package model

import (
	"fmt"
	"math/big"
	"strconv"

	"gorm.io/gorm"
)

// CanvasUpgradeDetail 金额按分收款，批次计价以元展示 8 位。剩余期数含当期，剩余秒数仅供界面显示。
type CanvasUpgradeDetail struct {
	FromPlanID        string  `json:"from_plan_id"`
	FromPriceCents    int64   `json:"from_price_cents"`
	ExpiresAt         int64   `json:"expires_at"`
	PeriodEnd         int64   `json:"period_end"`
	RemainingPeriods  int64   `json:"remaining_periods"`
	RemainingSeconds  int64   `json:"remaining_seconds"`
	UsedPoints        int64   `json:"used_points,string"`
	ClearPoints       int64   `json:"clear_points,string"`
	BonusPoints       int64   `json:"bonus_points,string"`
	BatchAmount       string  `json:"batch_amount"`
	UnitPrice         string  `json:"unit_price"`
	AllocationCents   []int64 `json:"allocation_cents"`
	SubscriptionCents int64   `json:"subscription_cents"`
}

// canvasUpgradeSettlement 保留实际换批时的用量、已耗金额及特殊摊价。精确金额不从展示字符串反推。
type canvasUpgradeSettlement struct {
	Detail           CanvasUpgradeDetail
	UsedAmount       string
	ClearedAmount    string
	CurrentUnitPrice string
	FutureUnitPrice  string
	RenewalOrderID   int64
}

// lockPlanPrices 首次开通锁定同周期各档，不因后续后台调价或连续升档重新取价。
func (o *canvasOrder) lockPlanPrices(tx *gorm.DB, paid CanvasOffer) error {
	products, err := canvasProducts(tx)
	if err != nil {
		return err
	}
	prices := make(map[string]canvasSalePrice)
	for _, item := range products.Items {
		if !item.OffSale && item.Kind == "plan" && item.Cycle == paid.Cycle {
			prices[item.ID] = item.salePrice()
		}
	}
	// 开通前商品可能已下架或改价，原档仍以付款订单锁定的售价为准。
	prices[paid.ID] = paid.salePrice()
	o.LockedPrices = &ConfigJSON[map[string]canvasSalePrice]{Data: prices}
	return nil
}

// currentMemberBatch 精确关联本订阅、本期的发放凭证，避免动到同一用户上一订阅未过期的尾批。
func (o canvasOrder) currentMemberBatch(tx *gorm.DB, end int64) (PointBatch, error) {
	flows := tx.Model(&canvasOrderFlow{}).Select("point_record_id").
		Where("canvas_order_id=? AND deleted=0 AND point_record_id IS NOT NULL", o.ID)
	var batches []PointBatch
	err := lockForUpdate(tx).Where("user_id=? AND source=? AND expires_at=? AND deleted=0", o.UserID, "member", end).
		Where("point_record_id IN (?)", flows).Limit(2).Find(&batches).Error
	if err != nil {
		return PointBatch{}, err
	}
	if len(batches) == 0 && o.UpgradeSettlement != nil {
		d := o.UpgradeSettlement.Data.Detail
		if d.PeriodEnd == end && d.BonusPoints == 0 {
			return PointBatch{}, nil
		}
	}
	if len(batches) != 1 {
		return PointBatch{}, ErrPointConflict
	}
	batch := batches[0]
	frozen, err := canvasBatchFrozen(tx, o.UserID, batch.ID)
	if err != nil {
		return PointBatch{}, err
	}
	if frozen {
		// 未结算的冻结不算实耗。已付款的升档留在 paid，由原订单补偿任务重试。
		return PointBatch{}, ErrPointConflict
	}
	return batch, nil
}

// canvasUpgradeAmounts 目录、报价和履约共用同一差价公式。先分摊再按剩余期数汇总，最后才取整到分。
func canvasUpgradeAmounts(target, current *big.Rat, periods, remaining int64) (*big.Rat, *big.Rat) {
	periodDiff := new(big.Rat).Sub(target, current)
	periodDiff.Quo(periodDiff, big.NewRat(periods, 1))
	return periodDiff, new(big.Rat).Mul(periodDiff, big.NewRat(remaining, 1))
}

