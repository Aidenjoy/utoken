package model

import (
	"context"
	"math"
	"math/big"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/dto"
	"gorm.io/gorm"
)

// CanvasPrice 保存一组型号和规格的基准元价。nil 代表该分量没有定价，不等价于零。
type CanvasPrice struct {
	Model             string  `json:"model"`
	Spec              string  `json:"spec"`
	Unit              string  `json:"unit"`
	Multiplier        string  `json:"multiplier"`
	Input             *string `json:"input"`
	Output            *string `json:"output"`
	CacheRead         *string `json:"cache_read"`
	CacheWrite        *string `json:"cache_write"`
	VideoWithInput    *string `json:"video_with_input"`
	VideoWithoutInput *string `json:"video_without_input"`
}

// CanvasPricing 管理员整组读取、乐观更新，配置版本和任务快照分离。
type CanvasPricing struct {
	Revision      int64         `json:"revision"`
	FreeUnitPrice string        `json:"free_unit_price"`
	Items         []CanvasPrice `json:"items"`
}

// CanvasRate 仅公开用户选择模型时显示的倍率，能力仍由授权目录控制。
type CanvasRate struct {
	Priced     bool   `json:"priced"`
	Unit       string `json:"unit"`
	Model      string `json:"model"`
	Spec       string `json:"spec"`
	Multiplier string `json:"multiplier"`
}

// CanvasRates 提供同一配置版本下的全部倍率。
type CanvasRates struct {
	BillingEnabled bool         `json:"billing_enabled"`
	Revision       int64        `json:"revision"`
	Items          []CanvasRate `json:"items"`
}

// CanvasUsage 记录各列独立计量值。缓存量不再重复计入普通输入。
type CanvasUsage struct {
	Input             int64 `json:"input"`
	Output            int64 `json:"output"`
	CacheRead         int64 `json:"cache_read"`
	CacheWrite        int64 `json:"cache_write"`
	VideoWithInput    int64 `json:"video_with_input"`
	VideoWithoutInput int64 `json:"video_without_input"`
}

// CanvasEstimateRequest 仅供试算。实际任务使用经服务端转换后的规格和用量。
type CanvasEstimateRequest struct {
	Model string      `json:"model"`
	Spec  string      `json:"spec"`
	Usage CanvasUsage `json:"usage"`
}

// CanvasEstimate 返回按版本锁定的金额、积分及余额是否充足。
type CanvasEstimate struct {
	CanvasEstimateRequest
	Revision    int64  `json:"revision"`
	Multiplier  string `json:"multiplier"`
	Amount      string `json:"amount"`
	ExactAmount string `json:"exact_amount,omitempty"`
	Points      int64  `json:"points,string"`
	Sufficient  bool   `json:"sufficient"`
}

const maxCanvasPriceRatio = 2048

var (
	canvasDecimal = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
	canvasRatio   = regexp.MustCompile(`^[1-9][0-9]*(/[1-9][0-9]*)?$`)
)

// canvasMoney 仅解析非负十进制配置。限制输入长度，拒绝指数、分数、NaN。
func canvasMoney(value string, positive bool) (*big.Rat, error) {
	if len(value) > 40 {
		return nil, ErrPointInput
	}
	v, err := canvasComputedAmount(value)
	if err != nil || positive && v.Sign() == 0 {
		return nil, ErrPointInput
	}
	return v, nil
}

// canvasComputedAmount 两项最多 40 字符的配置相乘，另含用量及百万分母，内部计算结果可比单项更长。
func canvasComputedAmount(value string) (*big.Rat, error) {
	if len(value) > 100 || !canvasDecimal.MatchString(value) {
		return nil, ErrPointInput
	}
	v, ok := new(big.Rat).SetString(value)
	if !ok {
		return nil, ErrPointInput
	}
	return v, nil
}

// columns 保持基准和用量的列顺序一致。
func (p CanvasPrice) columns() [6]*string {
	return [6]*string{p.Input, p.Output, p.CacheRead, p.CacheWrite, p.VideoWithInput, p.VideoWithoutInput}
}

