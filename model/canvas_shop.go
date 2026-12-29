package model

import (
	"context"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"
	"unicode"

	"gorm.io/gorm"
)

// CanvasProduct 保存一档充值卡或会员的一种周期，元价保留原始精度，支付按分，积分对外为整数字符串。
type CanvasProduct struct {
	ID            string   `json:"id"`
	Kind          string   `json:"kind"`
	Cycle         string   `json:"cycle"`
	Name          string   `json:"name"`
	Tag           string   `json:"tag"`
	Description   string   `json:"description,omitempty"`
	OffSale       bool     `json:"off_sale,omitempty"`
	PriceYuan     string   `json:"price_yuan,omitempty"`
	OriginalYuan  string   `json:"original_yuan,omitempty"`
	RenewYuan     string   `json:"renew_yuan,omitempty"`
	Rank          int64    `json:"rank"`
	PriceCents    int64    `json:"price_cents"`
	OriginalCents int64    `json:"original_cents"`
	RenewCents    *int64   `json:"renew_cents"`
	PaidPoints    int64    `json:"paid_points,string"`
	BonusPoints   int64    `json:"bonus_points,string"`
	ValidYears    int      `json:"valid_years"`
	ValidMonths   int      `json:"valid_months,omitempty"`
	PeriodPoints  int64    `json:"period_points,string"`
	Concurrency   int64    `json:"concurrency"`
	StorageGB     int64    `json:"storage_gb"`
	Models        []string `json:"models"`
}

// CanvasProducts 是可整组编辑的后台价目表，不接受派生价格。
type CanvasProducts struct {
	FormatVersion int             `json:"format_version,omitempty"`
	Revision      int64           `json:"revision"`
	Items         []CanvasProduct `json:"items"`
}

// CanvasOffer 返回卡片价格、购买资格和权益。参考单价不参与账本结算。
type CanvasOffer struct {
	CanvasProduct
	SavingCents    int64  `json:"saving_cents"`
	TotalPoints    int64  `json:"total_points,string"`
	Periods        int64  `json:"periods"`
	Days           int    `json:"days"`
	UnitPrice      string `json:"unit_price"`
	MonthlyCents   int64  `json:"monthly_cents"`
	MonthlyAmount  string `json:"monthly_amount,omitempty"`
	ExactUnitPrice string `json:"exact_unit_price,omitempty"`
	Purchasable    bool   `json:"purchasable"`
	Reason         string `json:"reason"`
	Upgrade        bool   `json:"upgrade"`
	TestQuota      bool   `json:"test_quota,omitempty"`
}

// CanvasShopCatalog 按登录用户过滤购买资格，支付能力独立展示。
type CanvasShopCatalog struct {
	AutoRenew bool          `json:"auto_renew"`
	Revision  int64         `json:"revision"`
	Items     []CanvasOffer `json:"items"`
	Methods   []string      `json:"methods"`
}

// CanvasSelection 唯一定位用户看过的商品和版本，不接受客户端指定金额。
type CanvasSelection struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Cycle    string `json:"cycle"`
	Revision int64  `json:"revision"`
}

// CanvasPurchaseQuote 是确认页和订单共同使用的服务端报价。
type CanvasPurchaseQuote struct {
	Revision         int64       `json:"revision"`
	Offer            CanvasOffer `json:"offer"`
	PayableCents     int64       `json:"payable_cents"`
	PayableRatio     string      `json:"payable_ratio,omitempty"`
	UpgradeUnitRatio string      `json:"upgrade_unit_ratio,omitempty"`
	Currency         string      `json:"currency"`
	Methods          []string    `json:"methods"`
	// 续费标价不等于已签约。当前普通支付只购买本次周期。
	AutoRenew     bool                 `json:"auto_renew"`
	UpgradeDetail *CanvasUpgradeDetail `json:"upgrade_detail,omitempty"`
	upgradeFromID int64
}

