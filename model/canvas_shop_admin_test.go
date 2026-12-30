package model

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// renewalTestChannel 只用于独立测试数据库。按商户单号去重，可模拟扣款后响应丢失与拒付。
type renewalTestChannel struct {
	shopTestChannel
	mu             sync.Mutex
	facts          map[string]CanvasPaymentFact
	declined, lost bool
	charges        int
	contract       string
}

// LookupPayment 返回测试渠道已确认的交易；空表示尚未发生。
func (c *renewalTestChannel) LookupPayment(_ context.Context, id string) (*CanvasPaymentFact, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f, ok := c.facts[id]
	if !ok {
		return nil, nil
	}
	return &f, nil
}

// SubscriptionCode 明确区分签约付款和普通扫码。
func (c *renewalTestChannel) SubscriptionCode(_ context.Context, v CanvasOrder) (string, error) {
	return "test-sign:" + v.OrderID, nil
}

// ChargeSubscription 同一商户单号仅生成一份结果，即使上次返回超时。
func (c *renewalTestChannel) ChargeSubscription(_ context.Context, contract string, v CanvasOrder) (CanvasPaymentFact, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if fact, ok := c.facts[v.OrderID]; ok {
		return fact, nil
	}
	c.charges++
	c.contract = contract
	f := CanvasPaymentFact{OrderID: v.OrderID, TradeNo: "renew-" + v.OrderID, Merchant: c.Merchant(), Method: v.Method, Currency: "CNY"}
	if !c.declined {
		f.Success = true
		f.PaidCents = v.Quote.PayableCents
		f.PaidAt = v.ServerTime
	}
	c.facts[v.OrderID] = f
	if c.lost {
		return CanvasPaymentFact{}, errors.New("模拟渠道超时")
	}
	return f, nil
}

