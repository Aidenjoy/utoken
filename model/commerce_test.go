package model

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/internal/payment"
	"github.com/QuantumNous/new-api/internal/paytest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// commerceFixture 复用隔离运营库，对每个用例单独配置测试渠道、用户及商品。
func commerceFixture(t *testing.T, member bool) (*User, *User, Product, *paytest.Mock) {
	root, u, _ := activityFixture(t)
	require.NoError(t, InitCommerce())
	require.NoError(t, InitBilling())
	mock := paytest.New([]byte("payment-fixture-key"))
	Sandbox = mock
	t.Cleanup(func() { Sandbox = nil; billingReady.Store(false) })
	var c CommerceConfig
	require.NoError(t, DB.First(&c).Error)
	in := shopIntent(0)
	in.Revision = c.Revision
	in.Policy = ShopPolicy{Visible: true, Channel: true, Membership: true, Recharge: true, Timeout: 5, Categories: []string{"recharge", "member"}}
	_, err := SaveShop(t.Context(), root, "policy", in)
	require.NoError(t, err)
	in = shopIntent(0)
	in.Code = root.Username
	in.Rule = ProductRule{Name: "Package", Price: 199, Points: 100, Bonus: 5, BonusDays: 1, Currency: "CNY", Kind: "recharge", Visible: true, Scope: "image", Users: []int{u.Id}}
	if member {
		in.Rule = memberFixtureOrder(u.Id).Terms.Data
		in.Rule.Visible = true
	}
	p, err := SaveShop(t.Context(), root, "save", in)
	require.NoError(t, err)
	publish := shopIntent(p.ID)
	publish.Revision = p.Revision
	p, err = SaveShop(t.Context(), root, "on", publish)
	require.NoError(t, err)
	return root, u, p, mock
}

func shopIntent(id int64) ShopCommand {
	return ShopCommand{ID: id, Confirm: true, RequestID: fmt.Sprint("test", pointAudit("test").ID), Reason: "fixture"}
}

// testPurchase 创建并支付一个上架版本。
func testPurchase(t *testing.T, uid int, p Product) PaymentOrder {
	in := shopIntent(p.ID)
	in.Revision = p.Revision
	o, err := BuyProduct(t.Context(), uid, in)
	require.NoError(t, err)
	o, err = PayOrder(t.Context(), uid, shopIntent(o.ID))
	require.NoError(t, err)
	require.Equal(t, "done", o.Status)
	return o
}

// TestCommerceSnapshotsAndRefund 验证改价、他人越权、范围、回收、财务隔离及退款回调重复。
func TestCommerceSnapshotsAndRefund(t *testing.T) {
	root, u, p, m := commerceFixture(t, false)
	ctx := t.Context()
	in := shopIntent(p.ID)
	in.Revision = p.Revision
	_, err := BuyProduct(ctx, root.Id, in)
	require.ErrorIs(t, err, ErrShop)
	o, err := BuyProduct(ctx, u.Id, in)
	require.NoError(t, err)
	again, err := BuyProduct(ctx, u.Id, in)
	require.NoError(t, err)
	require.Equal(t, o.ID, again.ID)
	in.Rule = p.Rule.Data
	in.Rule.Price = 799
	in.Rule.Points = 1
	_, err = SaveShop(ctx, u, "save", in)
	require.Error(t, err)
	_, err = SaveShop(ctx, root, "save", in)
	require.NoError(t, err)
	_, err = BuyProduct(ctx, u.Id, shopIntent(p.ID))
	require.ErrorIs(t, err, ErrShop)
	_, err = PayOrder(ctx, root.Id, shopIntent(o.ID))
	require.Error(t, err)
	o, err = PayOrder(ctx, u.Id, shopIntent(o.ID))
	require.NoError(t, err)
	require.Equal(t, "done", o.Status)
	assert.Equal(t, int64(199), o.Amount)
	assert.Equal(t, int64(100), o.Terms.Data.Points)
	assert.True(t, o.First && o.FirstRecharge)
	signed := m.Result(o.PaymentRequest(), "paid")
	for _, change := range []func(*payment.Notice){
		func(n *payment.Notice) { n.Merchant = "untrusted" },
		func(n *payment.Notice) { n.Amount++ },
		func(n *payment.Notice) { n.Currency = "USD" },
		func(n *payment.Notice) { n.Trade = "other" },
		func(n *payment.Notice) { n.Status = "pending" },
		func(n *payment.Notice) { n.Event = "" },
	} {
		wrong := signed.Notice
		change(&wrong)
		_, err = ConfirmPayment(ctx, m.Sign(wrong))
		require.Error(t, err)
	}
	bad := signed
	bad.Signature = "invalid"
	_, err = ConfirmPayment(ctx, bad)
	require.ErrorIs(t, err, ErrShop)
	for _, n := range []payment.Signed{signed, m.Result(o.PaymentRequest(), "failed"), signed} {
		replay, err := ConfirmPayment(ctx, n)
		require.NoError(t, err)
		assert.Equal(t, "done", replay.Status)
	}
	wallet, err := UserWallet(ctx, u.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(105), wallet.Balance)
	_, err = ApplyPoints(ctx, u.Id, u.Id, PointCommand{Action: "freeze", Scope: "video", RequestKey: "wrong_scope", Amount: 1})
	require.ErrorIs(t, err, ErrPointBalance)
	_, err = ApplyRefund(ctx, root.Id, shopIntent(o.ID))
	require.Error(t, err)
	_, err = ApplyRefund(ctx, u.Id, shopIntent(o.ID))
	require.NoError(t, err)
	_, err = ApplyRefund(ctx, u.Id, shopIntent(o.ID))
	require.Error(t, err)
	_, err = ManageOrder(ctx, u, "approve", shopIntent(o.ID))
	require.Error(t, err)
	o, err = ManageOrder(ctx, root, "approve", shopIntent(o.ID))
	require.NoError(t, err)
	require.Equal(t, "refunded", o.Status)
	_, err = ManageOrder(ctx, root, "approve", shopIntent(o.ID))
	require.Error(t, err)
	_, err = ConfirmPayment(ctx, m.Result(o.PaymentRequest(), "refunded"))
	require.NoError(t, err)
	wallet, err = UserWallet(ctx, u.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(0), wallet.Balance)
	f, err := commerceFinance(DB)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, f.Refunded, int64(199))
	Sandbox = nil
	f, err = commerceFinance(DB)
	require.NoError(t, err)
	assert.Zero(t, f.Received)
	assert.Zero(t, f.Refunded)
	_, err = ConfirmPayment(ctx, signed)
	require.ErrorIs(t, err, ErrShop)
}

