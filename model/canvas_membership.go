package model

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

const canvasPeriodSeconds int64 = 31 * 24 * 60 * 60

// membershipTerm 从已履约快照恢复生效时点。订阅截止不截断最后一批已发积分的 31 天期限。
func (o canvasOrder) membershipTerm() (CanvasOffer, int64, error) {
	view, err := o.view()
	if err != nil {
		return CanvasOffer{}, 0, err
	}
	p := view.Quote.Offer
	periods, days := p.term()
	if o.Kind != "plan" || p.Kind != o.Kind || periods == 0 || p.Periods != periods || p.Days != days ||
		p.PeriodPoints < 1 || !validLimits(p.PeriodPoints) || p.TotalPoints != periods*p.PeriodPoints ||
		!validLimits(p.TotalPoints, p.PriceCents) || p.PriceCents < 1 || (!p.Upgrade && p.PriceCents != view.Quote.PayableCents) ||
		(p.Upgrade && (o.UpgradeSettlement == nil || o.UpgradeFromID <= 0 || o.LockedPrices == nil || o.LockedPrices.Data[p.ID] != p.PriceCents)) ||
		o.MembershipEnd <= int64(days)*86400 {
		return CanvasOffer{}, 0, ErrPointConflict
	}
	return p, o.MembershipEnd - int64(days)*86400, nil
}

// dueCanvasOrders 后台补偿和本人查询共用到期条件。订阅已截止时，末期的 31 天仍可能尚未结束。
func dueCanvasOrders(db *gorm.DB, now int64) *gorm.DB {
	return db.Model(&canvasOrder{}).
		Where("next_grant_at > 0 AND next_grant_at <= ? AND kind = ? AND status = ? AND deleted = 0", now, "plan", "fulfilled").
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

// recoverCanvasPeriods 在订单行锁内按原定生效时点补记，发放、到期、凭证关联和下次时点一并提交。
func recoverCanvasPeriods(db *gorm.DB, id, now int64) error {
	return canvasOrderTx(db, func(tx *gorm.DB) error {
		var order canvasOrder
		err := lockForUpdate(tx).Where("id = ? AND deleted = 0", id).First(&order).Error
		if err != nil || order.Status != "fulfilled" || order.NextGrantAt == 0 || order.NextGrantAt > now {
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
				PriceCents: p.PriceCents, PricePoints: p.TotalPoints, Amount: p.PeriodPoints, CanvasModels: p.Models,
				ExpiresAt: next + canvasPeriodSeconds, Detail: fmt.Sprintf("%s，第%d期", p.Name, period),
			}
			if order.UpgradeSettlement != nil && order.UpgradeSettlement.Data.FutureUnitPrice != "" {
				cmd.PriceCents, cmd.PricePoints = 0, 0
				cmd.PriceRatio = order.UpgradeSettlement.Data.FutureUnitPrice
			}
			result, err := ledgerOn(due).Apply(order.UserID, order.UserID, cmd)
			if err != nil {
				return err
			}
			flow := canvasOrderFlow{PointAudit: pointAudit("system"), CanvasOrderID: id, Status: "fulfilled", IsAutoRenew: order.IsAutoRenew, PointRecordID: &result.Entry.ID}
			if err := tx.Create(&flow).Error; err != nil {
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
