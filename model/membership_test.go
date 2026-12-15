package model

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func memberFixtureOrder(uid int) PaymentOrder {
	r := ProductRule{Kind: "member", Name: "Test", Level: "test", Price: 100, Currency: "CNY", Scope: "image", Cycle: "month", Grant: "once", Points: 60, PointDays: 30, Rate: 3333, Jobs: 1}
	return PaymentOrder{PointAudit: pointAudit("system"), UserID: uid, ProductID: 1, Amount: r.Price, Kind: r.Kind, PaidAt: time.Now().Unix(), Terms: ConfigJSON[ProductRule]{Data: r}}
}

// 月底、闰年与短月后日期恢复，时区固定为中国标准时间。
func TestMemberAnniversary(t *testing.T) {
	start := time.Date(2024, 1, 31, 23, 59, 58, 0, billingZone)
	assert.Equal(t, "2024-02-29 23:59:58", memberMonth(start, 1).Format(time.DateTime))
	assert.Equal(t, "2024-03-31 23:59:58", memberMonth(start, 2).Format(time.DateTime))
	assert.Equal(t, "2025-02-28 23:59:58", memberMonth(start, 13).Format(time.DateTime))
}

func TestMemberGrantsAndRenewal(t *testing.T) {
	_, u, _ := activityFixture(t)
	require.NoError(t, InitCommerce())
	ctx := t.Context()
	o := memberFixtureOrder(u.Id)
	o.PaidAt -= 86400*3 + 60
	o.Terms.Data.Grant = "days"
	o.Terms.Data.Interval = 2
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return activateMember(tx, o, false) }))
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return activateMember(tx, o, false) }))
	var first UserMembership
	require.NoError(t, DB.Where("payment_order_id=?", o.ID).First(&first).Error)
	assert.Equal(t, o.PaidAt+86400*2, first.NextGrant)
	next := memberFixtureOrder(u.Id)
	next.Terms.Data.Level = "other"
	assert.False(t, canBuyMember(DB, u.Id, next.Terms.Data))
	require.ErrorIs(t, DB.Transaction(func(tx *gorm.DB) error { return activateMember(tx, next, false) }), ErrReview)
	next.Terms.Data.Level = first.Level
	next.Terms.Data.Points = 150
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return activateMember(tx, next, false) }))
	var renewal UserMembership
	require.NoError(t, DB.Where("payment_order_id=?", next.ID).First(&renewal).Error)
	assert.Equal(t, "renewal", renewal.Origin)
	assert.Equal(t, first.End, renewal.Start)
	assert.Equal(t, first.End, renewal.NextGrant)
	require.ErrorIs(t, DB.Transaction(func(tx *gorm.DB) error { return revokeMember(tx, o.ID, false) }), ErrReview)
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- RunMembership(ctx) }()
	}
	firstRun, secondRun := <-results, <-results
	require.NoError(t, firstRun)
	require.NoError(t, secondRun)
	var grants []MemberGrant
	require.NoError(t, DB.Where("user_id=?", u.Id).Order("due").Find(&grants).Error)
	require.Len(t, grants, 2)
	assert.Equal(t, o.PaidAt+86400*2, grants[1].Due)
	assert.Equal(t, o.PaidAt+86400*32, grants[1].ExpiresAt)
	assert.EqualValues(t, 60, grants[1].Amount)
	balance, err := ApplyPoints(ctx, u.Id, u.Id, PointCommand{Action: "balance"})
	require.NoError(t, err)
	assert.EqualValues(t, 120, balance.Balance)
	current, err := memberAt(DB, u.Id, first.End)
	require.NoError(t, err)
	assert.Equal(t, renewal.ID, current.ID)
	expired, err := memberAt(DB, u.Id, renewal.End)
	require.NoError(t, err)
	assert.Zero(t, expired.ID)
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return revokeMember(tx, next.ID, false) }))
	current, err = memberAt(DB, u.Id, first.End)
	require.NoError(t, err)
	assert.Zero(t, current.ID)
}

