package model

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/internal/payment"
	"gorm.io/gorm"
)

// Sandbox 只由隔离测试入口赋值。正式程序无适配器、密钥、环境变量或动态加载入口。
var Sandbox payment.Channel

// ShopSandbox 标明当前进程是否提供测试渠道，持久化的开关本身不能启用模拟支付。
func ShopSandbox() bool { return Sandbox != nil }

// PaymentLog 订单状态及关联退款的只追加记录，状态更新与记录原子提交。
type PaymentLog struct {
	PointAudit
	PaymentOrderID       int64  `json:",string" gorm:"index:idx_payment_order_log_payment_order_id"`
	Status, RefundStatus string `gorm:"size:24"`
	Issue                string `gorm:"size:160"`
}

func (PaymentLog) TableName() string { return "payment_order_log" }

// transition 推进订单并写入同事务的状态历史。退款申请与审批同时记录两个状态。
func (o *PaymentOrder) transition(tx *gorm.DB, status string, refund *PaymentRefund) error {
	// 雪花 ID 在入库前已生成，新增必须用 INSERT，碰撞时连同资产变更回滚。
	creating := o.Status == ""
	o.Status = status
	log := PaymentLog{PointAudit: pointAudit(o.UpdateBy), PaymentOrderID: o.ID, Status: status, Issue: o.Issue}
	if refund != nil {
		if refund.CreateTime.IsZero() {
			if err := tx.Create(refund).Error; err != nil {
				return err
			}
		} else if err := tx.Select("*").Updates(refund).Error; err != nil {
			return err
		}
		log.RefundStatus = refund.Status
	}
	if creating {
		if err := tx.Create(o).Error; err != nil {
			return err
		}
	} else if err := tx.Select("*").Updates(o).Error; err != nil {
		return err
	}
	return tx.Create(&log).Error
}

// BuyProduct 按当前版本及受信登录用户预占一件库存，重试返回同一笔订单。
func BuyProduct(ctx context.Context, uid int, in ShopCommand) (PaymentOrder, error) {
	var o PaymentOrder
	if !in.valid() || uid <= 0 || in.ID <= 0 {
		return o, ErrShop
	}
	err := commerceTx(ctx, func(tx *gorm.DB, c *CommerceConfig) error {
		if err := tx.Where("user_id=? AND request_key=?", uid, "buy_"+in.RequestID).Limit(1).Find(&o).Error; err != nil {
			return err
		}
		if o.ID != 0 {
			if o.ProductID != in.ID || o.Revision != in.Revision {
				return ErrPointConflict
			}
			return nil
		}
		var p Product
		if err := tx.First(&p, in.ID).Error; err != nil {
			return err
		}
		now := time.Now().Unix()
		if !p.available(c.Policy.Data, uid, now) || p.Revision != in.Revision || p.Rule.Data.Validate() != nil {
			return ErrShop
		}
		r := p.Rule.Data
		// 步骤1：未终结订单占用库存，退款不重置首次购买资格。
		var count int64
		orders := tx.Model(&PaymentOrder{}).Where("channel=? AND status NOT IN ?", "sandbox", []string{"failed", "closed"}).Session(&gorm.Session{})
		if r.Stock > 0 {
			if err := orders.Where("product_id=?", p.ID).Count(&count).Error; err != nil {
				return err
			}
			if count >= r.Stock {
				return ErrShop
			}
		}
		if r.Limit > 0 || r.First {
			q := orders.Where("user_id=?", uid)
			if !r.First {
				q = q.Where("product_id=?", p.ID)
			} else {
				q = q.Where("kind=?", r.Kind)
			}
			if err := q.Count(&count).Error; err != nil {
				return err
			}
			if r.First && count > 0 || r.Limit > 0 && count >= r.Limit {
				return ErrShop
			}
		}
		if r.Kind == "member" {
			if !canBuyMember(tx, uid, r) {
				return ErrReview
			}
			if err := orders.Where("user_id=? AND kind='member' AND status NOT IN ?", uid, []string{"done", "refunded"}).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return ErrReview
			}
		}
		// 步骤2：只使用服务端商品快照，后续改价不重算订单。
		o = PaymentOrder{PointAudit: pointAudit(strconv.Itoa(uid)), UserID: uid, RequestKey: "buy_" + in.RequestID, ProductID: p.ID, Revision: p.Revision, Kind: p.Kind, Terms: p.Rule, Deadline: now + int64(c.Policy.Data.Timeout)*60, Channel: "sandbox", Amount: r.Price, Currency: r.Currency}
		return o.transition(tx, "pending", nil)
	})
	return o, err
}

