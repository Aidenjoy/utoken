package model

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// confirmShopPayment 使用下单返回的原价和订单号，模拟渠道在指定时点已核验的支付回调。
func confirmShopPayment(t *testing.T, s CanvasStore, o CanvasOrder, paidAt int64) {
	t.Helper()
	require.NoError(t, s.ConfirmPayment(t.Context(), CanvasPaymentFact{
		OrderID: o.OrderID, Merchant: s.Channel.Merchant(), TradeNo: "payment_" + o.OrderID,
		Currency: "CNY", PaidAt: paidAt, PaidCents: o.Quote.PayableCents, Method: o.Method, Success: true,
	}))
}

// TestCanvasShopDelegatedStatus 新代购复核双方账号，停用后仍能处理已经产生的真实收款事实。
func TestCanvasShopDelegatedStatus(t *testing.T) {
	s, uid, admin := canvasShopFixture(t)
	ctx := t.Context()
	in := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "light", Kind: "pack", Cycle: "once"}, Method: "test_scan", PayableCents: 49900}
	_, err := s.QuoteCanvasPurchaseFor(ctx, uid, admin, in.CanvasSelection)
	require.ErrorIs(t, err, ErrCanvasForbidden)
	old, err := s.CreateOrderFor(ctx, admin, uid, "before_disable", in)
	require.NoError(t, err)
	_, err = s.QuoteCanvasPurchaseFor(ctx, admin, uid, in.CanvasSelection)
	require.NoError(t, err)
	for _, status := range []int{2, 3} {
		require.NoError(t, DB.Model(&User{}).Where("id=?", uid).Update("status", status).Error)
		_, err = s.QuoteCanvasPurchaseFor(ctx, admin, uid, in.CanvasSelection)
		require.ErrorIs(t, err, ErrCanvasPurchase)
		_, err = s.CreateOrderFor(ctx, admin, uid, "after_disable", in)
		require.ErrorIs(t, err, ErrCanvasPurchase)
	}
	confirmShopPayment(t, s, old, old.ServerTime)
	history, err := CanvasPurchases(ctx, uid, CanvasShopFilter{})
	require.NoError(t, err)
	require.Len(t, history.Items, 1)
	assert.EqualValues(t, 11250, history.Items[0].Remaining)
	removed := User{Username: "removed_shop_user"}
	require.NoError(t, removed.Insert())
	require.NoError(t, DB.Model(&removed).UpdateColumn("deleted_at", DB.NowFunc()).Error)
	_, err = s.QuoteCanvasPurchaseFor(ctx, admin, removed.Id, in.CanvasSelection)
	require.ErrorIs(t, err, ErrCanvasNotFound)
	_, err = s.CreateOrderFor(ctx, admin, removed.Id, "after_delete", in)
	require.ErrorIs(t, err, ErrCanvasNotFound)
	var count int64
	require.NoError(t, DB.Model(&canvasOrder{}).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}

