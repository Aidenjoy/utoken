package model

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// canvasOrder 将一次确认的报价、商户和归属锁定。履约会员的有效期和续约状态随订单保存。
type canvasOrder struct {
	PointAudit
	UserID          int     `gorm:"not null;uniqueIndex:uk_canvas_order_record_user_id_request_key;index:idx_canvas_order_record_user_id_membership_end"`
	Kind            string  `gorm:"size:8;not null"`
	RequestKey      string  `gorm:"size:64;not null;uniqueIndex:uk_canvas_order_record_user_id_request_key"`
	Status          string  `gorm:"size:16;not null;index:idx_canvas_order_record_status"`
	Merchant        string  `gorm:"size:64;not null;uniqueIndex:uk_canvas_order_record_merchant_provider_trade_no"`
	ProviderTradeNo *string `gorm:"size:96;uniqueIndex:uk_canvas_order_record_merchant_provider_trade_no"`
	Method          string  `gorm:"size:32;not null"`
	PaymentProvider string  `gorm:"size:16"`
	PaymentCode     *string `gorm:"type:text"`
	QuoteSnapshot   string  `gorm:"type:text;not null"`
	ExpiresAt       int64   `gorm:"not null"`
	PaidAt          int64   `gorm:"not null"`
	MembershipEnd   int64   `gorm:"not null;index:idx_canvas_order_record_user_id_membership_end"`
	NextGrantAt     int64   `gorm:"index:idx_canvas_order_record_next_grant_at"`
	IsAutoRenew     uint8   `gorm:"not null"`
	// 历史订单持有同周期价目，新订单仅保留成交档快照。
	ProductName       string `gorm:"size:128"`
	Cycle             string `gorm:"size:16"`
	ActorName         string `gorm:"size:64"`
	ContractOrderID   int64
	RenewalFromID     int64
	IsEnded           uint8                                   `gorm:"default:0"`
	LockedPrices      *ConfigJSON[map[string]canvasSalePrice] `gorm:"type:text"`
	UpgradeFromID     int64
	ReplacedByID      int64
	UpgradeSettlement *ConfigJSON[canvasUpgradeSettlement] `gorm:"type:text"`
}

// TableName 将画布购买与历史桌面充值、模型扣费订单隔离。
func (canvasOrder) TableName() string { return "canvas_order_record" }

// canvasOrderFlow 在订单事务中追加每次状态变化，保留重复通知和恢复时的唯一履约事实。
type canvasOrderFlow struct {
	PointAudit
	CanvasOrderID int64  `gorm:"not null;index:idx_canvas_order_flow_canvas_order_id"`
	Status        string `gorm:"size:16;not null"`
	IsAutoRenew   uint8  `gorm:"not null"`
	PointRecordID *int64 `gorm:"uniqueIndex:uk_canvas_order_flow_point_record_id"`
}

// TableName 返回画布收款和权益流转记录表。
func (canvasOrderFlow) TableName() string { return "canvas_order_flow" }

// initCanvasShop 只补表和安全缺列，不迁移旧充值或创建收款配置。
func initCanvasShop() error {
	if err := prepareTables(&canvasOrder{}, &canvasOrderFlow{}, &epayTradeRecord{}, &canvasMemberChangeLog{}, &canvasStorageRecord{}); err != nil {
		return err
	}
	// prepareTables 为已有表补列时不会同步建索引。
	m := DB.Migrator()
	const index = "idx_canvas_order_record_next_grant_at"
	if !m.HasIndex(&canvasOrder{}, index) {
		if err := m.CreateIndex(&canvasOrder{}, index); err != nil && !m.HasIndex(&canvasOrder{}, index) {
			return err
		}
	}
	return backfillCanvasShopNames()
}

// CanvasOrder 只向本人展示订单。托管表单按渠道要求包含商户号，不返回密钥、收款流水或内部发放指令。
type CanvasOrder struct {
	CanCancel        bool                 `json:"can_cancel"`
	OrderID          string               `json:"order_id"`
	Status           string               `json:"status"`
	Quote            CanvasPurchaseQuote  `json:"quote"`
	Method           string               `json:"method"`
	QRCode           *string              `json:"qr_code"`
	PaymentForm      *CanvasPaymentForm   `json:"payment_form,omitempty"`
	UpgradeUnitRatio string               `json:"upgrade_unit_ratio,omitempty"`
	UpgradeResult    *CanvasUpgradeDetail `json:"upgrade_result,omitempty"`
	ExpiresAt        int64                `json:"expires_at"`
	ServerTime       int64                `json:"server_time"`
}

