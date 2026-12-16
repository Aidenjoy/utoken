package service

import (
	"testing"

	"github.com/QuantumNous/new-api/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 钱包只有一个资金池，三行视图靠「先扣测试、后扣充值」推算。
// 这里守住两条对外承诺：分摊顺序，以及「两行剩余 + 其他变动 = 真实余额」的对账恒等式。
func TestAllocateWalletFunding(t *testing.T) {
	cases := []struct {
		name              string
		in                walletFundingInput
		wantRechargeUsed  int64
		wantRechargeLeft  int64
		wantTestUsed      int64
		wantTestLeft      int64
		wantOtherDelta    int64
		wantWalletUsed    int64
		wantRechargeGrant int64
	}{
		{
			name: "no test grant puts all consumption on recharge",
			in: walletFundingInput{
				WalletBalance: 700,
				UsedQuota:     300,
				Recharge:      model.UserRechargeInflow{OnlineQuota: 1000},
			},
			wantRechargeUsed:  300,
			wantRechargeLeft:  700,
			wantTestUsed:      0,
			wantTestLeft:      0,
			wantOtherDelta:    0,
			wantWalletUsed:    300,
			wantRechargeGrant: 1000,
		},
		{
			name: "test grant covers consumption so recharge stays untouched",
			in: walletFundingInput{
				WalletBalance: 1500,
				UsedQuota:     500,
				Recharge:      model.UserRechargeInflow{OnlineQuota: 1000},
				Adjust:        model.UserQuotaAdjustment{TestQuota: 1000},
			},
			wantRechargeUsed:  0,
			wantRechargeLeft:  1000,
			wantTestUsed:      500,
			wantTestLeft:      500,
			wantOtherDelta:    0,
			wantWalletUsed:    500,
			wantRechargeGrant: 1000,
		},
		{
			name: "test grant exhausted then recharge is charged",
			in: walletFundingInput{
				WalletBalance: 400,
				UsedQuota:     800,
				Recharge:      model.UserRechargeInflow{OnlineQuota: 1000},
				Adjust:        model.UserQuotaAdjustment{TestQuota: 200},
			},
			wantRechargeUsed:  600,
			wantRechargeLeft:  400,
			wantTestUsed:      200,
			wantTestLeft:      0,
			wantOtherDelta:    0,
			wantWalletUsed:    800,
			wantRechargeGrant: 1000,
		},
		{
			name: "coupon consumption is excluded from wallet usage",
			in: walletFundingInput{
				WalletBalance:   900,
				UsedQuota:       600,
				CouponQuotaUsed: 500,
				Recharge:        model.UserRechargeInflow{OnlineQuota: 1000},
				Adjust:          model.UserQuotaAdjustment{TestQuota: 300},
			},
			wantRechargeUsed:  0,
			wantRechargeLeft:  1000,
			wantTestUsed:      100,
			wantTestLeft:      200,
			wantOtherDelta:    -300,
			wantWalletUsed:    100,
			wantRechargeGrant: 1000,
		},
		{
			name: "offline recharge and redemption count as real money, refunds subtract",
			in: walletFundingInput{
				WalletBalance: 1200,
				UsedQuota:     0,
				Recharge: model.UserRechargeInflow{
					OnlineQuota:     500,
					RedemptionQuota: 400,
					RefundQuota:     100,
				},
				Adjust: model.UserQuotaAdjustment{OfflineQuota: 500, RefundQuota: 100},
			},
			wantRechargeUsed:  0,
			wantRechargeLeft:  1200,
			wantTestUsed:      0,
			wantTestLeft:      0,
			wantOtherDelta:    0,
			wantWalletUsed:    0,
			wantRechargeGrant: 1200,
		},
		{
			name: "negative net test grant is clamped and surfaces as other delta",
			in: walletFundingInput{
				WalletBalance: 100,
				UsedQuota:     0,
				Recharge:      model.UserRechargeInflow{OnlineQuota: 300},
				Adjust:        model.UserQuotaAdjustment{TestQuota: -200},
			},
			wantRechargeUsed:  0,
			wantRechargeLeft:  300,
			wantTestUsed:      0,
			wantTestLeft:      0,
			wantOtherDelta:    -200,
			wantWalletUsed:    0,
			wantRechargeGrant: 300,
		},
		{
			name: "consumption beyond recorded inflow never yields negative remaining",
			in: walletFundingInput{
				WalletBalance: 0,
				UsedQuota:     900,
				Recharge:      model.UserRechargeInflow{OnlineQuota: 100},
			},
			wantRechargeUsed:  900,
			wantRechargeLeft:  0,
			wantTestUsed:      0,
			wantTestLeft:      0,
			wantOtherDelta:    0,
			wantWalletUsed:    900,
			wantRechargeGrant: 100,
		},
		{
			name: "transfer in raises balance above inflow and is reported as other delta",
			in: walletFundingInput{
				WalletBalance: 800,
				UsedQuota:     200,
				Recharge:      model.UserRechargeInflow{OnlineQuota: 500},
			},
			wantRechargeUsed:  200,
			wantRechargeLeft:  300,
			wantTestUsed:      0,
			wantTestLeft:      0,
			wantOtherDelta:    500,
			wantWalletUsed:    200,
			wantRechargeGrant: 500,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := allocateWalletFunding(tc.in)
			assert.Equal(t, tc.wantRechargeGrant, got.Recharge.Granted)
			assert.Equal(t, tc.wantRechargeUsed, got.Recharge.Used)
			assert.Equal(t, tc.wantRechargeLeft, got.Recharge.Remaining)
			assert.Equal(t, tc.wantTestUsed, got.Test.Used)
			assert.Equal(t, tc.wantTestLeft, got.Test.Remaining)
			assert.Equal(t, tc.wantWalletUsed, got.WalletUsed)
			assert.Equal(t, tc.wantOtherDelta, got.OtherDelta)
			assert.Equal(t, tc.in.WalletBalance,
				got.Recharge.Remaining+got.Test.Remaining+got.OtherDelta)
			assert.GreaterOrEqual(t, got.Recharge.Remaining, int64(0))
			assert.GreaterOrEqual(t, got.Test.Remaining, int64(0))
		})
	}
}

