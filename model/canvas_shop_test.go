package model

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// shopTestChannel 只存在于隔离测试，返回不可支付的测试串；不经过真实网关或用户接口。
type shopTestChannel struct {
	unavailable      bool
	merchant, method string
}

func (c shopTestChannel) Merchant() string {
	if c.merchant != "" {
		return c.merchant
	}
	return "test-merchant"
}
func (c shopTestChannel) Methods() []string {
	if c.method != "" {
		return []string{c.method}
	}
	return []string{"test_scan"}
}
func (shopTestChannel) QRCode(_ context.Context, o CanvasOrder) (string, error) {
	return "test-only:" + o.OrderID, nil
}
func (c shopTestChannel) CloseOrder(context.Context, string) error {
	if c.unavailable {
		return ErrCanvasPayment
	}
	return nil
}
func (c shopTestChannel) StopRenewal(context.Context, string) error {
	if c.unavailable {
		return ErrCanvasPayment
	}
	return nil
}

// canvasShopFixture 为购买、通知及账本使用同一个独立数据库。
func canvasShopFixture(t *testing.T) (CanvasStore, int, int) {
	t.Helper()
	ledgerDB(t)
	require.NoError(t, InitCanvasMembership())
	u := User{Username: "shop_user"}
	admin := User{Username: "shop_admin", Role: common.RoleAdminUser}
	require.NoError(t, u.Insert())
	require.NoError(t, admin.Insert())
	return CanvasStore{Channel: shopTestChannel{}}, u.Id, admin.Id
}

// TestCanvasShopCards 对照原始六张充值卡和十五张会员表，检查金额、权益、续价及派生值。
func TestCanvasShopCards(t *testing.T) {
	_, uid, _ := canvasShopFixture(t)
	catalog, err := (CanvasStore{}).ReadCanvasShopCatalog(t.Context(), uid)
	require.NoError(t, err)
	assert.Empty(t, catalog.Methods)
	require.Len(t, catalog.Items, 21)
	for i, want := range []struct {
		name                                       string
		paid, gift, total, price, original, saving int64
	}{
		{"轻量尝鲜", 7500, 3750, 11250, 499, 749, 250}, {"日常创作", 15000, 7500, 22500, 999, 1499, 500},
		{"项目启动", 30000, 15000, 45000, 1999, 2999, 1000}, {"高频创作", 45000, 22500, 67500, 2999, 4499, 1500},
		{"重度创作", 90000, 90000, 180000, 5999, 11999, 6000}, {"无忧创作", 225000, 225000, 450000, 14999, 29999, 15000},
	} {
		p := catalog.Items[i]
		assert.Equal(t, want.name, p.Name)
		assert.Equal(t, []int64{want.paid, want.gift, want.total, want.price * 100, want.original * 100, want.saving * 100}, []int64{p.PaidPoints, p.BonusPoints, p.TotalPoints, p.PriceCents, p.OriginalCents, p.SavingCents})
		assert.Equal(t, 2, p.ValidYears)
		assert.True(t, p.Purchasable)
	}
	for i, want := range []struct {
		price, original, saving, monthly, renew int64
		unit                                    string
	}{
		{569, 729, 160, 47, 599, "0.032"}, {1199, 2199, 1000, 100, 1799, "0.022"}, {3899, 7399, 3500, 325, 5099, "0.020"}, {6699, 14999, 8300, 558, 7399, "0.017"}, {16999, 40999, 24000, 1417, 0, "0.015"},
		{179, 189, 10, 60, 189, "0.04"}, {499, 559, 60, 166, 559, "0.036"}, {1599, 1899, 300, 533, 1899, "0.033"}, {2699, 3499, 800, 900, 3499, "0.027"}, {6699, 8999, 2300, 2233, 8999, "0.024"},
		{66, 66, 0, 66, 66, "0.044"}, {199, 199, 0, 199, 199, "0.043"}, {649, 669, 20, 649, 669, "0.04"}, {1199, 1299, 100, 1199, 1299, "0.037"}, {3099, 3569, 470, 3099, 3569, "0.034"},
	} {
		p := catalog.Items[6+i]
		assert.Equal(t, []string{"标准版", "进阶版", "高级版", "豪华版", "至尊版"}[i%5], p.Name)
		assert.Equal(t, []int64{1500, 4600, 16300, 32800, 92000}[i%5], p.PeriodPoints)
		assert.Equal(t, []int64{5, 8, 11, 20, 30}[i%5], p.Concurrency)
		assert.Equal(t, []int64{10, 20, 30, 50, 60}[i%5], p.StorageGB)
		assert.Equal(t, []string{"year", "quarter", "month"}[i/5], p.Cycle)
		assert.Equal(t, []int{372, 93, 31}[i/5], p.Days)
		assert.Equal(t, []int64{12, 3, 1}[i/5]*p.PeriodPoints, p.TotalPoints)
		assert.Equal(t, []int64{want.price * 100, want.original * 100, want.saving * 100, want.monthly * 100}, []int64{p.PriceCents, p.OriginalCents, p.SavingCents, p.MonthlyCents})
		assert.Equal(t, want.unit, p.UnitPrice)
		if want.renew == 0 {
			assert.Nil(t, p.RenewCents)
		} else {
			require.NotNil(t, p.RenewCents)
			assert.Equal(t, want.renew*100, *p.RenewCents)
		}
	}
}