// TestCommerceRecover 赠分失败必须连同本金回滚，重建模块后从已付款订单恢复一次。
func TestCommerceRecover(t *testing.T) {
	_, u, p, _ := commerceFixture(t, false)
	ctx := t.Context()
	fail := true
	require.NoError(t, DB.Callback().Create().Before("gorm:create").Register("shop:fail", func(tx *gorm.DB) {
		if b, ok := tx.Statement.Dest.(*PointBatch); ok && b.Source == "bonus" && fail {
			tx.AddError(ErrDatabase)
		}
	}))
	in := shopIntent(p.ID)
	in.Revision = p.Revision
	o, err := BuyProduct(ctx, u.Id, in)
	require.NoError(t, err)
	o, err = PayOrder(ctx, u.Id, shopIntent(o.ID))
	require.NoError(t, err)
	require.Equal(t, "paid", o.Status)
	require.Positive(t, o.NextRetry)
	w, err := UserWallet(ctx, u.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(0), w.Balance)
	fail = false
	require.NoError(t, DB.Model(&o).Update("next_retry", 0).Error)
	require.NoError(t, InitCommerce())
	require.NoError(t, RunCommerce(ctx))
	require.NoError(t, RunCommerce(ctx))
	require.NoError(t, DB.First(&o, o.ID).Error)
	require.Equal(t, "done", o.Status)
	w, err = UserWallet(ctx, u.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(105), w.Balance)
	var count int64
	require.NoError(t, DB.Model(&ActivityEvent{}).Where("source='commerce' AND object=?", fmt.Sprint(o.ID)).Count(&count).Error)
	assert.Equal(t, int64(3), count)
}

// deferredChannel 模拟网络超时。渠道已经记账，业务侧只能通过查询或通知恢复。
type deferredChannel struct{ *paytest.Mock }

func (m deferredChannel) Pay(_ context.Context, r payment.Request) (payment.Signed, error) {
	return m.Result(r, "paid"), context.DeadlineExceeded
}
func (m deferredChannel) Refund(_ context.Context, r payment.Request) (payment.Signed, error) {
	return m.Result(r, "refunded"), context.DeadlineExceeded
}