// CanvasMembership 为当前权益或最近已过期方案，生效档位来自购买快照，非会员并发读取当前配置。
type CanvasMembership struct {
	Status        string   `json:"status"`
	PlanID        string   `json:"plan_id"`
	Name          string   `json:"name"`
	Cycle         string   `json:"cycle"`
	ExpiresAt     int64    `json:"expires_at"`
	AutoRenew     bool     `json:"auto_renew"`
	Concurrency   int64    `json:"concurrency"`
	StorageGB     int64    `json:"storage_gb"`
	Models        []string `json:"models"`
	Rank          int64    `json:"rank,omitempty"`
	PriceCents    int64    `json:"price_cents"`
	PriceYuan     string   `json:"price_yuan,omitempty"`
	OriginalCents int64    `json:"original_cents"`
	OriginalYuan  string   `json:"original_yuan,omitempty"`
	RenewYuan     string   `json:"renew_yuan,omitempty"`
	RenewCents    *int64   `json:"renew_cents"`
	PeriodPoints  int64    `json:"period_points,string"`
	Periods       int64    `json:"periods"`
	Period        int64    `json:"period"`
	PeriodEnd     int64    `json:"period_end"`
	TestQuota     bool     `json:"test_quota,omitempty"`
}

// defaultCanvasProducts 对照原表 72、85、89、92。会员按年、季、月展示，空白模型列不推导权限。
func defaultCanvasProducts() []CanvasProduct {
	items := []CanvasProduct{
		{ID: "heavy", Name: "重度创作", PaidPoints: 90000, BonusPoints: 90000, PriceCents: 599900, OriginalCents: 1199900},
		{ID: "worry_free", Name: "无忧创作", PaidPoints: 225000, BonusPoints: 225000, PriceCents: 1499900, OriginalCents: 2999900},
		{ID: "light", Name: "轻量尝鲜", PaidPoints: 7500, BonusPoints: 3750, PriceCents: 49900, OriginalCents: 74900},
		{ID: "daily", Name: "日常创作", PaidPoints: 15000, BonusPoints: 7500, PriceCents: 99900, OriginalCents: 149900},
		{ID: "project", Name: "项目启动", PaidPoints: 30000, BonusPoints: 15000, PriceCents: 199900, OriginalCents: 299900},
		{ID: "frequent", Name: "高频创作", PaidPoints: 45000, BonusPoints: 22500, PriceCents: 299900, OriginalCents: 449900},
	}
	for i := range items {
		items[i].Kind, items[i].Cycle, items[i].ValidYears, items[i].Models = "pack", "once", 2, []string{}
	}
	tiers := []CanvasProduct{
		{ID: "standard", Name: "标准版", Tag: "新手尝鲜", PeriodPoints: 1500, Concurrency: 5, StorageGB: 10},
		{ID: "advanced", Name: "进阶版", Tag: "日常使用", PeriodPoints: 4600, Concurrency: 8, StorageGB: 20},
		{ID: "pro", Name: "高级版", Tag: "工作常用", PeriodPoints: 16300, Concurrency: 11, StorageGB: 30},
		{ID: "deluxe", Name: "豪华版", Tag: "专业必选", PeriodPoints: 32800, Concurrency: 20, StorageGB: 50},
		{ID: "supreme", Name: "至尊版", Tag: "全能创作", PeriodPoints: 92000, Concurrency: 30, StorageGB: 60},
	}
	// 每档依次为现价、原价、续价（分）。至尊年付无续价。
	for _, group := range []struct {
		cycle  string
		prices [5][3]int64
	}{
		{"year", [5][3]int64{{56900, 72900, 59900}, {119900, 219900, 179900}, {389900, 739900, 509900}, {669900, 1499900, 739900}, {1699900, 4099900, 0}}},
		{"quarter", [5][3]int64{{17900, 18900, 18900}, {49900, 55900, 55900}, {159900, 189900, 189900}, {269900, 349900, 349900}, {669900, 899900, 899900}}},
		{"month", [5][3]int64{{6600, 6600, 6600}, {19900, 19900, 19900}, {64900, 66900, 66900}, {119900, 129900, 129900}, {309900, 356900, 356900}}},
	} {
		for i, p := range tiers {
			values := group.prices[i]
			p.Kind, p.Cycle, p.Rank, p.Models = "plan", group.cycle, int64(i+1), []string{}
			p.PriceCents, p.OriginalCents = values[0], values[1]
			if values[2] > 0 {
				p.RenewCents = &values[2]
			}
			items = append(items, p)
		}
	}
	return items
}

