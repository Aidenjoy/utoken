package service

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 钱包两行全部读原始数据：已消耗看 logs.test_quota 净额，剩余看 users.quota /
// users.test_quota 两个子池，累计入账由「已消耗 + 剩余」推出。
// 这里守住三条对外承诺：每行累计入账 = 已消耗 + 剩余、两行剩余之和恒等于钱包余额、
// 两行已消耗之和恒等于钱包消耗。
func TestAllocateWalletFunding(t *testing.T) {
	cases := []struct {
		name              string
		in                walletFundingInput
		wantRechargeGrant int
		wantRechargeUsed  int
		wantRechargeLeft  int
		wantTestGrant     int
		wantTestUsed      int
		wantTestLeft      int
		wantWalletUsed    int
	}{
		{
			name: "no test consumption puts all usage on recharge",
			in: walletFundingInput{
				WalletBalance: 700,
				UsedQuota:     300,
			},
			wantRechargeGrant: 1000,
			wantRechargeUsed:  300,
			wantRechargeLeft:  700,
			wantTestGrant:     0,
			wantTestUsed:      0,
			wantTestLeft:      0,
			wantWalletUsed:    300,
		},
		{
			name: "test usage comes from log column regardless of grant",
			in: walletFundingInput{
				WalletBalance:      1500,
				TestQuotaRemaining: 500,
				UsedQuota:          500,
				TestQuotaUsed:      500,
			},
			wantRechargeGrant: 1000,
			wantRechargeUsed:  0,
			wantRechargeLeft:  1000,
			wantTestGrant:     1000,
			wantTestUsed:      500,
			wantTestLeft:      500,
			wantWalletUsed:    500,
		},
		{
			name: "mixed row splits by the recorded test amount",
			in: walletFundingInput{
				WalletBalance:      400,
				TestQuotaRemaining: 0,
				UsedQuota:          800,
				TestQuotaUsed:      200,
			},
			wantRechargeGrant: 1000,
			wantRechargeUsed:  600,
			wantRechargeLeft:  400,
			wantTestGrant:     200,
			wantTestUsed:      200,
			wantTestLeft:      0,
			wantWalletUsed:    800,
		},
		{
			name: "coupon consumption is excluded from wallet usage",
			in: walletFundingInput{
				WalletBalance:      900,
				TestQuotaRemaining: 200,
				UsedQuota:          600,
				CouponQuotaUsed:    500,
				TestQuotaUsed:      100,
			},
			wantRechargeGrant: 700,
			wantRechargeUsed:  0,
			wantRechargeLeft:  700,
			wantTestGrant:     300,
			wantTestUsed:      100,
			wantTestLeft:      200,
			wantWalletUsed:    100,
		},
		{
			name: "inflow without any ledger record still shows as granted",
			in: walletFundingInput{
				WalletBalance:      93310471,
				TestQuotaRemaining: 89810471,
				UsedQuota:          656689529,
				TestQuotaUsed:      656689529,
			},
			wantRechargeGrant: 3500000,
			wantRechargeUsed:  0,
			wantRechargeLeft:  3500000,
			wantTestGrant:     746500000,
			wantTestUsed:      656689529,
			wantTestLeft:      89810471,
			wantWalletUsed:    656689529,
		},
		{
			name: "recorded test usage beyond wallet usage is clamped",
			in: walletFundingInput{
				WalletBalance:      0,
				TestQuotaRemaining: 0,
				UsedQuota:          900,
				TestQuotaUsed:      2000,
			},
			wantRechargeGrant: 0,
			wantRechargeUsed:  0,
			wantRechargeLeft:  0,
			wantTestGrant:     900,
			wantTestUsed:      900,
			wantTestLeft:      0,
			wantWalletUsed:    900,
		},
		{
			name: "test pool above wallet balance is clamped to keep the invariant",
			in: walletFundingInput{
				WalletBalance:      300,
				TestQuotaRemaining: 900,
			},
			wantRechargeGrant: 0,
			wantRechargeUsed:  0,
			wantRechargeLeft:  0,
			wantTestGrant:     300,
			wantTestUsed:      0,
			wantTestLeft:      300,
			wantWalletUsed:    0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := allocateWalletFunding(tc.in)
			assert.Equal(t, tc.wantRechargeGrant, got.Recharge.Granted)
			assert.Equal(t, tc.wantRechargeUsed, got.Recharge.Used)
			assert.Equal(t, tc.wantRechargeLeft, got.Recharge.Remaining)
			assert.Equal(t, tc.wantTestGrant, got.Test.Granted)
			assert.Equal(t, tc.wantTestUsed, got.Test.Used)
			assert.Equal(t, tc.wantTestLeft, got.Test.Remaining)
			assert.Equal(t, tc.wantWalletUsed, got.Recharge.Used+got.Test.Used)
			// 每行累计入账 = 已消耗 + 剩余。
			assert.Equal(t, got.Recharge.Used+got.Recharge.Remaining, got.Recharge.Granted)
			assert.Equal(t, got.Test.Used+got.Test.Remaining, got.Test.Granted)
			// 两行剩余直接读子池余额：之和恒等于钱包余额。
			assert.Equal(t, tc.in.WalletBalance, got.Recharge.Remaining+got.Test.Remaining)
			assert.GreaterOrEqual(t, got.Recharge.Remaining, 0)
			assert.GreaterOrEqual(t, got.Test.Remaining, 0)
			assert.GreaterOrEqual(t, got.Recharge.Used, 0)
			assert.GreaterOrEqual(t, got.Test.Used, 0)
		})
	}
}