// validate 防止错误单位把百万 token 当作单个计量，或把缺失分量当作免费。
func (p CanvasPrice) validate() error {
	if !validChannelModel(p.Model, nil) || len(p.Spec) > 64 || p.Spec != "" && !validChannelModel(p.Spec, nil) {
		return ErrPointInput
	}
	if _, err := canvasMoney(p.Multiplier, true); err != nil {
		return err
	}
	switch p.Unit {
	case "image", "second":
		if p.CacheRead != nil || p.CacheWrite != nil || p.VideoWithInput != nil || p.VideoWithoutInput != nil {
			return ErrPointInput
		}
	case "million_tokens":
		if (p.VideoWithInput != nil || p.VideoWithoutInput != nil) && (p.Input != nil || p.Output != nil || p.CacheRead != nil || p.CacheWrite != nil) {
			return ErrPointInput
		}
	default:
		return ErrPointInput
	}
	for _, value := range p.columns() {
		if value != nil {
			if _, err := canvasMoney(*value, false); err != nil {
				return err
			}
		}
	}
	return nil
}

// canvasPricing 从当前事务读取同一版配置。未保存时使用原表。
func canvasPricing(tx *gorm.DB) (CanvasPricing, error) {
	var p CanvasPricing
	revision, err := readCanvasConfig(tx, "pricing", &p)
	if err != nil {
		return CanvasPricing{}, err
	}
	if revision == 0 {
		return defaultCanvasPricing(), nil
	}
	p.Revision = revision
	return p, nil
}

// ReadCanvasPricing 同步已发布型号，未配置的型号先显示 1 倍和空基准，不授予调用权限。
func ReadCanvasPricing(ctx context.Context) (CanvasPricing, error) {
	p, _, err := canvasPricingCatalog(ctx)
	return p, err
}

// canvasPricingCatalog 同一份已发布目录决定倍率展示与受管渠道计费开关。
func canvasPricingCatalog(ctx context.Context) (CanvasPricing, bool, error) {
	p, err := canvasPricing(DB.WithContext(ctx))
	if err != nil {
		return CanvasPricing{}, false, err
	}
	channel, err := ReadChannel(ctx)
	if err != nil {
		return CanvasPricing{}, false, err
	}
	included := make(map[string]bool, len(p.Items))
	for _, item := range p.Items {
		included[item.Model] = true
	}
	for _, item := range channel.catalog("", "").Models {
		if !included[item.Model] {
			p.Items = append(p.Items, CanvasPrice{Model: item.Model, Unit: "million_tokens", Multiplier: "1"})
			included[item.Model] = true
		}
	}
	return p, CanvasBillingEnabled() && channel.Managed(), nil
}

// ReadCanvasRates 仅公开规格、单位和倍率。目录有型号而基准全空时不承诺可计价。
func ReadCanvasRates(ctx context.Context) (CanvasRates, error) {
	pricing, enabled, err := canvasPricingCatalog(ctx)
	if err != nil {
		return CanvasRates{}, err
	}
	rates := CanvasRates{BillingEnabled: enabled, Revision: pricing.Revision, Items: make([]CanvasRate, 0, len(pricing.Items))}
	for _, item := range pricing.Items {
		priced := false
		for _, value := range item.columns() {
			if value != nil {
				priced = true
				break
			}
		}
		rates.Items = append(rates.Items, CanvasRate{Priced: priced, Unit: item.Unit, Model: item.Model, Spec: item.Spec, Multiplier: item.Multiplier})
	}
	return rates, nil
}

// SaveCanvasPricing 只接受完整的价格表，避免用单行试算样例覆盖其他定价。
func SaveCanvasPricing(ctx context.Context, uid int, p CanvasPricing) (CanvasPricing, error) {
	if _, err := canvasMoney(p.FreeUnitPrice, true); err != nil {
		return CanvasPricing{}, err
	}
	if p.Revision < 0 || len(p.Items) == 0 {
		return CanvasPricing{}, ErrPointInput
	}
	seen := make(map[[2]string]bool, len(p.Items))
	for i := range p.Items {
		item := &p.Items[i]
		item.Spec = strings.ToLower(item.Spec)
		key := [2]string{item.Model, item.Spec}
		if seen[key] || item.validate() != nil {
			return CanvasPricing{}, ErrPointInput
		}
		seen[key] = true
	}
	prior, err := canvasPricing(DB.WithContext(ctx))
	if err != nil {
		return CanvasPricing{}, err
	}
	if p.Revision != prior.Revision {
		return CanvasPricing{}, ErrPointConflict
	}
	for _, item := range prior.Items {
		if !seen[[2]string{item.Model, item.Spec}] {
			return CanvasPricing{}, ErrPointInput
		}
	}
	if err := saveCanvasConfig(ctx, uid, "pricing", p.Revision, p); err != nil {
		return CanvasPricing{}, err
	}
	p.Revision++
	return p, nil
}