// validate 校验新旧版本共用的商品身份、价格和权益边界。仅新版要求的上架规则在保存时校验。
func (products CanvasProducts) validate() error {
	if products.Items == nil {
		return ErrPointInput
	}
	const maxSafe = 1<<53 - 1
	seen := make(map[[2]string]bool)
	tiers := make(map[string]bool)
	for _, p := range products.Items {
		key := [2]string{p.ID, p.Cycle}
		if seen[key] || !validLimits(p.PaidPoints, p.BonusPoints, p.PeriodPoints) || !pointKey.MatchString(p.ID) || strings.TrimSpace(p.Name) == "" || len(p.Name) > 128 || len(p.Tag) > 128 ||
			strings.IndexFunc(p.Name+p.Tag, unicode.IsControl) >= 0 || p.Models == nil || len(p.Description) > 1000 ||
			strings.IndexFunc(p.Description, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' }) >= 0 {
			return ErrPointInput
		}
		price := p.salePrice().amount()
		original := canvasSalePrice{p.OriginalCents, p.OriginalYuan}.amount()
		if price == nil || original == nil || original.Cmp(price) < 0 || (p.RenewCents == nil && p.RenewYuan != "") {
			return ErrPointInput
		}
		seen[key] = true
		switch p.Kind {
		case "pack":
			if p.Cycle != "once" || p.PaidPoints+p.BonusPoints <= 0 || p.PriceCents <= 0 || !validLimits(p.PaidPoints+p.BonusPoints) ||
				p.ValidYears < 0 || p.ValidYears > 9999-time.Now().Year() || p.ValidMonths < 0 || p.months() < 1 || p.months() > (9999-time.Now().Year())*12 || p.PeriodPoints != 0 || p.RenewCents != nil || p.Rank != 0 ||
				p.Concurrency != 0 || p.StorageGB != 0 || len(p.Models) != 0 {
				return ErrPointInput
			}
		case "plan":
			periods, _ := p.term()
			if periods == 0 || (p.PeriodPoints > 0 && p.PriceCents == 0) || !validLimits(p.PeriodPoints*periods) ||
				p.Rank < 1 || p.Rank > maxSafe || p.Concurrency < 0 || p.StorageGB < 0 || p.Concurrency > maxSafe || p.StorageGB > maxSafe ||
				p.ValidYears != 0 || p.ValidMonths != 0 || p.PaidPoints != 0 || p.BonusPoints != 0 {
				return ErrPointInput
			}
			if p.RenewCents != nil && (*p.RenewCents <= 0 || (canvasSalePrice{*p.RenewCents, p.RenewYuan}).amount() == nil) {
				return ErrPointInput
			}
			tiers[p.ID] = true
			models := make(map[string]bool)
			for _, name := range p.Models {
				if models[name] || !validChannelModel(name, nil) {
					return ErrPointInput
				}
				models[name] = true
			}
		default:
			return ErrPointInput
		}
	}
	for id := range tiers {
		if seen[[2]string{id, "once"}] || !seen[[2]string{id, "year"}] || !seen[[2]string{id, "quarter"}] || !seen[[2]string{id, "month"}] {
			return ErrPointInput
		}
	}
	return nil
}

// months 新配置按月销售，既有的整年订单按相同的日历跨度履约。
func (p CanvasProduct) months() int {
	if p.ValidMonths > 0 {
		return p.ValidMonths
	}
	return p.ValidYears * 12
}

