package model

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// CanvasEpayTradePrefix 与桌面 USR 前缀互斥，标识应按画布订单快照履约的商户单号。
const CanvasEpayTradePrefix = "CV"

// CanvasPaymentFact 仅接收渠道适配器验签后的支付事实。易支付未提供可信付款时刻时 PaidAt 保持 0。
type CanvasPaymentFact struct {
	OrderID, Merchant, Method, TradeNo, Currency string
	PaidCents, PaidAt                            int64
	Success, RenewalSigned                       bool
}

// ConfirmPayment 分开持久化收款和履约。通知迟到时，只有确实在有效期内完成的付款可以自动履约。
func (s CanvasStore) ConfirmPayment(ctx context.Context, f CanvasPaymentFact) error {
	_, hosted := s.Channel.(canvasEpayChannel)
	id, err := strconv.ParseInt(f.OrderID, 10, 64)
	if err != nil || id < 1 || strconv.FormatInt(id, 10) != f.OrderID || s.Channel == nil || s.Channel.Merchant() != f.Merchant || f.Merchant == "" ||
		f.Currency != "CNY" || f.TradeNo == "" || strings.TrimSpace(f.TradeNo) != f.TradeNo || len(f.TradeNo) > 96 ||
		f.Success && (f.PaidCents <= 0 || f.PaidAt < 0 || !hosted && f.PaidAt == 0) || !f.Success && f.PaidCents != 0 {
		return ErrPointInput
	}
	db := DB.WithContext(ctx)
	var order canvasOrder
	err = canvasOrderTx(db, func(tx *gorm.DB) error {
		// 步骤1：只按商户原单读取归属和实付价，拒绝跨渠道、错金额、换流水。
		if err := lockForUpdate(tx).Where("id = ? AND deleted = 0", id).First(&order).Error; err != nil {
			return err
		}
		view, err := order.view()
		if err != nil {
			return err
		}
		if hosted != (order.PaymentProvider == "epay") || order.Merchant != f.Merchant || order.Method != f.Method || view.Quote.Currency != f.Currency || f.Success && f.PaidCents != view.Quote.PayableCents {
			return ErrPointConflict
		}
		if !f.Success {
			if order.Status != "pending" {
				return nil
			}
			return order.transition(tx, "failed", "payment", nil)
		}
		if order.ProviderTradeNo != nil {
			if *order.ProviderTradeNo != f.TradeNo || order.PaidAt != f.PaidAt {
				return ErrPointConflict
			}
			return nil
		}
		// 步骤2：旧充值已经入账的流水不能改作画布收款。新旧业务并发时由同一张凭据表仲裁。
		if hosted {
			var prior int64
			if err := tx.Model(&CompatWalletReceipt{}).Where("merchant = ? AND provider_trade_no = ?", f.Merchant, f.TradeNo).Count(&prior).Error; err != nil {
				return err
			}
			if prior != 0 {
				return ErrPointConflict
			}
			if err := claimEpayTrade(tx, f.Merchant, f.TradeNo, CanvasEpayTradePrefix+f.OrderID, f.PaidCents); err != nil {
				return err
			}
		}
		// 步骤3：有效期内已收到验签成功的收款通知即可履约，不以本地通知时间冒充付款时间。
		order.ProviderTradeNo, order.PaidAt = &f.TradeNo, f.PaidAt
		status := "paid"
		inTime := f.PaidAt >= order.CreateTime.Unix() && f.PaidAt < order.ExpiresAt && f.PaidAt <= view.ServerTime
		if f.PaidAt == 0 {
			inTime = order.Status == "pending" && view.ServerTime >= order.CreateTime.Unix() && view.ServerTime < order.ExpiresAt
		}
		if !inTime || order.Status != "pending" && order.Status != "expired" ||
			f.RenewalSigned && (view.Quote.Offer.RenewCents == nil || view.Quote.Offer.Upgrade || hosted) {
			status = "review"
		} else if f.RenewalSigned {
			order.IsAutoRenew = 1
		}
		return order.transition(tx, status, "payment", nil)
	})
	if isUniqueViolation(err) {
		return ErrPointConflict
	}
	if err != nil {
		return err
	}
	if order.Status == "review" {
		common.SysError(fmt.Sprintf("canvas payment requires review order=%d", id))
	}
	if order.Status != "paid" {
		return nil
	}
	// 步骤4：账本故障不丢失已收款凭据，重试复用同一订单和发放键。
	return fulfillCanvasOrder(db, id)
}