// TestCanvasShopLegacyProducts 旧价目可逐周期读取，改名、恢复整档状态并重新发布后保留历史和逐卡审计。
func TestCanvasShopLegacyProducts(t *testing.T) {
	store, uid, admin := canvasShopFixture(t)
	store.Channel = &renewalTestChannel{}
	ctx := t.Context()
	legacy := defaultCanvasProducts()
	renew := int64(1699900)
	for i, item := range legacy {
		switch {
		case item.ID == "heavy":
			legacy[i].Name = "无忧创作"
		case item.ID == "standard" && item.Cycle == "month":
			legacy[i].OffSale = true
		case item.ID == "supreme" && item.Cycle == "year":
			legacy[i].RenewCents = &renew
		}
	}
	raw, err := common.Marshal(legacy)
	require.NoError(t, err)
	row := CanvasConfig{PointAudit: pointAudit("legacy"), Scope: "products", Revision: 1, Content: string(raw)}
	require.NoError(t, DB.Create(&row).Error)
	require.NoError(t, InitCanvasMembership())

	cfg, err := ReadCanvasProducts(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, 1, cfg.Revision)
	catalog, err := store.ReadCanvasShopCatalog(ctx, uid)
	require.NoError(t, err)
	require.Len(t, catalog.Items, 20)
	selection := CanvasSelection{ID: "standard", Kind: "plan", Cycle: "month", Revision: 1}
	_, err = store.QuoteCanvasPurchase(ctx, uid, selection)
	require.ErrorIs(t, err, ErrCanvasNotFound)
	selection.Cycle = "year"
	q, err := store.QuoteCanvasPurchase(ctx, uid, selection)
	require.NoError(t, err)
	assert.True(t, q.AutoRenew)
	selection.ID = "supreme"
	q, err = store.QuoteCanvasPurchase(ctx, uid, selection)
	require.NoError(t, err)
	assert.Nil(t, q.Offer.RenewCents)
	assert.False(t, q.AutoRenew)

	_, err = SaveCanvasProducts(ctx, admin, cfg)
	require.ErrorIs(t, err, ErrPointInput)
	for i, p := range cfg.Items {
		if p.ID == "heavy" {
			cfg.Items[i].Name = "重度创作"
		}
	}
	_, err = SaveCanvasProducts(ctx, admin, cfg)
	require.ErrorIs(t, err, ErrPointInput)
	for i, p := range cfg.Items {
		if p.ID == "standard" {
			cfg.Items[i].OffSale = true
		}
	}
	saved, err := SaveCanvasProducts(ctx, admin, cfg)
	require.NoError(t, err)
	assert.EqualValues(t, 2, saved.Revision)
	var old CanvasConfig
	require.NoError(t, DB.First(&old, row.ID).Error)
	assert.Equal(t, string(raw), old.Content)
	var removal OperationAudit
	require.NoError(t, DB.Where("action=? AND object=?", "canvas.products.remove", "canvas/pack/heavy").First(&removal).Error)
	assert.Contains(t, removal.Previous, "无忧创作")
	for i, p := range saved.Items {
		if p.ID == "supreme" && p.Cycle == "year" {
			saved.Items[i].RenewCents = &renew
		}
	}
	_, err = SaveCanvasProducts(ctx, admin, saved)
	require.ErrorIs(t, err, ErrPointInput)
}