// 券行自身也要平账：发放 = 已扣减 + 可用 + 过期作废 + 撤销作废。
func TestAllocateWalletFundingCouponRow(t *testing.T) {
	in := walletFundingInput{
		WalletBalance: 100,
		Coupon: model.UserCouponSummary{
			GrantedQuota:  1000,
			UsedQuota:     400,
			UsableQuota:   350,
			ExpiredQuota:  200,
			RevokedQuota:  50,
			UsableCount:   2,
			TotalCount:    5,
			NextExpiresAt: 1893456000,
		},
		Requests: model.UserConsumeRequests{Recharge: 1, Test: 2, Coupon: 4, Subscription: 3},
	}
	got := allocateWalletFunding(in)
	require.Equal(t, 1000, got.Coupon.Granted)
	assert.Equal(t, 400, got.Coupon.Used)
	assert.Equal(t, 350, got.Coupon.Remaining)
	assert.Equal(t, 4, got.Coupon.Requests)
	assert.Equal(t, int64(1893456000), got.Coupon.NextExpiresAt)
	assert.Equal(t, got.Coupon.Granted,
		got.Coupon.Used+got.Coupon.Remaining+got.Coupon.ExpiredQuota+got.Coupon.RevokedQuota)
	// 券消耗不进入钱包两行
	assert.Equal(t, 0, got.Recharge.Used)
	assert.Equal(t, 0, got.Test.Used)
}

// 三行次数与套餐次数之和恒等于总请求数：底部总数与各行同源，不会出现行之和超出总数。
func TestAllocateWalletFundingRequestSplit(t *testing.T) {
	in := walletFundingInput{
		WalletBalance: 1000,
		UsedQuota:     200,
		Requests:      model.UserConsumeRequests{Recharge: 44, Test: 1069, Coupon: 3, Subscription: 2},
	}
	got := allocateWalletFunding(in)
	assert.Equal(t, 44, got.Recharge.Requests)
	assert.Equal(t, 1069, got.Test.Requests)
	assert.Equal(t, 3, got.Coupon.Requests)
	assert.Equal(t, 2, got.SubscriptionRequestCount)
	assert.Equal(t, 1118, got.RequestCount)
	assert.Equal(t, got.RequestCount,
		got.Recharge.Requests+got.Test.Requests+got.Coupon.Requests+got.SubscriptionRequestCount)
}