func TestMemberQuoteAndUsage(t *testing.T) {
	root, u, in := billingFixture(t)
	ctx := t.Context()
	require.NoError(t, InitCommerce())
	in.Revision = 1
	in.RequestID += "private"
	in.Price.MemberOnly = true
	in.Price.DailyCost = 100
	require.NoError(t, SaveBilling(ctx, root, "price", in))
	// 回环 MySQL 中其他用例的价格仍可公开，只检查本例创建的规格。
	target := func(p BillingOffer) bool { return p.Code == in.Price.Code }
	offers, err := BillingOffers(ctx, u.Id)
	require.NoError(t, err)
	assert.False(t, slices.ContainsFunc(offers, target))
	req := ConsumeRequest{Code: in.Price.Code, RequestID: "submit", Prompt: "test", Quantity: 1}
	_, _, err = ReserveConsumption(ctx, u.Id, req, false)
	require.ErrorIs(t, err, ErrBilling)
	o := memberFixtureOrder(u.Id)
	o.Terms.Data.Models = []string{in.Price.Model}
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return activateMember(tx, o, true) }))
	offers, err = BillingOffers(ctx, u.Id)
	require.NoError(t, err)
	require.True(t, slices.ContainsFunc(offers, target))
	q, _, err := ReserveConsumption(ctx, u.Id, req, false)
	require.NoError(t, err)
	assert.EqualValues(t, 20, q.Original)
	assert.EqualValues(t, 7, q.Points)
	req.Quote = q.Quote
	_, order, err := ReserveConsumption(ctx, u.Id, req, true)
	require.NoError(t, err)
	assert.EqualValues(t, 7, order.Points)
	assert.EqualValues(t, 20, order.Member.Data.Original)
	assert.Equal(t, 3333, order.Member.Data.Rate)
	assert.EqualValues(t, 2, order.Terms.Data.Revision)
	req.RequestID = "second"
	_, _, err = ReserveConsumption(ctx, u.Id, req, false)
	require.ErrorIs(t, err, ErrCapacity)
	require.ErrorIs(t, DB.Transaction(func(tx *gorm.DB) error { return revokeMember(tx, o.ID, true) }), ErrReview)
	require.NoError(t, DB.Model(&UserMembership{}).Where("payment_order_id=?", o.ID).Update("ends_at", time.Now().Unix()).Error)
	offers, err = BillingOffers(ctx, u.Id)
	require.NoError(t, err)
	assert.False(t, slices.ContainsFunc(offers, target))
	req.RequestID = "submit"
	_, existing, err := ReserveConsumption(ctx, u.Id, req, true)
	require.NoError(t, err)
	assert.Equal(t, order.ID, existing.ID)
	assert.Equal(t, order.Member, existing.Member)
	// 回环 MySQL 多用例共用全局领取队列，验证历史快照后正常取消本人尚未派发的任务。
	require.NoError(t, DecideOrder(ctx, u, "cancel", OrderDecision{ID: order.ID, RequestID: in.Price.Code + "end", Reason: "finish fixture", Confirm: true}))
}

func TestMemberExclusiveActivity(t *testing.T) {
	root, u, _ := activityFixture(t)
	require.NoError(t, InitCommerce())
	in := activityDraft()
	in.Rule.MemberOnly = true
	a := publishRule(t, root, in)
	ctx := t.Context()
	f := ActivityFact{Kind: "USER_CHECK_IN", Source: "user", Object: "free", UserID: u.Id, At: time.Now()}
	e, err := CaptureActivity(ctx, f)
	require.NoError(t, err)
	assert.Empty(t, e.Snapshots.Data)
	o := memberFixtureOrder(u.Id)
	o.Terms.Data.Activities = []string{a.Code}
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return activateMember(tx, o, true) }))
	f.Object = "member"
	f.At = time.Now()
	e, err = CaptureActivity(ctx, f)
	require.NoError(t, err)
	require.Len(t, e.Snapshots.Data, 1)
	require.NoError(t, ProcessActivityEvent(ctx, e.ID))
	var w Reward
	require.NoError(t, DB.Where("activity_id=? AND user_id=?", a.ID, u.Id).First(&w).Error)
	assert.Equal(t, in.Rule.Amount, w.Amount)
	require.ErrorIs(t, DB.Transaction(func(tx *gorm.DB) error { return revokeMember(tx, o.ID, true) }), ErrReview)
}

// 首充、金额门槛、套餐赠送叠加策略及退款与异步消费的先后次序。
func TestMemberPaidEvents(t *testing.T) {
	root, u, _ := activityFixture(t)
	require.NoError(t, InitCommerce())
	in := activityDraft()
	in.Rule.Kind = "first_recharge"
	in.Rule.Category = "payment"
	in.Rule.UserTotal = 100
	in.Rule.Threshold = 100
	a := publishRule(t, root, in)
	ctx := t.Context()
	for i, c := range []struct {
		amount, bonus       int64
		first, cancel, wins bool
	}{
		{99, 0, true, false, false}, {100, 1, true, false, false}, {100, 0, false, false, false}, {100, 0, true, true, false}, {100, 0, true, false, true},
	} {
		o := memberFixtureOrder(u.Id)
		o.Terms.Data.Kind = "recharge"
		o.First = true
		o.FirstRecharge = c.first
		o.Amount = c.amount
		o.Terms.Data.Bonus = c.bonus
		require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
			if err := enqueuePaidEvents(tx, o); err != nil {
				return err
			}
			return enqueuePaidEvents(tx, o)
		}))
		var events []ActivityEvent
		require.NoError(t, DB.Where("source=? AND object=?", "commerce", fmt.Sprint(o.ID)).Find(&events).Error)
		require.Len(t, events, 3)
		if c.cancel {
			require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return allowEventRefund(tx, o.ID) }))
		}
		for _, e := range events {
			require.NoError(t, ProcessActivityEvent(ctx, e.ID))
		}
		var rewards []Reward
		require.NoError(t, DB.Where("activity_id=?", a.ID).Find(&rewards).Error)
		if c.wins {
			require.Len(t, rewards, 1)
			require.ErrorIs(t, DB.Transaction(func(tx *gorm.DB) error { return allowEventRefund(tx, o.ID) }), ErrReview)
		} else {
			assert.Empty(t, rewards, "case %d", i)
		}
	}
}