// TestCanvasShopRenewal 在原订阅到期后按签约价续费，确认新权益来自扣款时已下架产品，网络重试不重复扣款。
func TestCanvasShopRenewal(t *testing.T) {
	for _, mode := range []string{"success", "declined", "lost", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			s, uid, admin := canvasShopFixture(t)
			ctx := t.Context()
			now := time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC)
			previous := DB.NowFunc
			t.Cleanup(func() { DB.NowFunc = previous })
			DB.NowFunc = func() time.Time { return now }
			channel := &renewalTestChannel{facts: make(map[string]CanvasPaymentFact), declined: mode == "declined", lost: mode == "lost"}
			s.Channel = channel
			lockedRenew := int64(21900)
			cfg, err := ReadCanvasProducts(ctx)
			require.NoError(t, err)
			for i, p := range cfg.Items {
				if p.ID == "advanced" && p.Cycle == "month" {
					cfg.Items[i].RenewCents = &lockedRenew
				}
			}
			cfg, err = SaveCanvasProducts(ctx, admin, cfg)
			require.NoError(t, err)
			purchase := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "advanced", Cycle: "month", Kind: "plan", Revision: cfg.Revision}, Method: "test_scan", PayableCents: 19900}
			order, err := s.CreateOrder(ctx, uid, "buy_member", purchase)
			require.NoError(t, err)
			require.NotNil(t, order.QRCode)
			assert.Equal(t, "test-sign:"+order.OrderID, *order.QRCode)
			channel.facts[order.OrderID] = CanvasPaymentFact{OrderID: order.OrderID, Merchant: channel.Merchant(), Method: purchase.Method, TradeNo: "signed", Currency: "CNY", Success: true, RenewalSigned: true, PaidCents: 19900, PaidAt: order.ServerTime}
			verified, err := s.ReadCanvasOrder(ctx, uid, order.OrderID)
			require.NoError(t, err)
			require.Equal(t, "fulfilled", verified.Status)
			old, err := ReadCanvasMembership(ctx, uid)
			require.NoError(t, err)
			require.True(t, old.AutoRenew)
			assert.Equal(t, &lockedRenew, old.RenewCents)
			nextRenew := int64(33000)
			for i := range cfg.Items {
				p := &cfg.Items[i]
				if p.ID == "advanced" {
					p.OffSale = true
					p.RenewCents = &nextRenew
					if p.Cycle == "month" {
						p.PriceCents, p.OriginalCents = 25800, 39800
					}
					p.PeriodPoints, p.StorageGB, p.Concurrency, p.Models = 9000, 56, 13, []string{"wan3.0-video"}
				}
			}
			_, err = SaveCanvasProducts(ctx, admin, cfg)
			require.NoError(t, err)
			if mode == "cancel" {
				now = now.Add(time.Hour)
				for range 2 {
					m, err := s.CancelRenewal(ctx, uid, CanvasCancelRenewal{PlanID: old.PlanID, ExpiresAt: old.ExpiresAt})
					require.NoError(t, err)
					assert.False(t, m.AutoRenew)
					assert.Equal(t, old.StorageGB, m.StorageGB)
				}
			}
			now = time.Unix(old.ExpiresAt, 0).UTC()
			require.NoError(t, RecoverCanvasMemberships(ctx))
			if mode == "lost" {
				require.Error(t, s.RecoverSubscriptions(ctx))
				require.NoError(t, InitCanvasMembership())
			}
			errs := make(chan error, 2)
			for range 2 {
				go func() { errs <- s.RecoverSubscriptions(ctx) }()
			}
			for range 2 {
				require.NoError(t, <-errs)
			}
			m, err := ReadCanvasMembership(ctx, uid)
			require.NoError(t, err)
			history, err := CanvasMemberChanges(ctx, uid, CanvasShopFilter{})
			require.NoError(t, err)
			require.GreaterOrEqual(t, len(history.Items), 2)
			balance, _, err := CanvasBalanceFor(ctx, uid)
			require.NoError(t, err)
			if mode == "declined" || mode == "cancel" {
				assert.Equal(t, "expired", m.Status)
				assert.False(t, m.AutoRenew)
				assert.EqualValues(t, 3, m.StorageGB)
				assert.EqualValues(t, 0, balance.Member)
				assert.Equal(t, "expire", history.Items[0].Type)
				assert.Equal(t, "system", history.Items[0].Actor)
				assert.Equal(t, m, history.Items[0].After)
				assert.Nil(t, history.Items[0].PaidCents)
				if mode == "cancel" {
					require.Len(t, history.Items, 3)
					assert.Equal(t, 0, channel.charges)
					cancel := history.Items[1]
					assert.Equal(t, "cancel", cancel.Type)
					assert.Equal(t, "shop_user", cancel.Actor)
					assert.Equal(t, old, cancel.Before)
					old.AutoRenew = false
					assert.Equal(t, old, cancel.After)
					assert.Nil(t, cancel.PaidCents)
				} else {
					require.Len(t, history.Items, 2)
					assert.Equal(t, 1, channel.charges)
				}
				assert.Equal(t, old, history.Items[0].Before)
				return
			}
			assert.Equal(t, 1, channel.charges)
			assert.Equal(t, order.OrderID, channel.contract)
			assert.True(t, m.AutoRenew)
			assert.Equal(t, "active", m.Status)
			assert.Equal(t, lockedRenew, m.PriceCents)
			assert.EqualValues(t, 39800, m.OriginalCents)
			assert.EqualValues(t, 1, m.Period)
			assert.Equal(t, old.ExpiresAt+canvasPeriodSeconds, m.PeriodEnd)
			assert.Equal(t, &nextRenew, m.RenewCents)
			assert.Equal(t, old.ExpiresAt+canvasPeriodSeconds, m.ExpiresAt)
			assert.EqualValues(t, 9000, balance.Member)
			assert.EqualValues(t, 56, m.StorageGB)
			assert.EqualValues(t, 13, m.Concurrency)
			assert.Equal(t, []string{"wan3.0-video"}, m.Models)
			assert.EqualValues(t, 2, history.Total)
			assert.Equal(t, "renew", history.Items[0].Type)
			assert.Equal(t, "shop_user", history.Items[0].Actor)
			assert.Equal(t, &lockedRenew, history.Items[0].PaidCents)
			assert.Equal(t, old, history.Items[0].Before)
			assert.Equal(t, m, history.Items[0].After)
			var batches []PointBatch
			require.NoError(t, DB.Where("user_id=? AND source=?", uid, "member").Order("expires_at").Find(&batches).Error)
			require.Len(t, batches, 2)
			assert.Equal(t, "expired", batches[0].Status)
			assert.Zero(t, batches[0].Remaining)
			assert.Equal(t, "available", batches[1].Status)
			assert.Equal(t, "0.02433333", batches[1].UnitPrice)
			assert.Equal(t, m.PeriodEnd, batches[1].ExpiresAt)
		})
	}
}

