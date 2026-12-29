package model

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"
)

const canvasPeriodSeconds int64 = 31 * 24 * 60 * 60

var ErrCanvasModelAccess = errors.New("当前会员方案不支持该模型")

// allowsModel 非会员和历史空名单继续遵循站点已有的模型权限，受限方案同时校验请求名与真实模型。
func (m CanvasMembership) allowsModel(name, actual string) bool {
	return m.Status != "active" || len(m.Models) == 0 || slices.Contains(m.Models, name) && (actual == "" || slices.Contains(m.Models, actual))
}

// membershipTerm 从已履约快照恢复生效时点。测试会员保留原标价计量，实际应付固定为零。
func (o canvasOrder) membershipTerm() (CanvasOffer, int64, error) {
	view, err := o.view()
	if err != nil {
		return CanvasOffer{}, 0, err
	}
	p := view.Quote.Offer
	periods, days := p.term()
	if o.PaymentProvider == canvasTestMethod && view.Quote.PayableCents != 0 {
		return CanvasOffer{}, 0, ErrPointConflict
	}
	// 已售 365/92 天订单按旧合同生效，不因版本升级修改历史截止日。
	if p.Cycle == "year" && p.Days == 365 || p.Cycle == "quarter" && p.Days == 92 {
		days = p.Days
	}
	if o.Kind != "plan" || p.Kind != o.Kind || periods == 0 || p.Periods != periods || p.Days != days ||
		!validLimits(p.PeriodPoints) || p.TotalPoints != periods*p.PeriodPoints ||
		!validLimits(p.TotalPoints, p.PriceCents) || p.PeriodPoints > 0 && p.PriceCents < 1 || (!p.Upgrade && o.PaymentProvider != canvasTestMethod && p.PriceCents != view.Quote.PayableCents) ||
		(p.Upgrade && (o.UpgradeSettlement == nil || o.UpgradeFromID <= 0)) ||
		o.MembershipEnd <= int64(days)*86400 {
		return CanvasOffer{}, 0, ErrPointConflict
	}
	return p, o.MembershipEnd - int64(days)*86400, nil
}

// dueCanvasOrders 后台补偿和本人查询共用到期条件。订阅已截止时，末期的 31 天仍可能尚未结束。
func dueCanvasOrders(db *gorm.DB, now int64) *gorm.DB {
	return db.Model(&canvasOrder{}).
		Where("kind=? AND status=? AND deleted=0 AND COALESCE(replaced_by_id,0)=0 AND COALESCE(is_ended,0)=0", "plan", "fulfilled").
		Where("(next_grant_at>0 AND next_grant_at<=?) OR (membership_end>0 AND membership_end<=? AND is_auto_renew=0)", now, now).
		Order("id")
}

// recoverUserCanvasPeriods 在获取账户锁之前按用户补齐已付款期次。失败时中止本次计价，不能改扣其他来源。
func recoverUserCanvasPeriods(db *gorm.DB, uid int, now int64) error {
	if uid <= 0 {
		return ErrPointInput
	}
	var ids []int64
	if err := dueCanvasOrders(db, now).Where("user_id = ?", uid).Pluck("id", &ids).Error; err != nil {
		return err
	}
	// 长期停机后旧单和续购单可能都要追补。受理事务先按主键锁齐订单，避免持有账户锁再等另一笔订单。
	if len(ids) > 1 {
		var locked []int64
		if err := lockForUpdate(db).Model(&canvasOrder{}).Where("id IN ?", ids).Order("id").Pluck("id", &locked).Error; err != nil {
			return err
		}
	}
	for _, id := range ids {
		if err := recoverCanvasPeriods(db, id, now); err != nil {
			return fmt.Errorf("recover canvas membership order=%d: %w", id, err)
		}
	}
	return nil
}

// RecoverCanvasMemberships 只恢复已付款且曾生效的期次。解约停止续扣，不取消已付期次。
func RecoverCanvasMemberships(ctx context.Context) error {
	db := DB.WithContext(ctx)
	now := db.NowFunc().Unix()
	var last int64
	var failures error
	for {
		var ids []int64
		err := dueCanvasOrders(db, now).Where("id > ?", last).Limit(100).Pluck("id", &ids).Error
		if err != nil {
			return errors.Join(failures, err)
		}
		for _, id := range ids {
			if err := recoverCanvasPeriods(db, id, now); err != nil {
				failures = errors.Join(failures, fmt.Errorf("recover canvas membership order=%d: %w", id, err))
			}
			last = id
		}
		if len(ids) < 100 {
			return failures
		}
	}
}