// 旧订单没有会员快照。未提交报价跨越开通或到期边界时需要用户重新确认。
func TestMemberQuoteBoundary(t *testing.T) {
	_, u, in := billingFixture(t)
	require.NoError(t, InitCommerce())
	ctx := t.Context()
	_, err := ApplyPoints(ctx, u.Id, u.Id, PointCommand{Action: "grant", Amount: 40, RequestKey: "original"})
	require.NoError(t, err)
	req := ConsumeRequest{Code: in.Price.Code, RequestID: "free", Prompt: "test", Quantity: 1}
	free, _, err := ReserveConsumption(ctx, u.Id, req, false)
	require.NoError(t, err)
	req.Quote = free.Quote
	assert.EqualValues(t, 20, free.Points)
	o := memberFixtureOrder(u.Id)
	o.Terms.Data.Points = 0
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return activateMember(tx, o, true) }))
	_, _, err = ReserveConsumption(ctx, u.Id, req, true)
	require.ErrorIs(t, err, ErrQuote)
	reduced, _, err := ReserveConsumption(ctx, u.Id, req, false)
	require.NoError(t, err)
	assert.EqualValues(t, 7, reduced.Points)
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return revokeMember(tx, o.ID, true) }))
	req.Quote = reduced.Quote
	_, _, err = ReserveConsumption(ctx, u.Id, req, true)
	require.ErrorIs(t, err, ErrQuote)
	req.Quote = free.Quote
	_, order, err := ReserveConsumption(ctx, u.Id, req, true)
	require.NoError(t, err)
	require.NoError(t, DB.Model(&order).UpdateColumn("member", nil).Error)
	var old ConsumeOrder
	require.NoError(t, DB.First(&old, order.ID).Error)
	assert.Equal(t, free.Points, old.Points)
	assert.Zero(t, old.Member.Data.UserMembershipID)
	// 回环 MySQL 多用例共用全局领取队列，验证历史快照后正常取消本人尚未派发的任务。
	require.NoError(t, DecideOrder(ctx, u, "cancel", OrderDecision{ID: order.ID, RequestID: in.Price.Code + "end", Reason: "finish fixture", Confirm: true}))
}

// 模拟服务停机跨过月度发放点。已过期的首笔不能顺延，合法补发仍要去重。
func TestMemberMonthlyRecovery(t *testing.T) {
	_, u, _ := activityFixture(t)
	require.NoError(t, InitCommerce())
	ctx := t.Context()
	o := memberFixtureOrder(u.Id)
	o.Terms.Data.Cycle = "quarter"
	o.Terms.Data.Grant = "monthly"
	o.Terms.Data.PointDays = 14
	o.PaidAt -= 35 * 86400
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return activateMember(tx, o, false) }))
	require.NoError(t, RunMembership(ctx))
	require.NoError(t, RunMembership(ctx))
	var grants []MemberGrant
	require.NoError(t, DB.Where("payment_order_id=?", o.ID).Order("due").Find(&grants).Error)
	require.Len(t, grants, 2)
	assert.Equal(t, "expired", grants[0].Status)
	assert.Zero(t, grants[0].PointRecordID)
	assert.Equal(t, "granted", grants[1].Status)
	var batch PointBatch
	require.NoError(t, DB.Where("user_id=? AND payment_order_id=? AND point_record_id=?", u.Id, o.ID, grants[1].PointRecordID).First(&batch).Error)
	assert.Equal(t, "member", batch.Source)
	assert.Equal(t, "image", batch.Scope)
	assert.Equal(t, o.Terms.Data.Points, batch.Remaining)
	var member UserMembership
	require.NoError(t, DB.Where("payment_order_id=?", o.ID).First(&member).Error)
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return member.issueGrant(tx, member.End) }))
	assert.Zero(t, member.NextGrant)
	balance, err := ApplyPoints(ctx, u.Id, u.Id, PointCommand{Action: "balance"})
	require.NoError(t, err)
	assert.EqualValues(t, 60, balance.Balance)
}
