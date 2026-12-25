package model

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// hostedTestChannel 仅表示托管渠道的本地测试能力，不生成可用的支付材料。
type hostedTestChannel struct{ CanvasPaymentChannel }

func (hostedTestChannel) PaymentForm(CanvasOrder) CanvasPaymentForm {
	return CanvasPaymentForm{Message: "success", URL: "https://test.example.invalid/submit.php"}
}

// TestCanvasShopEpayHistory 核验未部署画布时的旧收款，以及部署后拒绝历史流水的跨业务复用。
func TestCanvasShopEpayHistory(t *testing.T) {
	ledgerDB(t)
	ctx := t.Context()
	require.NoError(t, prepareTables(&CompatWalletOrder{}, &CompatWalletReceipt{}))
	user := User{Username: "epay_history"}
	require.NoError(t, user.Insert())
	old, err := CreateCompatWalletOrder(ctx, CompatWalletOrder{
		UserID: user.Id, RequestKey: "previous", TradeNo: "USRprevious", Merchant: "test-merchant", Method: "test_form", Amount: 50, MoneyFen: 49900,
	})
	require.NoError(t, err)
	require.NoError(t, CreditCompatWallet(ctx, old.TradeNo, old.Merchant, old.Method, "history_paid", old.MoneyFen))
	require.NoError(t, InitCanvasMembership())
	require.NoError(t, CreditCompatWallet(ctx, old.TradeNo, old.Merchant, old.Method, "history_paid", old.MoneyFen))
	s := CanvasStore{Channel: hostedTestChannel{shopTestChannel{method: old.Method}}}
	in := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "light", Kind: "pack", Cycle: "once"}, Method: old.Method, PayableCents: 49900}
	o, err := s.CreateOrder(ctx, user.Id, "buy", in)
	require.NoError(t, err)
	f := CanvasPaymentFact{OrderID: o.OrderID, Merchant: old.Merchant, Method: old.Method, TradeNo: "history_paid", Currency: "CNY", PaidCents: 49900, Success: true}
	require.ErrorIs(t, s.ConfirmPayment(ctx, f), ErrPointConflict)

	// 新流水已确认，模拟账本故障后只补履约，不凭空写入付款时间或第二笔充值。
	f.TradeNo = "buy_confirmed"
	failure := errors.New("ledger temporarily unavailable")
	require.NoError(t, DB.Callback().Create().Before("gorm:create").Register("epay:failure", func(tx *gorm.DB) {
		if tx.Statement.Table == "point_flow" {
			tx.AddError(failure)
		}
	}))
	require.ErrorIs(t, s.ConfirmPayment(ctx, f), failure)
	require.NoError(t, DB.Callback().Create().Remove("epay:failure"))
	stored, err := canvasOrderByID(DB, user.Id, o.OrderID)
	require.NoError(t, err)
	assert.Equal(t, "paid", stored.Status)
	assert.Zero(t, stored.PaidAt)
	var receipt canvasOrderFlow
	require.NoError(t, DB.Where("canvas_order_id=? AND status=?", stored.ID, "paid").First(&receipt).Error)
	previous := DB.NowFunc
	t.Cleanup(func() { DB.NowFunc = previous })
	DB.NowFunc = func() time.Time { return receipt.CreateTime.Add(24 * time.Hour) }
	before, _, err := CanvasBalanceFor(ctx, user.Id)
	require.NoError(t, err)
	assert.Zero(t, before.Total)
	require.NoError(t, InitCanvasMembership())
	require.NoError(t, RecoverCanvasPayments(ctx))
	require.NoError(t, s.ConfirmPayment(ctx, f))
	after, _, err := CanvasBalanceFor(ctx, user.Id)
	require.NoError(t, err)
	assert.EqualValues(t, 11250, after.Recharge)
	var pack PointBatch
	require.NoError(t, DB.Where("user_id=? AND source=?", user.Id, "recharge").First(&pack).Error)
	assert.Equal(t, receipt.CreateTime.In(billingZone).AddDate(0, 24, 0).Unix(), pack.ExpiresAt)
	overall, err := ApplyPoints(ctx, user.Id, user.Id, PointCommand{Action: "balance"})
	require.NoError(t, err)
	assert.EqualValues(t, 11300, overall.Balance)
}

