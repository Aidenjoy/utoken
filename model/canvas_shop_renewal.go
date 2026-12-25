package model

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// CanvasTradeLookup 必须核验商户、订单号、签名后返回最终支付事实，未确定返回 nil。易支付未实现此能力。
type CanvasTradeLookup interface {
	LookupPayment(context.Context, string) (*CanvasPaymentFact, error)
}

// CanvasRenewalChannel 仅接入具备签约扫码、幂等代扣、查单和解约能力的渠道。
// 签约必须由付款人在渠道确认，完成后通过验签回调传入 RenewalSigned。重复扣款请求必须以商户单号去重。
type CanvasRenewalChannel interface {
	CanvasPaymentChannel
	CanvasTradeLookup
	SubscriptionCode(ctx context.Context, order CanvasOrder) (string, error)
	ChargeSubscription(ctx context.Context, contractID string, order CanvasOrder) (CanvasPaymentFact, error)
}

// renewalOrder 持原单锁创建唯一续费意图，固定本次扣款价和新一轮权益。网络请求在事务外执行。
func (s CanvasStore) renewalOrder(db *gorm.DB, id int64) (canvasOrder, error) {
	var renewal canvasOrder
	err := canvasOrderTx(db, func(tx *gorm.DB) error {
		var prior canvasOrder
		if err := lockForUpdate(tx).Where("id=? AND deleted=0", id).First(&prior).Error; err != nil {
			return err
		}
		now := tx.NowFunc().Truncate(time.Second)
		if prior.IsAutoRenew != 1 || prior.IsEnded != 0 || prior.Status != "fulfilled" || prior.ReplacedByID != 0 || prior.MembershipEnd > now.Unix() {
			return nil
		}
		// 服务器停机可能跨过旧合同中的多个整期。旧期次未能补齐时不替换该订单。
		if prior.NextGrantAt > 0 && prior.NextGrantAt <= now.Unix() {
			if err := recoverCanvasPeriods(tx, prior.ID, now.Unix()); err != nil {
				return err
			}
		}
		// 步骤1：重启或并发执行只复用同一续费订单，不重新定价，客户端幂等键不允许冒号。
		key := fmt.Sprint("renew:", prior.ID)
		row := lockForUpdate(tx).Where("user_id=? AND request_key=?", prior.UserID, key).Limit(1).Find(&renewal)
		if row.Error != nil || row.RowsAffected > 0 {
			return row.Error
		}
		contract, err := canvasOrderByID(tx, prior.UserID, strconv.FormatInt(prior.contractID(), 10))
		if err != nil {
			return err
		}
		if s.Channel == nil || s.Channel.Merchant() != contract.Merchant {
			return ErrCanvasPayment
		}
		if _, ok := s.Channel.(CanvasRenewalChannel); !ok {
			return ErrCanvasPayment
		}
		plan, _, err := prior.membershipTerm()
		if err != nil {
			return err
		}
		if plan.RenewCents == nil || *plan.RenewCents <= 0 {
			return prior.expireSubscription(tx)
		}
		// 步骤2：已下架的同档仍可根据签约续扣。找不到方案时禁用扣款，不能冒用其他档位。
		products, err := canvasProducts(tx)
		if err != nil {
			return err
		}
		var product CanvasProduct
		for _, p := range products.Items {
			if p.Kind == "plan" && p.ID == plan.ID && p.Cycle == plan.Cycle {
				product = p
				break
			}
		}
		if product.ID == "" {
			return prior.expireSubscription(tx)
		}
		var user User
		if err := tx.Select("id", "username", "status").First(&user, prior.UserID).Error; err != nil {
			return err
		}
		if user.Status != common.UserStatusEnabled {
			return prior.expireSubscription(tx)
		}
		// 步骤3：只替换成交价，原价和下一次续费价取扣款时产品。旧升档单价不进入新一轮。
		product.PriceCents, product.PriceYuan = *plan.RenewCents, ""
		offer := product.offer(CanvasMembership{})
		offer.OriginalCents, offer.OriginalYuan = product.OriginalCents, product.OriginalYuan
		quote := CanvasPurchaseQuote{Revision: products.Revision, Offer: offer, PayableCents: *plan.RenewCents, Currency: "CNY", Methods: []string{contract.Method}, AutoRenew: product.RenewCents != nil}
		raw, err := common.Marshal(quote)
		if err != nil {
			return err
		}
		renewal = canvasOrder{PointAudit: pointAudit(strconv.Itoa(prior.UserID)), UserID: prior.UserID, ActorName: user.Username, RequestKey: key, Kind: "plan", PaymentProvider: "renewal", Merchant: contract.Merchant, Method: contract.Method, ContractOrderID: contract.ID, RenewalFromID: id, Cycle: product.Cycle, ProductName: product.Name, QuoteSnapshot: string(raw), ExpiresAt: now.Add(15 * time.Minute).Unix()}
		renewal.CreateTime = now
		return renewal.transition(tx, "renewing", "system", nil)
	})
	return renewal, err
}

