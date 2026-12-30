package model

import (
	"context"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// 大量小批次会使同一请求的扣退明细超过 MySQL TEXT 的 64 KiB。
type canvasUsageSnapshot struct{ ConfigJSON[CanvasUsageView] }

func (canvasUsageSnapshot) GormDBDataType(db *gorm.DB, _ *schema.Field) string {
	if db.Dialector.Name() == "mysql" {
		return "LONGTEXT"
	}
	return "TEXT"
}

// CanvasUsageLog 独立记录每次生成的终态。请求与类型唯一，明细只追加一次。
type CanvasUsageLog struct {
	PointAudit
	UserID    int    `gorm:"index:idx_canvas_usage_log_user_id"`
	RequestID string `gorm:"size:64;uniqueIndex:uk_canvas_usage_log_request_id_kind"`
	Kind      string `gorm:"size:16;uniqueIndex:uk_canvas_usage_log_request_id_kind"`
	TaskID    string `gorm:"size:128;index:idx_canvas_usage_log_task_id"`
	Username  string `gorm:"size:64"`
	Model     string `gorm:"size:255"`
	Status    string `gorm:"size:16"`
	Snapshot  canvasUsageSnapshot
}

// TableName 保持日志表名稳定。
func (CanvasUsageLog) TableName() string { return "canvas_usage_log" }

// CanvasUsageView 为管理员保留一次生成的价格、用量和逐批收支，渠道未报实收时利润为空。
type CanvasUsageView struct {
	ID          string          `json:"id"`
	Time        int64           `json:"time"`
	Type        string          `json:"type"`
	Status      string          `json:"status"`
	Username    string          `json:"username"`
	RequestID   string          `json:"request_id"`
	TaskID      string          `json:"task_id"`
	Model       string          `json:"model"`
	Spec        string          `json:"spec"`
	Usage       *CanvasUsage    `json:"usage"`
	Prices      []CanvasPrice   `json:"prices"`
	Multiplier  string          `json:"multiplier"`
	Prepaid     string          `json:"prepaid"`
	Delta       string          `json:"delta,omitempty"`
	Due         string          `json:"due,omitempty"`
	Paid        string          `json:"paid"`
	Points      int64           `json:"points,string"`
	PointSource string          `json:"point_source"`
	Unpaid      string          `json:"unpaid"`
	ChannelPaid *string         `json:"channel_paid"`
	Profit      *string         `json:"profit"`
	Details     []CanvasPortion `json:"details"`
}

// canvasDecimalValue 仅解析账本自身生成的定点数，不接受浮点和科学计数法。
func canvasDecimalValue(s string) *big.Rat {
	v, ok := new(big.Rat).SetString(s)
	if !ok {
		return new(big.Rat)
	}
	return v
}

// reverseCanvasRefund 原预扣的前几批均已扣光。按锁定顺序让原批次承担较小的实际原价，
// 即可得到应保留的前缀，再倒序退还差额，避免用已舍入的分批原价反推应留积分。
func (t canvasTerms) reverseCanvasRefund(actual *big.Rat) ([]CanvasPortion, []CanvasPortion, error) {
	kept, err := allocateCanvasMoney(actual, t.Batches, t.Price.Multiplier)
	if err != nil {
		return nil, nil, err
	}
	if kept.remaining.Sign() != 0 || len(kept.parts) > len(t.Parts) {
		return nil, nil, ErrPointConflict
	}
	var refunds []CanvasPortion
	for i := len(t.Parts) - 1; i >= 0; i-- {
		refund := t.Parts[i]
		if i < len(kept.parts) {
			part := kept.parts[i]
			if part.BatchID != refund.BatchID || part.Points > refund.Points {
				return nil, nil, ErrPointConflict
			}
			refund.Points -= part.Points
			if refund.Points == 0 {
				continue
			}
			refund.Due = new(big.Rat).Sub(canvasDecimalValue(refund.Due), canvasDecimalValue(part.Due)).FloatString(8)
			refund.Paid = new(big.Rat).Mul(canvasDecimalValue(part.UnitPrice), big.NewRat(refund.Points, 1)).FloatString(8)
		}
		refunds = append(refunds, refund)
	}
	return kept.parts, refunds, nil
}

// reverseLegacyCanvasRefund 沿用旧任务预扣时的舍入规则。
func reverseLegacyCanvasRefund(parts []CanvasPortion, difference *big.Rat, keepOne bool) ([]CanvasPortion, []CanvasPortion) {
	kept := slices.Clone(parts)
	var refunds []CanvasPortion
	for i := len(kept) - 1; i >= 0 && difference.Sign() > 0; i-- {
		part := &kept[i]
		due := canvasDecimalValue(part.Due)
		refund := *part
		if difference.Cmp(due) >= 0 {
			kept = kept[:i]
			difference.Sub(difference, due)
		} else {
			unit := canvasDecimalValue(part.UnitPrice)
			n, _ := strconv.ParseInt(new(big.Rat).Quo(difference, unit).FloatString(0), 10, 64)
			refund.Points = min(n, part.Points)
			// 首批最后退。应付仍为正时，避免差额舍入后把整单已扣的积分全部退光。
			if keepOne && i == 0 && part.Points > 0 {
				refund.Points = min(refund.Points, part.Points-1)
			}
			refund.Due = difference.FloatString(8)
			refund.Paid = new(big.Rat).Mul(unit, big.NewRat(refund.Points, 1)).FloatString(8)
			part.Points -= refund.Points
			part.Due = due.Sub(due, difference).FloatString(8)
			part.Paid = new(big.Rat).Mul(unit, big.NewRat(part.Points, 1)).FloatString(8)
			difference.SetInt64(0)
		}
		refunds = append(refunds, refund)
	}
	return kept, refunds
}

// returnCanvasPortion 退回原批次。升档清零后另建退回批次，继承原来源、到期日和模型范围。
func (a *PointAccount) returnCanvasPortion(tx *gorm.DB, debit PointRecord, part CanvasPortion, now time.Time) error {
	var b PointBatch
	if err := lockForUpdate(tx).Where("id=? AND user_id=? AND deleted=0", part.BatchID, a.UserID).First(&b).Error; err != nil {
		return err
	}
	rec := PointRecord{PointAudit: pointAudit("system"), UserID: a.UserID, RequestKey: fmt.Sprintf("return_%d_%d", debit.ID, b.ID), Action: "refund", Delta: part.Points, Amount: part.Points, TaskID: debit.TaskID, Async: debit.Async, Model: debit.Model, Project: debit.Project, TaskType: debit.TaskType, Detail: debit.Detail, ExpiresAt: b.ExpiresAt}
	rec.CreateTime = now
	if b.Status == "cleared" && part.Points > 0 {
		if b.Source != "member" || canvasDecimalValue(part.UnitPrice).Sign() <= 0 {
			return ErrPointConflict
		}
		rec.RequestKey = fmt.Sprintf("canvas_reissue_%d_%d", debit.ID, b.ID)
		b = PointBatch{
			PointAudit: pointAudit("system"), UserID: a.UserID, PointRecordID: rec.ID, Source: "member", PointSource: b.canvasPointOrigin(),
			UnitPrice: part.UnitPrice, Discount: canvasDiscount(canvasDecimalValue(part.UnitPrice)).FloatString(8),
			PriceRatio: canvasDecimalValue(part.UnitPrice).RatString(), ExpiresAt: b.ExpiresAt, CanvasModels: b.CanvasModels,
		}
		if err := tx.Create(&b).Error; err != nil {
			return err
		}
	}
	flow := PointFlow{PointBatchID: b.ID, Delta: part.Points, Due: canvasDecimalValue(part.Due).Neg(canvasDecimalValue(part.Due)).FloatString(8), Paid: new(big.Rat).Neg(canvasDecimalValue(part.Paid)).FloatString(8)}
	if err := a.post(tx, &rec, []PointFlow{flow}); err != nil {
		return err
	}
	if part.Points > 0 && b.ExpiresAt != 0 && b.ExpiresAt <= now.Unix() {
		exp := PointRecord{PointAudit: pointAudit("system"), UserID: a.UserID, RequestKey: fmt.Sprintf("expire_return_%d", rec.ID), Action: "expire", Delta: -part.Points, ExpiresAt: b.ExpiresAt, TaskID: debit.TaskID, Async: debit.Async, Model: debit.Model, Project: debit.Project, TaskType: debit.TaskType}
		exp.CreateTime = now
		return a.post(tx, &exp, []PointFlow{{PointBatchID: b.ID, Delta: exp.Delta}})
	}
	return nil
}

// settleCanvas 按受理快照和终态用量结算，成功时补扣或退差，明确失败时原路全退，异常回滚整笔事务。
func (r CompatRequest) settleCanvas(tx *gorm.DB, success bool, actual ...*CanvasUsage) error {
	t := r.CanvasTerms.Data
	var usage *CanvasUsage
	if len(actual) > 1 {
		return ErrPointInput
	}
	if len(actual) == 1 {
		usage = actual[0]
	}
	// 步骤1：只接受可信终态。失败使用原始预扣作对冲，绝不按上游用量重算。
	final := t.Estimate
	if success {
		if usage == nil {
			return ErrCanvasPending
		}
		var err error
		final, err = t.actualCharge(*usage)
		if err != nil {
			return err
		}
	}
	if _, err := ledgerOn(tx).Apply(r.UserID, r.UserID, PointCommand{Action: "balance"}); err != nil {
		return err
	}
	var account PointAccount
	if err := lockForUpdate(tx).Where("user_id=?", r.UserID).First(&account).Error; err != nil {
		return err
	}
	var debit PointRecord
	if err := lockForUpdate(tx).Where("id=? AND user_id=? AND task_id=? AND action=? AND amount=?", t.FreezeRecordID, r.UserID, r.PublicID(), "debit", t.Estimate.Points).First(&debit).Error; err != nil {
		return err
	}
	now := tx.NowFunc().UTC()
	rec := PointRecord{PointAudit: pointAudit("system"), Action: "settle", UserID: r.UserID, RequestKey: "canvas_settle_" + r.PublicID(), DebitRecordID: &debit.ID, TaskID: debit.TaskID, Async: debit.Async, TaskType: r.Kind, Model: r.Model, Project: debit.Project, Detail: debit.Detail}
	rec.CreateTime = now
	parts := slices.Clone(t.Parts)
	finalAmount := canvasDecimalValue(final.billingAmount())
	diff := new(big.Rat).Sub(finalAmount, canvasDecimalValue(t.Estimate.billingAmount()))
	delta := diff.FloatString(8)
	unpaid := "0.00000000"
	var flows []PointFlow
	// 最后一个测试批次或文本最低预扣已覆盖的尾差先抵扣，避免补扣时再次收费。
	if !t.DiscountBilling && success && diff.Sign() > 0 && len(parts) > 0 {
		last := &parts[len(parts)-1]
		due := canvasDecimalValue(last.Due)
		covered := new(big.Rat).Sub(canvasDecimalValue(last.Paid), due)
		if covered.Sign() > 0 && (last.PointSource == "test" || t.TextMinimum && len(parts) == 1 && last.Points == 1) {
			if covered.Cmp(diff) > 0 {
				covered.Set(diff)
			}
			last.Due = due.Add(due, covered).FloatString(8)
			diff.Sub(diff, covered)
		}
	}
	// 步骤2：补扣只读取原名单当前余量，退款与到期同事务，不能加回到升级后的新套餐。
	if !success || diff.Sign() < 0 {
		var returns []CanvasPortion
		switch {
		case !success:
			rec.Action = "refund"
			returns = slices.Clone(parts)
			slices.Reverse(returns)
		case t.DiscountBilling:
			var err error
			parts, returns, err = t.reverseCanvasRefund(finalAmount)
			if err != nil {
				return err
			}
		default:
			testFirst := len(parts) > 0 && parts[0].PointSource == "test"
			keepOne := finalAmount.Sign() > 0 && (t.TextMinimum || testFirst)
			parts, returns = reverseLegacyCanvasRefund(parts, new(big.Rat).Neg(diff), keepOne)
		}
		for _, part := range returns {
			if err := account.returnCanvasPortion(tx, debit, part, now); err != nil {
				return err
			}
		}
	} else if diff.Sign() > 0 {
		available, err := availableCanvasBatches(lockForUpdate(tx), r.UserID, now.Unix())
		if err != nil {
			return err
		}
		balances := map[int64]int64{}
		for _, b := range available {
			balances[b.ID] = b.Remaining
		}
		locked := slices.Clone(t.Batches)
		for i, b := range locked {
			locked[i].Points = balances[b.BatchID]
		}
		var extra []CanvasPortion
		if t.DiscountBilling {
			// 补扣仅对正尾差独立向上取整。无法承担的原价只记录，不产生欠款。
			allocation, err := allocateCanvasMoney(diff, locked, t.Price.Multiplier)
			if err != nil {
				return err
			}
			extra = allocation.parts
			unpaid = allocation.remaining.FloatString(8)
		} else {
			extra, _, _, err = allocateLegacyCanvasMoney(diff.FloatString(8), locked)
			if err != nil {
				return err
			}
		}
		for _, part := range extra {
			flows = append(flows, PointFlow{PointBatchID: part.BatchID, Delta: -part.Points, Due: part.Due, Paid: part.Paid})
			rec.Delta -= part.Points
			i := slices.IndexFunc(parts, func(v CanvasPortion) bool { return v.BatchID == part.BatchID })
			if i < 0 {
				parts = append(parts, part)
				continue
			}
			if part.Points > math.MaxInt64-parts[i].Points {
				return ErrPointBalance
			}
			parts[i].Points += part.Points
			parts[i].Due = new(big.Rat).Add(canvasDecimalValue(parts[i].Due), canvasDecimalValue(part.Due)).FloatString(8)
			parts[i].Paid = new(big.Rat).Add(canvasDecimalValue(parts[i].Paid), canvasDecimalValue(part.Paid)).FloatString(8)
		}
	}
	// 步骤3：唯一扣款关联防止重放。成功只写一条；失败同时追加正负两条。
	final.Points = 0
	for _, part := range parts {
		if part.Points > math.MaxInt64-final.Points {
			return ErrPointBalance
		}
		final.Points += part.Points
	}
	if success {
		rec.Amount = final.Points
		t.Actual = &final
	}
	if err := account.post(tx, &rec, flows); err != nil {
		return err
	}
	if success {
		if err := tx.Model(&r).UpdateColumn("canvas_terms", &ConfigJSON[canvasTerms]{Data: t}).Error; err != nil {
			return err
		}
	}
	var user User
	if err := tx.Select("username").First(&user, r.UserID).Error; err != nil {
		return err
	}
	v := CanvasUsageView{Time: debit.CreateTime.Unix(), Username: user.Username, Type: "consume", Status: "success", RequestID: r.PublicID(), Model: r.Model, Spec: final.Spec, Usage: usage, Prices: t.Prices, Multiplier: t.Price.Multiplier, Prepaid: t.Estimate.Amount, Due: final.Amount, Points: final.Points, Details: parts}
	v.Delta, v.Unpaid = delta, unpaid
	if !t.DiscountBilling {
		remaining := canvasDecimalValue(v.Due)
		for _, part := range parts {
			remaining.Sub(remaining, canvasDecimalValue(part.Due))
		}
		v.Unpaid = remaining.FloatString(8)
	}
	if r.Kind == "video" || t.Async {
		v.TaskID = r.PublicID()
	}
	if !success {
		v.Status = "failed"
		v.Delta = ""
	}
	if err := v.appendLog(tx, r.UserID, r.ChannelPaid); err != nil {
		return err
	}
	if !success {
		v.Type, v.Status = "refund", "returned"
		v.Prepaid = "-" + v.Prepaid
		v.Due = "-" + v.Due
		v.Points = -v.Points
		for i := range v.Details {
			part := &v.Details[i]
			part.Points = -part.Points
			part.Paid = "-" + part.Paid
			part.Due = "-" + part.Due
		}
		return v.appendLog(tx, r.UserID, "0")
	}
	return nil
}

// resolvePointSource 按实际扣退的批次汇总来源。旧快照只有类别时按历史发放规则还原，不重算历史金额。
func (v *CanvasUsageView) resolvePointSource() {
	v.PointSource = ""
	for i := range v.Details {
		part := &v.Details[i]
		if part.PointSource == "" {
			part.PointSource = PointBatch{Source: part.Category}.canvasPointOrigin()
		}
		// 退差舍入后可能保留零积分分录，不应将整笔标成混合扣费。
		if part.Points == 0 {
			continue
		}
		if v.PointSource == "" {
			v.PointSource = part.PointSource
		} else if v.PointSource != part.PointSource {
			v.PointSource = "mixed"
		}
	}
}

// appendLog 按积分类别计算收入，免费积分只计入实付。未扣尾差不重复扣减利润。
func (v CanvasUsageView) appendLog(tx *gorm.DB, uid int, channel string) error {
	v.resolvePointSource()
	paid, income := new(big.Rat), new(big.Rat)
	for _, part := range v.Details {
		paid.Add(paid, canvasDecimalValue(part.Paid))
		if part.Category == "member" || part.Category == "recharge" {
			income.Add(income, canvasDecimalValue(part.Paid))
		}
	}
	v.Paid = paid.FloatString(8)
	if cost, err := canvasMoney(channel, false); err == nil {
		c, p := cost.FloatString(8), income.Sub(income, cost).FloatString(8)
		v.ChannelPaid = &c
		v.Profit = &p
	}
	row := CanvasUsageLog{PointAudit: pointAudit("system"), UserID: uid, Kind: v.Type, RequestID: v.RequestID, TaskID: v.TaskID, Username: v.Username, Model: v.Model, Status: v.Status}
	row.CreateTime = time.Unix(v.Time, 0).UTC()
	v.ID = strconv.FormatInt(row.ID, 10)
	row.Snapshot.Data = v
	return tx.Create(&row).Error
}

// CanvasAdminFilter 统一后台分页和半开时间区间，积分流水可按批次号精确筛选。
type CanvasAdminFilter struct {
	Page        int    `form:"page,default=1"`
	PageSize    int    `form:"page_size,default=20"`
	Username    string `form:"username"`
	Model       string `form:"model"`
	Type        string `form:"type"`
	Status      string `form:"status"`
	RequestID   string `form:"request_id"`
	TaskID      string `form:"task_id"`
	From        int64  `form:"from"`
	Until       int64  `form:"until"`
	Category    string `form:"category"`
	Source      string `form:"source"`
	Action      string `form:"action"`
	BatchID     *int64 `form:"batch_id" json:",string,omitempty"`
	Email       string `form:"email"`
	WithSources bool   `form:"with_sources"`
	// 仅导出使用游标。首批为 0，不给不同宽度的用户主键传入 64 位上界。
	exportBefore *int64
}

// Valid 校验分页、时间范围和可选批次号，防止无效批次号被当成未筛选。
func (q CanvasAdminFilter) Valid() bool {
	return q.Page > 0 && q.Page <= 100000000 && q.PageSize > 0 && q.PageSize <= 100 &&
		q.From >= 0 && q.Until >= 0 && (q.Until == 0 || q.Until > q.From) &&
		(q.BatchID == nil || *q.BatchID > 0)
}

// CanvasAdminPage 返回筛选后的页数据与总量。
type CanvasAdminPage[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
}

// ListCanvasUsageReport 后台列表和导出均隐藏应付金额，保留账本中的原始结算快照。
func ListCanvasUsageReport(ctx context.Context, q CanvasAdminFilter) (CanvasAdminPage[CanvasUsageView], error) {
	page, err := ListCanvasUsage(ctx, q)
	for i := range page.Items {
		item := &page.Items[i]
		item.Due = ""
		for j := range item.Details {
			item.Details[j].Due = ""
		}
	}
	return page, err
}

// ListCanvasUsage 按后台条件分页查询，导出时按主键分批读取。旧快照仅在返回时补齐来源。
func ListCanvasUsage(ctx context.Context, q CanvasAdminFilter) (CanvasAdminPage[CanvasUsageView], error) {
	out := CanvasAdminPage[CanvasUsageView]{Items: []CanvasUsageView{}}
	db := DB.WithContext(ctx).Model(&CanvasUsageLog{}).Where("deleted=0")
	if q.Model != "" {
		db = db.Where("model LIKE ?", "%"+q.Model+"%")
	}
	if q.Username != "" {
		db = db.Where("username LIKE ?", "%"+q.Username+"%")
	}
	for column, value := range map[string]string{"status": q.Status, "kind": q.Type, "task_id": q.TaskID, "request_id": q.RequestID} {
		if value != "" {
			db = db.Where(column+"=?", value)
		}
	}
	if q.From > 0 {
		db = db.Where("create_time>=?", time.Unix(q.From, 0).UTC())
	}
	if q.Until > 0 {
		db = db.Where("create_time<?", time.Unix(q.Until, 0).UTC())
	}
	order := "create_time DESC,id DESC"
	if q.exportBefore != nil {
		order = "id DESC"
		if *q.exportBefore > 0 {
			db = db.Where("id < ?", *q.exportBefore)
		}
	} else if err := db.Count(&out.Total).Error; err != nil {
		return out, err
	}
	var rows []CanvasUsageLog
	if err := db.Order(order).Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return out, err
	}
	for _, row := range rows {
		view := row.Snapshot.Data
		if q.exportBefore != nil {
			view.ID = strconv.FormatInt(row.ID, 10)
		}
		if view.PointSource == "" {
			view.resolvePointSource()
		}
		out.Items = append(out.Items, view)
	}
	return out, nil
}