// TestCommerceChannelRecovery 迟到成功、失败、主动查单、退款冻结以及关闭入口后的对账。
func TestCommerceChannelRecovery(t *testing.T) {
	root, u, p, m := commerceFixture(t, false)
	ctx := t.Context()
	Sandbox = deferredChannel{m}
	pending := func() PaymentOrder {
		in := shopIntent(p.ID)
		in.Revision = p.Revision
		o, err := BuyProduct(ctx, u.Id, in)
		require.NoError(t, err)
		return o
	}
	closed := pending()
	require.NoError(t, DB.Model(&closed).Update("deadline", time.Now().Unix()-1).Error)
	require.NoError(t, RunCommerce(ctx))
	require.NoError(t, DB.First(&closed, closed.ID).Error)
	require.Equal(t, "closed", closed.Status)
	late, err := ConfirmPayment(ctx, m.Result(closed.PaymentRequest(), "paid"))
	require.NoError(t, err)
	assert.Equal(t, "review", late.Status)
	failed := pending()
	_, err = PayOrder(ctx, u.Id, shopIntent(failed.ID))
	require.ErrorIs(t, err, ErrReview)
	failed, err = ConfirmPayment(ctx, m.Result(failed.PaymentRequest(), "failed"))
	require.NoError(t, err)
	assert.Equal(t, "failed", failed.Status)
	o := pending()
	_, err = PayOrder(ctx, u.Id, shopIntent(o.ID))
	require.ErrorIs(t, err, ErrReview)
	var c CommerceConfig
	require.NoError(t, DB.First(&c).Error)
	in := shopIntent(0)
	in.Revision = c.Revision
	_, err = SaveShop(ctx, root, "policy", in)
	require.NoError(t, err)
	o, err = QueryPayment(ctx, u.Id, shopIntent(o.ID))
	require.NoError(t, err)
	require.Equal(t, "done", o.Status)
	_, err = ApplyRefund(ctx, u.Id, shopIntent(o.ID))
	require.NoError(t, err)
	_, err = ManageOrder(ctx, root, "approve", shopIntent(o.ID))
	require.ErrorIs(t, err, ErrReview)
	w, err := UserWallet(ctx, u.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(0), w.Balance)
	assert.Equal(t, int64(105), w.Frozen)
	o, err = QueryPayment(ctx, u.Id, shopIntent(o.ID))
	require.NoError(t, err)
	assert.Equal(t, "refunded", o.Status)
	w, err = UserWallet(ctx, u.Id)
	require.NoError(t, err)
	assert.Zero(t, w.Frozen)
}

// TestCommerceMemberRefund 会员退款和后台授权撤销均回收原批次，不将人工授权计作支付。
func TestCommerceMemberRefund(t *testing.T) {
	root, u, p, _ := commerceFixture(t, true)
	ctx := t.Context()
	o := testPurchase(t, u.Id, p)
	_, err := ApplyRefund(ctx, u.Id, shopIntent(o.ID))
	require.NoError(t, err)
	o, err = ManageOrder(ctx, root, "approve", shopIntent(o.ID))
	require.NoError(t, err)
	assert.Equal(t, "refunded", o.Status)
	grant := shopIntent(p.ID)
	grant.UserID, grant.Revision = u.Id, p.Revision
	admin, err := ManageOrder(ctx, root, "grant", grant)
	require.NoError(t, err)
	assert.Zero(t, admin.Amount)
	_, err = ManageOrder(ctx, root, "grant", grant)
	require.Error(t, err)
	_, err = ManageOrder(ctx, root, "revoke", shopIntent(admin.ID))
	require.NoError(t, err)
	current, err := memberAt(DB, u.Id, time.Now().Unix())
	require.NoError(t, err)
	assert.Zero(t, current.ID)
	w, err := UserWallet(ctx, u.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(0), w.Balance)
}