// TestCanvasShopAdmin 验证代购不免付、后台实际余额与每笔历史、状态过滤、用完后到期不重记。
func TestCanvasShopAdmin(t *testing.T) {
	s, uid, admin := canvasShopFixture(t)
	ctx := t.Context()
	now := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	previous := DB.NowFunc
	t.Cleanup(func() { DB.NowFunc = previous })
	DB.NowFunc = func() time.Time { return now }
	cfg, err := ReadCanvasProducts(ctx)
	require.NoError(t, err)
	cfg.Items[0].ValidMonths = 1
	cfg.Items[0].ValidYears = 0
	cfg.Items[0].PaidPoints = 0
	cfg.Items[0].BonusPoints = 2000
	_, err = SaveCanvasProducts(ctx, admin, cfg)
	require.NoError(t, err)
	in := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "light", Kind: "pack", Cycle: "once", Revision: 1}, PayableCents: 49900, Method: "test_scan"}
	_, err = s.CreateOrderFor(ctx, uid, admin, "other", in)
	require.ErrorIs(t, err, ErrCanvasForbidden)
	for i := range 2 {
		order, err := s.CreateOrderFor(ctx, admin, uid, fmt.Sprint("admin_", i), in)
		require.NoError(t, err)
		assert.Equal(t, "pending", order.Status)
		_, err = CanvasOrderForActor(ctx, uid, uid, order.OrderID)
		require.ErrorIs(t, err, ErrCanvasNotFound)
		rows, err := CanvasPurchases(ctx, uid, CanvasShopFilter{})
		require.NoError(t, err)
		assert.EqualValues(t, i, rows.Total)
		payment := CanvasPaymentFact{OrderID: order.OrderID, TradeNo: fmt.Sprint("admin_trade_", i), Merchant: s.Channel.Merchant(), Method: in.Method, Currency: "CNY", PaidCents: 49900, PaidAt: now.Unix(), Success: true}
		for range 2 {
			require.NoError(t, s.ConfirmPayment(ctx, payment))
		}
		now = now.Add(time.Hour)
	}
	available, err := CanvasCustomers(ctx, CanvasShopFilter{Status: "available", Username: "shop_"})
	require.NoError(t, err)
	require.Len(t, available.Items, 1)
	assert.EqualValues(t, 4000, available.Items[0].Balance)
	_, err = ApplyPoints(ctx, uid, uid, PointCommand{Canvas: true, Action: "debit", Amount: 2100, RequestKey: "test_consume", TaskType: "image", TaskID: "image", Model: "demo"})
	require.NoError(t, err)
	purchases, err := CanvasPurchases(ctx, uid, CanvasShopFilter{Name: "尝鲜", PageSize: 1})
	require.NoError(t, err)
	assert.EqualValues(t, 2, purchases.Total)
	require.Len(t, purchases.Items, 1)
	assert.EqualValues(t, 1900, purchases.Items[0].Remaining)
	assert.Equal(t, "474.05000000", purchases.Items[0].RemainingAmount)
	assert.Equal(t, "shop_admin", purchases.Items[0].Actor)
	assert.Equal(t, 1, purchases.Items[0].Offer.ValidMonths)
	now = now.AddDate(0, 1, 0)
	require.NoError(t, s.RecoverSubscriptions(ctx))
	for _, state := range []string{"expired", "used"} {
		list, err := CanvasPurchases(ctx, uid, CanvasShopFilter{Status: state})
		require.NoError(t, err)
		require.Len(t, list.Items, 1)
		assert.EqualValues(t, 0, list.Items[0].Remaining)
		assert.Equal(t, "0.00000000", list.Items[0].RemainingAmount)
		if state == "expired" {
			assert.Equal(t, "system", list.Items[0].Actor)
		} else {
			assert.Equal(t, "shop_admin", list.Items[0].Actor)
		}
	}
}

