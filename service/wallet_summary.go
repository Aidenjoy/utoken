package service

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// WalletFundingBucket 是钱包页三行统计的统一口径：累计入账、已消耗、剩余、调用次数。
type WalletFundingBucket struct {
	Granted   int64 `json:"granted"`
	Used      int64 `json:"used"`
	Remaining int64 `json:"remaining"`
	Requests  int   `json:"requests"`
}

// WalletRechargeBucket 真实资金行：线上支付 + 线下充值 + 兑换码 − 线下退款。
type WalletRechargeBucket struct {
	WalletFundingBucket
	OnlineQuota     int64 `json:"online_quota"`
	OfflineQuota    int64 `json:"offline_quota"`
	RedemptionQuota int64 `json:"redemption_quota"`
	RefundQuota     int64 `json:"refund_quota"`
	OnlineCount     int   `json:"online_count"`
	RedemptionCount int   `json:"redemption_count"`
}

// WalletTestBucket 测试额度行：管理员未标记线下性质的调额净额。
type WalletTestBucket struct {
	WalletFundingBucket
	AdjustCount int   `json:"adjust_count"`
	NetQuota    int64 `json:"net_quota"`
}

// WalletCouponBucket 优惠券行：额外带有效期与作废信息。
type WalletCouponBucket struct {
	WalletFundingBucket
	UsableCount   int   `json:"usable_count"`
	TotalCount    int   `json:"total_count"`
	ExpiredCount  int   `json:"expired_count"`
	ExpiredQuota  int64 `json:"expired_quota"`
	RevokedQuota  int64 `json:"revoked_quota"`
	NextExpiresAt int64 `json:"next_expires_at"`
}

// WalletFundingSummary 钱包资金三分视图。
// Recharge.Remaining + Test.Remaining + OtherDelta 恒等于 WalletBalance。
type WalletFundingSummary struct {
	Recharge                 WalletRechargeBucket `json:"recharge"`
	Test                     WalletTestBucket     `json:"test"`
	Coupon                   WalletCouponBucket   `json:"coupon"`
	WalletBalance            int64                `json:"wallet_balance"`
	OtherDelta               int64                `json:"other_delta"`
	WalletUsed               int64                `json:"wallet_used"`
	RequestCount             int                  `json:"request_count"`
	SubscriptionRequestCount int                  `json:"subscription_request_count"`
	WalletRequests           int                  `json:"wallet_requests"`
	CouponRequests           int                  `json:"coupon_requests"`
	SubscriptionRequests     int                  `json:"subscription_requests"`
}

// walletFundingInput 是分配所需的全部量，便于表驱动测试直接构造。
type walletFundingInput struct {
	WalletBalance            int64
	UsedQuota                int64
	CouponQuotaUsed          int64
	RequestCount             int
	SubscriptionRequestCount int
	Recharge                 model.UserRechargeInflow
	Adjust                   model.UserQuotaAdjustment
	Coupon                   model.UserCouponSummary
	Requests                 model.UserConsumeRequests
}

// splitWalletUsedByTestGrant 测试额度优先扣减：钱包消耗先记测试额度，用尽才记现金。
// 负数输入 clamp 到 0，保证拆分结果非负且 testUsed+cashUsed==walletUsed。
func splitWalletUsedByTestGrant(walletUsed, testGranted int64) (testUsed, cashUsed int64) {
	if walletUsed < 0 {
		walletUsed = 0
	}
	if testGranted < 0 {
		testGranted = 0
	}
	testUsed = walletUsed
	if testUsed > testGranted {
		testUsed = testGranted
	}
	cashUsed = walletUsed - testUsed
	return testUsed, cashUsed
}