// recoverCanvasPeriods 在订单行锁内按原定生效时点和来源补记，发放、到期、凭证关联和下次时点一并提交。
func recoverCanvasPeriods(db *gorm.DB, id, now int64) error {
	return canvasOrderTx(db, func(tx *gorm.DB) error {
		var order canvasOrder
		err := lockForUpdate(tx).Where("id = ? AND deleted = 0", id).First(&order).Error
		if err != nil || order.Status != "fulfilled" || order.ReplacedByID > 0 || order.IsEnded != 0 || ((order.NextGrantAt == 0 || order.NextGrantAt > now) && (order.MembershipEnd > now || order.IsAutoRenew == 1)) {
			return err
		}
		p, start, err := order.membershipTerm()
		if err != nil {
			return err
		}
		next := order.NextGrantAt
		for next > 0 && next <= now {
			// 第一期已在支付事务发放。拒绝损坏的游标，避免重发或越过订阅截止。
			if next <= start || next >= order.MembershipEnd || (next-start)%canvasPeriodSeconds != 0 {
				return ErrPointConflict
			}
			period := (next-start)/canvasPeriodSeconds + 1
			at := time.Unix(next, 0).UTC()
			due := tx.Session(&gorm.Session{NowFunc: func() time.Time { return at }})
			cmd := PointCommand{
				Canvas: true, Action: "grant", Source: "member", RequestKey: fmt.Sprintf("canvas_period_%d_%d", order.ID, period),
				Amount: p.PeriodPoints, CanvasModels: p.Models,
				ExpiresAt: next + canvasPeriodSeconds, Detail: fmt.Sprintf("%s，第%d期", p.Name, period),
			}
			before, err := order.membershipSnapshot(tx, next-1)
			if err != nil {
				return err
			}
			flow := canvasOrderFlow{PointAudit: pointAudit("system"), CanvasOrderID: id, Status: "fulfilled", IsAutoRenew: order.IsAutoRenew}
			if cmd.Amount > 0 {
				if err := order.periodPrice(p, period, &cmd); err != nil {
					return err
				}
				flow.PointRecordID, err = order.grantPoints(due, cmd)
				if err != nil {
					return err
				}
			}
			if err := tx.Create(&flow).Error; err != nil {
				return err
			}
			if err := order.recordMembershipChange(tx, "period", before, next); err != nil {
				return err
			}
			next = cmd.ExpiresAt
			if period == p.Periods {
				next = 0
			}
		}
		// 停机跨过多个到期时点也不能恢复过期余额，保留原到期批次及其流水。
		if _, err := ledgerOn(tx).Apply(order.UserID, order.UserID, PointCommand{Action: "balance"}); err != nil {
			return err
		}
		if order.MembershipEnd <= now && order.IsAutoRenew == 0 {
			return order.expireSubscription(tx)
		}
		result := tx.Model(&order).Where("next_grant_at = ?", order.NextGrantAt).
			Updates(map[string]any{"next_grant_at": next, "update_by": "system"})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrPointConflict
		}
		return nil
	})
}

// expireSubscription 到期或明确扣款失败才结束订阅，已用完的批次不追加到期流水。
func (o *canvasOrder) expireSubscription(tx *gorm.DB) error {
	before, err := o.membershipSnapshot(tx, o.MembershipEnd-1)
	if err != nil {
		return err
	}
	if _, err := ledgerOn(tx).Apply(o.UserID, o.UserID, PointCommand{Action: "balance"}); err != nil {
		return err
	}
	o.IsEnded, o.IsAutoRenew, o.NextGrantAt = 1, 0, 0
	if err := o.transition(tx, "fulfilled", "system", nil); err != nil {
		return err
	}
	return o.recordMembershipChange(tx, "expire", before, o.MembershipEnd)
}

// periodPrice 后续升档期按锁定低档折合价加当期记账差价计算；保留旧版已售订单原批价。
func (o canvasOrder) periodPrice(p CanvasOffer, period int64, cmd *PointCommand) error {
	if o.UpgradeSettlement == nil {
		return p.setBatchPrice(cmd)
	}
	snapshot := o.UpgradeSettlement.Data
	cmd.Detail = fmt.Sprintf("%s，升档第%d期", p.Name, period)
	if snapshot.FutureBaseAmount == "" {
		if snapshot.FutureUnitPrice == "" {
			return p.setBatchPrice(cmd)
		}
		cmd.PriceRatio = snapshot.FutureUnitPrice
		return nil
	}
	index := period - (p.Periods - snapshot.Detail.RemainingPeriods + 1)
	if index < 1 || index >= int64(len(snapshot.Detail.AllocationAmounts)) {
		return ErrPointConflict
	}
	base, e := canvasMoney(snapshot.FutureBaseAmount, false)
	if e != nil {
		return e
	}
	part, e := canvasMoney(snapshot.Detail.AllocationAmounts[index], false)
	if e != nil {
		return e
	}
	amount := base.Add(base, part)
	cmd.PriceRatio = canvasBatchRatio(amount, cmd.Amount)
	return nil
}
