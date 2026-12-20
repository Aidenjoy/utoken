package service

import (
	"testing"

	"github.com/QuantumNous/new-api/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 钱包两行全部读原始数据：已消耗看 logs.test_quota 净额，剩余看 users.quota /
// users.test_quota 两个子池，次数按行级 test_quota > 0 计数。
// 这里守住三条对外承诺：两行剩余之和恒等于钱包余额、两行已消耗之和恒等于钱包消耗、
// 两行次数之和恒等于日志钱包次数；OtherDelta 保留为授予推算与真实子池的差异诊断。
func TestAllocateWalletFunding(t *testing.T) {
	cases := []struct {
		name              string
		in                walletFundingInput
		wantRechargeUsed  int
		wantRechargeLeft  int
		wantTestUsed      int
		wantTestLeft      int
		wantOtherDelta    int
		wantWalletUsed    int
		wantRechargeGrant int
	}{
		{
			name: "no test consumption puts all usage on recharge",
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
			name: "test usage comes from log column regardless of grant",
			in: walletFundingInput{
				WalletBalance:      1500,
				TestQuotaRemaining: 500,
				UsedQuota:          500,
				TestQuotaUsed:      500,
				Recharge:           model.UserRechargeInflow{OnlineQuota: 1000},
				Adjust:             model.UserQuotaAdjustment{TestQuota: 1000},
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
			name: "mixed row splits by the recorded test amount",
			in: walletFundingInput{
				WalletBalance:      400,
				TestQuotaRemaining: 0,
				UsedQuota:          800,
				TestQuotaUsed:      200,
				Recharge:           model.UserRechargeInflow{OnlineQuota: 1000},
				Adjust:             model.UserQuotaAdjustment{TestQuota: 200},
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
				WalletBalance:      900,
				TestQuotaRemaining: 200,
				UsedQuota:          600,
				CouponQuotaUsed:    500,
				TestQuotaUsed:      100,
				Recharge:           model.UserRechargeInflow{OnlineQuota: 1000},
				Adjust:             model.UserQuotaAdjustment{TestQuota: 300},
			},
			wantRechargeUsed:  0,
			wantRechargeLeft:  700,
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
			name: "negative net test grant surfaces as other delta",
			in: walletFundingInput{
				WalletBalance: 100,
				UsedQuota:     0,
				Recharge:      model.UserRechargeInflow{OnlineQuota: 300},
				Adjust:        model.UserQuotaAdjustment{TestQuota: -200},
			},
			wantRechargeUsed:  0,
			wantRechargeLeft:  100,
			wantTestUsed:      0,
			wantTestLeft:      0,
			wantOtherDelta:    -200,
			wantWalletUsed:    0,
			wantRechargeGrant: 300,
		},
		{
			name: "recorded test usage beyond wallet usage is clamped",
			in: walletFundingInput{
				WalletBalance:      0,
				TestQuotaRemaining: 0,
				UsedQuota:          900,
				TestQuotaUsed:      2000,
				Recharge:           model.UserRechargeInflow{OnlineQuota: 100},
			},
			wantRechargeUsed:  0,
			wantRechargeLeft:  0,
			wantTestUsed:      900,
			wantTestLeft:      0,
			wantOtherDelta:    800,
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
			wantRechargeLeft:  800,
			wantTestUsed:      0,
			wantTestLeft:      0,
			wantOtherDelta:    500,
			wantWalletUsed:    200,
			wantRechargeGrant: 500,
		},
		{
			name: "test pool above wallet balance is clamped to keep the invariant",
			in: walletFundingInput{
				WalletBalance:      300,
				TestQuotaRemaining: 900,
				UsedQuota:          0,
				Recharge:           model.UserRechargeInflow{OnlineQuota: 300},
			},
			wantRechargeUsed:  0,
			wantRechargeLeft:  0,
			wantTestUsed:      0,
			wantTestLeft:      300,
			wantOtherDelta:    0,
			wantWalletUsed:    0,
			wantRechargeGrant: 300,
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
			// 两行剩余直接读子池余额：之和恒等于钱包余额。
			assert.Equal(t, tc.in.WalletBalance, got.Recharge.Remaining+got.Test.Remaining)
			// 两行已消耗之和恒等于钱包消耗。
			assert.Equal(t, got.WalletUsed, got.Recharge.Used+got.Test.Used)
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
		Recharge:      model.UserRechargeInflow{OnlineQuota: 100},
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
		Requests: model.UserConsumeRequests{Wallet: 7, Coupon: 4, Subscription: 2},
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

// 钱包次数按行级 test_quota > 0 计数（原始列），两行之和必须等于日志钱包次数。
func TestAllocateWalletFundingRequestSplit(t *testing.T) {
	cases := []struct {
		name         string
		walletCalls  int
		testCalls    int
		wantTestCall int
	}{
		{name: "no consumption", walletCalls: 0, testCalls: 0, wantTestCall: 0},
		{name: "all on test", walletCalls: 10, testCalls: 10, wantTestCall: 10},
		{name: "all on recharge", walletCalls: 10, testCalls: 0, wantTestCall: 0},
		{name: "mixed rows counted individually", walletCalls: 10, testCalls: 4, wantTestCall: 4},
		{name: "test calls beyond wallet calls clamped", walletCalls: 3, testCalls: 9, wantTestCall: 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := allocateWalletFunding(walletFundingInput{
				WalletBalance: 1000,
				UsedQuota:     200,
				Recharge:      model.UserRechargeInflow{OnlineQuota: 1000},
				Requests:      model.UserConsumeRequests{Wallet: tc.walletCalls, Test: tc.testCalls},
			})
			assert.Equal(t, tc.wantTestCall, got.Test.Requests)
			assert.Equal(t, tc.walletCalls, got.Test.Requests+got.Recharge.Requests)
		})
	}
}