// allocateWalletFunding 把单一钱包池拆成「充值」「测试」两行。
// 日志只记录钱包扣费、不记录扣的是哪一笔钱，因此按既定顺序推算：
// 先扣测试额度，测试额度用尽后才动真实充值。优惠券在计费侧已最先抵扣，
// 这里把券消耗从 used_quota 中剔除，避免重复计入钱包消耗。
func allocateWalletFunding(in walletFundingInput) WalletFundingSummary {
	walletUsed := in.UsedQuota - in.CouponQuotaUsed
	if walletUsed < 0 {
		walletUsed = 0
	}
	testGranted := in.Adjust.TestQuota
	if testGranted < 0 {
		testGranted = 0
	}
	rechargeGranted := in.Recharge.OnlineQuota + in.Recharge.OfflineQuota +
		in.Recharge.RedemptionQuota + in.Adjust.OfflineQuota -
		in.Recharge.RefundQuota - in.Adjust.RefundQuota
	if rechargeGranted < 0 {
		rechargeGranted = 0
	}

	testUsed, rechargeUsed := splitWalletUsedByTestGrant(walletUsed, testGranted)
	rechargeRemaining := rechargeGranted - rechargeUsed
	if rechargeRemaining < 0 {
		rechargeRemaining = 0
	}
	testRemaining := testGranted - testUsed

	summary := WalletFundingSummary{
		Recharge: WalletRechargeBucket{
			WalletFundingBucket: WalletFundingBucket{
				Granted:   rechargeGranted,
				Used:      rechargeUsed,
				Remaining: rechargeRemaining,
			},
			OnlineQuota:     in.Recharge.OnlineQuota,
			OfflineQuota:    in.Recharge.OfflineQuota + in.Adjust.OfflineQuota,
			RedemptionQuota: in.Recharge.RedemptionQuota,
			RefundQuota:     in.Recharge.RefundQuota + in.Adjust.RefundQuota,
			OnlineCount:     in.Recharge.OnlineCount,
			RedemptionCount: in.Recharge.RedemptionCount,
		},
		Test: WalletTestBucket{
			WalletFundingBucket: WalletFundingBucket{
				Granted:   testGranted,
				Used:      testUsed,
				Remaining: testRemaining,
			},
			AdjustCount: in.Adjust.TestCount,
			NetQuota:    in.Adjust.TestQuota,
		},
		Coupon: WalletCouponBucket{
			WalletFundingBucket: WalletFundingBucket{
				Granted:   in.Coupon.GrantedQuota,
				Used:      in.Coupon.UsedQuota,
				Remaining: in.Coupon.UsableQuota,
				Requests:  in.Requests.Coupon,
			},
			UsableCount:   in.Coupon.UsableCount,
			TotalCount:    in.Coupon.TotalCount,
			ExpiredCount:  in.Coupon.ExpiredCount,
			ExpiredQuota:  in.Coupon.ExpiredQuota,
			RevokedQuota:  in.Coupon.RevokedQuota,
			NextExpiresAt: in.Coupon.NextExpiresAt,
		},
		WalletBalance:            in.WalletBalance,
		OtherDelta:               in.WalletBalance - rechargeRemaining - testRemaining,
		WalletUsed:               walletUsed,
		RequestCount:             in.RequestCount,
		SubscriptionRequestCount: in.SubscriptionRequestCount,
		WalletRequests:           in.Requests.Wallet,
		CouponRequests:           in.Requests.Coupon,
		SubscriptionRequests:     in.Requests.Subscription,
	}

	// 钱包次数无法按笔归属到某一笔入账，按两行已消耗金额占比拆分，
	// 余数给充值行，保证两行次数之和等于日志钱包次数。
	summary.Test.Requests = splitRequestsByUsage(in.Requests.Wallet, testUsed, walletUsed)
	summary.Recharge.Requests = in.Requests.Wallet - summary.Test.Requests
	return summary
}

// splitRequestsByUsage 按金额占比拆分次数，向下取整避免两行相加超出总次数。
// 金额是 micro 整数，与次数相乘会超出 int64，改用 float64 比例计算。
func splitRequestsByUsage(total int, part, whole int64) int {
	if total <= 0 || part <= 0 || whole <= 0 {
		return 0
	}
	if part >= whole {
		return total
	}
	return int(float64(total) * float64(part) / float64(whole))
}

// GetWalletFundingSummary 组装本人钱包资金三分视图。
// 单项聚合失败只降级该项为零并记日志，不让整个钱包页不可用。
func GetWalletFundingSummary(user *model.User) WalletFundingSummary {
	in := walletFundingInput{
		WalletBalance:            user.Quota,
		UsedQuota:                user.UsedQuota,
		RequestCount:             user.RequestCount,
		SubscriptionRequestCount: int(user.SubscriptionRequestCount),
	}
	if recharge, err := model.GetUserRechargeInflow(user.Id); err != nil {
		common.SysError("failed to sum wallet recharge inflow: " + err.Error())
	} else {
		in.Recharge = recharge
	}
	if adjust, err := model.GetUserQuotaAdjustment(user.Id); err != nil {
		common.SysError("failed to sum wallet quota adjustments: " + err.Error())
	} else {
		in.Adjust = adjust
	}
	if coupon, err := model.GetUserCouponSummary(user.Id, common.GetTimestamp()); err != nil {
		common.SysError("failed to sum wallet coupons: " + err.Error())
	} else {
		in.Coupon = coupon
	}
	if requests, err := model.CountUserConsumeRequests(user.Id); err != nil {
		common.SysError("failed to count wallet consume requests: " + err.Error())
	} else {
		in.Requests = requests
	}
	if used, err := model.SumCouponQuotaByUserIds([]int{user.Id}); err != nil {
		common.SysError("failed to sum wallet coupon quota used: " + err.Error())
	} else {
		in.CouponQuotaUsed = used[user.Id]
	}
	return allocateWalletFunding(in)
}
