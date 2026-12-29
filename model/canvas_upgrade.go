package model

import (
	"fmt"
	"math/big"
	"strconv"

	"gorm.io/gorm"
)

// CanvasUpgradeDetail 金额按分收款，批次计价以元展示 8 位。剩余期数含当期，剩余秒数仅供界面显示。
type CanvasUpgradeDetail struct {
	FromPlanID        string   `json:"from_plan_id"`
	FromPriceCents    int64    `json:"from_price_cents"`
	ExpiresAt         int64    `json:"expires_at"`
	PeriodEnd         int64    `json:"period_end"`
	RemainingPeriods  int64    `json:"remaining_periods"`
	RemainingSeconds  int64    `json:"remaining_seconds"`
	UsedPoints        int64    `json:"used_points,string"`
	ClearPoints       int64    `json:"clear_points,string"`
	BonusPoints       int64    `json:"bonus_points,string"`
	BatchAmount       string   `json:"batch_amount"`
	UnitPrice         string   `json:"unit_price"`
	AllocationCents   []int64  `json:"allocation_cents"`
	AllocationAmounts []string `json:"allocation_amounts"`
	PeriodDifference  string   `json:"period_difference"`
	SubscriptionCents int64    `json:"subscription_cents"`
}

// canvasUpgradeSettlement 保留实际换批时的用量、已耗金额及特殊摊价。精确金额不从展示字符串反推。
type canvasUpgradeSettlement struct {
	Detail           CanvasUpgradeDetail
	UsedAmount       string
	ClearedAmount    string
	CurrentUnitPrice string
	FutureUnitPrice  string
	FutureBaseAmount string
	RenewalOrderID   int64
}

// currentMemberBatches 在账户锁内按本期固定的到期时刻定位所有会员批次，含已耗尽、已清零和失败补回的批次。
func (o canvasOrder) currentMemberBatches(tx *gorm.DB, end int64) ([]PointBatch, error) {
	var account PointAccount
	if err := lockForUpdate(tx).Select("id").Where("user_id=? AND deleted=0", o.UserID).First(&account).Error; err != nil {
		return nil, err
	}
	var batches []PointBatch
	err := lockForUpdate(tx).Where("user_id=? AND source=? AND expires_at=? AND deleted=0", o.UserID, "member", end).Order("id").Find(&batches).Error
	return batches, err
}

// periodUsage 汇总本期同来源会员批次的净消耗，拒绝把测试额度与真实付款合并升档。
func (o canvasOrder) periodUsage(tx *gorm.DB, batches []PointBatch, d *CanvasUpgradeDetail) (*big.Rat, *big.Rat, error) {
	used, unused := new(big.Rat), new(big.Rat)
	if len(batches) == 0 {
		return used, unused, nil
	}
	units := make(map[int64]*big.Rat, len(batches))
	ids := make([]int64, 0, len(batches))
	for _, b := range batches {
		if (b.canvasPointOrigin() == "test") != (o.PaymentProvider == canvasTestMethod) {
			return nil, nil, ErrPointConflict
		}
		frozen, err := canvasBatchFrozen(tx, o.UserID, b.ID)
		if err != nil {
			return nil, nil, err
		}
		if frozen || b.Remaining < 0 {
			return nil, nil, ErrPointConflict
		}
		unit, err := canvasUnitPrice(b, "")
		if err != nil {
			return nil, nil, err
		}
		if b.UnitPrice == "" {
			unit, _ = new(big.Rat).SetString(unit.FloatString(8))
		}
		units[b.ID] = unit
		ids = append(ids, b.ID)
		unused.Add(unused, new(big.Rat).Mul(unit, big.NewRat(b.Remaining, 1)))
		d.ClearPoints += b.Remaining
	}
	var flows []PointFlow
	err := lockForUpdate(tx).Table("point_flow AS f").Select("f.*").
		Joins("JOIN point_record AS r ON f.point_record_id=r.id").
		Where("r.user_id=? AND f.point_batch_id IN ? AND r.action IN ? AND r.deleted=0 AND f.deleted=0", o.UserID, ids, []string{"debit", "refund", "freeze", "settle", "release"}).Find(&flows).Error
	if err != nil {
		return nil, nil, err
	}
	for _, f := range flows {
		d.UsedPoints -= f.Delta
		if f.Paid != "" {
			paid, ok := new(big.Rat).SetString(f.Paid)
			if !ok {
				return nil, nil, ErrPointConflict
			}
			used.Add(used, paid)
		} else {
			used.Sub(used, new(big.Rat).Mul(units[f.PointBatchID], big.NewRat(f.Delta, 1)))
		}
	}
	if d.UsedPoints < 0 || used.Sign() < 0 {
		return nil, nil, ErrPointConflict
	}
	return used, unused, nil
}