// PaymentRequest 只从已持久化的订单构造支付参数。
func (o PaymentOrder) PaymentRequest() payment.Request {
	return payment.Request{OrderID: o.ID, Amount: o.Amount, Currency: o.Currency, Trade: o.Trade}
}

// PayOrder 先持久化渠道请求意图，释放数据库锁后才允许调用渠道。
func PayOrder(ctx context.Context, uid int, in ShopCommand) (PaymentOrder, error) {
	var o PaymentOrder
	if uid <= 0 || in.ID <= 0 || !in.valid() || !ShopSandbox() {
		return o, ErrShop
	}
	err := commerceTx(ctx, func(tx *gorm.DB, c *CommerceConfig) error {
		if err := tx.Where("user_id=? AND channel=?", uid, "sandbox").First(&o, in.ID).Error; err != nil {
			return err
		}
		if o.Status != "pending" || !c.Policy.Data.Channel {
			return ErrShop
		}
		if o.Deadline <= time.Now().Unix() {
			return o.transition(tx, "closed", nil)
		}
		o.NextRetry = time.Now().Unix() + 30
		return o.transition(tx, "processing", nil)
	})
	if err != nil || o.Status != "processing" {
		return o, err
	}
	return contactChannel(ctx, o, "pay")
}

// contactChannel 外部异常不猜测结果，保留处理中的订单供主动查询对账。
func contactChannel(ctx context.Context, o PaymentOrder, action string) (PaymentOrder, error) {
	if !ShopSandbox() || o.Channel != "sandbox" {
		return o, ErrShop
	}
	call, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var result payment.Signed
	var err error
	switch action {
	case "pay":
		result, err = Sandbox.Pay(call, o.PaymentRequest())
	case "refund":
		result, err = Sandbox.Refund(call, o.PaymentRequest())
	case "query":
		result, err = Sandbox.Query(call, o.PaymentRequest())
	default:
		return o, ErrShop
	}
	if err != nil || result.OrderID != o.ID {
		return o, ErrReview
	}
	return ConfirmPayment(ctx, result)
}

// ConfirmPayment 验签后只推进合法状态。已受理订单的通知不依赖当前销售策略。
func ConfirmPayment(ctx context.Context, n payment.Signed) (PaymentOrder, error) {
	var o PaymentOrder
	if !ShopSandbox() || !Sandbox.Verify(n) || n.OrderID <= 0 || n.Amount <= 0 || strings.TrimSpace(n.Event) == "" || len(n.Event) > 128 || strings.TrimSpace(n.Trade) == "" || len(n.Trade) > 120 || !slices.Contains([]string{"paid", "failed", "refunded"}, n.Status) {
		return o, ErrShop
	}
	err := commerceTx(ctx, func(tx *gorm.DB, _ *CommerceConfig) error {
		if err := tx.First(&o, n.OrderID).Error; err != nil {
			return err
		}
		if o.Channel != "sandbox" || o.Currency != n.Currency || o.Amount != n.Amount || o.Trade != "" && o.Trade != n.Trade {
			return ErrShop
		}
		// 步骤1：事件键防重放，成功交易号不可复用于另一订单。
		var prior PaymentNotice
		if err := tx.Where("event=?", n.Event).Limit(1).Find(&prior).Error; err != nil {
			return err
		}
		if prior.ID != 0 {
			if prior.PaymentOrderID != n.OrderID || prior.Status != n.Status || prior.Trade != n.Trade {
				return ErrShop
			}
			return nil
		}
		notice := PaymentNotice{PointAudit: pointAudit("channel"), PaymentOrderID: o.ID, Event: n.Event, Trade: n.Trade, Status: n.Status, Amount: n.Amount, Currency: n.Currency}
		if n.Status != "failed" {
			ref := fmt.Sprintf("%x", sha256.Sum256([]byte(n.Status+"|"+n.Trade)))
			if err := tx.Where("reference=?", ref).Limit(1).Find(&prior).Error; err != nil {
				return err
			}
			if prior.ID != 0 {
				if prior.PaymentOrderID != o.ID {
					return ErrShop
				}
			} else {
				notice.Reference = &ref
			}
		}
		if err := tx.Create(&notice).Error; err != nil {
			return err
		}
		// 步骤2：支付事实先独立提交。已确认交易拒绝被迟来的失败通知逆转。
		o.UpdateBy = "channel"
		switch n.Status {
		case "refunded":
			if o.Status == "refunded" {
				return nil
			}
			if o.Status != "refunding" {
				return ErrReview
			}
			var f PaymentRefund
			if err := tx.Where("payment_order_id=? AND status='refunding'", o.ID).First(&f).Error; err != nil {
				return err
			}
			f.Status, f.Trade, f.UpdateBy = "refunded", n.Trade, "channel"
			o.NextRetry, o.Issue = 0, ""
			return o.transition(tx, "refunded", &f)
		case "failed":
			if o.Status != "processing" {
				return nil
			}
			return o.transition(tx, "failed", nil)
		}
		if o.PaidAt > 0 {
			return nil
		}
		if o.Status != "processing" && o.Status != "review" {
			o.Issue = "unexpected payment"
			o.Trade = n.Trade
			return o.transition(tx, "review", nil)
		}
		if o.Issue == "unexpected payment" {
			return nil
		}
		var count int64
		q := tx.Model(&PaymentOrder{}).Where("user_id=? AND channel=? AND paid_at>0", o.UserID, o.Channel)
		if err := q.Count(&count).Error; err != nil {
			return err
		}
		o.First = count == 0
		if o.Kind == "recharge" {
			if err := q.Where("kind='recharge'").Count(&count).Error; err != nil {
				return err
			}
			o.FirstRecharge = count == 0
		}
		o.Attempts = 0
		o.PaidAt, o.Trade, o.Issue, o.NextRetry = time.Now().Unix(), n.Trade, "", 0
		return o.transition(tx, "paid", nil)
	})
	if err != nil || o.Status != "paid" {
		return o, err
	}
	return fulfillOrder(ctx, o.ID, false)
}