// quoteUpgrade 用同一算法计算确认页和履约日的分配，期间消费可以改变补发数，但不会改变本期的补差金额。
func (q *CanvasPurchaseQuote) quoteUpgrade(tx *gorm.DB, order canvasOrder, now int64) (PointBatch, canvasUpgradeSettlement, error) {
	var batch PointBatch
	var result canvasUpgradeSettlement
	prior, start, err := order.membershipTerm()
	if err != nil {
		return batch, result, err
	}
	target := q.Offer
	price, previous := target.salePrice().amount(), prior.salePrice().amount()
	if now < start || now >= order.MembershipEnd || !target.Upgrade || target.Cycle != prior.Cycle || target.ID == prior.ID ||
		target.Rank <= prior.Rank || target.OffSale || price == nil || previous == nil || price.Cmp(previous) <= 0 || target.PeriodPoints <= 0 || target.Periods != prior.Periods ||
		order.LockedPrices == nil || order.LockedPrices.Data[prior.ID] != prior.salePrice() || order.LockedPrices.Data[target.ID] != target.salePrice() {
		return batch, result, ErrCanvasPurchase
	}
	// 步骤1：每期固定 31 天，未结束的本期完整计价，尾批即使跨过会员截止也不截断。
	elapsed := (now - start) / canvasPeriodSeconds
	end := start + (elapsed+1)*canvasPeriodSeconds
	n := prior.Periods
	left := n - elapsed
	// 从两个原始价直接计算应付，避免分别取整到分再相减。循环小数用分数留在报价快照。
	periodDiff, payable := canvasUpgradeAmounts(price, previous, n, left)
	q.PayableRatio, q.PayableCents = payable.RatString(), canvasPaymentCents(payable)
	if left <= 0 || q.PayableCents <= 0 {
		return batch, result, ErrCanvasPurchase
	}
	q.upgradeFromID = order.ID
	d := &result.Detail
	*d = CanvasUpgradeDetail{FromPlanID: prior.ID, FromPriceCents: prior.PriceCents, ExpiresAt: order.MembershipEnd,
		PeriodEnd: end, RemainingPeriods: left, RemainingSeconds: end - now, AllocationCents: make([]int64, left),
		BatchAmount: "0.00000000", UnitPrice: "0.00000000"}
	// 建单和履约持锁期间都遵循账户、批次、分录的顺序，与同期扣减保持一致。
	var account PointAccount
	if err := lockForUpdate(tx).Select("id").Where("user_id=? AND deleted=0", order.UserID).First(&account).Error; err != nil {
		return batch, result, err
	}
	batch, err = order.currentMemberBatch(tx, end)
	if err != nil {
		return batch, result, err
	}
	// 步骤2：连续升档按已用各段实际单价累加，不能将前一次已经消耗的积分重新按中间档计价。
	issued := prior.PeriodPoints
	usedAmount := new(big.Rat)
	cleared := new(big.Rat)
	if past := order.UpgradeSettlement; past != nil && past.Data.Detail.PeriodEnd == end {
		issued = past.Data.Detail.BonusPoints
		d.UsedPoints = past.Data.Detail.UsedPoints
		if _, ok := usedAmount.SetString(past.Data.UsedAmount); !ok || usedAmount.Sign() < 0 {
			return batch, result, ErrPointConflict
		}
		if issued == 0 {
			// 前次没有补发，差价已转出，仅保留原批清零金额，不能将转摊的差价重复计入本期。
			if _, ok := cleared.SetString(past.Data.ClearedAmount); !ok || cleared.Sign() < 0 {
				return batch, result, ErrPointConflict
			}
		}
	}
	if batch.Remaining < 0 || batch.Remaining > issued {
		return batch, result, ErrPointConflict
	}
	if issued > 0 {
		unit, e := canvasUnitPrice(batch, "")
		if e != nil {
			return batch, result, e
		}
		spent := issued - batch.Remaining
		d.UsedPoints += spent
		cleared.Mul(unit, big.NewRat(batch.Remaining, 1))
		usedAmount.Add(usedAmount, unit.Mul(unit, big.NewRat(spent, 1)))
	}
	result.ClearedAmount = cleared.RatString()
	result.UsedAmount = usedAmount.RatString()
	d.ClearPoints = batch.Remaining
	d.BonusPoints = max(int64(0), target.PeriodPoints-d.UsedPoints)
	// 步骤3：按分记每期补差，尾差只在最后一份消化。批次单价使用原始分数，避免累计舍入。
	first := int64(0)
	share := canvasPaymentCents(periodDiff)
	var future *big.Rat
	if past := order.UpgradeSettlement; left > 1 && past != nil && past.Data.FutureUnitPrice != "" {
		// 后续期可能已承接过早前零补发的差价。再次升档要保留每期已分配的金额。
		unit, err := canvasUnitPrice(PointBatch{Source: "member", PriceRatio: past.Data.FutureUnitPrice}, "")
		if err != nil {
			return batch, result, err
		}
		future = unit.Mul(unit, big.NewRat(prior.PeriodPoints, 1))
		future.Add(future, periodDiff)
	}
	if d.BonusPoints == 0 {
		first = 1
		if left == 1 {
			d.SubscriptionCents = q.PayableCents
		} else {
			share = (q.PayableCents + (left-1)/2) / (left - 1)
			if future == nil {
				future = new(big.Rat).Quo(price, big.NewRat(n, 1))
			}
			future.Add(future, new(big.Rat).Quo(periodDiff, big.NewRat(left-1, 1)))
		}
	} else {
		amount := new(big.Rat).Add(cleared, periodDiff)
		d.BatchAmount = amount.FloatString(8)
		unit := new(big.Rat).Quo(amount, big.NewRat(d.BonusPoints, 1))
		result.CurrentUnitPrice = unit.RatString()
		d.UnitPrice = unit.FloatString(8)
	}
	if future != nil {
		result.FutureUnitPrice = future.Quo(future, big.NewRat(target.PeriodPoints, 1)).RatString()
	}
	unallocated := q.PayableCents - d.SubscriptionCents
	for i := first; i < left; i++ {
		part := min(unallocated, share)
		if i == left-1 {
			part = unallocated
		}
		d.AllocationCents[i] = part
		unallocated -= part
	}
	q.UpgradeDetail, q.UpgradeUnitRatio = d, result.CurrentUnitPrice
	return batch, result, nil
}