// rate 先匹配精确规格，再匹配工作台像素档位，最后回退该型号的通用价格。
func (p CanvasPricing) rate(model, spec string) (CanvasPrice, error) {
	class := canvasImageClass(spec)
	var tier, generic CanvasPrice
	for _, r := range p.Items {
		if r.Model != model {
			continue
		}
		if strings.EqualFold(r.Spec, spec) {
			return r, nil
		}
		if class != "" && strings.EqualFold(r.Spec, class) {
			tier = r
		} else if r.Spec == "" {
			generic = r
		}
	}
	if tier.Model != "" {
		return tier, nil
	}
	if generic.Model == "" {
		return CanvasPrice{}, ErrCanvasPrice
	}
	return generic, nil
}

// amount 按精确十进制计算基准、用量和倍率，中间步骤不截断。
func (p CanvasPrice) amount(u CanvasUsage) (*big.Rat, error) {
	if p.validate() != nil || u == (CanvasUsage{}) || u.VideoWithInput != 0 && u.VideoWithoutInput != 0 {
		return nil, ErrPointInput
	}
	limit := int64(math.MaxInt32 / 2)
	switch p.Unit {
	case "image":
		limit = dto.MaxImageN
	case "second":
		limit = dto.MaxTaskDurationSeconds
	}
	total := new(big.Rat)
	prices := p.columns()
	for i, n := range []int64{u.Input, u.Output, u.CacheRead, u.CacheWrite, u.VideoWithInput, u.VideoWithoutInput} {
		if n < 0 || n > limit {
			return nil, ErrPointInput
		}
		if n == 0 {
			continue
		}
		if prices[i] == nil {
			return nil, ErrCanvasPrice
		}
		rate, err := canvasMoney(*prices[i], false)
		if err != nil {
			return nil, err
		}
		total.Add(total, rate.Mul(rate, big.NewRat(n, 1)))
	}
	if p.Unit == "million_tokens" {
		total.Quo(total, big.NewRat(1000000, 1))
	}
	multiplier, err := canvasMoney(p.Multiplier, true)
	if err != nil {
		return nil, err
	}
	return total.Mul(total, multiplier), nil
}

// setAmount 新预扣及其结算用完整十进制金额，旧客户端继续读取八位 amount。
// 历史冻结没有 exact_amount，必须按原规则结算，避免实扣超出已冻结积分。
func (e *CanvasEstimate) setAmount(value *big.Rat, exact bool) {
	e.Amount = value.FloatString(8)
	e.ExactAmount = ""
	if exact {
		precision, _ := value.FloatPrec()
		e.ExactAmount = value.FloatString(precision)
	}
}

// billingAmount 返回与该笔任务预扣版本一致的元价。
func (e CanvasEstimate) billingAmount() string {
	if e.ExactAmount != "" {
		return e.ExactAmount
	}
	return e.Amount
}

// canvasUnitPrice 人工发放与免费领取共用免费单价，购买批次按原成交快照换算。
func canvasUnitPrice(batch PointBatch, freePrice string) (*big.Rat, error) {
	if batch.PriceRatio != "" {
		if (batch.Source != "member" && batch.Source != "recharge") || batch.PriceCents != 0 || batch.PricePoints != 0 ||
			len(batch.PriceRatio) > maxCanvasPriceRatio || !canvasRatio.MatchString(batch.PriceRatio) {
			return nil, ErrCanvasPending
		}
		// 仅接受正数的规范表示，防止同一单价以不同分数绕过幂等比对。
		unit, ok := new(big.Rat).SetString(batch.PriceRatio)
		if !ok || unit.RatString() != batch.PriceRatio {
			return nil, ErrCanvasPending
		}
		return unit, nil
	}
	switch batch.Source {
	case "register", "login", "admin":
		return canvasMoney(freePrice, true)
	case "member", "recharge":
		if batch.PriceCents > 0 && batch.PricePoints > 0 {
			return new(big.Rat).Quo(big.NewRat(batch.PriceCents, batch.PricePoints), big.NewRat(100, 1)), nil
		}
	}
	return nil, ErrCanvasPending
}