// fulfillOrder 原子发放订单资产和可信事件。只有经审计的管理员重试可以跳过自动补偿限制。
func fulfillOrder(ctx context.Context, id int64, manual bool) (PaymentOrder, error) {
	var o PaymentOrder
	err := commerceTx(ctx, func(tx *gorm.DB, c *CommerceConfig) error {
		if err := lockCommerceOperation(tx); err != nil {
			return err
		}
		if err := tx.First(&o, id).Error; err != nil {
			return err
		}
		if o.Status != "paid" || o.Channel != "sandbox" || !ShopSandbox() {
			return nil
		}
		// 重复通知、用户查单和多实例扫描均须在锁内复核退避和重试上限。
		if !manual && (o.Attempts >= 8 || o.NextRetry > time.Now().Unix()) {
			return nil
		}
		o.UpdateBy = "system"
		o.Attempts++
		err := tx.Transaction(func(work *gorm.DB) error {
			if err := issueProduct(work, o, false); err != nil {
				return err
			}
			return enqueuePaidEvents(work, o)
		})
		if err != nil {
			common.SysError(fmt.Sprintf("payment fulfillment order=%d attempt=%d failed", id, o.Attempts))
			o.Issue = "delivery pending"
			if errors.Is(err, ErrReview) {
				o.Issue = "expired delivery or membership conflict"
				o.Attempts = 8
			}
			o.NextRetry = time.Now().Unix() + 60
			return o.transition(tx, "paid", nil)
		}
		o.Issue, o.NextRetry = "", 0
		return o.transition(tx, "done", nil)
	})
	return o, err
}

// issueProduct 分别发放充值本金、套餐赠送与会员积分，同一订单不会重复入账。
func issueProduct(tx *gorm.DB, o PaymentOrder, admin bool) error {
	r := o.Terms.Data
	grant := func(source string, amount int64, days int) error {
		if amount == 0 {
			return nil
		}
		var expiry int64
		if days > 0 {
			expiry = o.PaidAt + int64(days)*86400
			if expiry <= time.Now().Unix() {
				return ErrReview
			}
		}
		scope := r.Scope
		if source == "bonus" && r.BonusScope != "" {
			scope = r.BonusScope
		}
		_, err := ledgerOn(tx).Apply(o.UserID, o.UserID, PointCommand{Action: "grant", Scope: scope, OrderID: o.ID, Source: source, RequestKey: fmt.Sprintf("shop_%s_%d", source, o.ID), Amount: amount, ExpiresAt: expiry})
		return err
	}
	if r.Kind == "member" {
		if err := activateMember(tx, o, admin); err != nil {
			return err
		}
	} else if err := grant("purchase", r.Points, r.PointDays); err != nil {
		return err
	}
	return grant("bonus", r.Bonus, r.BonusDays)
}

