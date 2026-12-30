package model

import (
	"errors"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestCanvasPaidPeriods 校验停机补发、取消续费和整档下架都不截短已付款的最后一期。
func TestCanvasPaidPeriods(t *testing.T) {
	for _, tc := range []struct {
		cycle              string
		cents, days, count int64
	}{{"year", 56900, 372, 12}, {"quarter", 17900, 93, 3}, {"month", 6600, 31, 1}} {
		t.Run(tc.cycle, func(t *testing.T) {
			s, uid, admin := canvasShopFixture(t)
			s.Channel = &renewalTestChannel{facts: make(map[string]CanvasPaymentFact)}
			ctx := t.Context()
			in := CanvasCheckout{CanvasSelection: CanvasSelection{ID: "standard", Kind: "plan", Cycle: tc.cycle}, Method: "test_scan", PayableCents: tc.cents}
			order, err := s.CreateOrder(ctx, uid, "period_buy", in)
			require.NoError(t, err)
			f := CanvasPaymentFact{OrderID: order.OrderID, Merchant: s.Channel.Merchant(), Method: in.Method, TradeNo: "period_trade", Currency: "CNY", Success: true, RenewalSigned: true, PaidCents: tc.cents, PaidAt: order.ServerTime}
			require.NoError(t, s.ConfirmPayment(ctx, f))
			saved, err := canvasOrderByID(DB, uid, order.OrderID)
			require.NoError(t, err)
			start := saved.MembershipEnd - tc.days*86400
			require.InDelta(t, order.ServerTime, start, 5)
			m, err := s.CancelRenewal(ctx, uid, CanvasCancelRenewal{PlanID: "standard", ExpiresAt: saved.MembershipEnd})
			require.NoError(t, err)
			assert.False(t, m.AutoRenew)
			cfg, err := ReadCanvasProducts(ctx)
			require.NoError(t, err)
			for i, p := range cfg.Items {
				if p.ID == "standard" || p.ID == "light" {
					cfg.Items[i].OffSale = true
				}
			}
			_, err = SaveCanvasProducts(ctx, admin, cfg)
			require.NoError(t, err)
			for _, sel := range []CanvasSelection{{ID: "standard", Kind: "plan", Cycle: tc.cycle, Revision: 1}, {ID: "light", Kind: "pack", Cycle: "once", Revision: 1}} {
				_, err = s.QuoteCanvasPurchase(ctx, uid, sel)
				require.ErrorIs(t, err, ErrCanvasNotFound)
			}
			// 直接跨过订阅终点，补偿只能按历史时间登记付费期次。
			until := time.Unix(saved.MembershipEnd, 0)
			original := DB.NowFunc
			t.Cleanup(func() { DB.NowFunc = original })
			DB.NowFunc = func() time.Time { return until }
			for range 2 {
				require.NoError(t, RecoverCanvasMemberships(ctx))
			}
			member, _, err := canvasMembership(DB, uid, until.Unix())
			require.NoError(t, err)
			assert.Equal(t, "expired", member.Status)
			assert.EqualValues(t, 3, member.StorageGB)
			var grants []PointBatch
			require.NoError(t, DB.Where("user_id = ? AND source = ?", uid, "member").Order("expires_at").Find(&grants).Error)
			require.Len(t, grants, int(tc.count))
			for i, b := range grants {
				assert.Equal(t, start+int64(i+1)*31*86400, b.ExpiresAt)
				assert.Equal(t, tc.cents, b.PriceCents)
				assert.Equal(t, 1500*tc.count, b.PricePoints)
			}
			bal, _, err := CanvasBalanceFor(ctx, uid)
			require.NoError(t, err)
			assert.Zero(t, bal.Member)
			until = time.Unix(start+tc.count*31*86400, 0)
			bal, _, err = CanvasBalanceFor(ctx, uid)
			require.NoError(t, err)
			assert.Zero(t, bal.Member)
			_, total, err := CanvasDetails(ctx, uid, CanvasDetailQuery{Tab: "expired", Source: "member"})
			require.NoError(t, err)
			assert.Equal(t, tc.count, total)
		})
	}
}

// canvasUpgradeFixture 固定开通时点和测试渠道，跨期只推进数据库时钟。
type canvasUpgradeFixture struct {
	CanvasStore
	uid, admin int
	cycle      string
	now        time.Time
	revision   int64
}

// newCanvasUpgradeFixture 在隔离库开通标准版，使用正常下单和收款路径建立锁价。
func newCanvasUpgradeFixture(t *testing.T, cycle string, cents int64) *canvasUpgradeFixture {
	t.Helper()
	store, uid, admin := canvasShopFixture(t)
	f := &canvasUpgradeFixture{CanvasStore: store, uid: uid, admin: admin, cycle: cycle, now: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	previous := DB.NowFunc
	t.Cleanup(func() { DB.NowFunc = previous })
	DB.NowFunc = func() time.Time { return f.now }
	_, payment := f.checkout(t, "standard", cents)
	require.NoError(t, f.ConfirmPayment(t.Context(), payment))
	return f
}

// checkout 用目标档和确认金额建单，仅构造测试付款事实，便于在回调前推进时间或变更用量。
func (f *canvasUpgradeFixture) checkout(t *testing.T, id string, cents int64) (CanvasOrder, CanvasPaymentFact) {
	t.Helper()
	in := CanvasCheckout{CanvasSelection: CanvasSelection{ID: id, Kind: "plan", Cycle: f.cycle, Revision: f.revision}, Method: "test_scan", PayableCents: cents}
	o, err := f.CreateOrder(t.Context(), f.uid, "buy_"+id, in)
	require.NoError(t, err)
	return o, CanvasPaymentFact{OrderID: o.OrderID, Merchant: f.Channel.Merchant(), Method: o.Method, TradeNo: "trade_" + id, Currency: "CNY", Success: true, PaidCents: cents, PaidAt: o.ServerTime}
}

// TestCanvasUpgradePreview 低档取开通锁价，高档取最新现价。实收按期，实际换批按履约时用量，连续升档保留各段已耗金额。
func TestCanvasUpgradePreview(t *testing.T) {
	f := newCanvasUpgradeFixture(t, "month", 6600)
	ctx := t.Context()
	end := f.now.Unix() + canvasPeriodSeconds
	cfg, err := ReadCanvasProducts(ctx)
	require.NoError(t, err)
	for i := range cfg.Items {
		p := &cfg.Items[i]
		if p.Cycle == "month" {
			p.PriceCents += 1000 * p.Rank
			p.OriginalCents = p.PriceCents
		}
	}
	saved, err := SaveCanvasProducts(ctx, f.admin, cfg)
	require.NoError(t, err)
	f.revision = saved.Revision
	f.now = time.Unix(end-canvasPeriodSeconds/2, 0).UTC()
	in := CanvasSelection{ID: "advanced", Kind: "plan", Cycle: "quarter", Revision: f.revision}
	_, err = f.QuoteCanvasPurchase(ctx, f.uid, in)
	require.ErrorIs(t, err, ErrCanvasPurchase)
	in.Cycle = "month"
	q, err := f.QuoteCanvasPurchase(ctx, f.uid, in)
	require.NoError(t, err)
	require.NotNil(t, q.UpgradeDetail)
	assert.EqualValues(t, 15300, q.PayableCents)
	assert.EqualValues(t, 21900, q.Offer.PriceCents)
	assert.Equal(t, []string{"test_scan"}, q.Methods)
	assert.Equal(t, CanvasUpgradeDetail{FromPlanID: "standard", FromPriceCents: 6600, ExpiresAt: end, PeriodEnd: end, RemainingPeriods: 1, RemainingSeconds: canvasPeriodSeconds / 2,
		ClearPoints: 1500, BonusPoints: 4600, BatchAmount: "219.00002000", UnitPrice: "0.04760870", AllocationCents: []int64{15300}, AllocationAmounts: []string{"153.00000000"}, PeriodDifference: "153.00"}, *q.UpgradeDetail)
	f.now = f.now.Add(time.Second)
	o, payment := f.checkout(t, "advanced", 15300)
	spend := PointCommand{Canvas: true, Action: "debit", RequestKey: "spend_old", TaskType: "image", TaskID: "test_old", Model: "demo", Amount: 500}
	debit, err := ApplyPoints(ctx, f.uid, f.uid, spend)
	require.NoError(t, err)
	notifications := make(chan error, 2)
	for range 2 {
		go func() { notifications <- f.ConfirmPayment(ctx, payment) }()
	}
	for range 2 {
		require.NoError(t, <-notifications)
	}
	done, err := f.ReadCanvasOrder(ctx, f.uid, o.OrderID)
	require.NoError(t, err)
	require.Equal(t, "fulfilled", done.Status)
	assert.Equal(t, o.Quote.UpgradeDetail, done.Quote.UpgradeDetail)
	require.NotNil(t, done.UpgradeResult)
	actual := *o.Quote.UpgradeDetail
	actual.UsedPoints, actual.ClearPoints, actual.BonusPoints = 500, 1000, 4100
	actual.BatchAmount, actual.UnitPrice = "196.99999800", "0.04804878"
	assert.Equal(t, actual, *done.UpgradeResult)
	var batches []PointBatch
	require.NoError(t, DB.Where("user_id=? AND source=?", f.uid, "member").Order("id").Find(&batches).Error)
	require.Len(t, batches, 2)
	assert.EqualValues(t, 0, batches[0].Remaining)
	assert.EqualValues(t, 6600, batches[0].PriceCents)
	assert.EqualValues(t, 1500, batches[0].PricePoints)
	assert.EqualValues(t, 4100, batches[1].Remaining)
	assert.Equal(t, end, batches[1].ExpiresAt)
	assert.Equal(t, "0.04804878", batches[1].UnitPrice)
	// 同一笔 3 元的生成按换批后的折扣扣 ceil(3 / 0.05 × 0.9609756) = 58 分。
	assert.Equal(t, "0.96097560", batches[1].Discount)
	estimate, err := QuoteCanvasPoints(ctx, f.uid, CanvasEstimateRequest{Model: "wan3.0-video", Spec: "720p", Usage: CanvasUsage{Output: 5}})
	require.NoError(t, err)
	assert.EqualValues(t, 58, estimate.Points)
	_, err = ApplyPoints(ctx, f.uid, f.uid, PointCommand{Canvas: true, Action: "refund", RequestKey: "late", DebitRecordID: debit.Entry.ID})
	require.ErrorIs(t, err, ErrPointConflict)
	spent, count, err := CanvasDetails(ctx, f.uid, CanvasDetailQuery{Tab: "spent"})
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	require.Len(t, spent, 1)
	assert.Equal(t, "500", spent[0].Points)
	// 第二次升档保留标准版已耗 22 元和进阶版已耗 19.69999980 元。
	spend.Amount, spend.RequestKey, spend.TaskID = 410, "spend_new", "test_new"
	_, err = ApplyPoints(ctx, f.uid, f.uid, spend)
	require.NoError(t, err)
	pro, next := f.checkout(t, "pro", 46000)
	require.NotNil(t, pro.Quote.UpgradeDetail)
	assert.EqualValues(t, 910, pro.Quote.UpgradeDetail.UsedPoints)
	assert.EqualValues(t, 15390, pro.Quote.UpgradeDetail.BonusPoints)
	assert.Equal(t, "637.30005390", pro.Quote.UpgradeDetail.BatchAmount)
	require.NoError(t, f.ConfirmPayment(ctx, next))
	member, err := ReadCanvasMembership(ctx, f.uid)
	require.NoError(t, err)
	assert.Equal(t, "pro", member.PlanID)
	assert.Equal(t, end, member.ExpiresAt)
	bal, _, err := CanvasBalanceFor(ctx, f.uid)
	require.NoError(t, err)
	assert.Equal(t, CanvasBalance{Total: 15390, Member: 15390}, bal)
}

// TestCanvasUpgradeQuarter 从第二期起补差，检查整笔舍入、尾差、原订阅停发和末期有效期。
func TestCanvasUpgradeQuarter(t *testing.T) {
	f := newCanvasUpgradeFixture(t, "quarter", 17900)
	ctx := t.Context()
	start := f.now
	f.now = start.AddDate(0, 0, 31)
	o, payment := f.checkout(t, "advanced", 21333)
	d := o.Quote.UpgradeDetail
	require.NotNil(t, d)
	assert.EqualValues(t, 2, d.RemainingPeriods)
	assert.Equal(t, []int64{10667, 10666}, d.AllocationCents)
	assert.Equal(t, "166.33167600", d.BatchAmount)
	assert.Equal(t, start.AddDate(0, 0, 62).Unix(), d.PeriodEnd)
	assert.Equal(t, start.AddDate(0, 0, 93).Unix(), d.ExpiresAt)
	require.NoError(t, f.ConfirmPayment(ctx, payment))
	f.now = start.AddDate(0, 0, 92)
	for range 2 {
		require.NoError(t, RecoverCanvasMemberships(ctx))
	}
	var grants []PointBatch
	require.NoError(t, DB.Where("user_id=? AND source=?", f.uid, "member").Order("id").Find(&grants).Error)
	require.Len(t, grants, 4)
	assert.EqualValues(t, 17900, grants[0].PriceCents)
	assert.Equal(t, start.AddDate(0, 0, 31).Unix(), grants[0].ExpiresAt)
	assert.EqualValues(t, 0, grants[1].Remaining)
	assert.Equal(t, "0.03615906", grants[2].UnitPrice)
	last := grants[3]
	assert.Equal(t, "0.03615906", last.UnitPrice)
	assert.Equal(t, []string{"106.66500000", "106.66500000"}, d.AllocationAmounts)
	assert.EqualValues(t, 4600, last.Remaining)
	assert.Equal(t, start.AddDate(0, 0, 93).Unix(), last.ExpiresAt)
	_, count, err := CanvasDetails(ctx, f.uid, CanvasDetailQuery{Tab: "expired", Source: "member"})
	require.NoError(t, err)
	assert.EqualValues(t, 2, count)
}

// TestCanvasUpgradeNoGrant 当期已耗达到或超过高档额度，补差仍按含当期平均分摊，不生成零分批次。
func TestCanvasUpgradeNoGrant(t *testing.T) {
	for _, tc := range []struct {
		cycle                         string
		base, due, used, subscription int64
		shares                        []int64
	}{
		{"quarter", 17900, 32000, 300, 0, []int64{10667, 10667, 10666}},
		{"month", 6600, 13300, 1500, 0, []int64{13300}},
	} {
		t.Run(tc.cycle, func(t *testing.T) {
			f := newCanvasUpgradeFixture(t, tc.cycle, tc.base)
			ctx := t.Context()
			cfg, err := ReadCanvasProducts(ctx)
			require.NoError(t, err)
			for i := range cfg.Items {
				if cfg.Items[i].ID == "advanced" {
					cfg.Items[i].PeriodPoints = 300
				}
			}
			saved, err := SaveCanvasProducts(ctx, f.admin, cfg)
			require.NoError(t, err)
			f.revision = saved.Revision
			_, err = ApplyPoints(ctx, f.uid, f.uid, PointCommand{Canvas: true, Action: "debit", RequestKey: "used", TaskType: "image", TaskID: "image", Model: "demo", Amount: tc.used})
			require.NoError(t, err)
			o, payment := f.checkout(t, "advanced", tc.due)
			require.NoError(t, f.ConfirmPayment(ctx, payment))
			done, err := f.ReadCanvasOrder(ctx, f.uid, o.OrderID)
			require.NoError(t, err)
			d := done.UpgradeResult
			require.NotNil(t, d)
			assert.Zero(t, d.BonusPoints)
			assert.Equal(t, 1500-tc.used, d.ClearPoints)
			assert.Equal(t, tc.subscription, d.SubscriptionCents)
			assert.Equal(t, tc.shares, d.AllocationCents)
			assert.Empty(t, d.UnitPrice)
			bal, _, err := CanvasBalanceFor(ctx, f.uid)
			require.NoError(t, err)
			assert.Zero(t, bal.Member)
			f.now = f.now.AddDate(0, 0, 31)
			require.NoError(t, RecoverCanvasMemberships(ctx))
			if tc.cycle == "quarter" {
				// 第二期再次升到高级，前次本期的差价不能转摊到后续期。
				pro, pay := f.checkout(t, "pro", 73333)
				require.NotNil(t, pro.Quote.UpgradeDetail)
				assert.Equal(t, "532.99826400", pro.Quote.UpgradeDetail.BatchAmount)
				require.NoError(t, f.ConfirmPayment(ctx, pay))
				f.now = f.now.AddDate(0, 0, 31)
				require.NoError(t, RecoverCanvasMemberships(ctx))
			}
			var batches []PointBatch
			require.NoError(t, DB.Where("user_id=? AND source=?", f.uid, "member").Order("id").Find(&batches).Error)
			if tc.cycle == "month" {
				require.Len(t, batches, 1)
			} else {
				require.Len(t, batches, 4)
				assert.Equal(t, "0.55444444", batches[1].UnitPrice)
				assert.Equal(t, "0.03269928", batches[2].UnitPrice)
				assert.Equal(t, batches[2].PriceRatio, batches[3].PriceRatio)
				assert.EqualValues(t, 16300, batches[3].Remaining)
			}
		})
	}
}

// TestCanvasUpgradeLegacyPrice 旧订单没有全档价目时仍有本档的开通快照，可以按目标现价升档。
func TestCanvasUpgradeLegacyPrice(t *testing.T) {
	f := newCanvasUpgradeFixture(t, "quarter", 17900)
	ctx := t.Context()
	require.NoError(t, DB.Model(&canvasOrder{}).Where("user_id = ?", f.uid).
		Updates(map[string]any{"locked_prices": nil, "replaced_by_id": nil, "upgrade_from_id": nil}).Error)
	require.NoError(t, InitCanvasMembership())
	member, err := ReadCanvasMembership(ctx, f.uid)
	require.NoError(t, err)
	assert.Equal(t, "standard", member.PlanID)
	in := CanvasSelection{ID: "advanced", Kind: "plan", Cycle: "quarter"}
	quote, err := f.QuoteCanvasPurchase(ctx, f.uid, in)
	require.NoError(t, err)
	assert.EqualValues(t, 32000, quote.PayableCents)
	_, err = f.CreateOrder(ctx, f.uid, "missing_price", CanvasCheckout{CanvasSelection: in, Method: "test_scan", PayableCents: 32000})
	require.NoError(t, err)
	f.now = f.now.AddDate(0, 0, 31)
	require.NoError(t, RecoverCanvasMemberships(ctx))
	bal, _, err := CanvasBalanceFor(ctx, f.uid)
	require.NoError(t, err)
	assert.EqualValues(t, 1500, bal.Member)
}

// TestCanvasUpgradeRecovery 未结算的冻结不能当作消费，升档中断后整笔恢复且只发一次。
func TestCanvasUpgradeRecovery(t *testing.T) {
	f := newCanvasUpgradeFixture(t, "month", 6600)
	ctx := t.Context()
	o, payment := f.checkout(t, "advanced", 13300)
	held, err := ApplyPoints(ctx, f.uid, f.uid, PointCommand{Canvas: true, Action: "freeze", RequestKey: "hold", TaskType: "image", TaskID: "test_hold", Model: "demo", Amount: 600})
	require.NoError(t, err)
	_, err = f.QuoteCanvasPurchase(ctx, f.uid, CanvasSelection{ID: "advanced", Kind: "plan", Cycle: "month"})
	require.ErrorIs(t, err, ErrPointConflict)
	require.ErrorIs(t, f.ConfirmPayment(ctx, payment), ErrPointConflict)
	paid, err := f.ReadCanvasOrder(ctx, f.uid, o.OrderID)
	require.NoError(t, err)
	assert.Equal(t, "paid", paid.Status)
	assert.Nil(t, paid.UpgradeResult)
	_, err = ApplyPoints(ctx, f.uid, f.uid, PointCommand{Canvas: true, Action: "settle", RequestKey: "settle", DebitRecordID: held.Entry.ID, Amount: 500})
	require.NoError(t, err)
	// 原批转出后、新批写入前注入故障，保留收款，回滚转出。
	failure := errors.New("interrupted upgrade grant")
	require.NoError(t, DB.Callback().Create().Before("gorm:create").Register("shop:upgrade", func(tx *gorm.DB) {
		if tx.Statement.Table == "point_batch_info" {
			tx.AddError(failure)
		}
	}))
	err = RecoverCanvasPayments(ctx)
	require.NoError(t, DB.Callback().Create().Remove("shop:upgrade"))
	require.ErrorIs(t, err, failure)
	member, err := ReadCanvasMembership(ctx, f.uid)
	require.NoError(t, err)
	assert.Equal(t, "standard", member.PlanID)
	bal, _, err := CanvasBalanceFor(ctx, f.uid)
	require.NoError(t, err)
	assert.EqualValues(t, 1000, bal.Member)
	require.NoError(t, RecoverCanvasPayments(ctx))
	require.NoError(t, f.ConfirmPayment(ctx, payment))
	done, err := f.ReadCanvasOrder(ctx, f.uid, o.OrderID)
	require.NoError(t, err)
	require.NotNil(t, done.UpgradeResult)
	assert.EqualValues(t, 500, done.UpgradeResult.UsedPoints)
	bal, _, err = CanvasBalanceFor(ctx, f.uid)
	require.NoError(t, err)
	assert.EqualValues(t, 4100, bal.Member)
}

// TestCanvasUpgradePeriodCutoff 补差单不能跨期继续支付，跨期到达的旧单收款不得冲掉新一期余额。
func TestCanvasUpgradePeriodCutoff(t *testing.T) {
	f := newCanvasUpgradeFixture(t, "quarter", 17900)
	ctx := t.Context()
	end := f.now.AddDate(0, 0, 31)
	f.now = end.Add(-time.Second)
	o, payment := f.checkout(t, "advanced", 32000)
	assert.Equal(t, end.Unix(), o.ExpiresAt)
	f.now = end
	require.NoError(t, RecoverCanvasMemberships(ctx))
	require.NoError(t, f.ConfirmPayment(ctx, payment))
	review, err := f.ReadCanvasOrder(ctx, f.uid, o.OrderID)
	require.NoError(t, err)
	assert.Equal(t, "review", review.Status)
	member, err := ReadCanvasMembership(ctx, f.uid)
	require.NoError(t, err)
	assert.Equal(t, "standard", member.PlanID)
	bal, _, err := CanvasBalanceFor(ctx, f.uid)
	require.NoError(t, err)
	assert.EqualValues(t, 1500, bal.Member)
}

// TestCanvasUpgradeAfterDebit 已实扣的任务可跨升档失败。原批不复活，原单价的独立退回在下次升档时一起清零。
func TestCanvasUpgradeAfterDebit(t *testing.T) {
	f := newCanvasUpgradeFixture(t, "month", 6600)
	ctx := t.Context()
	require.NoError(t, prepareTables(&CompatRequest{}))
	row, started, err := BeginCompatRequest(ctx, CompatRequest{UserID: f.uid, TokenID: 123, ServiceID: ChannelServiceID, RequestHash: "video", Digest: "video", Kind: "video", Spec: "720p", Model: "wan3.0-video", Meter: &CanvasUsage{Output: 5}})
	require.NoError(t, err)
	require.True(t, started)
	o, payment := f.checkout(t, "advanced", 13300)
	require.NotNil(t, o.Quote.UpgradeDetail)
	require.EqualValues(t, 53, o.Quote.UpgradeDetail.UsedPoints)
	require.NoError(t, f.ConfirmPayment(ctx, payment))
	require.NoError(t, row.Finish("failed", 502, "", "", nil))
	bal, _, err := CanvasBalanceFor(ctx, f.uid)
	require.NoError(t, err)
	assert.EqualValues(t, 4600, bal.Member)
	var batches []PointBatch
	require.NoError(t, DB.Where("user_id=? AND source=?", f.uid, "member").Order("id").Find(&batches).Error)
	require.Len(t, batches, 3)
	assert.Equal(t, "cleared", batches[0].Status)
	assert.Equal(t, batches[0].UnitPrice, batches[2].UnitPrice)
	assert.Equal(t, "0.88000000", batches[0].Discount)
	assert.Equal(t, batches[0].Discount, batches[2].Discount)
	assert.Equal(t, batches[0].ExpiresAt, batches[2].ExpiresAt)
	assert.EqualValues(t, 53, batches[2].Remaining)
	pro, next := f.checkout(t, "pro", 45000)
	require.NotNil(t, pro.Quote.UpgradeDetail)
	assert.Zero(t, pro.Quote.UpgradeDetail.UsedPoints)
	assert.EqualValues(t, 4600, pro.Quote.UpgradeDetail.ClearPoints)
	require.NoError(t, f.ConfirmPayment(ctx, next))
	bal, _, err = CanvasBalanceFor(ctx, f.uid)
	require.NoError(t, err)
	assert.EqualValues(t, 16300, bal.Member)
	require.NoError(t, DB.Where("user_id=? AND source=?", f.uid, "member").Order("id").Find(&batches).Error)
	require.Len(t, batches, 4)
	for _, b := range batches[:3] {
		assert.Zero(t, b.Remaining)
		assert.Equal(t, "cleared", b.Status)
	}
}

// TestCanvasUpgradeSevenPeriods 对照管理端文档 569 元升 1000 元示例。支付前再次改价不追溯订单。
func TestCanvasUpgradeSevenPeriods(t *testing.T) {
	f := newCanvasUpgradeFixture(t, "year", 56900)
	ctx := t.Context()
	f.now = f.now.AddDate(0, 0, 5*31)
	cfg, err := ReadCanvasProducts(ctx)
	require.NoError(t, err)
	for i, p := range cfg.Items {
		if p.ID == "advanced" && p.Cycle == "year" {
			cfg.Items[i].PriceCents = 100000
		}
	}
	cfg, err = SaveCanvasProducts(ctx, f.admin, cfg)
	require.NoError(t, err)
	f.revision = cfg.Revision
	o, payment := f.checkout(t, "advanced", 25142)
	d := o.Quote.UpgradeDetail
	require.NotNil(t, d)
	assert.Equal(t, "35.92", d.PeriodDifference)
	assert.Equal(t, []string{"35.91714286", "35.91714286", "35.91714286", "35.91714286", "35.91714286", "35.91714286", "35.91714284"}, d.AllocationAmounts)
	for i, p := range cfg.Items {
		if p.ID == "advanced" && p.Cycle == "year" {
			cfg.Items[i].PriceCents = 119900
		}
	}
	_, err = SaveCanvasProducts(ctx, f.admin, cfg)
	require.NoError(t, err)
	require.NoError(t, f.ConfirmPayment(ctx, payment))
	done, err := f.ReadCanvasOrder(ctx, f.uid, o.OrderID)
	require.NoError(t, err)
	assert.Equal(t, "fulfilled", done.Status)
	require.NotNil(t, done.UpgradeResult)
	assert.Equal(t, d.AllocationAmounts, done.UpgradeResult.AllocationAmounts)
	m, err := ReadCanvasMembership(ctx, f.uid)
	require.NoError(t, err)
	assert.EqualValues(t, 100000, m.PriceCents)
	assert.EqualValues(t, 6, m.Period)
}

// TestCanvasUpgradeHistoricalTerm 旧合同升级仍按原始开通日发放，重复迁移从原始报价恢复检索列。
func TestCanvasUpgradeHistoricalTerm(t *testing.T) {
	f := newCanvasUpgradeFixture(t, "quarter", 17900)
	ctx := t.Context()
	_, o, err := canvasMembership(DB, f.uid, f.now.Unix())
	require.NoError(t, err)
	v, err := o.view()
	require.NoError(t, err)
	v.Quote.Offer.Days = 92
	raw, err := common.Marshal(v.Quote)
	require.NoError(t, err)
	end := f.now.AddDate(0, 0, 92).Unix()
	require.NoError(t, DB.Model(&o).Updates(map[string]any{"cycle": nil, "product_name": nil, "quote_snapshot": string(raw), "membership_end": end}).Error)
	for range 2 {
		require.NoError(t, InitCanvasMembership())
	}
	matches, err := CanvasMembers(ctx, CanvasShopFilter{Cycle: "quarter", Name: "标准", Username: "shop_user"})
	require.NoError(t, err)
	require.Len(t, matches.Items, 1)
	assert.Equal(t, end, matches.Items[0].Membership.ExpiresAt)
	_, fact := f.checkout(t, "advanced", 32000)
	require.NoError(t, f.ConfirmPayment(ctx, fact))
	f.now = f.now.AddDate(0, 0, 31)
	require.NoError(t, RecoverCanvasMemberships(ctx))
	member, err := ReadCanvasMembership(ctx, f.uid)
	require.NoError(t, err)
	assert.EqualValues(t, 2, member.Period)
	assert.Equal(t, end, member.ExpiresAt)
	assert.Equal(t, f.now.AddDate(0, 0, 31).Unix(), member.PeriodEnd)
}