// fulfillCanvasOrder 只消费持久化的已收款单。订单、会员、批次和流水在同一事务内生效。
func fulfillCanvasOrder(db *gorm.DB, id int64) error {
	return canvasOrderTx(db, func(tx *gorm.DB) error {
		// 步骤1：锁定订单，同一付款的查询补偿、通知和启动恢复只有一个能进入发放。
		var order canvasOrder
		if err := lockForUpdate(tx).Where("id = ? AND deleted = 0", id).First(&order).Error; err != nil {
			return err
		}
		if order.Status != "paid" {
			return nil
		}
		if order.ProviderTradeNo == nil || order.PaidAt <= 0 && order.PaymentProvider != "epay" {
			return ErrPointConflict
		}
		view, err := order.view()
		if err != nil {
			return err
		}
		p := view.Quote.Offer
		if order.Kind != p.Kind || view.Quote.Currency != "CNY" || p.Upgrade != (view.Quote.UpgradeDetail != nil) ||
			p.Upgrade && (p.Kind != "plan" || order.UpgradeFromID <= 0) ||
			!p.Upgrade && (order.UpgradeFromID != 0 || view.Quote.PayableCents != p.PriceCents) {
			return ErrPointConflict
		}
		// 步骤2：按付款快照计算到账和原期限，不读取现价，不为赠送金额另开流水。
		now := tx.NowFunc().In(billingZone)
		cmd := PointCommand{Canvas: true, Action: "grant", RequestKey: "canvas_buy_" + view.OrderID}
		switch p.Kind {
		case "pack":
			cmd.Source, cmd.Amount = "recharge", p.TotalPoints
			cmd.ExpiresAt = now.AddDate(p.ValidYears, 0, 0).Unix()
			cmd.Detail = fmt.Sprintf("%s，充%d，赠%d（赠送金额0元）", p.Name, p.PaidPoints, p.BonusPoints)
		case "plan":
			var user User
			if err := lockForUpdate(tx).Select("id").First(&user, order.UserID).Error; err != nil {
				return err
			}
			member, prior, err := canvasMembership(lockForUpdate(tx), order.UserID, now.Unix())
			if err != nil {
				return err
			}
			if p.Upgrade {
				return order.fulfillUpgrade(tx, view.Quote, prior, now.Unix())
			}
			if member.Status == "active" {
				return order.transition(tx, "review", "system", nil)
			}
			// 首次生效与锁定同周期价目在一个事务中，后续升档沿用这一份价目。
			if err := order.lockPlanPrices(tx, p); err != nil {
				return err
			}
			order.MembershipEnd = now.AddDate(0, 0, p.Days).Unix()
			cmd.Source, cmd.Amount = "member", p.PeriodPoints
			cmd.CanvasModels = p.Models
			cmd.ExpiresAt = now.AddDate(0, 0, 31).Unix()
			if p.Periods > 1 {
				order.NextGrantAt = cmd.ExpiresAt
			}
			cmd.Detail = p.Name + "，第1期"
		default:
			return ErrPointConflict
		}
		// 步骤3：仅通过现有账本发放；任一写入异常，外层事务全部回滚并保留 paid。
		if err := p.setBatchPrice(&cmd); err != nil {
			return err
		}
		result, err := ledgerOn(tx).Apply(order.UserID, order.UserID, cmd)
		if err != nil {
			return err
		}
		return order.transition(tx, "fulfilled", "system", &result.Entry.ID)
	})
}

// RecoverCanvasPayments 启动时按主键分页重试未履约订单，单笔失败不阻塞后续订单。
func RecoverCanvasPayments(ctx context.Context) error {
	db := DB.WithContext(ctx)
	var last int64
	var failures error
	for {
		var ids []int64
		if err := db.Model(&canvasOrder{}).Where("status = ? AND deleted = 0 AND id > ?", "paid", last).Order("id").Limit(100).Pluck("id", &ids).Error; err != nil {
			return err
		}
		for _, id := range ids {
			if err := fulfillCanvasOrder(db, id); err != nil {
				failures = errors.Join(failures, fmt.Errorf("recover canvas order %d: %w", id, err))
			}
			last = id
		}
		if len(ids) < 100 {
			return failures
		}
	}
}