// CanvasPaymentForm 沿用桌面易支付 POST 表单。签名仅随本人有效下单请求返回，不持久化。
type CanvasPaymentForm struct {
	Message string            `json:"message"`
	URL     string            `json:"url"`
	Data    map[string]string `json:"data"`
}

// CanvasCheckout 携带原报价和支付方式，实付金额始终重新核对。
type CanvasCheckout struct {
	CanvasSelection
	Method       string `json:"method"`
	PayableCents int64  `json:"payable_cents"`
}

// CanvasCancelRenewal 只作用于用户确认的当期会员，防止重试时误取消新方案。
type CanvasCancelRenewal struct {
	PlanID    string `json:"plan_id"`
	ExpiresAt int64  `json:"expires_at"`
}

// CanvasPaymentChannel 将支付材料与关闭、解约分开。关单、解约必须等渠道确认。
type CanvasPaymentChannel interface {
	Merchant() string
	Methods() []string
	CloseOrder(ctx context.Context, orderID string) error
	StopRenewal(ctx context.Context, orderID string) error
}

// canvasEpayChannel 仅为易支付托管收银台生成表单，和原生付款码互斥。
type canvasEpayChannel interface {
	PaymentForm(order CanvasOrder) CanvasPaymentForm
}

// canvasQRChannel 只接收原生扫码材料，不将托管地址转换成二维码。
type canvasQRChannel interface {
	QRCode(ctx context.Context, order CanvasOrder) (string, error)
}

// CanvasStore 仅管理端路由设置 Admin，测试额度仍须在账户锁内核验操作权限。
type CanvasStore struct {
	Channel CanvasPaymentChannel
	Admin   bool
}

// canvasTestMethod 仅用于管理端免付订单，批次仍按原商品单价折算消费积分。
const canvasTestMethod = "test"

// methods 只允许具备一种明确支付方式的适配器建单，缺少密钥时不展示可用渠道。
func (s CanvasStore) methods() []string {
	_, hosted := s.Channel.(canvasEpayChannel)
	_, scan := s.Channel.(canvasQRChannel)
	if common.CryptoSecret != "" && hosted != scan && s.Channel.Merchant() != "" && len(s.Channel.Merchant()) <= 64 && len(s.Channel.Methods()) > 0 {
		return s.Channel.Methods()
	}
	return []string{}
}

// canDisplayCode 仅允许当前仍启用的原商户、原支付方式展示付款码。关单和履约不依赖该开关。
func (s CanvasStore) canDisplayCode(o canvasOrder) bool {
	_, hosted := s.Channel.(canvasEpayChannel)
	return s.Channel != nil && hosted == (o.PaymentProvider == "epay") && s.Channel.Merchant() == o.Merchant && slices.Contains(s.methods(), o.Method)
}

// transition 在持锁事务中写入订单和流程。测试订单无渠道收款可复核，履约冲突直接回滚。
func (o *canvasOrder) transition(tx *gorm.DB, status, actor string, recordID *int64) error {
	if status == "review" && o.PaymentProvider == canvasTestMethod {
		return ErrPointConflict
	}
	previous := o.Status
	o.Status, o.UpdateBy = status, actor
	if previous == "" {
		if err := tx.Create(o).Error; err != nil {
			return err
		}
	} else {
		// 只在待支付期间保留短期扫码材料。
		o.PaymentCode = nil
		res := tx.Model(o).Where("status = ? AND deleted = 0", previous).
			Select("Status", "UpdateBy", "ProviderTradeNo", "PaidAt", "MembershipEnd", "NextGrantAt", "IsAutoRenew", "PaymentCode", "LockedPrices", "ReplacedByID", "UpgradeSettlement", "ContractOrderID", "IsEnded").Updates(o)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrPointConflict
		}
	}
	return tx.Create(&canvasOrderFlow{PointAudit: pointAudit(actor), CanvasOrderID: o.ID, Status: status, IsAutoRenew: o.IsAutoRenew, PointRecordID: recordID}).Error
}

