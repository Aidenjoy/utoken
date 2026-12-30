package model

import (
	"context"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/dto"
	"gorm.io/gorm"
)

// CanvasPrice 保存一组型号和规格的基准元价。nil 代表该分量没有定价，不等价于零。
type CanvasPrice struct {
	Mode              string   `json:"mode,omitempty"`
	Tags              []string `json:"tags,omitempty"`
	BillingMethod     string   `json:"billing_method,omitempty"`
	ImageInput        *string  `json:"image_input"`
	AudioInput        *string  `json:"audio_input"`
	AudioOutput       *string  `json:"audio_output"`
	Model             string   `json:"model"`
	Spec              string   `json:"spec"`
	Unit              string   `json:"unit"`
	Multiplier        string   `json:"multiplier"`
	Input             *string  `json:"input"`
	Output            *string  `json:"output"`
	CacheRead         *string  `json:"cache_read"`
	CacheWrite        *string  `json:"cache_write"`
	VideoWithInput    *string  `json:"video_with_input"`
	VideoWithoutInput *string  `json:"video_without_input"`
}

// CanvasPricing 管理员整组读取、乐观更新，配置版本和任务快照分离。
type CanvasPricing struct {
	Replace       bool          `json:"replace,omitempty"`
	Removed       []string      `json:"removed,omitempty"`
	Revision      int64         `json:"revision"`
	FreeUnitPrice string        `json:"free_unit_price"`
	Items         []CanvasPrice `json:"items"`
}

// CanvasRate 仅公开用户选择模型时显示的倍率，能力仍由授权目录控制。
type CanvasRate struct {
	Tags          []string `json:"tags,omitempty"`
	BillingMethod string   `json:"billing_method,omitempty"`
	Mode          string   `json:"mode,omitempty"`
	Priced        bool     `json:"priced"`
	Unit          string   `json:"unit"`
	Model         string   `json:"model"`
	Spec          string   `json:"spec"`
	Multiplier    string   `json:"multiplier"`
}

// CanvasRates 提供同一配置版本下的全部倍率。
type CanvasRates struct {
	BillingEnabled bool         `json:"billing_enabled"`
	Revision       int64        `json:"revision"`
	Items          []CanvasRate `json:"items"`
}

// CanvasUsage 记录各列独立计量值。缓存量不再重复计入普通输入。
type CanvasUsage struct {
	Spec              string `json:"spec,omitempty"`
	ImageInput        int64  `json:"image_input,omitempty"`
	AudioInput        int64  `json:"audio_input,omitempty"`
	AudioOutput       int64  `json:"audio_output,omitempty"`
	Input             int64  `json:"input"`
	Output            int64  `json:"output"`
	CacheRead         int64  `json:"cache_read"`
	CacheWrite        int64  `json:"cache_write"`
	VideoWithInput    int64  `json:"video_with_input"`
	VideoWithoutInput int64  `json:"video_without_input"`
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
func (p CanvasPrice) columns() [9]*string {
	return [9]*string{p.Input, p.Output, p.CacheRead, p.CacheWrite, p.VideoWithInput, p.VideoWithoutInput, p.ImageInput, p.AudioInput, p.AudioOutput}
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
		if p.ImageInput != nil || p.AudioInput != nil || p.AudioOutput != nil || p.CacheRead != nil || p.CacheWrite != nil || p.VideoWithInput != nil || p.VideoWithoutInput != nil {
			return ErrPointInput
		}
	case "million_tokens":
		if (p.VideoWithInput != nil || p.VideoWithoutInput != nil) && (p.ImageInput != nil || p.AudioInput != nil || p.AudioOutput != nil || p.Input != nil || p.Output != nil || p.CacheRead != nil || p.CacheWrite != nil) {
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

// canvasPricingCatalog 返回已发布价目及渠道是否受管，受管渠道统一按画布积分计费。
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
		if !included[item.Model] && !slices.Contains(p.Removed, item.Model) {
			p.Items = append(p.Items, CanvasPrice{Model: item.Model, Unit: "million_tokens", Multiplier: "1"})
			included[item.Model] = true
		}
	}
	return p, channel.Managed(), nil
}

// ReadCanvasRates 公开标签、计价模式、规格、单位和倍率，不返回渠道价格。目录有型号而基准全空时不承诺可计价。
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
		if item.Unit == "second" {
			priced = item.hasSecondOutputPrice()
		}
		rates.Items = append(rates.Items, CanvasRate{Tags: item.Tags, BillingMethod: item.BillingMethod, Mode: item.pricingMode(), Priced: priced, Unit: item.Unit, Model: item.Model, Spec: item.Spec, Multiplier: item.Multiplier})
	}
	return rates, nil
}