// TestCanvasShopConfig 检查增编权限、版本、整档下架、跨周期约束、溢出和普通支付资格。
func TestCanvasShopConfig(t *testing.T) {
	s, uid, admin := canvasShopFixture(t)
	ctx := t.Context()
	in, err := ReadCanvasProducts(ctx)
	require.NoError(t, err)
	_, err = SaveCanvasProducts(ctx, uid, in)
	require.ErrorIs(t, err, ErrCanvasForbidden)
	_, err = SaveCanvasProducts(ctx, admin, CanvasProducts{})
	require.ErrorIs(t, err, ErrPointInput)
	_, err = SaveCanvasProducts(ctx, admin, CanvasProducts{Items: in.Items[:20]})
	require.ErrorIs(t, err, ErrPointInput)
	in.Items[0].PaidPoints = math.MaxInt64
	_, err = SaveCanvasProducts(ctx, admin, in)
	require.ErrorIs(t, err, ErrPointInput)
	in.Items[0].PaidPoints = 1<<53 - 1
	_, err = SaveCanvasProducts(ctx, admin, in)
	require.ErrorIs(t, err, ErrPointInput)
	in.Items[0].PaidPoints = 90000
	in.Items[6].PeriodPoints = (1<<53-1)/12 + 1
	_, err = SaveCanvasProducts(ctx, admin, in)
	require.ErrorIs(t, err, ErrPointInput)
	in.Items[6].PeriodPoints = 1500
	card := in.Items[2]
	card.ID, card.Name = "additional", "自定义卡"
	in.Items = append(in.Items, card)
	for _, i := range []int{6, 11, 16} {
		p := in.Items[i]
		p.ID, p.Name, p.Rank = "new_plan", "自定义会员", 6
		p.Models = []string{"wan3.0-video"}
		in.Items = append(in.Items, p)
	}
	_, err = SaveCanvasProducts(ctx, admin, CanvasProducts{Items: in.Items[:24]})
	require.ErrorIs(t, err, ErrPointInput)
	saved, err := SaveCanvasProducts(ctx, admin, in)
	require.NoError(t, err)
	assert.EqualValues(t, 1, saved.Revision)
	_, err = SaveCanvasProducts(ctx, admin, in)
	require.ErrorIs(t, err, ErrPointConflict)
	for _, i := range []int{6, 10, 11, 15, 20} {
		p := in.Items[i]
		checkout := CanvasCheckout{CanvasSelection: CanvasSelection{ID: p.ID, Kind: p.Kind, Cycle: p.Cycle, Revision: 1}, Method: "test_scan", PayableCents: p.PriceCents}
		order, err := s.CreateOrder(ctx, uid, p.ID+"_"+p.Cycle, checkout)
		require.NoError(t, err)
		assert.False(t, order.Quote.AutoRenew)
		assert.Equal(t, p.PriceCents, order.Quote.PayableCents)
		_, err = s.CancelOrder(ctx, uid, order.OrderID)
		require.NoError(t, err)
	}
}