// view 以创建时的报价生成只读视图，历史订单不读取当前配置。
func (o canvasOrder) view() (CanvasOrder, error) {
	out := CanvasOrder{OrderID: strconv.FormatInt(o.ID, 10), Status: o.Status, Method: o.Method, ExpiresAt: o.ExpiresAt, ServerTime: DB.NowFunc().Unix()}
	if o.UpgradeSettlement != nil {
		out.UpgradeResult = &o.UpgradeSettlement.Data.Detail
		out.UpgradeUnitRatio = o.UpgradeSettlement.Data.CurrentUnitPrice
	}
	if err := common.UnmarshalJsonStr(o.QuoteSnapshot, &out.Quote); err != nil {
		return CanvasOrder{}, err
	}
	return out, nil
}

// membershipSnapshot 保留成交价和签约信息。订阅到期后并发和存储即时回到非会员配置。
func (order canvasOrder) membershipSnapshot(tx *gorm.DB, now int64) (CanvasMembership, error) {
	out := CanvasMembership{Status: "none", Cycle: "none", Models: []string{}}
	if order.ID == 0 || now >= order.MembershipEnd {
		cfg, err := ReadCanvasBenefits(tx.Session(&gorm.Session{NewDB: true}))
		if err != nil {
			return out, err
		}
		out.Concurrency, out.StorageGB = cfg.NonMemberConcurrency, cfg.NonMemberStorageGB
		if order.ID == 0 {
			return out, nil
		}
	}
	p, start, err := order.membershipTerm()
	if err != nil {
		return out, err
	}
	out.PlanID, out.Name, out.Cycle, out.ExpiresAt = p.ID, p.Name, p.Cycle, order.MembershipEnd
	out.TestQuota = order.PaymentProvider == canvasTestMethod
	out.Periods, out.PeriodPoints = p.Periods, p.PeriodPoints
	out.Period = min(p.Periods, 1+max(int64(0), now-start)/canvasPeriodSeconds)
	out.PeriodEnd = start + out.Period*canvasPeriodSeconds
	out.PriceCents, out.PriceYuan, out.OriginalCents, out.RenewCents = p.PriceCents, p.PriceYuan, p.OriginalCents, p.RenewCents
	out.OriginalYuan, out.RenewYuan = p.OriginalYuan, p.RenewYuan
	if now >= order.MembershipEnd {
		out.Status = "expired"
		return out, nil
	}
	out.Status, out.Rank, out.AutoRenew = "active", p.Rank, order.IsAutoRenew == 1
	out.Concurrency, out.StorageGB, out.Models = p.Concurrency, p.StorageGB, p.Models
	return out, nil
}

// canvasMembership 读取最后一次成功开通、续费或升级的订单，不查询后来修改的价目。
func canvasMembership(tx *gorm.DB, uid int, now int64) (CanvasMembership, canvasOrder, error) {
	var order canvasOrder
	err := tx.Where("user_id=? AND status=? AND deleted=0 AND membership_end>0 AND COALESCE(replaced_by_id,0)=0", uid, "fulfilled").Order("membership_end DESC,id DESC").Limit(1).Find(&order).Error
	if err != nil {
		return CanvasMembership{}, order, err
	}
	out, err := order.membershipSnapshot(tx, now)
	return out, order, err
}

// ReadCanvasMembership 按服务端当前秒获取会话用户的会员权益。
func ReadCanvasMembership(ctx context.Context, uid int) (CanvasMembership, error) {
	m, _, err := canvasMembership(DB.WithContext(ctx), uid, DB.NowFunc().Unix())
	return m, err
}

// canvasOrderByID 按主键和所属用户查单，未知单和越权均不透露订单状态。
func canvasOrderByID(tx *gorm.DB, uid int, id string) (canvasOrder, error) {
	var order canvasOrder
	n, err := strconv.ParseInt(id, 10, 64)
	if uid <= 0 || err != nil || n < 1 || strconv.FormatInt(n, 10) != id {
		return order, ErrCanvasNotFound
	}
	err = tx.Where("id = ? AND user_id = ? AND deleted = 0", n, uid).First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = ErrCanvasNotFound
	}
	return order, err
}