// TestCanvasShopFreePlan 零积分方案和末期补差为零均不请求支付，会员变更及额度仍须真实记录。
func TestCanvasShopFreePlan(t *testing.T) {
	_, uid, admin := canvasShopFixture(t)
	s := CanvasStore{}
	ctx := t.Context()
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	previous := DB.NowFunc
	t.Cleanup(func() { DB.NowFunc = previous })
	DB.NowFunc = func() time.Time { return now }
	cfg, err := ReadCanvasProducts(ctx)
	require.NoError(t, err)
	for i := range cfg.Items {
		p := &cfg.Items[i]
		if p.Cycle == "year" && p.ID == "standard" {
			p.PeriodPoints, p.PriceCents, p.RenewCents = 0, 0, nil
			p.Concurrency, p.StorageGB = 0, 0
		}
		if p.Cycle == "year" && p.ID == "advanced" {
			p.PriceCents = 1
			p.PeriodPoints = 0
		}
	}
	_, err = SaveCanvasProducts(ctx, admin, cfg)
	require.NoError(t, err)
	in := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "standard", Kind: "plan", Cycle: "year", Revision: 1}, PayableCents: 0, Method: "free"}
	for range 2 {
		v, err := s.CreateOrderFor(ctx, admin, uid, "open", in)
		require.NoError(t, err)
		assert.Equal(t, "fulfilled", v.Status)
		assert.Nil(t, v.QRCode)
	}
	now = now.AddDate(0, 0, 31*11)
	require.NoError(t, RecoverCanvasMemberships(ctx))
	rows, err := CanvasMembers(ctx, CanvasShopFilter{Status: "active", Cycle: "year", Name: "标准"})
	require.NoError(t, err)
	require.Len(t, rows.Items, 1)
	assert.EqualValues(t, 12, rows.Items[0].Membership.Period)
	assert.EqualValues(t, 0, rows.Items[0].Membership.Concurrency)
	in.ID = "advanced"
	q, err := s.QuoteCanvasPurchase(ctx, uid, in.CanvasSelection)
	require.NoError(t, err)
	require.NotNil(t, q.UpgradeDetail)
	assert.Zero(t, q.PayableCents)
	order, err := s.CreateOrderFor(ctx, admin, uid, "up", in)
	require.NoError(t, err)
	assert.Equal(t, "fulfilled", order.Status)
	hist, err := CanvasMemberChanges(ctx, uid, CanvasShopFilter{Type: "upgrade"})
	require.NoError(t, err)
	require.Len(t, hist.Items, 1)
	assert.Equal(t, "shop_admin", hist.Items[0].Actor)
	assert.Equal(t, &in.PayableCents, hist.Items[0].PaidCents)
	require.NotNil(t, hist.Items[0].UnusedAmount)
	assert.Equal(t, "0.00000000", *hist.Items[0].UnusedAmount)
	var count int64
	require.NoError(t, DB.Model(&PointBatch{}).Where("user_id=?", uid).Count(&count).Error)
	assert.Zero(t, count)
	none, err := CanvasMembers(ctx, CanvasShopFilter{Status: "none"})
	require.NoError(t, err)
	require.Len(t, none.Items, 1)
	assert.Equal(t, admin, none.Items[0].UserID)
}