// TestCanvasShopPayment 覆盖并发建单、重放、改价快照、越权、错误金额与跨单冒用流水。
func TestCanvasShopPayment(t *testing.T) {
	s, uid, admin := canvasShopFixture(t)
	ctx := t.Context()
	in := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "light", Kind: "pack", Cycle: "once"}, Method: "test_scan", PayableCents: 49900}
	results := make(chan CanvasOrder, 2)
	errs := make(chan error, 2)
	for range 2 {
		go func() { o, err := s.CreateOrder(ctx, uid, "buy", in); results <- o; errs <- err }()
	}
	for range 2 {
		require.NoError(t, <-errs)
	}
	o := <-results
	assert.Equal(t, o.OrderID, (<-results).OrderID)
	require.NotNil(t, o.QRCode)
	assert.Equal(t, "pending", o.Status)
	stored, err := canvasOrderByID(DB, uid, o.OrderID)
	require.NoError(t, err)
	assert.EqualValues(t, 900, o.ExpiresAt-stored.CreateTime.Unix())
	pending, err := s.ReadCanvasOrder(ctx, uid, o.OrderID)
	require.NoError(t, err)
	assert.Equal(t, o.QRCode, pending.QRCode)
	for _, changed := range []CanvasStore{{}, {Channel: shopTestChannel{merchant: "changed"}}, {Channel: shopTestChannel{method: "other"}}} {
		hidden, err := changed.ReadCanvasOrder(ctx, uid, o.OrderID)
		require.NoError(t, err)
		assert.Equal(t, "pending", hidden.Status)
		assert.Nil(t, hidden.QRCode)
		_, err = changed.CreateOrder(ctx, uid, "buy", in)
		require.ErrorIs(t, err, ErrCanvasPayment)
	}
	_, err = s.ReadCanvasOrder(ctx, admin, o.OrderID)
	require.ErrorIs(t, err, ErrCanvasNotFound)
	_, err = s.CancelOrder(ctx, admin, o.OrderID)
	require.ErrorIs(t, err, ErrCanvasNotFound)
	second, err := s.CreateOrder(ctx, uid, "second", in)
	require.NoError(t, err)
	in.PayableCents++
	_, err = s.CreateOrder(ctx, uid, "buy", in)
	require.ErrorIs(t, err, ErrPointConflict)
	in.PayableCents--
	cfg, err := ReadCanvasProducts(ctx)
	require.NoError(t, err)
	cfg.Items[0].PriceCents, cfg.Items[0].BonusPoints, cfg.Items[0].ValidYears = 55000, 0, 1
	_, err = SaveCanvasProducts(ctx, admin, cfg)
	require.NoError(t, err)
	replay, err := s.CreateOrder(ctx, uid, "buy", in)
	require.NoError(t, err)
	assert.Equal(t, o.Quote, replay.Quote)
	updated := in.CanvasSelection
	updated.Revision = 1
	fresh, err := s.QuoteCanvasPurchase(ctx, uid, updated)
	require.NoError(t, err)
	assert.EqualValues(t, 55000, fresh.PayableCents)
	assert.EqualValues(t, 7500, fresh.Offer.TotalPoints)
	assert.Equal(t, 1, fresh.Offer.ValidYears)
	_, err = s.CreateOrder(ctx, uid, "stale", in)
	require.ErrorIs(t, err, ErrPointConflict)
	f := CanvasPaymentFact{OrderID: o.OrderID, Merchant: s.Channel.Merchant(), Method: in.Method, TradeNo: "trade_1", Currency: "CNY", Success: true, PaidCents: in.PayableCents, PaidAt: o.ServerTime}
	bad := f
	bad.PaidCents++
	require.ErrorIs(t, s.ConfirmPayment(ctx, bad), ErrPointConflict)
	bad = f
	bad.Currency = "USD"
	require.ErrorIs(t, s.ConfirmPayment(ctx, bad), ErrPointInput)
	bad = f
	bad.Merchant = "other"
	require.ErrorIs(t, s.ConfirmPayment(ctx, bad), ErrPointInput)
	bad = f
	bad.Method = "another_method"
	require.ErrorIs(t, s.ConfirmPayment(ctx, bad), ErrPointConflict)
	for range 2 {
		go func() { errs <- s.ConfirmPayment(ctx, f) }()
	}
	for range 2 {
		require.NoError(t, <-errs)
	}
	done, err := s.ReadCanvasOrder(ctx, uid, o.OrderID)
	require.NoError(t, err)
	assert.Equal(t, "fulfilled", done.Status)
	assert.Nil(t, done.QRCode)
	replayed, err := s.CreateOrder(ctx, uid, "buy", in)
	require.NoError(t, err)
	assert.Equal(t, done.OrderID, replayed.OrderID)
	assert.Equal(t, "fulfilled", replayed.Status)
	assert.Nil(t, replayed.QRCode)
	f.OrderID = second.OrderID
	require.ErrorIs(t, s.ConfirmPayment(ctx, f), ErrPointConflict)
	f.TradeNo, f.PaidAt = "trade_2", second.ServerTime
	require.NoError(t, s.ConfirmPayment(ctx, f))
	var batches []PointBatch
	require.NoError(t, DB.Where("user_id = ? AND source = ?", uid, "recharge").Find(&batches).Error)
	require.Len(t, batches, 2)
	for _, b := range batches {
		assert.EqualValues(t, 11250, b.Remaining)
		assert.EqualValues(t, 49900, b.PriceCents)
		assert.EqualValues(t, 11250, b.PricePoints)
		assert.GreaterOrEqual(t, b.ExpiresAt, time.Unix(o.ServerTime, 0).In(billingZone).AddDate(2, 0, 0).Unix())
	}
}