// ReadCanvasOrder 只在本地订单到期或需要补履约时写入。前端轮询不触发收款。
func (s CanvasStore) ReadCanvasOrder(ctx context.Context, uid int, id string) (CanvasOrder, error) {
	db := DB.WithContext(ctx)
	order, err := canvasOrderByID(db, uid, id)
	if err != nil {
		return CanvasOrder{}, err
	}
	// 主动查单只通过提供验签事实的原渠道。易支付只依赖验签回调。
	if query, ok := s.Channel.(CanvasTradeLookup); ok && order.Status == "pending" && order.Merchant == s.Channel.Merchant() {
		fact, e := query.LookupPayment(ctx, id)
		if e != nil {
			return CanvasOrder{}, ErrCanvasPayment
		}
		if fact != nil {
			if fact.OrderID != id {
				return CanvasOrder{}, ErrPointConflict
			}
			if e := s.ConfirmPayment(ctx, *fact); e != nil {
				return CanvasOrder{}, e
			}
			order, err = canvasOrderByID(db, uid, id)
			if err != nil {
				return CanvasOrder{}, err
			}
		}
	}
	if order.Status == "paid" {
		if err = fulfillCanvasOrder(db, order.ID); err != nil {
			common.SysError(fmt.Sprintf("canvas paid order waiting for recovery order=%d", order.ID))
			return order.view()
		}
		order, err = canvasOrderByID(db, uid, id)
	} else if order.Status == "pending" && DB.NowFunc().Unix() >= order.ExpiresAt {
		// 支持查单的原生渠道先确认未支付且已关闭。网络中断时保持待核实，防止关单前遗漏收款。
		if _, ok := s.Channel.(CanvasTradeLookup); ok && order.PaymentProvider != "epay" && s.Channel.Merchant() == order.Merchant {
			if err := s.Channel.CloseOrder(ctx, id); err != nil {
				return CanvasOrder{}, ErrCanvasPayment
			}
		}
		err = canvasOrderTx(db, func(tx *gorm.DB) error {
			var e error
			order, e = canvasOrderByID(lockForUpdate(tx), uid, id)
			if e != nil || order.Status != "pending" {
				return e
			}
			return order.transition(tx, "expired", "system", nil)
		})
	}
	if err != nil {
		return CanvasOrder{}, err
	}
	out, err := order.view()
	out.CanCancel = order.PaymentProvider != "epay" && out.Status == "pending" && s.canDisplayCode(order)
	if err == nil && out.Status == "pending" && out.ServerTime < out.ExpiresAt && order.PaymentCode != nil && s.canDisplayCode(order) {
		if raw, decodeErr := decryptModelKey(*order.PaymentCode); decodeErr == nil {
			out.QRCode = &raw
		}
	}
	return out, err
}

// CreateOrder 优先重放原单；新订单重新验价、验资格并先落库，渠道以同一商户单号幂等出码。
func (s CanvasStore) CreateOrder(ctx context.Context, uid int, key string, in CanvasCheckout) (CanvasOrder, error) {
	return s.CreateOrderFor(ctx, uid, uid, key, in)
}

// canvasPurchaseOperator 建单按账号编号顺序加锁。管理端给本人发放同样需要对应的实时写权限。
func (s CanvasStore) canvasPurchaseOperator(tx *gorm.DB, actorID, uid int, kind string, forOrder bool) (User, error) {
	if actorID <= 0 || uid <= 0 {
		return User{}, ErrPointInput
	}
	var users []User
	q := tx.Select("id", "status", "username", "role").Where("id IN ?", []int{uid, actorID}).Order("id")
	if forOrder {
		q = lockForUpdate(q)
	}
	if err := q.Find(&users).Error; err != nil {
		return User{}, err
	}
	var target, operator User
	for _, u := range users {
		if u.Id == uid {
			target = u
		}
		if u.Id == actorID {
			operator = u
		}
	}
	if target.Id == 0 {
		return User{}, ErrCanvasNotFound
	}
	if target.Status != common.UserStatusEnabled {
		return User{}, ErrCanvasPurchase
	}
	if !s.Admin && actorID == uid {
		return operator, nil
	}
	if operator.Status != common.UserStatusEnabled || operator.Role != common.RoleAdminUser && operator.Role != common.RoleRootUser {
		return User{}, ErrCanvasForbidden
	}
	perms, err := EffectiveCanvasPermissions(tx, actorID, operator.Role)
	if err != nil {
		return User{}, err
	}
	key := "members"
	if kind == "pack" {
		key = "shop"
	}
	if !slices.Contains(perms.Permissions, key) || !slices.Contains(perms.Permissions, key+".write") {
		return User{}, ErrCanvasForbidden
	}
	return operator, nil
}