// 两个汇总相加后三条承诺必须继续成立：每行累计入账 = 已消耗 + 剩余、
// 两行剩余之和 = 钱包余额、底部请求数 = 三行 + 套餐；券的最近到期时间取非零最小值。
func TestAddWalletFundingPreservesInvariants(t *testing.T) {
	first := allocateWalletFunding(walletFundingInput{
		WalletBalance:      400,
		TestQuotaRemaining: 100,
		UsedQuota:          800,
		CouponQuotaUsed:    200,
		TestQuotaUsed:      120,
		Requests:           model.UserConsumeRequests{Recharge: 2, Test: 3, Coupon: 1, Subscription: 1},
		Coupon: model.UserCouponSummary{
			GrantedQuota: 1000, UsedQuota: 200, UsableQuota: 500, ExpiredQuota: 300,
			RevokedQuota: 0, UsableCount: 2, TotalCount: 4, ExpiredCount: 1, NextExpiresAt: 1893456000,
		},
	})
	second := allocateWalletFunding(walletFundingInput{
		WalletBalance:      300,
		TestQuotaRemaining: 900,
		UsedQuota:          100,
		TestQuotaUsed:      500,
		Requests:           model.UserConsumeRequests{Recharge: 1, Test: 1},
		Coupon: model.UserCouponSummary{
			GrantedQuota: 400, UsedQuota: 100, UsableQuota: 300,
			UsableCount: 1, TotalCount: 1, NextExpiresAt: 1890000000,
		},
	})

	var total WalletFundingSummary
	addWalletFunding(&total, first)
	addWalletFunding(&total, second)

	assert.Equal(t, first.Recharge.Granted+second.Recharge.Granted, total.Recharge.Granted)
	assert.Equal(t, total.Recharge.Used+total.Recharge.Remaining, total.Recharge.Granted)
	assert.Equal(t, total.Test.Used+total.Test.Remaining, total.Test.Granted)
	assert.Equal(t, first.WalletBalance+second.WalletBalance, total.Recharge.Remaining+total.Test.Remaining)
	assert.Equal(t, total.WalletBalance, total.Recharge.Remaining+total.Test.Remaining)
	assert.Equal(t, first.RequestCount+second.RequestCount, total.RequestCount)
	assert.Equal(t, total.RequestCount,
		total.Recharge.Requests+total.Test.Requests+total.Coupon.Requests+total.SubscriptionRequestCount)
	assert.Equal(t, first.Coupon.Granted+second.Coupon.Granted, total.Coupon.Granted)
	assert.Equal(t, int64(1890000000), total.Coupon.NextExpiresAt, "取非零最小值")
}