// TestCanvasShopRecovery 付款后故障不落半笔账，重启可履约一次，会员解约不丢失已购权益。
func TestCanvasShopRecovery(t *testing.T) {
	s, uid, admin := canvasShopFixture(t)
	s.Channel = &renewalTestChannel{facts: make(map[string]CanvasPaymentFact)}
	ctx := t.Context()
	in := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "advanced", Kind: "plan", Cycle: "month"}, Method: "test_scan", PayableCents: 19900}
	// 待支付的充值卡不能占用会员名额，反向也不互相阻塞。
	pack := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "light", Kind: "pack", Cycle: "once"}, Method: "test_scan", PayableCents: 49900}
	_, err := s.CreateOrder(ctx, uid, "first_pack", pack)
	require.NoError(t, err)
	o, err := s.CreateOrder(ctx, uid, "plan", in)
	require.NoError(t, err)
	_, err = s.CreateOrder(ctx, uid, "another_pack", pack)
	require.NoError(t, err)
	_, err = s.CreateOrder(ctx, uid, "parallel", in)
	require.ErrorIs(t, err, ErrPointConflict)
	f := CanvasPaymentFact{OrderID: o.OrderID, Merchant: s.Channel.Merchant(), Method: in.Method, TradeNo: "plan_trade", Currency: "CNY", Success: true, RenewalSigned: true, PaidCents: in.PayableCents, PaidAt: o.ServerTime}
	failure := errors.New("interrupted ledger")
	require.NoError(t, DB.Callback().Create().Before("gorm:create").Register("shop:test", func(tx *gorm.DB) {
		if tx.Statement.Table == "point_flow" {
			tx.AddError(failure)
		}
	}))
	require.ErrorIs(t, s.ConfirmPayment(ctx, f), failure)
	require.NoError(t, DB.Callback().Create().Remove("shop:test"))
	m, err := ReadCanvasMembership(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, "none", m.Status)
	cfg, err := ReadCanvasProducts(ctx)
	require.NoError(t, err)
	cfg.Items[17].PeriodPoints, cfg.Items[17].StorageGB = 9000, 100
	_, err = SaveCanvasProducts(ctx, admin, cfg)
	require.NoError(t, err)
	// 断开本地文件库后重建数据库连接，避免内存状态掩盖补偿缺陷。
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		conn, err := DB.DB()
		require.NoError(t, err)
		require.NoError(t, conn.Close())
		reopened, err := gorm.Open(DB.Dialector, &gorm.Config{})
		require.NoError(t, err)
		DB = reopened
		conn, err = reopened.DB()
		require.NoError(t, err)
		t.Cleanup(func() { conn.Close() })
		require.NoError(t, InitPoints())
	}
	require.NoError(t, InitCanvasMembership())
	require.NoError(t, RecoverCanvasPayments(ctx))
	require.NoError(t, s.ConfirmPayment(ctx, f))
	m, err = ReadCanvasMembership(ctx, uid)
	require.NoError(t, err)
	assert.True(t, m.AutoRenew)
	assert.EqualValues(t, 20, m.StorageGB)
	assert.EqualValues(t, 8, m.Concurrency)
	balance, _, err := CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.EqualValues(t, 4600, balance.Member)
	for _, id := range []string{"standard", "advanced", "pro"} {
		selection := CanvasSelection{ID: id, Kind: "plan", Cycle: "month", Revision: 1}
		q, err := s.QuoteCanvasPurchase(ctx, uid, selection)
		if id == "pro" {
			require.NoError(t, err)
			assert.Equal(t, []string{"test_scan"}, q.Methods)
			require.NotNil(t, q.UpgradeDetail)
			assert.Equal(t, "advanced", q.UpgradeDetail.FromPlanID)
			assert.Equal(t, m.ExpiresAt, q.UpgradeDetail.PeriodEnd)
			_, err = s.CreateOrder(ctx, uid, "upgrade", CanvasCheckout{CanvasSelection: selection, Method: in.Method, PayableCents: q.PayableCents})
			require.NoError(t, err)
		} else {
			require.ErrorIs(t, err, ErrCanvasPurchase)
		}
	}
	cancel := CanvasCancelRenewal{PlanID: m.PlanID, ExpiresAt: m.ExpiresAt}
	_, err = (CanvasStore{}).CancelRenewal(ctx, uid, cancel)
	require.ErrorIs(t, err, ErrCanvasPayment)
	for range 2 {
		after, err := s.CancelRenewal(ctx, uid, cancel)
		require.NoError(t, err)
		assert.False(t, after.AutoRenew)
		assert.Equal(t, "active", after.Status)
		assert.Equal(t, m.ExpiresAt, after.ExpiresAt)
	}
	expired, _, err := canvasMembership(DB, uid, m.ExpiresAt)
	require.NoError(t, err)
	assert.Equal(t, "expired", expired.Status)
	assert.EqualValues(t, 3, expired.StorageGB)
}