// fulfillUpgrade 在收款单和用户锁内切换生效订单，原批转换、当期补分和之后的发放游标同事务提交。
func (o *canvasOrder) fulfillUpgrade(tx *gorm.DB, quote CanvasPurchaseQuote, prior canvasOrder, now int64) error {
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
	batch, actual, err := quote.quoteUpgrade(tx, prior, now)
	if err != nil {
		return err
	}
	if quote.PayableCents != paid || (exact != "" && quote.PayableRatio != exact) || snapshot.FromPlanID != actual.Detail.FromPlanID || snapshot.PeriodEnd != actual.Detail.PeriodEnd ||
		tx.NowFunc().Unix() >= min(snapshot.PeriodEnd, snapshot.ExpiresAt) {
		return o.transition(tx, "review", "system", nil)
	}
	// 步骤2：先按原批作转换分录。即使原批已全部消耗，也要防止之后的冲正恢复旧档余额。
	if batch.ID != 0 {
		if err := (localLedger{db: tx}).clearUpgradeBatch(o.UserID, batch, o.ID); err != nil {
			return err
		}
	}
	var recordID *int64
	d := actual.Detail
	p := quote.Offer
	if d.BonusPoints > 0 {
		cmd := PointCommand{Canvas: true, Action: "grant", Source: "member", RequestKey: "canvas_buy_" + strconv.FormatInt(o.ID, 10),
			Amount: d.BonusPoints, ExpiresAt: d.PeriodEnd, CanvasModels: p.Models,
			PriceRatio: actual.CurrentUnitPrice,
			Detail:     fmt.Sprintf("%s，升档第%d期", p.Name, p.Periods-d.RemainingPeriods+1)}
		granted, err := ledgerOn(tx).Apply(o.UserID, o.UserID, cmd)
		if err != nil {
			return err
		}
		recordID = &granted.Entry.ID
	}
	// 步骤3：原订单保留全部历史，只停止后续发放。新订单继承会员截止和原始价目。
	o.MembershipEnd, o.NextGrantAt = prior.MembershipEnd, prior.NextGrantAt
	o.LockedPrices = prior.LockedPrices
	if prior.IsAutoRenew == 1 {
		actual.RenewalOrderID = prior.ID
		if prior.UpgradeSettlement != nil {
			actual.RenewalOrderID = prior.UpgradeSettlement.Data.RenewalOrderID
		}
	}
	o.UpgradeSettlement = &ConfigJSON[canvasUpgradeSettlement]{Data: actual}
	o.IsAutoRenew = prior.IsAutoRenew
	prior.ReplacedByID, prior.NextGrantAt = o.ID, 0
	if err := prior.transition(tx, "fulfilled", "system", nil); err != nil {
		return err
	}
	return o.transition(tx, "fulfilled", "system", recordID)
}