// 全部用户合计必须逐字段等于逐人结果之和。
// 钳制不可加：先把输入加总再分配一次会与逐人相加不一致，所以实现必须逐人分配后相加。
func TestAllUsersSummaryEqualsSumOfPerUser(t *testing.T) {
	require.NoError(t, model.DB.AutoMigrate(&model.Coupon{}))
	t.Cleanup(func() {
		model.DB.Exec("DELETE FROM users WHERE id IN (9001, 9002)")
		model.DB.Exec("DELETE FROM coupons WHERE user_id IN (9001, 9002)")
		model.LOG_DB.Exec("DELETE FROM logs WHERE user_id IN (9001, 9002)")
	})
	// 用户 9001：正常混合扣减，剩余里测试额度与余额都有。
	require.NoError(t, model.DB.Create(&model.User{
		Id: 9001, Username: "funding_all_a", AffCode: "funding-all-a",
		Quota: 400, TestQuota: 100, UsedQuota: 800, CouponQuotaUsed: 200,
		IdentityTag: model.IdentityTagEmployee,
	}).Error)
	// 用户 9002：脏数据——测试额度已消耗超过钱包消耗、测试池大于余额，全靠钳制兜底。
	require.NoError(t, model.DB.Create(&model.User{
		Id: 9002, Username: "funding_all_b", AffCode: "funding-all-b",
		Quota: 300, TestQuota: 900, UsedQuota: 100,
		IdentityTag: model.IdentityTagCustomerTrial,
	}).Error)

	now := common.GetTimestamp()
	seedLog := func(userId int, logType int, quota int, subscriptionQuota int, fundingSource string, testQuota int, balanceQuota int) {
		t.Helper()
		require.NoError(t, model.LOG_DB.Create(&model.Log{
			UserId: userId, Type: logType, CreatedAt: now, Quota: quota,
			SubscriptionQuota: subscriptionQuota, FundingSource: fundingSource,
			TestQuota: testQuota, BalanceQuota: balanceQuota,
		}).Error)
	}
	seedLog(9001, model.LogTypeConsume, 300, 0, model.FundingSourceMixed, 120, 180)
	seedLog(9001, model.LogTypeConsume, 200, 0, model.FundingSourceTestQuota, 200, 0)
	seedLog(9001, model.LogTypeConsume, 100, 0, model.FundingSourceBalance, 0, 100)
	seedLog(9001, model.LogTypeConsume, 200, 0, model.FundingSourceCoupon, 0, 0)
	seedLog(9001, model.LogTypeConsume, 0, 100, model.FundingSourceSubscription, 0, 0)
	seedLog(9001, model.LogTypeRefund, 100, 0, model.FundingSourceMixed, 50, 50)
	// 不落任何一行的行：企业池、渠道测试、未计费。
	seedLog(9001, model.LogTypeConsume, 100, 0, model.FundingSourceOrganization, 100, 0)
	seedLog(9001, model.LogTypeConsume, 100, 0, model.FundingSourceChannelTest, 0, 0)
	seedLog(9001, model.LogTypeConsume, 0, 0, model.FundingSourceBalance, 0, 0)
	seedLog(9002, model.LogTypeConsume, 100, 0, model.FundingSourceTestQuota, 500, 0)
	require.NoError(t, model.DB.Create(&model.Coupon{
		UserId: 9001, AmountTotal: 1000, AmountUsed: 200, Status: model.CouponStatusActive, ExpiresAt: now + 3600,
	}).Error)
	require.NoError(t, model.DB.Create(&model.Coupon{
		UserId: 9001, AmountTotal: 300, AmountUsed: 100, Status: model.CouponStatusActive, ExpiresAt: now - 10,
	}).Error)
	require.NoError(t, model.DB.Create(&model.Coupon{
		UserId: 9002, AmountTotal: 400, AmountUsed: 0, Status: model.CouponStatusRevoked, ExpiresAt: now + 7200,
	}).Error)

	all, err := GetAllUsersWalletFundingSummary()
	require.NoError(t, err)

	var want WalletFundingSummary
	perIdentityTest := map[string]WalletFundingBucket{}
	for _, id := range []int{9001, 9002} {
		user, err := model.GetUserById(id, false)
		require.NoError(t, err)
		perUser := GetOperationsWalletFundingSummary(user)
		addWalletFunding(&want, perUser)
		perIdentityTest[model.NormalizeIdentityTag(user.IdentityTag)] = perUser.Test
	}
	totals := all
	totals.TestByIdentity = nil
	assert.Equal(t, want, totals)

	// 身份子行按固定顺序零值输出（未分类在末尾），每行等于该身份用户的测试额度行，
	// 因此子行之和恒等于测试额度行。
	identities := make([]string, 0, len(all.TestByIdentity))
	identitySum := WalletFundingBucket{}
	for _, bucket := range all.TestByIdentity {
		identities = append(identities, bucket.Identity)
		assert.Equal(t, perIdentityTest[bucket.Identity], bucket.WalletFundingBucket)
		identitySum.Granted += bucket.Granted
		identitySum.Used += bucket.Used
		identitySum.Remaining += bucket.Remaining
		identitySum.Requests += bucket.Requests
	}
	assert.Equal(t, model.IdentityTagOrder(), identities)
	assert.Equal(t, all.Test, identitySum)

	assert.Equal(t, all.Recharge.Used+all.Recharge.Remaining, all.Recharge.Granted)
	assert.Equal(t, all.Test.Used+all.Test.Remaining, all.Test.Granted)
	assert.Equal(t, all.WalletBalance, all.Recharge.Remaining+all.Test.Remaining)
	assert.Equal(t, all.RequestCount,
		all.Recharge.Requests+all.Test.Requests+all.Coupon.Requests+all.SubscriptionRequestCount)
}

// 本人钱包页不返回身份拆分：身份口径是内部成本分类，不能随钱包接口下发。
func TestSelfWalletSummaryOmitsIdentityBreakdown(t *testing.T) {
	require.NoError(t, model.DB.AutoMigrate(&model.Coupon{}))
	t.Cleanup(func() { model.DB.Exec("DELETE FROM users WHERE id = 9003") })
	require.NoError(t, model.DB.Create(&model.User{
		Id: 9003, Username: "funding_self", AffCode: "funding-self",
		Quota: 400, TestQuota: 100, UsedQuota: 200, IdentityTag: model.IdentityTagTester,
	}).Error)

	user, err := model.GetUserById(9003, false)
	require.NoError(t, err)
	assert.Nil(t, GetWalletFundingSummary(user).TestByIdentity)
}