// sortOffers 对每个周期分别按现价排序，已下架档也参与档次判断。
func (products *CanvasProducts) sortOffers() {
	cycles := []string{"once", "year", "quarter", "month"}
	slices.SortStableFunc(products.Items, func(a, b CanvasProduct) int {
		if a.Cycle != b.Cycle {
			return slices.Index(cycles, a.Cycle) - slices.Index(cycles, b.Cycle)
		}
		return a.salePrice().amount().Cmp(b.salePrice().amount())
	})
	var previous string
	var rank int64
	for i, p := range products.Items {
		if p.Kind != "plan" {
			continue
		}
		if p.Cycle != previous {
			rank = 0
			previous = p.Cycle
		}
		rank++
		products.Items[i].Rank = rank
	}
}

// canvasProducts 仅在没有任何保存版本时读取原价目，不以默认价替代读取异常。
func canvasProducts(tx *gorm.DB) (CanvasProducts, error) {
	var result CanvasProducts
	revision, err := readCanvasConfig(tx, "products", &result.Items)
	if err != nil {
		return result, err
	}
	result.Revision, result.FormatVersion = revision, 2
	if revision == 0 {
		result.Items = defaultCanvasProducts()
	}
	if result.validate() != nil {
		return CanvasProducts{}, fmt.Errorf("invalid canvas products revision %d", revision)
	}
	// 旧目录允许给包年至尊填续费价。新销售一律按一次性订阅，保留原配置和已成交的合同快照。
	for i, p := range result.Items {
		if p.ID == "supreme" && p.Cycle == "year" {
			result.Items[i].RenewCents, result.Items[i].RenewYuan = nil, ""
		}
	}
	result.sortOffers()
	return result, nil
}

// ReadCanvasProducts 返回管理员可编辑的完整价目和乐观锁版本。
func ReadCanvasProducts(ctx context.Context) (CanvasProducts, error) {
	return canvasProducts(DB.WithContext(ctx))
}

// SaveCanvasProducts 整组追加版本，下架可保留配置。保留旧版本、订单、已签约权益和批次。
func SaveCanvasProducts(ctx context.Context, uid int, in CanvasProducts) (CanvasProducts, error) {
	if err := in.validate(); err != nil {
		return CanvasProducts{}, err
	}
	// 旧配置可以按不同周期单独下架或同名销售。读取保留各自的原状态，发布新版本才要求统一。
	names, offSale := make(map[[2]string]bool), make(map[string]bool)
	for _, p := range in.Items {
		name := [2]string{strings.TrimSpace(p.Name), p.Cycle}
		if names[name] || p.ID == "supreme" && p.Cycle == "year" && p.RenewCents != nil {
			return CanvasProducts{}, ErrPointInput
		}
		if previous, ok := offSale[p.ID]; ok && previous != p.OffSale {
			return CanvasProducts{}, ErrPointInput
		}
		names[name], offSale[p.ID] = true, p.OffSale
	}
	// 旧编辑器整表提交时会剥离未知字段。不能让旧页面把已下架商品重新上架或抹掉精确标价。
	if in.FormatVersion < 2 && in.Revision > 0 {
		prev, err := ReadCanvasProducts(ctx)
		if err != nil {
			return CanvasProducts{}, err
		}
		for _, product := range prev.Items {
			if product.OffSale || product.Description != "" || product.PriceYuan != "" || product.OriginalYuan != "" || product.RenewYuan != "" {
				return CanvasProducts{}, ErrPointConflict
			}
		}
	}
	in.sortOffers()
	if err := saveCanvasConfig(ctx, uid, "products", in.Revision, in.Items); err != nil {
		return CanvasProducts{}, err
	}
	in.FormatVersion = 2
	in.Revision++
	return in, nil
}

// term 返回会员周期的期数和订阅天数，供总量校验、卡片和报价共同使用。
func (p CanvasProduct) term() (periods int64, days int) {
	switch p.Cycle {
	case "year":
		return 12, 12 * 31
	case "quarter":
		return 3, 3 * 31
	case "month":
		return 1, 31
	default:
		return 0, 0
	}
}