// TestCanvasShopPriceAudit 同档的周期变更合并一行；充值卡重命名按旧名称移除和新名称新增。非法价格不能落库。
func TestCanvasShopPriceAudit(t *testing.T) {
	s, uid, admin := canvasShopFixture(t)
	ctx := t.Context()
	cfg, err := ReadCanvasProducts(ctx)
	require.NoError(t, err)
	for _, bad := range []string{"-1", "499.000000001", "499.01", "100000000000000", "1e5", "0.001"} {
		cfg.Items[0].PriceYuan = bad
		_, err = SaveCanvasProducts(ctx, admin, cfg)
		require.ErrorIs(t, err, ErrPointInput)
	}
	cfg.Items[0].PriceYuan = "499.00499999"
	cfg.Items[0].Name = "充值小档"
	for i := range cfg.Items {
		p := &cfg.Items[i]
		if p.ID == "standard" {
			p.Name = "会员" + p.Cycle
			if p.Cycle == "month" {
				p.PriceYuan = "66.00499999"
				p.OriginalYuan = "66.00500000"
				p.OriginalCents = 6601
			}
		}
	}
	saved, err := SaveCanvasProducts(ctx, admin, cfg)
	require.NoError(t, err)
	var logs []OperationAudit
	require.NoError(t, DB.Where("action LIKE ? AND actor_id=?", "canvas.products.%", admin).Order("action").Find(&logs).Error)
	require.Len(t, logs, 3)
	assert.Equal(t, "canvas.products.add", logs[0].Action)
	assert.Contains(t, logs[0].Current, "充值小档")
	assert.Equal(t, "canvas.products.edit", logs[1].Action)
	for _, cycle := range []string{"month", "quarter", "year"} {
		assert.Contains(t, logs[1].Current, "会员"+cycle)
	}
	assert.Equal(t, "canvas.products.remove", logs[2].Action)
	assert.Contains(t, logs[2].Previous, "轻量尝鲜")
	// 积分超市按锁定的商品售价换算单价，渠道仍按分收款。旧报价履约不得改价。
	pack := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "light", Kind: "pack", Cycle: "once", Revision: saved.Revision}, Method: "test_scan", PayableCents: 49900}
	order, err := s.CreateOrder(ctx, uid, "precise_pack", pack)
	require.NoError(t, err)
	assert.EqualValues(t, 49900, order.Quote.PayableCents)
	assert.Equal(t, "0.04435600", order.Quote.Offer.ExactUnitPrice)
	confirmShopPayment(t, s, order, order.ServerTime)
	var recharge PointBatch
	require.NoError(t, DB.Where("user_id=? AND source=?", uid, "recharge").First(&recharge).Error)
	assert.Equal(t, "0.04435600", recharge.UnitPrice)
	assert.Equal(t, "0.88712000", recharge.Discount)
	legacy := order.Quote.Offer
	legacy.UnitPrice, legacy.ExactUnitPrice = "0.04435556", "0.04435556"
	cmd := PointCommand{Amount: legacy.TotalPoints}
	require.NoError(t, legacy.setBatchPrice(&cmd))
	assert.EqualValues(t, 49900, cmd.PriceCents)
	assert.Equal(t, legacy.TotalPoints, cmd.PricePoints)
	assert.Empty(t, cmd.PriceRatio)
	checkout := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "standard", Kind: "plan", Cycle: "month", Revision: saved.Revision}, Method: "test_scan", PayableCents: 6600}
	o, err := s.CreateOrder(ctx, uid, "precise", checkout)
	require.NoError(t, err)
	assert.Equal(t, "66.00499999", o.Quote.Offer.MonthlyAmount)
	assert.Equal(t, "0.04400333", o.Quote.Offer.ExactUnitPrice)
	require.NoError(t, s.ConfirmPayment(ctx, CanvasPaymentFact{OrderID: o.OrderID, Merchant: s.Channel.Merchant(), Method: o.Method, TradeNo: "precise", Currency: "CNY", Success: true, PaidCents: 6600, PaidAt: o.ServerTime}))
	m, err := ReadCanvasMembership(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, "66.00499999", m.PriceYuan)
	assert.Equal(t, "66.00500000", m.OriginalYuan)
	var batch PointBatch
	require.NoError(t, DB.Where("user_id=? AND source=?", uid, "member").First(&batch).Error)
	assert.Equal(t, "0.04400333", batch.UnitPrice)
	assert.Equal(t, "0.88006660", batch.Discount)
	saved.Items = saved.Items[1:]
	_, err = SaveCanvasProducts(ctx, admin, saved)
	require.ErrorIs(t, err, ErrPointInput)
	saved, err = ReadCanvasProducts(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, 1, saved.Revision)
}