// 券行自身也要平账：发放 = 已扣减 + 可用 + 过期作废 + 撤销作废。
func TestAllocateWalletFundingCouponRow(t *testing.T) {
	in := walletFundingInput{
		WalletBalance: 100,
		Recharge:      model.UserRechargeInflow{OnlineQuota: 100},
		Coupon: model.UserCouponSummary{
			GrantedQuota:  1000,
			UsedQuota:     400,
			UsableQuota:   350,
			ExpiredQuota:  200,
			RevokedQuota:  50,
			UsableCount:   2,
			TotalCount:    5,
			ExpiredCount:  1,
			NextExpiresAt: 1893456000,
		},
		Requests: model.UserConsumeRequests{Wallet: 7, Coupon: 4, Subscription: 2},
	}
	got := allocateWalletFunding(in)
	require.Equal(t, int64(1000), got.Coupon.Granted)
	assert.Equal(t, int64(400), got.Coupon.Used)
	assert.Equal(t, int64(350), got.Coupon.Remaining)
	assert.Equal(t, 4, got.Coupon.Requests)
	assert.Equal(t, int64(1893456000), got.Coupon.NextExpiresAt)
	assert.Equal(t, got.Coupon.Granted,
		got.Coupon.Used+got.Coupon.Remaining+got.Coupon.ExpiredQuota+got.Coupon.RevokedQuota)
	// 券消耗不进入钱包两行
	assert.Equal(t, int64(0), got.Recharge.Used)
	assert.Equal(t, int64(0), got.Test.Used)
}

// 钱包次数按已消耗金额占比拆到两行，且两行之和必须等于日志钱包次数。
func TestAllocateWalletFundingRequestSplit(t *testing.T) {
	cases := []struct {
		name         string
		walletCalls  int
		testQuota    int64
		usedQuota    int64
		wantTestCall int
	}{
		{name: "no consumption", walletCalls: 0, testQuota: 500, usedQuota: 0, wantTestCall: 0},
		{name: "all on test", walletCalls: 10, testQuota: 500, usedQuota: 200, wantTestCall: 10},
		{name: "all on recharge", walletCalls: 10, testQuota: 0, usedQuota: 200, wantTestCall: 0},
		{name: "half each", walletCalls: 10, testQuota: 100, usedQuota: 200, wantTestCall: 5},
		{name: "rounding down keeps sum exact", walletCalls: 3, testQuota: 100, usedQuota: 300, wantTestCall: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := allocateWalletFunding(walletFundingInput{
				WalletBalance: 1000,
				UsedQuota:     tc.usedQuota,
				Recharge:      model.UserRechargeInflow{OnlineQuota: 1000},
				Adjust:        model.UserQuotaAdjustment{TestQuota: tc.testQuota},
				Requests:      model.UserConsumeRequests{Wallet: tc.walletCalls},
			})
			assert.Equal(t, tc.wantTestCall, got.Test.Requests)
			assert.Equal(t, tc.walletCalls, got.Test.Requests+got.Recharge.Requests)
		})
	}
}

// TestSplitWalletUsedByTestGrant 锁定测试优先扣减的纯函数口径：
// 先扣测试额度、用尽才扣现金，负数输入 clamp，两段之和恒等于钱包消耗。
func TestSplitWalletUsedByTestGrant(t *testing.T) {
	cases := []struct {
		name        string
		walletUsed  int64
		testGranted int64
		wantTest    int64
		wantCash    int64
	}{
		{name: "all on test", walletUsed: 100, testGranted: 500, wantTest: 100, wantCash: 0},
		{name: "test exhausted", walletUsed: 700, testGranted: 500, wantTest: 500, wantCash: 200},
		{name: "no test grant", walletUsed: 300, testGranted: 0, wantTest: 0, wantCash: 300},
		{name: "exact boundary", walletUsed: 500, testGranted: 500, wantTest: 500, wantCash: 0},
		{name: "negative wallet clamped", walletUsed: -50, testGranted: 500, wantTest: 0, wantCash: 0},
		{name: "negative grant clamped", walletUsed: 100, testGranted: -20, wantTest: 0, wantCash: 100},
		{name: "zero usage", walletUsed: 0, testGranted: 500, wantTest: 0, wantCash: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testUsed, cashUsed := splitWalletUsedByTestGrant(tc.walletUsed, tc.testGranted)
			assert.Equal(t, tc.wantTest, testUsed)
			assert.Equal(t, tc.wantCash, cashUsed)
			assert.Equal(t, max(tc.walletUsed, 0), testUsed+cashUsed)
		})
	}
}