// TestCanvasShopTerminal 验证失败、取消、到期与乱序收款不会触发到账。
func TestCanvasShopTerminal(t *testing.T) {
	s, uid, _ := canvasShopFixture(t)
	ctx := t.Context()
	for _, status := range []string{"failed", "expired", "cancelled"} {
		in := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "light", Kind: "pack", Cycle: "once"}, Method: "test_scan", PayableCents: 49900}
		o, err := s.CreateOrder(ctx, uid, status, in)
		require.NoError(t, err)
		f := CanvasPaymentFact{OrderID: o.OrderID, Merchant: s.Channel.Merchant(), Method: in.Method, TradeNo: status, Currency: "CNY"}
		switch status {
		case "expired":
			require.NoError(t, DB.Model(&canvasOrder{}).Where("id = ?", o.OrderID).Update("expires_at", o.ServerTime).Error)
		case "cancelled":
			_, err = (CanvasStore{Channel: shopTestChannel{unavailable: true}}).CancelOrder(ctx, uid, o.OrderID)
			require.ErrorIs(t, err, ErrCanvasPayment)
			for range 2 {
				_, err = s.CancelOrder(ctx, uid, o.OrderID)
				require.NoError(t, err)
			}
		case "failed":
			require.NoError(t, s.ConfirmPayment(ctx, f))
		}
		out, err := s.ReadCanvasOrder(ctx, uid, o.OrderID)
		require.NoError(t, err)
		assert.Equal(t, status, out.Status)
		f.Success, f.PaidCents, f.PaidAt = true, in.PayableCents, o.ServerTime
		require.NoError(t, s.ConfirmPayment(ctx, f))
		out, err = s.ReadCanvasOrder(ctx, uid, o.OrderID)
		require.NoError(t, err)
		assert.Equal(t, "review", out.Status)
	}
	balance, _, err := CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Zero(t, balance.Total)
}

// TestCanvasShopCapacity 密钥缺失或冻结退回后将溢出时拒绝收款，边界相等时仍允许购买。
func TestCanvasShopCapacity(t *testing.T) {
	s, uid, _ := canvasShopFixture(t)
	ctx := t.Context()
	in := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "light", Kind: "pack", Cycle: "once"}, Method: "test_scan", PayableCents: 49900}
	secret := common.CryptoSecret
	t.Cleanup(func() { common.CryptoSecret = secret })
	common.CryptoSecret = ""
	quote, err := s.QuoteCanvasPurchase(ctx, uid, in.CanvasSelection)
	require.NoError(t, err)
	assert.Empty(t, quote.Methods)
	_, err = s.CreateOrder(ctx, uid, "missing_secret", in)
	require.ErrorIs(t, err, ErrCanvasPayment)
	common.CryptoSecret = secret
	// 先以原钱包占用空间，冻结后余额看似可容纳，但冻结部分也可能全部退回。
	_, err = ApplyPoints(ctx, uid, uid, PointCommand{Action: "grant", RequestKey: "near_limit", Amount: math.MaxInt64 - 11249})
	require.NoError(t, err)
	_, err = ApplyPoints(ctx, uid, uid, PointCommand{Action: "freeze", RequestKey: "hold", Amount: 100})
	require.NoError(t, err)
	_, err = s.CreateOrder(ctx, uid, "full", in)
	require.ErrorIs(t, err, ErrCanvasPurchase)
	var count int64
	require.NoError(t, DB.Model(&canvasOrder{}).Where("user_id = ?", uid).Count(&count).Error)
	assert.Zero(t, count)
	_, err = ApplyPoints(ctx, uid, uid, PointCommand{Action: "debit", RequestKey: "room", Amount: 1})
	require.NoError(t, err)
	o, err := s.CreateOrder(ctx, uid, "full", in)
	require.NoError(t, err)
	assert.NotNil(t, o.QRCode)
}