// TestCanvasShopEntitlements 改价不追溯现有权益。多端同时发起只能接纳一个，同键重放不占第二个并发。
func TestCanvasShopEntitlements(t *testing.T) {
	s, uid, admin := canvasShopFixture(t)
	ctx := t.Context()
	require.NoError(t, prepareTables(&CompatRequest{}, &SourceAsset{}))
	cfg, err := ReadCanvasProducts(ctx)
	require.NoError(t, err)
	for i, p := range cfg.Items {
		if p.ID == "standard" && p.Cycle == "month" {
			cfg.Items[i].Concurrency = 1
			cfg.Items[i].Models = []string{"wan3.0-video"}
		}
	}
	cfg, err = SaveCanvasProducts(ctx, admin, cfg)
	require.NoError(t, err)
	checkout := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "standard", Kind: "plan", Cycle: "month", Revision: cfg.Revision}, Method: "test_scan", PayableCents: 6600}
	o, err := s.CreateOrder(ctx, uid, "allowed", checkout)
	require.NoError(t, err)
	require.NoError(t, s.ConfirmPayment(ctx, CanvasPaymentFact{OrderID: o.OrderID, Merchant: s.Channel.Merchant(), Method: o.Method, TradeNo: "allowed", Currency: "CNY", Success: true, PaidCents: 6600, PaidAt: o.ServerTime}))
	for i, p := range cfg.Items {
		if p.ID == "standard" && p.Cycle == "month" {
			cfg.Items[i].Concurrency = 20
			cfg.Items[i].Models = []string{}
			cfg.Items[i].StorageGB = 0
		}
	}
	_, err = SaveCanvasProducts(ctx, admin, cfg)
	require.ErrorIs(t, err, ErrPointInput)
	for i, p := range cfg.Items {
		if p.ID == "standard" && p.Cycle == "month" {
			cfg.Items[i].Models = []string{"other"}
		}
	}
	_, err = SaveCanvasProducts(ctx, admin, cfg)
	require.NoError(t, err)
	_, err = QuoteCanvasPoints(ctx, uid, CanvasEstimateRequest{Model: "other"})
	require.ErrorIs(t, err, ErrCanvasModelAccess)
	require.NoError(t, CheckCanvasStorage(uid, 10<<30))
	require.ErrorIs(t, CheckCanvasStorage(uid, (10<<30)+1), ErrCanvasStorageFull)
	req := CompatRequest{UserID: uid, TokenID: 12, Kind: "video", RequestHash: "alpha", Digest: "alpha", Model: "wan3.0-video", MeterModel: "other", Spec: "720p", ServiceID: ChannelServiceID, Meter: &CanvasUsage{Output: 5}}
	_, _, err = BeginCompatRequest(ctx, req)
	require.ErrorIs(t, err, ErrCanvasModelAccess)
	req.MeterModel = ""
	type admission struct {
		row     CompatRequest
		created bool
		err     error
	}
	result := make(chan admission, 2)
	for _, key := range []string{"first", "second"} {
		go func() {
			request := req
			request.RequestHash = key
			row, created, err := BeginCompatRequest(ctx, request)
			result <- admission{row, created, err}
		}()
	}
	var a, b = <-result, <-result
	if !a.created {
		a, b = b, a
	}
	require.NoError(t, a.err)
	require.True(t, a.created)
	require.ErrorIs(t, b.err, ErrCanvasConcurrency)
	req.RequestHash = a.row.RequestHash
	replay, created, err := BeginCompatRequest(ctx, req)
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, a.row.ID, replay.ID)
	require.NoError(t, a.row.Finish("failed", 502, "", "", nil))
	benefits, err := ReadCanvasBenefits(DB)
	require.NoError(t, err)
	benefits.NonMemberConcurrency = 2
	require.NoError(t, SaveCanvasBenefits(ctx, admin, benefits))
	previous := DB.NowFunc
	t.Cleanup(func() { DB.NowFunc = previous })
	DB.NowFunc = func() time.Time { return time.Unix(o.ServerTime+canvasPeriodSeconds, 0) }
	require.NoError(t, RecoverCanvasMemberships(ctx))
	expired, err := ReadCanvasMembership(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, "expired", expired.Status)
	assert.EqualValues(t, 2, expired.Concurrency)
	require.ErrorIs(t, CheckCanvasStorage(uid, (3<<30)+1), ErrCanvasStorageFull)
	req.RequestHash = "after"
	_, _, err = BeginCompatRequest(ctx, req)
	require.ErrorIs(t, err, ErrPointBalance)
	_, err = s.QuoteCanvasPurchaseFor(ctx, admin, uid, CanvasSelection{ID: "advanced", Kind: "plan", Cycle: "month", Revision: 2})
	require.ErrorIs(t, err, ErrCanvasPurchase)
}