// ApplyRefund 提交本人的整单申请，重复申请不会产生第二笔退款。
func ApplyRefund(ctx context.Context, uid int, in ShopCommand) (PaymentRefund, error) {
	var f PaymentRefund
	if !in.valid() || in.ID <= 0 {
		return f, ErrShop
	}
	err := commerceTx(ctx, func(tx *gorm.DB, _ *CommerceConfig) error {
		var o PaymentOrder
		if err := tx.Where("user_id=? AND status='done' AND channel='sandbox'", uid).First(&o, in.ID).Error; err != nil {
			return err
		}
		if err := tx.Where("payment_order_id=?", o.ID).Limit(1).Find(&f).Error; err != nil {
			return err
		}
		if f.ID != 0 {
			return ErrShop
		}
		o.UpdateBy = strconv.Itoa(uid)
		f = PaymentRefund{PointAudit: pointAudit(o.UpdateBy), PaymentOrderID: o.ID, UserID: uid, Amount: o.Amount, Status: "requested", Reason: in.Reason}
		if in.Amount != nil && *in.Amount != o.Amount {
			if *in.Amount <= 0 || *in.Amount > o.Amount {
				return ErrShop
			}
			f.Status, f.Amount, f.Partial = "review", *in.Amount, true
			o.Issue = "refund review"
		}
		return o.transition(tx, o.Status, &f)
	})
	return f, err
}

// holdProduct 检查额外活动奖励与会员使用，按全部实发批次原子冻结，失败对现有权益无副作用。
func holdProduct(tx *gorm.DB, o PaymentOrder, actor int) error {
	return tx.Transaction(func(work *gorm.DB) error {
		if err := allowEventRefund(work, o.ID); err != nil {
			return err
		}
		r := o.Terms.Data
		amount := r.Points
		if o.Kind == "member" {
			if err := revokeMember(work, o.ID, o.Channel == "admin"); err != nil {
				return err
			}
			if err := work.Model(&MemberGrant{}).Where("payment_order_id=? AND status='granted'", o.ID).Select("COALESCE(SUM(amount),0)").Scan(&amount).Error; err != nil {
				return err
			}
		}
		if amount < 0 || amount > int64(1<<63-1)-r.Bonus {
			return ErrReview
		}
		_, err := ledgerOn(work).Apply(o.UserID, actor, PointCommand{Action: "refund_hold", RequestKey: fmt.Sprintf("shop_hold_%d", o.ID), OrderID: o.ID, Amount: amount + r.Bonus})
		return err
	})
}

// ManageOrder 审批、授权和对账共用事务内权限复查与唯一请求审计。不会直接把未付款单改为已支付。
func ManageOrder(ctx context.Context, actor *User, action string, in ShopCommand) (PaymentOrder, error) {
	var o PaymentOrder
	if !in.valid() || in.ID <= 0 {
		return o, ErrShop
	}
	err := commerceTx(ctx, func(tx *gorm.DB, _ *CommerceConfig) error {
		if err := lockCommerceOperation(tx); err != nil {
			return err
		}
		if err := operationActor(tx, actor, 10); err != nil {
			return err
		}
		who := strconv.Itoa(actor.Id)
		if action == "grant" {
			var p Product
			if err := tx.First(&p, in.ID).Error; err != nil {
				return err
			}
			if p.Kind != "member" || p.Revision != in.Revision || p.Status == "draft" || in.UserID <= 0 || !canBuyMember(tx, in.UserID, p.Rule.Data) {
				return ErrShop
			}
			var u User
			if err := tx.Select("id").Where("status=?", common.UserStatusEnabled).First(&u, in.UserID).Error; err != nil {
				return err
			}
			var count int64
			if err := tx.Model(&PaymentOrder{}).Where("user_id=? AND kind='member' AND status IN ?", u.Id, []string{"pending", "processing", "paid", "review", "refunding"}).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				return ErrReview
			}
			o = PaymentOrder{PointAudit: pointAudit(who), Channel: "admin", Currency: p.Rule.Data.Currency, Kind: "member", Terms: p.Rule, Revision: p.Revision, UserID: u.Id, ProductID: p.ID, RequestKey: "adm_" + in.RequestID, PaidAt: time.Now().Unix()}
			if err := issueProduct(tx, o, true); err != nil {
				return err
			}
			if err := o.transition(tx, "done", nil); err != nil {
				return err
			}
			return auditOperation(tx, actor, "shop_grant", fmt.Sprint("order/", o.ID), in.Reason, in.RequestID, nil, o)
		}
		if err := tx.First(&o, in.ID).Error; err != nil {
			return err
		}
		before := o
		o.UpdateBy = who
		switch action {
		case "approve", "reject":
			if !ShopSandbox() || o.Channel != "sandbox" || o.Status != "done" {
				return ErrShop
			}
			var f PaymentRefund
			if err := tx.Where("payment_order_id=? AND status IN ?", o.ID, []string{"requested", "review"}).First(&f).Error; err != nil {
				return err
			}
			f.UpdateBy = who
			if action == "reject" {
				f.Status = "rejected"
				o.Issue = ""
			} else if f.Partial || f.Amount != o.Amount {
				return ErrReview
			} else if err := holdProduct(tx, o, actor.Id); errors.Is(err, ErrReview) {
				f.Status = "review"
				o.Issue = "refund review"
			} else if err != nil {
				return err
			} else {
				o.Issue = ""
				o.Attempts = 0
				var hold PointRecord
				if err := tx.Where("user_id=? AND request_key=?", o.UserID, fmt.Sprintf("shop_hold_%d", o.ID)).First(&hold).Error; err != nil {
					return err
				}
				f.Held = hold.Amount
				f.Status, o.Status = "refunding", "refunding"
				o.NextRetry = time.Now().Unix() + 30
			}
			if err := o.transition(tx, o.Status, &f); err != nil {
				return err
			}
		case "revoke":
			if o.Channel != "admin" || o.Status != "done" {
				return ErrShop
			}
			if err := holdProduct(tx, o, actor.Id); err != nil {
				return err
			}
			if err := o.transition(tx, "revoked", nil); err != nil {
				return err
			}
		case "retry":
			if !ShopSandbox() || o.Status != "paid" && o.Status != "refunding" {
				return ErrShop
			}
		case "query":
			if !ShopSandbox() || o.Channel != "sandbox" {
				return ErrShop
			}
		default:
			return ErrShop
		}
		return auditOperation(tx, actor, "shop_"+action, fmt.Sprint("order/", o.ID), in.Reason, in.RequestID, before, o)
	})
	if err != nil {
		return o, err
	}
	if action == "retry" && o.Status == "paid" {
		return fulfillOrder(ctx, o.ID, true)
	}
	if action == "query" {
		return contactChannel(ctx, o, "query")
	}
	if o.Status == "refunding" {
		return contactChannel(ctx, o, "refund")
	}
	return o, nil
}