// TestCommerceRace 验证回调只入账一次，以及同一批次不能同时用于支付退款和模型冻结。
// MySQL 分支用独立进程、连接池和雪花节点，SQLite 用独立 goroutine。
func TestCommerceRace(t *testing.T) {
	ctx := t.Context()
	compete := func(action string, uid, actor int, id int64) error {
		switch action {
		case "refund":
			_, err := ManageOrder(ctx, &User{Id: actor}, "approve", shopIntent(id))
			return err
		case "freeze":
			_, err := ApplyPoints(ctx, uid, uid, PointCommand{Action: "freeze", Scope: "image", RequestKey: "race", Amount: 12})
			if errors.Is(err, ErrPointBalance) {
				return nil
			}
			return err
		default:
			var o PaymentOrder
			if err := DB.First(&o, id).Error; err != nil {
				return err
			}
			n := Sandbox.(*paytest.Mock).Result(o.PaymentRequest(), "paid")
			_, err := ConfirmPayment(ctx, n)
			return err
		}
	}
	if os.Getenv("YH_CHILD") != "" {
		ledgerDB(t)
		Sandbox = paytest.New([]byte("payment-fixture-key"))
		uid, _ := strconv.Atoi(os.Getenv("YH_UID"))
		actor, _ := strconv.Atoi(os.Getenv("YH_ACTOR"))
		id, _ := strconv.ParseInt(os.Getenv("YH_ORDER"), 10, 64)
		require.NoError(t, compete(os.Getenv("YH_ACTION"), uid, actor, id))
		return
	}
	root, u, p, m := commerceFixture(t, false)
	in := shopIntent(p.ID)
	in.Revision = p.Revision
	o, err := BuyProduct(ctx, u.Id, in)
	require.NoError(t, err)
	Sandbox = deferredChannel{m}
	_, err = PayOrder(ctx, u.Id, shopIntent(o.ID))
	require.ErrorIs(t, err, ErrReview)
	Sandbox = m
	race := func(actions ...string) {
		var wg sync.WaitGroup
		errs := make([]error, len(actions))
		for i, a := range actions {
			wg.Go(func() {
				if os.Getenv("YH_TEST_MYSQL_PASSWORD") == "" {
					errs[i] = compete(a, u.Id, root.Id, o.ID)
					return
				}
				cmd := exec.Command(os.Args[0], "-test.run=^TestCommerceRace$")
				cmd.Env = append(os.Environ(), fmt.Sprint("YH_CHILD=", 151+i), fmt.Sprint("YH_UID=", u.Id), fmt.Sprint("YH_ACTOR=", root.Id), fmt.Sprint("YH_ORDER=", o.ID), "YH_ACTION="+a)
				if output, err := cmd.CombinedOutput(); err != nil {
					errs[i] = fmt.Errorf("%w: %s", err, output)
				}
			})
		}
		wg.Wait()
		for _, err := range errs {
			require.NoError(t, err)
		}
	}
	race("callback", "callback")
	w, err := UserWallet(ctx, u.Id)
	require.NoError(t, err)
	require.Equal(t, int64(105), w.Balance)
	_, err = ApplyRefund(ctx, u.Id, shopIntent(o.ID))
	require.NoError(t, err)
	race("freeze", "refund")
	var refund PaymentRefund
	require.NoError(t, DB.Where("payment_order_id=?", o.ID).First(&refund).Error)
	w, err = UserWallet(ctx, u.Id)
	require.NoError(t, err)
	if refund.Status == "review" {
		assert.Equal(t, int64(93), w.Balance)
	} else {
		assert.Equal(t, "refunded", refund.Status)
		assert.Equal(t, int64(0), w.Balance)
	}
}

// TestCommerceLimitsAndScopes 验证库存、有效期、赠分用途、过期和部分退款都在服务端处理。
func TestCommerceLimitsAndScopes(t *testing.T) {
	root, u, p, _ := commerceFixture(t, false)
	ctx := t.Context()
	edit := shopIntent(p.ID)
	edit.Revision, edit.Rule = p.Revision, p.Rule.Data
	edit.Rule.Stock = 1
	edit.Rule.BonusScope = "video"
	edit.Rule.PointDays = 10
	p, err := SaveShop(ctx, root, "save", edit)
	require.NoError(t, err)
	on := shopIntent(p.ID)
	on.Revision = p.Revision
	p, err = SaveShop(ctx, root, "on", on)
	require.NoError(t, err)
	o := testPurchase(t, u.Id, p)
	buy := shopIntent(p.ID)
	buy.Revision = p.Revision
	_, err = BuyProduct(ctx, u.Id, buy)
	require.ErrorIs(t, err, ErrShop)
	video, err := ApplyPoints(ctx, u.Id, u.Id, PointCommand{Action: "balance", Scope: "video"})
	require.NoError(t, err)
	assert.EqualValues(t, 5, video.Balance)
	image, err := ApplyPoints(ctx, u.Id, u.Id, PointCommand{Action: "balance", Scope: "image"})
	require.NoError(t, err)
	assert.EqualValues(t, 100, image.Balance)
	require.NoError(t, DB.Model(&PointBatch{}).Where("payment_order_id=? AND source='bonus'", o.ID).Update("expires_at", 1).Error)
	_, err = ApplyRefund(ctx, u.Id, shopIntent(o.ID))
	require.NoError(t, err)
	reviewed, err := ManageOrder(ctx, root, "approve", shopIntent(o.ID))
	require.NoError(t, err)
	assert.Equal(t, "refund review", reviewed.Issue)
	wallet, err := UserWallet(ctx, u.Id)
	require.NoError(t, err)
	assert.EqualValues(t, 100, wallet.Balance)
}

// TestCommercePartialRefund 部分金额不会被忽略成整单退款或改变原单价。
func TestCommercePartialRefund(t *testing.T) {
	root, u, p, _ := commerceFixture(t, false)
	ctx := t.Context()
	o := testPurchase(t, u.Id, p)
	req := shopIntent(o.ID)
	amount := o.Amount - 1
	req.Amount = &amount
	f, err := ApplyRefund(ctx, u.Id, req)
	require.NoError(t, err)
	assert.Equal(t, "review", f.Status)
	assert.True(t, f.Partial)
	_, err = ManageOrder(ctx, root, "approve", shopIntent(o.ID))
	require.ErrorIs(t, err, ErrReview)
	w, err := UserWallet(ctx, u.Id)
	require.NoError(t, err)
	assert.EqualValues(t, 105, w.Balance)
}