// TestCanvasShopDelegated 代购可以远程关单，闭环始终使用管理员身份；渠道不能把代购付款人当作会员本人签约。
func TestCanvasShopDelegated(t *testing.T) {
	s, uid, admin := canvasShopFixture(t)
	ctx := t.Context()
	channel := &renewalTestChannel{facts: make(map[string]CanvasPaymentFact)}
	s.Channel = channel
	in := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "standard", Kind: "plan", Cycle: "month"}, Method: "test_scan", PayableCents: 6600}
	quote, err := s.QuoteCanvasPurchaseFor(ctx, admin, uid, in.CanvasSelection)
	require.NoError(t, err)
	assert.False(t, quote.AutoRenew)
	o, err := s.CreateOrderFor(ctx, admin, uid, "cancel-admin", in)
	require.NoError(t, err)
	require.NotNil(t, o.QRCode)
	assert.Equal(t, "test-only:"+o.OrderID, *o.QRCode)
	assert.False(t, o.Quote.AutoRenew)
	assert.True(t, o.CanCancel)
	_, err = s.CancelOrderFor(ctx, admin+1, uid, o.OrderID)
	require.ErrorIs(t, err, ErrCanvasNotFound)
	for range 2 {
		closed, err := s.CancelOrderFor(ctx, admin, uid, o.OrderID)
		require.NoError(t, err)
		assert.Equal(t, "cancelled", closed.Status)
		assert.False(t, closed.CanCancel)
	}
	var audit []OperationAudit
	require.NoError(t, DB.Where("action=? AND actor_id=?", "canvas.purchase.cancel", admin).Find(&audit).Error)
	require.Len(t, audit, 1)
	assert.Equal(t, "order/"+o.OrderID, audit[0].Object)
	o, err = s.CreateOrderFor(ctx, admin, uid, "contract-admin", in)
	require.NoError(t, err)
	require.NoError(t, s.ConfirmPayment(ctx, CanvasPaymentFact{OrderID: o.OrderID, Merchant: channel.Merchant(), Method: o.Method, TradeNo: "unexpected-contract", Currency: "CNY", Success: true, RenewalSigned: true, PaidCents: 6600, PaidAt: o.ServerTime}))
	pending, err := s.ReadCanvasOrder(ctx, uid, o.OrderID)
	require.NoError(t, err)
	assert.Equal(t, "review", pending.Status)
	m, err := ReadCanvasMembership(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, "none", m.Status)
	assert.False(t, m.AutoRenew)
}