// TestCanvasShopEpayLatePayment 已过本地时限后，缺少可信付款时间的通知进入复核；具备有效证据的渠道可以正常履约。
func TestCanvasShopEpayLatePayment(t *testing.T) {
	scan, uid, _ := canvasShopFixture(t)
	ctx := t.Context()
	require.NoError(t, prepareTables(&CompatWalletReceipt{}))
	hosted := CanvasStore{Channel: hostedTestChannel{shopTestChannel{method: "test_form"}}}
	now := time.Now().Truncate(time.Second)
	for _, test := range []struct {
		name   string
		store  CanvasStore
		paidAt int64
		want   string
	}{
		{"unknown", hosted, 0, "review"},
		{"in_time", scan, now.Unix() - 120, "fulfilled"},
		{"end_exclusive", scan, now.Unix() - 60, "review"},
	} {
		in := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "light", Kind: "pack", Cycle: "once"}, Method: test.store.Channel.Methods()[0], PayableCents: 49900}
		o, err := test.store.CreateOrder(ctx, uid, test.name, in)
		require.NoError(t, err)
		require.NoError(t, DB.Model(&canvasOrder{}).Where("id = ?", o.OrderID).
			UpdateColumns(map[string]any{"create_time": now.Add(-16 * time.Minute), "expires_at": now.Unix() - 60}).Error)
		out, err := test.store.ReadCanvasOrder(ctx, uid, o.OrderID)
		require.NoError(t, err)
		require.Equal(t, "expired", out.Status)
		f := CanvasPaymentFact{OrderID: o.OrderID, Merchant: test.store.Channel.Merchant(), Method: in.Method, TradeNo: test.name, Currency: "CNY", PaidCents: 49900, Success: true, PaidAt: test.paidAt}
		for range 2 {
			require.NoError(t, test.store.ConfirmPayment(ctx, f))
		}
		out, err = test.store.ReadCanvasOrder(ctx, uid, o.OrderID)
		require.NoError(t, err)
		assert.Equal(t, test.want, out.Status, test.name)
	}
	after, _, err := CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.EqualValues(t, 11250, after.Recharge)
}

// TestCanvasShopEpayConcurrentClaims 桌面充值和画布同时争用一笔付款，只有一个业务允许入账。
func TestCanvasShopEpayConcurrentClaims(t *testing.T) {
	_, uid, _ := canvasShopFixture(t)
	ctx := t.Context()
	require.NoError(t, prepareTables(&CompatWalletOrder{}, &CompatWalletReceipt{}))
	old, err := CreateCompatWalletOrder(ctx, CompatWalletOrder{
		UserID: uid, RequestKey: "desktop", TradeNo: "USRconcurrent", Merchant: "test-merchant", Method: "test_form", Amount: 50, MoneyFen: 49900,
	})
	require.NoError(t, err)
	s := CanvasStore{Channel: hostedTestChannel{shopTestChannel{method: old.Method}}}
	in := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "light", Kind: "pack", Cycle: "once"}, Method: old.Method, PayableCents: 49900}
	o, err := s.CreateOrder(ctx, uid, "buy", in)
	require.NoError(t, err)
	f := CanvasPaymentFact{OrderID: o.OrderID, Merchant: old.Merchant, Method: old.Method, TradeNo: "one_gateway_trade", Currency: "CNY", PaidCents: 49900, Success: true}
	canvas, desktop := make(chan error, 1), make(chan error, 1)
	go func() { canvas <- s.ConfirmPayment(ctx, f) }()
	go func() {
		desktop <- CreditCompatWallet(ctx, old.TradeNo, old.Merchant, old.Method, f.TradeNo, old.MoneyFen)
	}()
	canvasErr, desktopErr := <-canvas, <-desktop
	require.NotEqual(t, canvasErr == nil, desktopErr == nil, "canvas=%v desktop=%v", canvasErr, desktopErr)
	result, err := ApplyPoints(ctx, uid, uid, PointCommand{Action: "balance"})
	require.NoError(t, err)
	if canvasErr == nil {
		require.ErrorIs(t, CreditCompatWallet(ctx, old.TradeNo, old.Merchant, old.Method, f.TradeNo, old.MoneyFen), ErrPointConflict)
		assert.EqualValues(t, 11250, result.Balance)
	} else {
		require.ErrorIs(t, s.ConfirmPayment(ctx, f), ErrPointConflict)
		assert.EqualValues(t, 50, result.Balance)
	}
}
