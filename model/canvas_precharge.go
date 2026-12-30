package model

import (
	"context"
	"math"
	"math/big"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/dto"
)

// pricingMode 从原价表恢复五种模式，避免迁移时重写历史版本。
func (p CanvasPrice) pricingMode() string {
	switch p.Unit {
	case "image":
		return "image"
	case "second":
		if p.Input != nil || p.Mode == "second_io" {
			return "second_io"
		}
		return "second"
	default:
		if p.VideoWithoutInput != nil || p.VideoWithInput != nil {
			return "video_token"
		}
		return "token"
	}
}

// hasSecondOutputPrice 按秒计费的规格必须有正输出价，零输入价仍表示参考视频免费。
func (p CanvasPrice) hasSecondOutputPrice() bool {
	if p.Output == nil {
		return false
	}
	_, err := canvasMoney(*p.Output, true)
	return err == nil
}

// validTier 只允许当前模式对应的规格和价格通道。
func (p CanvasPrice) validTier() bool {
	if p.Unit == "second" && !p.hasSecondOutputPrice() {
		return false
	}
	switch p.pricingMode() {
	case "image":
		return slices.Contains([]string{"", "1.5k", "2k", "3k"}, p.Spec) && p.Output != nil
	case "token":
		return slices.Contains([]string{"", "1.5k", "2k", "3k", "8k", "16k", "24k", "48k"}, p.Spec)
	default:
		return slices.Contains([]string{"480p", "720p", "1080p", "4k"}, p.Spec) || p.Spec == "4k-hdr" && p.pricingMode() == "second_io"
	}
}

// ResetCanvasPricing 只重置在表中的型号，保留自定义型号的价格、标签和删除记录。
func ResetCanvasPricing(ctx context.Context, actor int, rev int64) (CanvasPricing, error) {
	p, err := ReadCanvasPricing(ctx)
	if err != nil {
		return CanvasPricing{}, err
	}
	if p.Revision != rev {
		return CanvasPricing{}, ErrPointConflict
	}
	defaults := defaultCanvasPricing()
	var items []CanvasPrice
	restored := map[string]bool{}
	for _, row := range p.Items {
		if restored[row.Model] {
			continue
		}
		for _, d := range defaults.Items {
			if d.Model != row.Model {
				continue
			}
			d.Tags, d.BillingMethod = row.Tags, row.BillingMethod
			items = append(items, d)
			restored[row.Model] = true
		}
		if !restored[row.Model] {
			row.Multiplier = "1"
			items = append(items, row)
		}
	}
	p.Items = append([]CanvasPrice{}, items...)
	p.Replace = true
	return SaveCanvasPricing(ctx, actor, p)
}