// offer 仅从在售目录和本人原锁价生成购买资格。旧客户端的参考价字段不参与结算。
func (p CanvasProduct) offer(member CanvasMembership) CanvasOffer {
	price := p.salePrice().amount()
	original := canvasSalePrice{p.OriginalCents, p.OriginalYuan}.amount()
	if original.Cmp(price) < 0 {
		p.OriginalCents, p.OriginalYuan = p.PriceCents, p.PriceYuan
		original.Set(price)
	}
	o := CanvasOffer{CanvasProduct: p, SavingCents: canvasPaymentCents(original.Sub(original, price)), Purchasable: !p.OffSale}
	o.Periods, o.Days = p.term()
	if p.Kind == "pack" {
		o.ValidMonths = p.months()
		o.TotalPoints = p.PaidPoints + p.BonusPoints
		o.UnitPrice = new(big.Rat).Quo(big.NewRat(p.PriceCents, 100), big.NewRat(o.TotalPoints, 1)).FloatString(8)
		o.ExactUnitPrice = o.UnitPrice
		return o
	}
	o.TotalPoints = p.PeriodPoints * o.Periods
	monthly := new(big.Rat).Quo(price, big.NewRat(o.Periods, 1))
	o.MonthlyAmount = monthly.FloatString(8)
	o.MonthlyCents = p.PriceCents
	if o.Periods > 1 {
		whole, _ := new(big.Int).SetString(monthly.FloatString(0), 10)
		o.MonthlyCents = whole.Int64() * 100
	}
	if o.TotalPoints > 0 {
		unit := new(big.Rat).Quo(price, big.NewRat(o.TotalPoints, 1))
		o.UnitPrice, o.ExactUnitPrice = unit.FloatString(3), unit.FloatString(8)
	}
	// 原表标准季付与高级月付均显示 0.04，高级年付则保留 0.020。
	if o.UnitPrice == "0.040" {
		o.UnitPrice = "0.04"
	}
	if member.Status == "active" && !p.OffSale {
		current := (canvasSalePrice{member.PriceCents, member.PriceYuan}).amount()
		switch {
		case p.Rank <= member.Rank || p.ID == member.PlanID:
			o.Purchasable = false
			o.Reason = fmt.Sprintf("当前已是%s，不可购买%s", member.Name, p.Name)
		case p.Cycle != member.Cycle:
			o.Purchasable = false
			o.Reason = "仅支持相同周期升档"
		case current == nil || price.Cmp(current) <= 0:
			o.Purchasable = false
			o.Reason = "目标档现价必须高于当前会员锁定价"
		default:
			o.Upgrade = true
		}
	}
	return o
}

// alignRank 当前档位以同一周期配置中的相对位置为准，比较差价时仍用订单锁价。
func (m *CanvasMembership) alignRank(products CanvasProducts) {
	for _, p := range products.Items {
		if p.ID == m.PlanID && p.Cycle == m.Cycle {
			m.Rank = p.Rank
			return
		}
	}
}

// ReadCanvasShopCatalog 按当前会员限制目录，测试会员不参与本人补差购买。
func (s CanvasStore) ReadCanvasShopCatalog(ctx context.Context, uid int) (CanvasShopCatalog, error) {
	products, err := ReadCanvasProducts(ctx)
	if err != nil {
		return CanvasShopCatalog{}, err
	}
	member, order, err := canvasMembership(DB.WithContext(ctx), uid, DB.NowFunc().Unix())
	if err != nil {
		return CanvasShopCatalog{}, err
	}
	member.alignRank(products)
	_, canRenew := s.Channel.(CanvasRenewalChannel)
	out := CanvasShopCatalog{AutoRenew: canRenew, Revision: products.Revision, Methods: s.methods(), Items: make([]CanvasOffer, 0, len(products.Items))}
	for _, item := range products.Items {
		if !item.OffSale {
			offer := item.offer(member)
			offer.TestQuota = s.Admin && (!offer.Upgrade || order.PaymentProvider == canvasTestMethod)
			if offer.Upgrade && order.PaymentProvider == canvasTestMethod && !s.Admin {
				offer.Purchasable, offer.Reason = false, "测试会员仅支持管理员升档"
			}
			out.Items = append(out.Items, offer)
		}
	}
	return out, nil
}