// resolveRenewal 查询有无已确认的收款，再按原单号请求代扣。网络错误保留待查，明确拒绝才结束订阅。
func (s CanvasStore) resolveRenewal(ctx context.Context, order canvasOrder) error {
	if order.ID == 0 {
		return nil
	}
	if order.Status == "paid" {
		return fulfillCanvasOrder(DB.WithContext(ctx), order.ID)
	}
	if order.Status != "renewing" {
		return nil
	}
	channel, ok := s.Channel.(CanvasRenewalChannel)
	if !ok || channel.Merchant() != order.Merchant {
		return ErrCanvasPayment
	}
	view, err := order.view()
	if err != nil {
		return err
	}
	fact, err := channel.LookupPayment(ctx, view.OrderID)
	if err != nil {
		return err
	}
	if fact == nil {
		if view.ServerTime >= order.ExpiresAt {
			if err := channel.CloseOrder(ctx, view.OrderID); err != nil {
				return err
			}
			return failCanvasRenewal(DB.WithContext(ctx), order.ID)
		}
		charge, err := channel.ChargeSubscription(ctx, strconv.FormatInt(order.ContractOrderID, 10), view)
		if err != nil {
			return err
		}
		fact = &charge
	}
	if fact.OrderID != view.OrderID {
		return ErrPointConflict
	}
	return s.ConfirmPayment(ctx, *fact)
}

// failCanvasRenewal 在已确认失败或已关单时关闭续费，保留失败订单并且只记一次到期。
func failCanvasRenewal(db *gorm.DB, id int64) error {
	return canvasOrderTx(db, func(tx *gorm.DB) error {
		var order canvasOrder
		if err := lockForUpdate(tx).First(&order, id).Error; err != nil {
			return err
		}
		if order.Status != "renewing" || order.RenewalFromID == 0 {
			return nil
		}
		var prior canvasOrder
		if err := lockForUpdate(tx).Where("user_id=? AND deleted=0", order.UserID).First(&prior, order.RenewalFromID).Error; err != nil {
			return err
		}
		if err := order.transition(tx, "failed", "payment", nil); err != nil {
			return err
		}
		if prior.IsEnded == 1 || prior.ReplacedByID != 0 {
			return nil
		}
		return prior.expireSubscription(tx)
	})
}

// RecoverSubscriptions 补齐付款、到期及签约订阅。每个用户的异常互相隔离，缺少渠道能力时不发起代扣。
func (s CanvasStore) RecoverSubscriptions(ctx context.Context) error {
	db := DB.WithContext(ctx)
	now := db.NowFunc().Unix()
	var faults error
	var last int64
	for {
		var orders []canvasOrder
		err := db.Select("id,user_id,status").Where("id>? AND deleted=0", last).
			Where("(status='fulfilled' AND is_auto_renew=1 AND membership_end>0 AND membership_end<=? AND COALESCE(is_ended,0)=0 AND COALESCE(replaced_by_id,0)=0) OR (status='pending' AND expires_at<=?)", now, now).
			Limit(100).Order("id").Find(&orders).Error
		if err != nil {
			return errors.Join(faults, err)
		}
		for _, o := range orders {
			last = o.ID
			if o.Status == "pending" {
				_, err = s.ReadCanvasOrder(ctx, o.UserID, strconv.FormatInt(o.ID, 10))
			} else {
				var next canvasOrder
				next, err = s.renewalOrder(db, o.ID)
				if err == nil {
					err = s.resolveRenewal(ctx, next)
				}
			}
			if err != nil {
				faults = errors.Join(faults, fmt.Errorf("recover canvas checkout %d: %w", o.ID, err))
			}
		}
		if len(orders) < 100 {
			break
		}
	}
	// 过期用户即使未再次登录，也要写清零流水。只扫描画布来源，避免处理独立钱包。
	var cursor int
	for {
		var users []int
		err := db.Model(&PointBatch{}).Distinct("user_id").Where("user_id>? AND deleted=0 AND remaining>0 AND expires_at>0 AND expires_at<=? AND source IN ?", cursor, now, canvasSources).Order("user_id").Limit(100).Pluck("user_id", &users).Error
		if err != nil {
			return errors.Join(faults, err)
		}
		for _, uid := range users {
			cursor = uid
			if _, err := ledgerOn(db).Apply(uid, uid, PointCommand{Action: "balance"}); err != nil {
				faults = errors.Join(faults, fmt.Errorf("expire canvas batches user=%d: %w", uid, err))
			}
		}
		if len(users) < 100 {
			return faults
		}
	}
}