// CreateOrderFor 同一用户按请求键幂等建单。管理端开通、充值由服务端限定免付，已创建的旧订单仍可重放。
func (s CanvasStore) CreateOrderFor(ctx context.Context, actorID, uid int, key string, in CanvasCheckout) (CanvasOrder, error) {
	var out CanvasOrder
	testQuota := in.Method == canvasTestMethod && in.PayableCents == 0
	if testQuota && !s.Admin {
		return out, ErrCanvasForbidden
	}
	if actorID <= 0 || uid < 1 || in.Revision < 0 || !pointKey.MatchString(key) || !ValidEpayMethod(in.Method) || in.PayableCents < 0 || (in.PayableCents == 0) != (in.Method == "free" || testQuota) {
		return out, ErrPointInput
	}
	db := DB.WithContext(ctx)
	var order canvasOrder
	err := canvasOrderTx(db, func(tx *gorm.DB) error {
		// 步骤1：同一用户下单串行化，已提交的同键请求不受后续改价影响。
		operator, err := s.canvasPurchaseOperator(tx, actorID, uid, in.Kind, true)
		if err != nil {
			return err
		}
		row := tx.Where("user_id = ? AND request_key = ? AND deleted = 0", uid, key).Limit(1).Find(&order)
		if row.Error != nil {
			return row.Error
		}
		if row.RowsAffected > 0 {
			return nil
		}
		// 步骤2：按当前订阅、期次及锁价重算，拒绝客户端旧金额。
		q, err := s.purchaseQuote(tx, actorID, uid, in.CanvasSelection)
		if err != nil {
			return err
		}
		if q.PayableCents != in.PayableCents {
			return ErrPointConflict
		}
		if !slices.Contains(q.Methods, in.Method) {
			return ErrCanvasPayment
		}
		if q.Offer.Kind == "plan" {
			var pending int64
			if err := tx.Model(&canvasOrder{}).Where("user_id = ? AND kind = ? AND deleted = 0 AND (status IN ? OR (status = ? AND expires_at > ?) OR (status=? AND is_auto_renew=1 AND membership_end<=? AND COALESCE(is_ended,0)=0 AND COALESCE(replaced_by_id,0)=0))", uid, "plan", []string{"paid", "renewing"}, "pending", DB.NowFunc().Unix(), "fulfilled", DB.NowFunc().Unix()).Count(&pending).Error; err != nil {
				return err
			}
			if pending > 0 {
				return ErrPointConflict
			}
		}
		// 步骤3：通过账本清算到期余额，给所有冻结分保留原批退回空间，不创建新的预留。
		account, err := ledgerOn(tx).Apply(uid, uid, PointCommand{Action: "balance"})
		if err != nil {
			return err
		}
		if account.Balance < 0 || account.Frozen < 0 || q.Offer.TotalPoints > math.MaxInt64-account.Balance-account.Frozen {
			return ErrCanvasPurchase
		}
		raw, err := common.Marshal(q)
		if err != nil {
			return err
		}
		if len(raw) > 65535 {
			return ErrPointInput
		}
		actor := strconv.Itoa(actorID)
		audit := pointAudit(actor)
		audit.CreateTime = tx.NowFunc().Truncate(time.Second)
		order = canvasOrder{
			PointAudit: audit, UserID: uid, Kind: q.Offer.Kind, RequestKey: key,
			Method: in.Method, ProductName: q.Offer.Name, Cycle: q.Offer.Cycle, ActorName: operator.Username, QuoteSnapshot: string(raw),
			ExpiresAt: audit.CreateTime.Add(15 * time.Minute).Unix(),
		}
		if q.UpgradeDetail != nil {
			order.UpgradeFromID = q.upgradeFromID
			order.ExpiresAt = min(order.ExpiresAt, q.UpgradeDetail.PeriodEnd, q.UpgradeDetail.ExpiresAt)
			if order.ExpiresAt <= audit.CreateTime.Unix() {
				return ErrPointConflict
			}
		}
		status := "pending"
		if q.PayableCents == 0 {
			// 仅服务端报价允许的 free 或 test 可免付，不生成或占用渠道流水。
			order.PaymentProvider, order.Merchant, order.PaidAt = in.Method, "internal", audit.CreateTime.Unix()
			status = "paid"
		} else {
			order.Merchant = s.Channel.Merchant()
			if _, hosted := s.Channel.(canvasEpayChannel); hosted {
				order.PaymentProvider = "epay"
			}
		}
		if err := order.transition(tx, status, actor, nil); err != nil {
			return err
		}
		if s.Admin || actorID != uid {
			if err := auditOperation(tx, &operator, "canvas.purchase", fmt.Sprint("user/", uid), "", fmt.Sprint("canvas:purchase:", order.ID), nil, q); err != nil {
				return err
			}
		}
		if testQuota {
			return fulfillCanvasOrder(tx, order.ID)
		}
		return nil
	})
	if err != nil && !isUniqueViolation(err) {
		return out, err
	}
	if err != nil {
		order = canvasOrder{}
		if e := db.Where("user_id = ? AND request_key = ? AND deleted = 0", uid, key).First(&order).Error; e != nil {
			return out, e
		}
	}
	// 步骤4：重放时核对整个意图，只有原渠道能为尚未支付的订单生成限时码。
	out, err = order.view()
	if err != nil {
		return CanvasOrder{}, err
	}
	p := out.Quote.Offer
	if order.CreateBy != strconv.Itoa(actorID) || in.ID != p.ID || in.Kind != p.Kind || in.Cycle != p.Cycle || in.Revision != out.Quote.Revision || in.Method != order.Method || in.PayableCents != out.Quote.PayableCents {
		return CanvasOrder{}, ErrPointConflict
	}
	if out.Status != "pending" || out.ServerTime >= out.ExpiresAt {
		return s.ReadCanvasOrder(ctx, uid, out.OrderID)
	}
	if !s.canDisplayCode(order) {
		return CanvasOrder{}, ErrCanvasPayment
	}
	if channel, hosted := s.Channel.(canvasEpayChannel); hosted {
		// 跳转表单按已提交快照现签。查询订单、过期或已收款订单均不附带签名。
		current, err := s.ReadCanvasOrder(ctx, uid, out.OrderID)
		if err != nil || current.Status != "pending" || current.ServerTime >= current.ExpiresAt {
			return current, err
		}
		form := channel.PaymentForm(current)
		current.PaymentForm = &form
		return current, nil
	}
	if order.PaymentCode == nil {
		var code string
		if out.Quote.AutoRenew {
			channel, ok := s.Channel.(CanvasRenewalChannel)
			if !ok {
				return CanvasOrder{}, ErrCanvasPayment
			}
			code, err = channel.SubscriptionCode(ctx, out)
		} else {
			code, err = s.Channel.(canvasQRChannel).QRCode(ctx, out)
		}
		if err != nil || code == "" {
			return CanvasOrder{}, ErrCanvasPayment
		}
		sealed, err := encryptModelKey(code)
		if err != nil || len(sealed) > 65535 {
			return CanvasOrder{}, ErrCanvasPayment
		}
		// 同键并发只保存第一份码，若已关单或已支付则不再写入。
		if err = db.Model(&canvasOrder{}).Where("id = ? AND status = ? AND payment_code IS NULL AND expires_at > ? AND deleted = 0", order.ID, "pending", DB.NowFunc().Unix()).UpdateColumn("payment_code", sealed).Error; err != nil {
			return CanvasOrder{}, err
		}
	}
	out, err = s.ReadCanvasOrder(ctx, uid, out.OrderID)
	if err == nil && out.Status == "pending" && out.QRCode == nil {
		return CanvasOrder{}, ErrCanvasPayment
	}
	return out, err
}