// TestCanvasShopMemberDirectory 付款与建单顺序相反。列表按付款倒序，未开通置底，原订阅价格和权益锁定到期。
func TestCanvasShopMemberDirectory(t *testing.T) {
	s, uid, admin := canvasShopFixture(t)
	ctx := t.Context()
	now := time.Date(2028, 3, 10, 0, 0, 0, 0, time.UTC)
	previous := DB.NowFunc
	t.Cleanup(func() { DB.NowFunc = previous })
	DB.NowFunc = func() time.Time { return now }
	waiting := User{Username: "visitor"}
	require.NoError(t, waiting.Insert())
	benefits := defaultCanvasBenefits()
	benefits.NonMemberConcurrency, benefits.NonMemberStorageGB = 2, 9
	require.NoError(t, SaveCanvasBenefits(ctx, admin, benefits))
	cfg, err := ReadCanvasProducts(ctx)
	require.NoError(t, err)
	for i, p := range cfg.Items {
		if p.ID == "standard" && p.Cycle == "quarter" {
			cfg.Items[i].Models = []string{"wan3.0-video"}
		}
	}
	cfg, err = SaveCanvasProducts(ctx, admin, cfg)
	require.NoError(t, err)
	early, err := s.CreateOrder(ctx, uid, "quarter", CanvasCheckout{CanvasSelection: CanvasSelection{ID: "standard", Kind: "plan", Cycle: "quarter", Revision: cfg.Revision}, Method: "test_scan", PayableCents: 17900})
	require.NoError(t, err)
	now = now.Add(time.Minute)
	late, err := s.CreateOrder(ctx, admin, "month", CanvasCheckout{CanvasSelection: CanvasSelection{ID: "advanced", Kind: "plan", Cycle: "month", Revision: cfg.Revision}, Method: "test_scan", PayableCents: 19900})
	require.NoError(t, err)
	confirmShopPayment(t, s, late, now.Unix())
	now = now.Add(time.Minute)
	confirmShopPayment(t, s, early, now.Unix())
	for i := range cfg.Items {
		p := &cfg.Items[i]
		if p.ID == "standard" && p.Cycle == "quarter" {
			next := int64(22900)
			p.Name, p.PriceCents, p.OriginalCents, p.RenewCents = "新方案", 20900, 23900, &next
			p.Concurrency, p.StorageGB, p.PeriodPoints, p.Models = 12, 27, 6500, []string{"other"}
		}
	}
	cfg, err = SaveCanvasProducts(ctx, admin, cfg)
	require.NoError(t, err)

	list, err := CanvasMembers(ctx, CanvasShopFilter{})
	require.NoError(t, err)
	require.Len(t, list.Items, 3)
	assert.Equal(t, 1, list.Page)
	assert.Equal(t, 20, list.PageSize)
	assert.Equal(t, common.RoleCommonUser, list.Items[0].Role)
	assert.True(t, list.Items[0].CanUpgrade)
	assert.False(t, list.Items[2].CanUpgrade)
	higher := map[string]bool{}
	for _, p := range cfg.Items {
		if p.Cycle == "quarter" && p.Rank > list.Items[0].Membership.Rank {
			higher[p.ID] = true
		}
	}
	for i, p := range cfg.Items {
		if higher[p.ID] {
			cfg.Items[i].OffSale = true
		}
	}
	_, err = SaveCanvasProducts(ctx, admin, cfg)
	require.NoError(t, err)
	assert.Equal(t, []int{uid, admin, waiting.Id}, []int{list.Items[0].UserID, list.Items[1].UserID, list.Items[2].UserID})
	member := list.Items[0].Membership
	assert.Equal(t, "shop_user", list.Items[0].Username)
	assert.Equal(t, "标准版", member.Name)
	assert.Equal(t, "quarter", member.Cycle)
	assert.Equal(t, "active", member.Status)
	require.NotNil(t, member.RenewCents)
	assert.Equal(t, []int64{17900, 18900, 18900, 1500, 5, 10}, []int64{member.PriceCents, member.OriginalCents, *member.RenewCents, member.PeriodPoints, member.Concurrency, member.StorageGB})
	assert.Equal(t, []string{"wan3.0-video"}, member.Models)
	assert.EqualValues(t, 1, member.Period)
	assert.EqualValues(t, 3, member.Periods)
	assert.Equal(t, now.Unix()+canvasPeriodSeconds, member.PeriodEnd)
	assert.Equal(t, now.Unix()+3*canvasPeriodSeconds, member.ExpiresAt)
	assert.False(t, member.AutoRenew)
	assert.Equal(t, CanvasMembership{Status: "none", Cycle: "none", Models: []string{}, Concurrency: 2, StorageGB: 9}, list.Items[2].Membership)

	second, err := CanvasMembers(ctx, CanvasShopFilter{Username: "shop", Status: "active", Page: 2, PageSize: 1})
	require.NoError(t, err)
	assert.EqualValues(t, 2, second.Total)
	require.Len(t, second.Items, 1)
	assert.Equal(t, admin, second.Items[0].UserID)
	none, err := CanvasMembers(ctx, CanvasShopFilter{Status: "none", Cycle: "none"})
	require.NoError(t, err)
	assert.Equal(t, list.Items[2:], none.Items)
	now = time.Unix(member.PeriodEnd, 0).UTC()
	require.NoError(t, RecoverCanvasMemberships(ctx))
	active, err := CanvasMembers(ctx, CanvasShopFilter{Username: "user", Name: "准", Status: "active", Cycle: "quarter"})
	require.NoError(t, err)
	require.Len(t, active.Items, 1)
	assert.False(t, active.Items[0].CanUpgrade, "同周期更高档均已下架")
	member.Period, member.PeriodEnd = 2, member.PeriodEnd+canvasPeriodSeconds
	assert.Equal(t, member, active.Items[0].Membership)
	expired, err := CanvasMembers(ctx, CanvasShopFilter{Username: "adm", Status: "expired", Cycle: "month"})
	require.NoError(t, err)
	require.Len(t, expired.Items, 1)
	assert.Equal(t, admin, expired.Items[0].UserID)
	assert.False(t, expired.Items[0].CanUpgrade)
	assert.EqualValues(t, 2, expired.Items[0].Membership.Concurrency)
	assert.EqualValues(t, 9, expired.Items[0].Membership.StorageGB)
}