// canvasUpgradeAmounts 目录、报价和履约共用同一差价公式。先分摊再按剩余期数汇总，最后才取整到分。
func canvasUpgradeAmounts(target, current *big.Rat, periods, remaining int64) (*big.Rat, *big.Rat) {
	periodDiff := new(big.Rat).Sub(target, current)
	periodDiff.Quo(periodDiff, big.NewRat(periods, 1))
	return periodDiff, new(big.Rat).Mul(periodDiff, big.NewRat(remaining, 1))
}

// quoteUpgrade 按当前会员的订单来源计算补差，测试升档仅按新档折算批次单价，不产生收款与金额抵扣。
func (q *CanvasPurchaseQuote) quoteUpgrade(tx *gorm.DB, order canvasOrder, now int64) ([]PointBatch, canvasUpgradeSettlement, error) {
	var result canvasUpgradeSettlement
	prior, start, err := order.membershipTerm()
	if err != nil {
		return nil, result, err
	}
	target := q.Offer
	price, previous := target.salePrice().amount(), prior.salePrice().amount()
	if now < start || now >= order.MembershipEnd || !target.Upgrade || target.Cycle != prior.Cycle || target.ID == prior.ID ||
		target.OffSale || price == nil || previous == nil || price.Cmp(previous) <= 0 || target.Periods != prior.Periods {
		return nil, result, ErrCanvasPurchase
	}
	// 步骤1：剩余期数含本期，仅总补差款四舍五入到分。合法的正差价可能舍入为零。
	elapsed := (now - start) / canvasPeriodSeconds
	end := start + (elapsed+1)*canvasPeriodSeconds
	left := prior.Periods - elapsed
	if left <= 0 {
		return nil, result, ErrCanvasPurchase
	}
	periodDiff, payable := canvasUpgradeAmounts(price, previous, prior.Periods, left)
	q.PayableRatio, q.PayableCents = payable.RatString(), canvasPaymentCents(payable)
	// 历史合同可能是 365/92 天，保留原起止以免剩余期次、游标和当期到期日一起偏移。
	q.Offer.Days = prior.Days
	q.upgradeFromID = order.ID
	d := &result.Detail
	*d = CanvasUpgradeDetail{FromPlanID: prior.ID, FromPriceCents: prior.PriceCents, ExpiresAt: order.MembershipEnd,
		PeriodEnd: end, RemainingPeriods: left, RemainingSeconds: end - now, AllocationCents: make([]int64, left),
		AllocationAmounts: make([]string, left), PeriodDifference: periodDiff.FloatString(2), BatchAmount: "0.00000000"}
	// 步骤2：锁定所有本期批次。历史升档后的退回也会形成新批次，不能只查当前订单。
	batches, err := order.currentMemberBatches(tx, end)
	if err != nil {
		return nil, result, err
	}
	used, unused, err := order.periodUsage(tx, batches, d)
	if err != nil {
		return nil, result, err
	}
	result.UsedAmount, result.ClearedAmount = used.FloatString(8), unused.FloatString(8)
	d.BonusPoints = max(int64(0), target.PeriodPoints-d.UsedPoints)
	if order.PaymentProvider == canvasTestMethod {
		q.PayableRatio, q.PayableCents = "0", 0
		d.PeriodDifference = "0.00"
		result.UsedAmount, result.ClearedAmount = "0.00000000", "0.00000000"
	}
	// 步骤3：按实际支付金额分到所有剩余期，最后一期吸收八位尾差。旧分字段仅供旧版界面展示。
	paid := big.NewRat(q.PayableCents, 100)
	share, _ := new(big.Rat).SetString(new(big.Rat).Quo(paid, big.NewRat(left, 1)).FloatString(8))
	rest := new(big.Rat).Set(paid)
	restCents := q.PayableCents
	for i := int64(0); i < left; i++ {
		part := share
		cents := min(restCents, canvasPaymentCents(share))
		if i == left-1 {
			part = rest
			cents = restCents
		}
		d.AllocationAmounts[i] = part.FloatString(8)
		d.AllocationCents[i] = cents
		rest.Sub(rest, part)
		restCents -= cents
	}
	// 步骤4：测试升档按新档原价计量，后续期次沿用首购算法。仅付费升档转摊未消耗金额。
	if order.PaymentProvider == canvasTestMethod {
		if d.BonusPoints > 0 {
			if target.TotalPoints < d.BonusPoints {
				return nil, result, ErrPointConflict
			}
			result.CurrentUnitPrice = canvasBatchRatio(price, target.TotalPoints)
		}
	} else {
		result.FutureBaseAmount = new(big.Rat).Quo(previous, big.NewRat(prior.Periods, 1)).FloatString(8)
		amount := new(big.Rat).Add(unused, share)
		if d.BonusPoints > 0 && amount.Sign() > 0 {
			result.CurrentUnitPrice = canvasBatchRatio(amount, d.BonusPoints)
		}
	}
	if result.CurrentUnitPrice != "" {
		unit, _ := new(big.Rat).SetString(result.CurrentUnitPrice)
		d.UnitPrice = unit.FloatString(8)
		unit, _ = new(big.Rat).SetString(d.UnitPrice)
		d.BatchAmount = unit.Mul(unit, big.NewRat(d.BonusPoints, 1)).FloatString(8)
	}
	q.UpgradeDetail, q.UpgradeUnitRatio = d, result.CurrentUnitPrice
	return batches, result, nil
}