// CancelOrder 先请求渠道关单，确认未收款后再在本地落状态，支付和取消竞争时重新核对。
func (s CanvasStore) CancelOrder(ctx context.Context, uid int, id string) (CanvasOrder, error) {
	return s.CancelOrderFor(ctx, uid, uid, id)
}

// CancelOrderFor 管理员只能取消自己创建的代购单，并以本人身份留痕。
func (s CanvasStore) CancelOrderFor(ctx context.Context, actorID, uid int, id string) (CanvasOrder, error) {
	if actorID != uid {
		if _, e := CanvasOrderForActor(ctx, actorID, uid, id); e != nil {
			return CanvasOrder{}, e
		}
	}
	out, err := s.ReadCanvasOrder(ctx, uid, id)
	if err != nil || out.Status == "cancelled" || out.Status == "expired" {
		return out, err
	}
	if out.Status != "pending" {
		return CanvasOrder{}, ErrPointConflict
	}
	db := DB.WithContext(ctx)
	order, err := canvasOrderByID(db, uid, id)
	if err != nil {
		return CanvasOrder{}, err
	}
	if s.Channel == nil || s.Channel.Merchant() != order.Merchant || s.Channel.CloseOrder(ctx, id) != nil {
		return CanvasOrder{}, ErrCanvasPayment
	}
	err = canvasOrderTx(db, func(tx *gorm.DB) error {
		o, e := canvasOrderByID(lockForUpdate(tx), uid, id)
		if e != nil || o.Status == "cancelled" {
			return e
		}
		if o.Status != "pending" {
			return ErrPointConflict
		}
		if e = o.transition(tx, "cancelled", strconv.Itoa(actorID), nil); e != nil {
			return e
		}
		if actorID != uid {
			var actor User
			if e = tx.Select("id", "role", "username").First(&actor, actorID).Error; e != nil {
				return e
			}
			return auditOperation(tx, &actor, "canvas.purchase.cancel", "order/"+id, "", "canvas:cancel:"+id, "pending", "cancelled")
		}
		return nil
	})
	if err != nil {
		return CanvasOrder{}, err
	}
	return s.ReadCanvasOrder(ctx, uid, id)
}