// purchaseQuote 报价和建单共用资格、补差和支付方式校验。测试会员仅可同来源升档，不能抵扣真实付款。
func (s CanvasStore) purchaseQuote(tx *gorm.DB, actorID, uid int, in CanvasSelection) (CanvasPurchaseQuote, error) {
	var out CanvasPurchaseQuote
	// 步骤1：以当前目录和实际生效订单判断商品资格，不接受客户端传入的原档信息。
	if !pointKey.MatchString(in.ID) || in.Revision < 0 || (in.Kind != "pack" || in.Cycle != "once") && (in.Kind != "plan" || in.Cycle != "month" && in.Cycle != "quarter" && in.Cycle != "year") {
		return out, ErrPointInput
	}
	products, err := canvasProducts(tx)
	if err != nil {
		return out, err
	}
	if in.Revision != products.Revision {
		return out, ErrPointConflict
	}
	now := tx.NowFunc().Unix()
	member, order, err := canvasMembership(tx, uid, now)
	if err != nil {
		return out, err
	}
	delegated := s.Admin || actorID != uid
	if delegated && in.Kind == "plan" && member.Status == "expired" {
		return out, ErrCanvasPurchase
	}
	member.alignRank(products)
	for _, p := range products.Items {
		if p.OffSale || p.ID != in.ID || p.Kind != in.Kind || p.Cycle != in.Cycle {
			continue
		}
		o := p.offer(member)
		if !o.Purchasable {
			return out, ErrCanvasPurchase
		}
		out = CanvasPurchaseQuote{Revision: products.Revision, Offer: o, PayableCents: o.PriceCents, PayableRatio: o.salePrice().amount().RatString(), Currency: "CNY", Methods: []string{}}
		// 步骤2：测试会员不能转成有收入的付费批次，付费会员升档继续按原价补差。
		if o.Upgrade {
			if order.PaymentProvider == canvasTestMethod && !s.Admin {
				return CanvasPurchaseQuote{}, ErrCanvasPurchase
			}
			if order.NextGrantAt > 0 && order.NextGrantAt <= now {
				if err := recoverCanvasPeriods(tx, order.ID, now); err != nil {
					return CanvasPurchaseQuote{}, err
				}
			}
			if _, _, err := out.quoteUpgrade(tx, order, now); err != nil {
				return CanvasPurchaseQuote{}, err
			}
		}
		// 步骤3：测试订单只将应付清零，商品快照保留原价供积分折算和后续发放使用。
		switch {
		case s.Admin && (!o.Upgrade || order.PaymentProvider == canvasTestMethod):
			out.Offer.TestQuota = true
			out.Methods, out.PayableCents, out.PayableRatio = []string{canvasTestMethod}, 0, "0"
		case out.PayableCents == 0:
			out.Methods = []string{"free"}
		default:
			out.Methods = s.methods()
			_, canRenew := s.Channel.(CanvasRenewalChannel)
			out.AutoRenew = !delegated && canRenew && o.RenewCents != nil
		}
		return out, nil
	}
	return out, ErrCanvasNotFound
}

// QuoteCanvasPurchase 返回本人购买确认页。同一商品在新版本必须重新确认。
func (s CanvasStore) QuoteCanvasPurchase(ctx context.Context, uid int, in CanvasSelection) (CanvasPurchaseQuote, error) {
	return s.QuoteCanvasPurchaseFor(ctx, uid, uid, in)
}

// QuoteCanvasPurchaseFor 通过管理端权限校验后默认使用测试额度开通会员、充值或升级测试会员。
func (s CanvasStore) QuoteCanvasPurchaseFor(ctx context.Context, actorID, uid int, in CanvasSelection) (CanvasPurchaseQuote, error) {
	db := DB.WithContext(ctx)
	if _, err := s.canvasPurchaseOperator(db, actorID, uid, in.Kind, false); err != nil {
		return CanvasPurchaseQuote{}, err
	}
	return s.purchaseQuote(db, actorID, uid, in)
}