// QueryPayment 根据本地会话约束订单归属，用户只能向渠道核实本人的订单。
func QueryPayment(ctx context.Context, uid int, in ShopCommand) (PaymentOrder, error) {
	var o PaymentOrder
	if !in.valid() || in.ID <= 0 {
		return o, ErrShop
	}
	if err := DB.WithContext(ctx).Where("user_id=?", uid).First(&o, in.ID).Error; err != nil {
		return o, err
	}
	return contactChannel(ctx, o, "query")
}

// RunCommerce 从持久化状态恢复。未发起支付的订单才直接超时关闭，渠道结果未知时必须查单。
func RunCommerce(ctx context.Context) error {
	if !ShopSandbox() {
		return nil
	}
	now := time.Now().Unix()
	var ids []int64
	if err := DB.WithContext(ctx).Model(&PaymentOrder{}).Where("channel=? AND ((status='pending' AND deadline<=?) OR (status IN ? AND next_retry<=? AND attempts<8))", "sandbox", now, []string{"paid", "processing", "refunding"}, now).Order("next_retry,id").Limit(50).Pluck("id", &ids).Error; err != nil {
		return err
	}
	var failures error
	for _, id := range ids {
		var o PaymentOrder
		err := commerceTx(ctx, func(tx *gorm.DB, _ *CommerceConfig) error {
			if err := tx.First(&o, id).Error; err != nil {
				return err
			}
			if o.NextRetry > now || o.Attempts >= 8 {
				o = PaymentOrder{}
				return nil
			}
			o.UpdateBy = "worker"
			if o.Status == "pending" && o.Deadline <= now {
				return o.transition(tx, "closed", nil)
			}
			if o.Status == "processing" || o.Status == "refunding" {
				o.Attempts++
				o.NextRetry = now + 60
				o.Issue = "query pending"
				if o.Attempts >= 8 && o.Status == "processing" {
					return o.transition(tx, "review", nil)
				}
				return o.transition(tx, o.Status, nil)
			}
			return nil
		})
		if err == nil {
			switch o.Status {
			case "paid":
				_, err = fulfillOrder(ctx, id, false)
			case "processing", "refunding":
				_, err = contactChannel(ctx, o, "query")
			}
		}
		if err != nil {
			failures = errors.Join(failures, fmt.Errorf("order %d: %w", id, err))
		}
	}
	return failures
}