// SaveCanvasPricing 只接受完整的价格表，避免用单行试算样例覆盖其他定价。
func SaveCanvasPricing(ctx context.Context, uid int, p CanvasPricing) (CanvasPricing, error) {
	free, err := canvasMoney(p.FreeUnitPrice, true)
	if err != nil || free.FloatString(8) == "0.00000000" {
		return CanvasPricing{}, ErrPointInput
	}
	p.FreeUnitPrice = free.FloatString(8)
	if len(p.FreeUnitPrice) > 40 {
		return CanvasPricing{}, ErrPointInput
	}
	if p.Revision < 0 || p.Items == nil || len(p.Items) == 0 && !p.Replace {
		return CanvasPricing{}, ErrPointInput
	}
	prior, err := canvasPricing(DB.WithContext(ctx))
	if err != nil {
		return CanvasPricing{}, err
	}
	if p.Revision != prior.Revision {
		return CanvasPricing{}, ErrPointConflict
	}
	seen := make(map[[2]string]bool, len(p.Items))
	models := map[string]CanvasPrice{}
	for i := range p.Items {
		item := &p.Items[i]
		item.Spec = strings.ToLower(item.Spec)
		if item.Multiplier == "" {
			item.Multiplier = "1"
		}
		mode := item.pricingMode()
		if item.Mode != "" && item.Mode != mode || len(item.Tags) > 32 || len(item.BillingMethod) > 64 {
			return CanvasPricing{}, ErrPointInput
		}
		if other, ok := models[item.Model]; ok && (mode != other.pricingMode() || item.Multiplier != other.Multiplier || !slices.Equal(other.Tags, item.Tags) || other.BillingMethod != item.BillingMethod) {
			return CanvasPricing{}, ErrPointInput
		}
		for _, tag := range item.Tags {
			if len(tag) > 128 || strings.TrimSpace(tag) == "" {
				return CanvasPricing{}, ErrPointInput
			}
		}
		if !item.validTier() {
			// 历史无模式规格和停用的秒价可以原样保留，不能新增或借改价启用无效档位。
			if !slices.ContainsFunc(prior.Items, func(old CanvasPrice) bool {
				return old.Mode == item.Mode && (old.Mode == "" || old.Unit == "second" && !old.hasSecondOutputPrice()) &&
					old.Model == item.Model && old.Spec == item.Spec &&
					old.pricingMode() == mode && reflect.DeepEqual(old.columns(), item.columns())
			}) {
				return CanvasPricing{}, ErrPointInput
			}
		}
		models[item.Model] = *item
		key := [2]string{item.Model, item.Spec}
		if seen[key] || item.validate() != nil {
			return CanvasPricing{}, ErrPointInput
		}
		seen[key] = true
	}
	p.Removed = nil
	for _, name := range prior.Removed {
		if _, ok := models[name]; !ok {
			p.Removed = append(p.Removed, name)
		}
	}
	if p.Replace {
		catalog, _, e := canvasPricingCatalog(ctx)
		if e != nil {
			return CanvasPricing{}, e
		}
		for _, item := range catalog.Items {
			if _, ok := models[item.Model]; !ok && !slices.Contains(p.Removed, item.Model) {
				p.Removed = append(p.Removed, item.Model)
			}
		}
	}
	for _, item := range prior.Items {
		if !p.Replace && !seen[[2]string{item.Model, item.Spec}] {
			return CanvasPricing{}, ErrPointInput
		}
	}
	p.Replace = false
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

// baseAmount 只计算用量原价。倍率在按批次换算积分时应用一次。
func (p CanvasPrice) baseAmount(u CanvasUsage) (*big.Rat, error) {
	if p.validate() != nil || u == (CanvasUsage{}) || u.VideoWithInput != 0 && u.VideoWithoutInput != 0 {
		return nil, ErrPointInput
	}
	limit := int64(math.MaxInt32 / 2)
	switch p.Unit {
	case "image":
		limit = dto.MaxImageN
	case "second":
		// 预扣和终态可能命中不同分辨率，历史锁价中的空价或零价也不能结算。
		if !p.hasSecondOutputPrice() {
			return nil, ErrCanvasPrice
		}
		limit = dto.MaxTaskDurationSeconds
	}
	total := new(big.Rat)
	prices := p.columns()
	for i, n := range []int64{u.Input, u.Output, u.CacheRead, u.CacheWrite, u.VideoWithInput, u.VideoWithoutInput, u.ImageInput, u.AudioInput, u.AudioOutput} {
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
	return total, nil
}

// legacyAmount 仅供已经按含倍率金额预扣的旧任务结算。
func (p CanvasPrice) legacyAmount(u CanvasUsage) (*big.Rat, error) {
	total, err := p.baseAmount(u)
	if err != nil {
		return nil, err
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
	if batch.UnitPrice != "" {
		return canvasMoney(batch.UnitPrice, false)
	}
	if batch.PriceRatio != "" {
		// 原零元方案经过零元补差后，后续期仍须发放目标档积分。零价批次仅保留到账，扣款时跳过。
		if batch.PriceRatio == "0" && batch.Source == "member" && batch.PriceCents == 0 && batch.PricePoints == 0 {
			return new(big.Rat), nil
		}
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

// canvasBatchPrice 按冻结顺序保留来源、积分数和精确元单价，补扣也沿用受理时的来源。
type canvasBatchPrice struct {
	ExpiresAt   int64
	BatchID     int64
	Source      string
	PointSource string `json:",omitempty"`
	Points      int64
	UnitPrice   string
	Discount    string `json:",omitempty"`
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

// QuoteCanvasPoints 按本人有效批次和服务端模型类型试算，返回预扣金额、积分及是否足额，不冻结积分。
func QuoteCanvasPoints(ctx context.Context, uid int, in CanvasEstimateRequest) (CanvasEstimate, error) {
	tx := DB.WithContext(ctx)
	member, _, err := canvasMembership(tx, uid, tx.NowFunc().Unix())
	if err != nil {
		return CanvasEstimate{}, err
	}
	if !member.allowsModel(in.Model, "") {
		return CanvasEstimate{}, ErrCanvasModelAccess
	}
	p, err := canvasPricing(tx)
	if err != nil {
		return CanvasEstimate{}, err
	}
	batches, err := CanvasBatches(tx, uid)
	if err != nil {
		return CanvasEstimate{}, err
	}
	terms, err := p.precharge(in, canvasModelBatches(batches, in.Model))
	return terms.Estimate, err
}

// auditCanvasPricing 按模型合并不同分辨率。删除保留旧表，增加保留新表，免费单价单独记账。
func auditCanvasPricing(tx *gorm.DB, user *User, request string, previous, current CanvasPricing) error {
	old, next := map[string][]CanvasPrice{}, map[string][]CanvasPrice{}
	names := map[string]bool{}
	for _, p := range previous.Items {
		old[p.Model] = append(old[p.Model], p)
		names[p.Model] = true
	}
	for _, p := range current.Items {
		next[p.Model] = append(next[p.Model], p)
		names[p.Model] = true
	}
	var keys []string
	for name := range names {
		if !reflect.DeepEqual(old[name], next[name]) {
			keys = append(keys, name)
		}
	}
	slices.Sort(keys)
	for i, name := range keys {
		action := "edit"
		if old[name] == nil {
			action = "add"
		} else if next[name] == nil {
			action = "remove"
		}
		obj := "canvas/model/" + name
		if len(obj) > 128 {
			obj = "canvas/model/" + CompatDigest(name)
		}
		if err := auditOperation(tx, user, "canvas.pricing."+action, obj, "", fmt.Sprintf("%s:%d", request, i), old[name], next[name]); err != nil {
			return err
		}
	}
	if previous.FreeUnitPrice != current.FreeUnitPrice {
		return auditOperation(tx, user, "canvas.pricing", "canvas/free_unit_price", "", request, previous.FreeUnitPrice, current.FreeUnitPrice)
	}
	if len(keys) == 0 {
		return auditOperation(tx, user, "canvas.pricing", "canvas/pricing", "", request, previous.Revision, current.Revision)
	}
	return nil
}