// TestCanvasShopMemberTimeline 跨期补发和订阅终止各记录一次。用户、事件、时间须在分页前过滤。
func TestCanvasShopMemberTimeline(t *testing.T) {
	f := newCanvasUpgradeFixture(t, "quarter", 17900)
	ctx := t.Context()
	start := f.now.Unix()
	f.now = f.now.Add(30 * time.Minute)
	checkout := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "advanced", Kind: "plan", Cycle: "quarter"}, Method: "test_scan", PayableCents: 32000}
	upgrade, err := f.CreateOrderFor(ctx, f.admin, f.uid, "admin_upgrade", checkout)
	require.NoError(t, err)
	confirmShopPayment(t, f.CanvasStore, upgrade, f.now.Unix())
	confirmShopPayment(t, f.CanvasStore, upgrade, f.now.Unix())
	_, err = f.QuoteCanvasPurchase(ctx, f.uid, CanvasSelection{Kind: "plan", ID: "standard", Cycle: "quarter"})
	require.ErrorIs(t, err, ErrCanvasPurchase)
	first, second, end := start+canvasPeriodSeconds, start+2*canvasPeriodSeconds, start+3*canvasPeriodSeconds
	f.now = time.Unix(end, 0).UTC()
	for range 2 {
		require.NoError(t, RecoverCanvasMemberships(ctx))
	}
	changes, err := CanvasMemberChanges(ctx, f.uid, CanvasShopFilter{})
	require.NoError(t, err)
	require.Len(t, changes.Items, 5)
	assert.Equal(t, 1, changes.Page)
	assert.Equal(t, 20, changes.PageSize)
	for i, expected := range []struct {
		event, actor string
		at           int64
		cents        int64
	}{
		{"expire", "system", end, 0},
		{"period", "system", second, 0},
		{"period", "system", first, 0},
		{"upgrade", "shop_admin", upgrade.ServerTime, 32000},
		{"open", "shop_user", start, 17900},
	} {
		v := changes.Items[i]
		assert.Equal(t, expected.event, v.Type)
		assert.Equal(t, expected.actor, v.Actor)
		assert.Equal(t, expected.at, v.Time)
		assert.Nil(t, v.UnusedAmount)
		if expected.cents == 0 {
			assert.Nil(t, v.PaidCents)
		} else {
			assert.Equal(t, &expected.cents, v.PaidCents)
		}
		if i > 0 {
			assert.Equal(t, changes.Items[i-1].Before, v.After)
		}
	}
	assert.Equal(t, "none", changes.Items[4].Before.Status)
	assert.Equal(t, "standard", changes.Items[3].Before.PlanID)
	assert.Equal(t, "advanced", changes.Items[3].After.PlanID)
	assert.Equal(t, end, changes.Items[3].After.ExpiresAt)
	assert.EqualValues(t, 2, changes.Items[2].After.Period)
	assert.EqualValues(t, 3, changes.Items[1].After.Period)
	assert.Equal(t, "expired", changes.Items[0].After.Status)
	periods, err := CanvasMemberChanges(ctx, f.uid, CanvasShopFilter{Type: "period", StartTime: first, EndTime: second, Page: 2, PageSize: 1})
	require.NoError(t, err)
	assert.EqualValues(t, 2, periods.Total)
	assert.Equal(t, changes.Items[2:3], periods.Items)
	window, err := CanvasMemberChanges(ctx, f.uid, CanvasShopFilter{StartTime: second, EndTime: second})
	require.NoError(t, err)
	assert.Equal(t, changes.Items[1:2], window.Items)
	other, err := CanvasMemberChanges(ctx, f.admin, CanvasShopFilter{})
	require.NoError(t, err)
	assert.Empty(t, other.Items)
	_, err = CanvasMemberChanges(ctx, f.uid, CanvasShopFilter{StartTime: first, EndTime: first - 1})
	require.ErrorIs(t, err, ErrPointInput)
	var expired []PointRecord
	require.NoError(t, DB.Where("user_id=? AND action=?", f.uid, "expire").Order("expires_at").Find(&expired).Error)
	require.Len(t, expired, 3)
	for i, until := range []int64{first, second, end} {
		assert.Equal(t, until, expired[i].ExpiresAt)
		assert.EqualValues(t, -4600, expired[i].Delta)
	}
}