// TestCanvasShopPendingTimeoutRecovery 查单失败或关单故障时不虚报过期，重新确认关单后清除支付材料。
func TestCanvasShopPendingTimeoutRecovery(t *testing.T) {
	s, uid, _ := canvasShopFixture(t)
	channel := &renewalTestChannel{facts: make(map[string]CanvasPaymentFact)}
	s.Channel = channel
	ctx := t.Context()
	in := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "light", Kind: "pack", Cycle: "once"}, Method: "test_scan", PayableCents: 49900}
	o, err := s.CreateOrder(ctx, uid, "expires", in)
	require.NoError(t, err)
	now := time.Unix(o.ExpiresAt, 0)
	previous := DB.NowFunc
	t.Cleanup(func() { DB.NowFunc = previous })
	DB.NowFunc = func() time.Time { return now }
	channel.unavailable = true
	require.ErrorIs(t, s.RecoverSubscriptions(ctx), ErrCanvasPayment)
	stored, err := canvasOrderByID(DB, uid, o.OrderID)
	require.NoError(t, err)
	assert.Equal(t, "pending", stored.Status)
	channel.unavailable = false
	require.NoError(t, s.RecoverSubscriptions(ctx))
	done, err := s.ReadCanvasOrder(ctx, uid, o.OrderID)
	require.NoError(t, err)
	assert.Equal(t, "expired", done.Status)
	assert.Nil(t, done.QRCode)
	assert.False(t, done.CanCancel)
	balance, _, err := CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Zero(t, balance.Recharge)
}

// TestCanvasShopZeroPeriodPrice 零元开通后在剩五期时升到一分年费。补差舍入为零，当期无补发，后续按期发积分但零价不参与结算。
func TestCanvasShopZeroPeriodPrice(t *testing.T) {
	_, uid, admin := canvasShopFixture(t)
	ctx := t.Context()
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	previous := DB.NowFunc
	t.Cleanup(func() { DB.NowFunc = previous })
	DB.NowFunc = func() time.Time { return now }
	cfg, err := ReadCanvasProducts(ctx)
	require.NoError(t, err)
	for i := range cfg.Items {
		p := &cfg.Items[i]
		if p.Cycle == "year" && p.ID == "standard" {
			p.PriceCents, p.PeriodPoints, p.RenewCents = 0, 0, nil
		}
		if p.Cycle == "year" && p.ID == "advanced" {
			p.PriceCents = 1
		}
	}
	cfg, err = SaveCanvasProducts(ctx, admin, cfg)
	require.NoError(t, err)
	s := CanvasStore{}
	in := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "standard", Kind: "plan", Cycle: "year", Revision: cfg.Revision}, Method: "free"}
	_, err = s.CreateOrder(ctx, uid, "first-zero", in)
	require.NoError(t, err)
	now = now.AddDate(0, 0, 31*7)
	in.ID = "advanced"
	up, err := s.CreateOrder(ctx, uid, "second-zero", in)
	require.NoError(t, err)
	require.NotNil(t, up.UpgradeResult)
	assert.Equal(t, "fulfilled", up.Status)
	assert.Zero(t, up.Quote.PayableCents)
	assert.EqualValues(t, 5, up.UpgradeResult.RemainingPeriods)
	bal, _, err := CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Zero(t, bal.Member)
	now = now.AddDate(0, 0, 31)
	require.NoError(t, RecoverCanvasMemberships(ctx))
	var batch PointBatch
	require.NoError(t, DB.Where("user_id=? AND source=?", uid, "member").First(&batch).Error)
	assert.EqualValues(t, 4600, batch.Remaining)
	assert.Equal(t, "0.00000000", batch.UnitPrice)
	estimated, err := QuoteCanvasPoints(ctx, uid, CanvasEstimateRequest{Model: "wan3.0-video", Spec: "720p", Usage: CanvasUsage{Output: 5}})
	require.NoError(t, err)
	assert.False(t, estimated.Sufficient)
}