// canvasBatchPrice 按冻结顺序保留批次标识、积分数和精确元单价。分数形式避免重复舍入。
type canvasBatchPrice struct {
	BatchID   int64
	Source    string
	Points    int64
	UnitPrice string
}

// canvasCost 顺序抵扣人民币金额，仅最后一批舍入。返回总积分、实际参与批次数和是否足够。
func canvasCost(amount string, batches []canvasBatchPrice) (int64, int, bool, error) {
	left, err := canvasComputedAmount(amount)
	if err != nil {
		return 0, 0, false, err
	}
	var used int64
	for i, batch := range batches {
		unit, ok := new(big.Rat).SetString(batch.UnitPrice)
		if !ok || unit.Sign() <= 0 || batch.Points < 0 {
			return 0, 0, false, ErrCanvasPending
		}
		// 还需下一批时整批耗尽。此处不把残余金额提前折算成整数分。
		coverage := new(big.Rat).Mul(unit, big.NewRat(batch.Points, 1))
		if left.Cmp(coverage) > 0 && i+1 < len(batches) {
			if batch.Points > math.MaxInt64-used {
				return 0, 0, false, ErrPointInput
			}
			left.Sub(left, coverage)
			used += batch.Points
			continue
		}
		// 剩余金额可能不足末批半分，只对整笔成功计费设置一分下限。
		last, ok := new(big.Int).SetString(left.Quo(left, unit).FloatString(0), 10)
		if !ok || !last.IsInt64() || last.Int64() > math.MaxInt64-used {
			return 0, 0, false, ErrPointInput
		}
		points := max(int64(1), used+last.Int64())
		return points, i + 1, points-used <= batch.Points, nil
	}
	return 0, 0, false, ErrPointBalance
}

// estimate 固定报价版本及覆盖本次任务的原始批次单价，实际用量按同一快照结算。
func (p CanvasPricing) estimate(in CanvasEstimateRequest, batches []PointBatch) (canvasTerms, error) {
	var terms canvasTerms
	// 步骤1：固定本次用量与价格版本，新单按原始十进制金额计费。
	if !validChannelModel(in.Model, nil) || len(in.Spec) > 64 || in.Spec != "" && !validChannelModel(in.Spec, nil) {
		return terms, ErrPointInput
	}
	item, err := p.rate(in.Model, in.Spec)
	if err != nil {
		return terms, err
	}
	amount, err := item.amount(in.Usage)
	if err != nil {
		return terms, err
	}
	if len(batches) == 0 {
		return terms, ErrPointBalance
	}
	// 步骤2：不同批次按实付及含赠总分独立换算。仅当实际需要缺价批次时阻止扣款。
	rates := make([]canvasBatchPrice, len(batches))
	for i, batch := range batches {
		price, err := canvasUnitPrice(batch, p.FreeUnitPrice)
		if err == nil {
			rates[i] = canvasBatchPrice{BatchID: batch.ID, Source: batch.Source, Points: batch.Remaining, UnitPrice: price.RatString()}
		}
	}
	terms.Estimate = CanvasEstimate{CanvasEstimateRequest: in, Revision: p.Revision, Multiplier: item.Multiplier}
	terms.Estimate.setAmount(amount, true)
	points, n, enough, err := canvasCost(terms.Estimate.billingAmount(), rates)
	if err != nil {
		return terms, err
	}
	// 步骤3：仅保留参与试算的批次和已占用份额，后续结算不重新读取用户次序或现价。
	terms.Price, terms.Batches = item, rates[:n]
	left := points
	for i := range terms.Batches {
		terms.Batches[i].Points = min(left, rates[i].Points)
		left -= terms.Batches[i].Points
	}
	terms.Estimate.Points, terms.Estimate.Sufficient = points, enough
	return terms, nil
}

// QuoteCanvasPoints 按已到期次补发后的有效批次试算，不冻结积分，不接受前端提交的扣分结果。
func QuoteCanvasPoints(ctx context.Context, uid int, in CanvasEstimateRequest) (CanvasEstimate, error) {
	tx := DB.WithContext(ctx)
	p, err := canvasPricing(tx)
	if err != nil {
		return CanvasEstimate{}, err
	}
	batches, err := CanvasBatches(tx, uid)
	if err != nil {
		return CanvasEstimate{}, err
	}
	terms, err := p.estimate(in, canvasModelBatches(batches, in.Model))
	return terms.Estimate, err
}