// fulfillUpgrade 仅允许同来源会员升档，原批转换、当期补分和之后的发放游标同事务提交。
func (o *canvasOrder) fulfillUpgrade(tx *gorm.DB, quote CanvasPurchaseQuote, prior canvasOrder, now int64) error {
	if (o.PaymentProvider == canvasTestMethod) != (prior.PaymentProvider == canvasTestMethod) {
		return ErrPointConflict
	}
	snapshot := quote.UpgradeDetail
	if snapshot == nil || o.UpgradeFromID != prior.ID || prior.ID == 0 || prior.MembershipEnd != snapshot.ExpiresAt ||
		now >= snapshot.PeriodEnd || now >= snapshot.ExpiresAt || prior.ReplacedByID != 0 || snapshot.FromPlanID == quote.Offer.ID {
		return o.transition(tx, "review", "system", nil)
	}
	// 步骤1：与冻结、查余额使用相同的账本加锁顺序，避免先锁账户再发分造成 MySQL 唯一索引锁升级。
	if _, err := ledgerOn(tx).Apply(o.UserID, o.UserID, PointCommand{Action: "balance"}); err != nil {
		return err
	}
	// 只读取锁定之后的实际余量，绝不重算已收款。
	paid, exact := quote.PayableCents, quote.PayableRatio
	batches, actual, err := quote.quoteUpgrade(tx, prior, now)
	if err != nil {
		return err
	}
	if quote.PayableCents != paid || (exact != "" && quote.PayableRatio != exact) || snapshot.FromPlanID != actual.Detail.FromPlanID || snapshot.PeriodEnd != actual.Detail.PeriodEnd ||
		tx.NowFunc().Unix() >= min(snapshot.PeriodEnd, snapshot.ExpiresAt) {
		return o.transition(tx, "review", "system", nil)
	}
	// 步骤2：先按原批作转换分录。已用完或已清零的批次保持原状态。
	for _, batch := range batches {
		if batch.Remaining == 0 {
			continue
		}
		if err := (localLedger{db: tx}).clearUpgradeBatch(o.UserID, batch, o.ID); err != nil {
			return err
		}
	}
	var recordID *int64
	d := actual.Detail
	p := quote.Offer
	if d.BonusPoints > 0 && actual.CurrentUnitPrice != "" {
		cmd := PointCommand{Canvas: true, Action: "grant", Source: "member", RequestKey: "canvas_buy_" + strconv.FormatInt(o.ID, 10),
			Amount: d.BonusPoints, ExpiresAt: d.PeriodEnd, CanvasModels: p.Models,
			PriceRatio: actual.CurrentUnitPrice,
			Detail:     fmt.Sprintf("%s，升档第%d期", p.Name, p.Periods-d.RemainingPeriods+1)}
		recordID, err = o.grantPoints(tx, cmd)
		if err != nil {
			return err
		}
	}
	// 步骤3：原订单保留全部历史，只停止后续发放。新订单继承会员截止，后续升档以本次锁价为低档价。
	o.MembershipEnd, o.NextGrantAt = prior.MembershipEnd, prior.NextGrantAt
	o.LockedPrices = &ConfigJSON[map[string]canvasSalePrice]{Data: map[string]canvasSalePrice{p.ID: p.salePrice()}}
	// 升档改变后续扣款条款。只接受本次收款确认的签约，不能复用旧授权代扣不同档位。
	o.UpgradeSettlement = &ConfigJSON[canvasUpgradeSettlement]{Data: actual}
	before, err := prior.membershipSnapshot(tx, now)
	if err != nil {
		return err
	}
	prior.ReplacedByID, prior.NextGrantAt = o.ID, 0
	if err := prior.transition(tx, "fulfilled", "system", nil); err != nil {
		return err
	}
	if err := o.transition(tx, "fulfilled", "system", recordID); err != nil {
		return err
	}
	return o.recordMembershipChange(tx, "upgrade", before, now)
}