// precharge 按服务端计量锁定原价、倍率和可用批次，分配完成前不舍入原价。
func (p CanvasPricing) precharge(in CanvasEstimateRequest, batches []PointBatch) (canvasTerms, error) {
	t := canvasTerms{DiscountBilling: true}
	if !validChannelModel(in.Model, nil) || len(in.Spec) > 64 || in.Spec != "" && !validChannelModel(in.Spec, nil) {
		return t, ErrPointInput
	}
	// 步骤1：记录完整规格表。分辨率未指定时，以本次实际使用的变体选择最高价。
	var selected CanvasPrice
	high := new(big.Rat)
	for _, row := range p.Items {
		if row.Model != in.Model {
			continue
		}
		t.Prices = append(t.Prices, row)
		// 只有视频模式在缺省分辨率时选最高单价。文本、音频和图片需使用通用价。
		if in.Spec != "" || row.pricingMode() == "image" || row.pricingMode() == "token" {
			continue
		}
		price := row.Output
		if row.pricingMode() == "video_token" {
			price = row.VideoWithoutInput
			if in.Usage.VideoWithInput > 0 {
				price = row.VideoWithInput
			}
		}
		if price == nil {
			continue
		}
		rate, e := canvasMoney(*price, false)
		if e != nil {
			return t, e
		}
		if rate.Cmp(high) > 0 {
			high = rate
			selected = row
		}
	}
	if selected.Model == "" {
		row, e := p.rate(in.Model, in.Spec)
		if e != nil {
			return t, e
		}
		selected = row
	}
	if selected.validate() != nil {
		return t, ErrPointInput
	}
	t.Price = selected
	u := in.Usage
	if u.Input < 0 || u.Input > math.MaxInt32/2 || u.Output < -1 || u.Output > math.MaxInt32/2 || u.VideoWithInput < 0 || u.VideoWithoutInput < 0 || u.VideoWithInput > 0 && u.VideoWithoutInput > 0 || u.CacheRead < 0 || u.CacheWrite < 0 || u.ImageInput < 0 || u.AudioInput < 0 || u.AudioOutput < 0 {
		return t, ErrPointInput
	}
	// 步骤2：逐模式预估。按 Token 只使用输入价格，分辨率 Token 固定预留 25 万。
	switch selected.pricingMode() {
	case "token":
		if u.Output < 0 {
			return t, ErrPointInput
		}
		u = CanvasUsage{Input: max(u.Input, 500) + u.Output}
	case "video_token":
		if u.VideoWithInput > 0 {
			u = CanvasUsage{VideoWithInput: 250000}
		} else {
			u = CanvasUsage{VideoWithoutInput: 250000}
		}
	case "image":
		if u.Output < 0 || u.Output > dto.MaxImageN || u.Input > dto.MaxImageN {
			return t, ErrPointInput
		}
		u = CanvasUsage{Input: u.Input, Output: max(1, u.Output)}
	case "second", "second_io":
		if u.Output <= 0 {
			u.Output = 5
		}
		if selected.pricingMode() == "second_io" {
			u.Output = min(u.Output, 45)
		}
		if u.Output > dto.MaxTaskDurationSeconds {
			return t, ErrPointInput
		}
		u = CanvasUsage{Output: u.Output}
	}
	amount, err := selected.baseAmount(u)
	if err != nil {
		return t, err
	}
	in.Usage = u
	t.Estimate = CanvasEstimate{CanvasEstimateRequest: in, Revision: p.Revision, Multiplier: selected.Multiplier}
	t.Estimate.setAmount(amount, true)
	if amount.Sign() <= 0 {
		return t, ErrCanvasPrice
	}
	// 步骤3：名单包含未参与首扣的有效批次。后续只更新其可用量，不再读现价或偏好。
	for _, b := range batches {
		if b.Remaining <= 0 || b.Status == "cleared" || b.Status == "expired" {
			continue
		}
		if e := b.lockCanvasPrice(p.FreeUnitPrice); e != nil {
			if b.PriceRatio != "" {
				return t, e
			}
			continue
		}
		if canvasDecimalValue(b.UnitPrice).Sign() <= 0 {
			continue
		}
		t.Batches = append(t.Batches, canvasBatchPrice{
			BatchID: b.ID, Source: b.Source, PointSource: b.canvasPointOrigin(),
			UnitPrice: b.UnitPrice, Discount: b.Discount, Points: b.Remaining, ExpiresAt: b.ExpiresAt,
		})
	}
	if len(batches) == 0 {
		return t, ErrPointBalance
	}
	allocation, err := allocateCanvasMoney(amount, t.Batches, selected.Multiplier)
	if err != nil {
		return t, err
	}
	t.Parts = allocation.parts
	t.Estimate.Points = allocation.points
	t.Estimate.Sufficient = allocation.remaining.Sign() == 0 && allocation.points > 0
	return t, nil
}

// CanvasPortion 的 Due 是该批承担的原价，Paid 是实际扣除积分按锁定单价折算的金额。
type CanvasPortion struct {
	BatchID     int64  `json:"batch_id,string"`
	Category    string `json:"category"`
	PointSource string `json:"point_source,omitempty"`
	Points      int64  `json:"points,string"`
	UnitPrice   string `json:"unit_price"`
	ExpiresAt   int64  `json:"expires_at"`
	Due         string `json:"due,omitempty"`
	Paid        string `json:"paid"`
}

type canvasAllocation struct {
	parts     []CanvasPortion
	points    int64
	remaining *big.Rat
}

// allocateCanvasMoney 在原价与积分之间按同一换算率双向换算。只有足额的批次
// 才向上取整，且它只承担剩余原价，不把进位产生的差值带到下一阶段。
func allocateCanvasMoney(amount *big.Rat, batches []canvasBatchPrice, multiplier string) (canvasAllocation, error) {
	out := canvasAllocation{remaining: new(big.Rat).Set(amount)}
	multiple, err := canvasMoney(multiplier, true)
	if err != nil || amount.Sign() < 0 {
		return out, ErrPointInput
	}
	for _, b := range batches {
		if out.remaining.Sign() == 0 {
			break
		}
		if b.Points <= 0 {
			continue
		}
		unit, err := canvasMoney(b.UnitPrice, false)
		if err != nil || unit.Sign() <= 0 {
			continue
		}
		discount, err := canvasComputedAmount(b.Discount)
		if err != nil || discount.Sign() <= 0 {
			return out, ErrPointInput
		}
		rate := new(big.Rat).Mul(discount, multiple)
		rate.Quo(rate, canvasFixedUnitPrice())
		required := new(big.Rat).Mul(out.remaining, rate)
		n := b.Points
		var due *big.Rat
		if required.Cmp(big.NewRat(n, 1)) > 0 {
			due = new(big.Rat).Quo(big.NewRat(n, 1), rate)
		} else {
			// 此处 required 已限定在 (0, b.Points]，取整后可安全转换。
			n = new(big.Int).Quo(required.Num(), required.Denom()).Int64()
			if !required.IsInt() {
				n++
			}
			due = new(big.Rat).Set(out.remaining)
		}
		if n > math.MaxInt64-out.points {
			return out, ErrPointInput
		}
		out.points += n
		out.remaining.Sub(out.remaining, due)
		out.parts = append(out.parts, CanvasPortion{
			BatchID: b.BatchID, Category: PointBatch{Source: b.Source}.canvasCategory(), PointSource: b.PointSource,
			Points: n, UnitPrice: b.UnitPrice, ExpiresAt: b.ExpiresAt,
			Due: due.FloatString(8), Paid: unit.Mul(unit, big.NewRat(n, 1)).FloatString(8),
		})
	}
	return out, nil
}