// TestCanvasShopPurchaseHistory 同一账户同时有已用完、到期清零、仍可用的卡。核对多种筛选下的余额和到期流水。
func TestCanvasShopPurchaseHistory(t *testing.T) {
	s, uid, admin := canvasShopFixture(t)
	ctx := t.Context()
	now := time.Date(2028, 1, 10, 0, 0, 0, 0, time.UTC)
	previous := DB.NowFunc
	t.Cleanup(func() { DB.NowFunc = previous })
	DB.NowFunc = func() time.Time { return now }
	require.NoError(t, DB.Model(&User{}).Where("id=?", uid).UpdateColumn("created_at", now.Unix()).Error)
	require.NoError(t, DB.Model(&User{}).Where("id=?", admin).UpdateColumn("created_at", now.Unix()-100).Error)
	empty, err := CanvasPurchases(ctx, uid, CanvasShopFilter{})
	require.NoError(t, err)
	assert.Empty(t, empty.Items)
	cfg, err := ReadCanvasProducts(ctx)
	require.NoError(t, err)
	for i, p := range cfg.Items {
		if p.ID == "light" {
			cfg.Items[i].ValidYears, cfg.Items[i].ValidMonths = 0, 1
		}
	}
	cfg, err = SaveCanvasProducts(ctx, admin, cfg)
	require.NoError(t, err)
	in := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "light", Kind: "pack", Cycle: "once", Revision: cfg.Revision}, Method: "test_scan", PayableCents: 49900}
	used, err := s.CreateOrder(ctx, uid, "first_pack", in)
	require.NoError(t, err)
	now = now.Add(5 * time.Minute)
	confirmShopPayment(t, s, used, now.Unix())
	now = now.Add(time.Hour)
	second, err := s.CreateOrderFor(ctx, admin, uid, "second_pack", in)
	require.NoError(t, err)
	secondAt := now.Add(time.Minute)
	now = now.Add(3 * time.Minute)
	confirmShopPayment(t, s, second, secondAt.Unix())
	_, err = ApplyPoints(ctx, uid, uid, PointCommand{Canvas: true, Action: "debit", Amount: 11251, RequestKey: "spend_first_pack", TaskType: "image", TaskID: "img_1", Model: "demo"})
	require.NoError(t, err)

	// 步骤1：修改旧卡并下架全部充值商品，旧批次的金额、有效期和购买时刻均应保留。
	for i := range cfg.Items {
		p := &cfg.Items[i]
		p.OffSale = p.Kind == "pack"
		if p.ID == "light" {
			p.Name, p.PriceCents, p.PaidPoints, p.BonusPoints, p.ValidMonths = "新卡名", 55000, 8000, 500, 6
		}
	}
	cfg, err = SaveCanvasProducts(ctx, admin, cfg)
	require.NoError(t, err)
	catalog, err := s.ReadCanvasShopCatalog(ctx, uid)
	require.NoError(t, err)
	for _, p := range catalog.Items {
		assert.NotEqual(t, "pack", p.Kind)
	}
	in.Revision = cfg.Revision
	_, err = s.QuoteCanvasPurchase(ctx, uid, in.CanvasSelection)
	require.ErrorIs(t, err, ErrCanvasNotFound)
	window, err := CanvasPurchases(ctx, uid, CanvasShopFilter{Name: "量尝", StartTime: secondAt.Unix(), EndTime: secondAt.Unix()})
	require.NoError(t, err)
	require.Len(t, window.Items, 1)
	record := window.Items[0]
	assert.Equal(t, "shop_admin", record.Actor)
	assert.Equal(t, "轻量尝鲜", record.Offer.Name)
	assert.Equal(t, []int64{7500, 3750, 11250, 49900, 74900, 25000}, []int64{record.Offer.PaidPoints, record.Offer.BonusPoints, record.Offer.TotalPoints, record.Offer.PriceCents, record.Offer.OriginalCents, record.Offer.SavingCents})
	assert.Equal(t, "0.04435556", record.UnitPrice)
	assert.Equal(t, secondAt.Unix(), record.PaidAt)
	assert.Equal(t, 1, record.Offer.ValidMonths)
	assert.Equal(t, secondAt.AddDate(0, 1, 0).Unix(), record.ExpiresAt)
	assert.EqualValues(t, 11249, record.Remaining)
	assert.Equal(t, "available", record.Status)

	// 步骤2：重新上架后购买新版本。中途取消的订单不能进入到账记录。
	for i, p := range cfg.Items {
		if p.ID == "light" {
			cfg.Items[i].OffSale = false
		}
	}
	cfg, err = SaveCanvasProducts(ctx, admin, cfg)
	require.NoError(t, err)
	in.Revision, in.PayableCents = cfg.Revision, 55000
	now = now.AddDate(0, 0, 3)
	cancelled, err := s.CreateOrder(ctx, uid, "no_payment", in)
	require.NoError(t, err)
	_, err = s.CancelOrder(ctx, uid, cancelled.OrderID)
	require.NoError(t, err)
	third, err := s.CreateOrder(ctx, uid, "third_pack", in)
	require.NoError(t, err)
	confirmShopPayment(t, s, third, now.Unix())
	confirmShopPayment(t, s, third, now.Unix())
	_, err = ApplyPoints(ctx, uid, uid, PointCommand{Canvas: true, Action: "grant", Source: "register", Amount: 80, RequestKey: "register_once", ExpiresAt: now.AddDate(0, 0, 31).Unix()})
	require.NoError(t, err)
	plan, err := s.CreateOrder(ctx, uid, "new_member", CanvasCheckout{CanvasSelection: CanvasSelection{ID: "standard", Kind: "plan", Cycle: "month", Revision: cfg.Revision}, Method: "test_scan", PayableCents: 6600})
	require.NoError(t, err)
	confirmShopPayment(t, s, plan, now.Unix())

	// 步骤3：两次到期扫描只写一批过期分录，其他资产仍可使用。
	now = time.Unix(record.ExpiresAt, 0).UTC()
	for range 2 {
		require.NoError(t, s.RecoverSubscriptions(ctx))
	}
	customers, err := CanvasCustomers(ctx, CanvasShopFilter{})
	require.NoError(t, err)
	assert.Equal(t, 1, customers.Page)
	assert.Equal(t, 20, customers.PageSize)
	assert.Equal(t, []CanvasCustomerRow{{uid, "shop_user", 8500}, {admin, "shop_admin", 0}}, customers.Items)
	all, err := CanvasPurchases(ctx, uid, CanvasShopFilter{})
	require.NoError(t, err)
	assert.Equal(t, 1, all.Page)
	assert.Equal(t, 20, all.PageSize)
	require.Len(t, all.Items, 3)
	assert.Equal(t, "新卡名", all.Items[0].Offer.Name)
	assert.Equal(t, 6, all.Items[0].Offer.ValidMonths)
	assert.Equal(t, "0.06470588", all.Items[0].UnitPrice)
	assert.EqualValues(t, 8500, all.Items[0].Remaining)
	for i, state := range []string{"available", "expired", "used"} {
		page, err := CanvasCustomers(ctx, CanvasShopFilter{Username: "op_u", Status: state, PageSize: 1})
		require.NoError(t, err)
		assert.EqualValues(t, 1, page.Total)
		assert.Equal(t, customers.Items[:1], page.Items)
		purchases, err := CanvasPurchases(ctx, uid, CanvasShopFilter{Status: state})
		require.NoError(t, err)
		assert.Equal(t, all.Items[i:i+1], purchases.Items)
		assert.Equal(t, state, all.Items[i].Status)
	}
	assert.Equal(t, "system", all.Items[1].Actor)
	assert.Equal(t, "shop_user", all.Items[2].Actor)
	assert.Equal(t, "0.00000000", all.Items[1].RemainingAmount)
	assert.Zero(t, all.Items[1].Remaining)
	assert.Zero(t, all.Items[2].Remaining)
	older, err := CanvasPurchases(ctx, uid, CanvasShopFilter{Name: "尝鲜", Page: 2, PageSize: 1})
	require.NoError(t, err)
	assert.EqualValues(t, 2, older.Total)
	assert.Equal(t, all.Items[2:], older.Items)
	var expiration []PointRecord
	require.NoError(t, DB.Where("user_id=? AND action=?", uid, "expire").Find(&expiration).Error)
	require.Len(t, expiration, 1)
	assert.EqualValues(t, -11249, expiration[0].Delta)
	assert.Equal(t, record.ExpiresAt, expiration[0].ExpiresAt)
	var flow PointFlow
	require.NoError(t, DB.Where("point_record_id=?", expiration[0].ID).First(&flow).Error)
	assert.EqualValues(t, -11249, flow.Delta)
	assert.Empty(t, flow.Due)
	assert.Empty(t, flow.Paid)
	var batch PointBatch
	require.NoError(t, DB.First(&batch, flow.PointBatchID).Error)
	assert.Equal(t, "expired", batch.Status)
	assert.Equal(t, "recharge", batch.Source)
	assert.Zero(t, batch.Remaining)
	balance, _, err := CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, CanvasBalance{Total: 10080, Free: 80, Member: 1500, Recharge: 8500}, balance)
	now = time.Unix(plan.ServerTime+canvasPeriodSeconds, 0).UTC()
	require.NoError(t, RecoverCanvasMemberships(ctx))
	balance, _, err = CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, CanvasBalance{Total: 8500, Recharge: 8500}, balance)
}