// CancelRenewal 使用原单解约，重复请求不收回本期积分或权益，也不可误停下一份订阅。
func (s CanvasStore) CancelRenewal(ctx context.Context, uid int, in CanvasCancelRenewal) (CanvasMembership, error) {
	if in.ExpiresAt <= 0 || !pointKey.MatchString(in.PlanID) {
		return CanvasMembership{}, ErrPointInput
	}
	db := DB.WithContext(ctx)
	m, o, err := canvasMembership(db, uid, DB.NowFunc().Unix())
	if err != nil {
		return CanvasMembership{}, err
	}
	if m.Status != "active" || m.PlanID != in.PlanID || m.ExpiresAt != in.ExpiresAt {
		return CanvasMembership{}, ErrPointConflict
	}
	if !m.AutoRenew {
		return m, nil
	}
	// 用实际签约单解约，可能来自开通、升档或历史订单。
	contract, err := canvasOrderByID(db, uid, strconv.FormatInt(o.contractID(), 10))
	if err != nil {
		return CanvasMembership{}, err
	}
	if s.Channel == nil || s.Channel.Merchant() != contract.Merchant || s.Channel.StopRenewal(ctx, strconv.FormatInt(contract.ID, 10)) != nil {
		return CanvasMembership{}, ErrCanvasPayment
	}
	err = canvasOrderTx(db, func(tx *gorm.DB) error {
		_, order, e := canvasMembership(lockForUpdate(tx), uid, tx.NowFunc().Unix())
		if e != nil {
			return e
		}
		if order.MembershipEnd != in.ExpiresAt || order.Status != "fulfilled" || order.contractID() != contract.ID {
			return ErrPointConflict
		}
		if order.IsAutoRenew == 0 {
			return nil
		}
		now := tx.NowFunc().Unix()
		before, e := order.membershipSnapshot(tx, now)
		if e != nil {
			return e
		}
		if before.Status != "active" {
			return ErrPointConflict
		}
		order.IsAutoRenew = 0
		if e := order.transition(tx, "fulfilled", strconv.Itoa(uid), nil); e != nil {
			return e
		}
		return order.recordMembershipChange(tx, "cancel", before, now)
	})
	if err != nil {
		return CanvasMembership{}, err
	}
	return ReadCanvasMembership(ctx, uid)
}

// canvasOrderTx 在 SQLite 首句取得写锁，避免两个回调同时从读事务升级。其他数据库按订单加行锁。
func canvasOrderTx(db *gorm.DB, apply func(*gorm.DB) error) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
			// 雪花 ID 不会为 0，不修改订单内容。
			if err := tx.Model(&canvasOrder{}).Where("id = ?", 0).UpdateColumn("status", gorm.Expr("status")).Error; err != nil {
				return err
			}
		}
		return apply(tx)
	})
}