// allocateLegacyCanvasMoney 只结算升级前已扣款的任务。
func allocateLegacyCanvasMoney(amount string, batches []canvasBatchPrice) ([]CanvasPortion, int64, bool, error) {
	left, err := canvasComputedAmount(amount)
	if err != nil {
		return nil, 0, false, err
	}
	var parts []CanvasPortion
	var total int64
	for _, b := range batches {
		unit, e := canvasMoney(b.UnitPrice, false)
		if e != nil {
			return nil, 0, false, e
		}
		if unit.Sign() == 0 || b.Points <= 0 {
			continue
		}
		count, ok := new(big.Int).SetString(new(big.Rat).Quo(left, unit).FloatString(0), 10)
		if !ok || !count.IsInt64() {
			return nil, 0, false, ErrPointInput
		}
		if count.Sign() == 0 {
			// 正金额不足半个测试积分时仍由测试额度承接，不能跳过它去扣后面的实付积分。
			if b.PointSource != "test" || left.Sign() <= 0 {
				continue
			}
			count.SetInt64(1)
		}
		n := min(count.Int64(), b.Points)
		if n > math.MaxInt64-total {
			return nil, 0, false, ErrPointInput
		}
		total += n
		paid := new(big.Rat).Mul(unit, big.NewRat(n, 1))
		part := CanvasPortion{
			BatchID: b.BatchID, Category: PointBatch{Source: b.Source}.canvasCategory(), PointSource: b.PointSource,
			Points: n, UnitPrice: b.UnitPrice, ExpiresAt: b.ExpiresAt, Due: paid.FloatString(8), Paid: paid.FloatString(8),
		}
		if n == count.Int64() {
			part.Due = left.FloatString(8)
			return append(parts, part), total, true, nil
		}
		parts = append(parts, part)
		left.Sub(left, paid)
	}
	return parts, total, false, nil
}

// actualCharge 依据提交时的价表和变体核对可信终态，缺失必需的计量则等待补查。
func (t canvasTerms) actualCharge(u CanvasUsage) (CanvasEstimate, error) {
	out := t.Estimate
	p := t.Price
	mode := p.pricingMode()
	if mode == "video_token" || mode == "second" || mode == "second_io" {
		if u.Spec == "" {
			return out, ErrCanvasPending
		}
		var e error
		p, e = (CanvasPricing{Items: t.Prices}).rate(p.Model, strings.ToLower(u.Spec))
		if e != nil || p.pricingMode() != mode {
			return out, ErrCanvasPrice
		}
		out.Spec = u.Spec
	}
	if mode == "video_token" && (t.Estimate.Usage.VideoWithInput > 0) != (u.VideoWithInput > 0) {
		return out, ErrPointConflict
	}
	out.Usage = u
	u.Spec = ""
	if mode == "token" {
		// 可选通道关闭时按零结算，仍在日志中保留真实用量。
		zero := "0"
		for _, field := range []**string{&p.Output, &p.CacheRead, &p.CacheWrite, &p.ImageInput, &p.AudioInput, &p.AudioOutput} {
			if *field == nil {
				*field = &zero
			}
		}
	}
	if mode == "second" {
		u.Input = 0
	}
	if mode == "second_io" && p.Input == nil {
		zero := "0"
		p.Input = &zero
	}
	if u == (CanvasUsage{}) && mode == "token" {
		out.setAmount(new(big.Rat), t.DiscountBilling)
		return out, nil
	}
	var amount *big.Rat
	var err error
	if t.DiscountBilling {
		amount, err = p.baseAmount(u)
	} else {
		amount, err = p.legacyAmount(u)
	}
	if err != nil {
		return out, err
	}
	out.setAmount(amount, t.DiscountBilling)
	return out, nil
}
