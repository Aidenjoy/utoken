package service

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// WalletFundingBucket 是钱包页三行统计的统一口径：累计入账、已消耗、剩余、调用次数。
type WalletFundingBucket struct {
	Granted   int `json:"granted"`
	Used      int `json:"used"`
	Remaining int `json:"remaining"`
	Requests  int `json:"requests"`
}

// WalletRechargeBucket 真实资金行：线上支付 + 线下充值 + 兑换码 − 线下退款。
type WalletRechargeBucket struct {
	WalletFundingBucket
	OnlineQuota     int `json:"online_quota"`
	OfflineQuota    int `json:"offline_quota"`
	RedemptionQuota int `json:"redemption_quota"`
	RefundQuota     int `json:"refund_quota"`
	OnlineCount     int `json:"online_count"`
	RedemptionCount int `json:"redemption_count"`
}

// WalletTestBucket 测试额度行：管理员未标记线下性质的调额净额。
type WalletTestBucket struct {
	WalletFundingBucket
	AdjustCount int `json:"adjust_count"`
	NetQuota    int `json:"net_quota"`
}

// WalletCouponBucket 优惠券行：额外带有效期与作废信息。
type WalletCouponBucket struct {
	WalletFundingBucket
	UsableCount   int   `json:"usable_count"`
	TotalCount    int   `json:"total_count"`
	ExpiredCount  int   `json:"expired_count"`
	ExpiredQuota  int   `json:"expired_quota"`
	RevokedQuota  int   `json:"revoked_quota"`
	NextExpiresAt int64 `json:"next_expires_at"`
}

// WalletFundingSummary 钱包资金三分视图。
// Recharge.Remaining / Test.Remaining 直接读钱包两个子池余额（users.quota − users.test_quota
// 与 users.test_quota），两者之和恒等于 WalletBalance；OtherDelta 是「授予净额 − 已消耗」
// 推算出的两行剩余与真实子池余额的差异，保留为诊断项（批量刷写失败、清零、历史不可重建行等）。
type WalletFundingSummary struct {
	Recharge                 WalletRechargeBucket `json:"recharge"`
	Test                     WalletTestBucket     `json:"test"`
	Coupon                   WalletCouponBucket   `json:"coupon"`
	WalletBalance            int                  `json:"wallet_balance"`
	OtherDelta               int                  `json:"other_delta"`
	WalletUsed               int                  `json:"wallet_used"`
	RequestCount             int                  `json:"request_count"`
	SubscriptionRequestCount int                  `json:"subscription_request_count"`
	WalletRequests           int                  `json:"wallet_requests"`
	CouponRequests           int                  `json:"coupon_requests"`
	SubscriptionRequests     int                  `json:"subscription_requests"`
}

// walletFundingInput 是分配所需的全部量，便于表驱动测试直接构造。
type walletFundingInput struct {
	WalletBalance int
	// TestQuotaRemaining 是钱包测试额度子池的实时余额（users.test_quota）。
	TestQuotaRemaining int
	UsedQuota          int
	CouponQuotaUsed    int
	// TestQuotaUsed 是 logs.test_quota 净额（consume − refund），由 model.SumUserTestQuotaUsed 给出。
	TestQuotaUsed            int
	RequestCount             int
	SubscriptionRequestCount int
	Recharge                 model.UserRechargeInflow
	Adjust                   model.UserQuotaAdjustment
	Coupon                   model.UserCouponSummary
	Requests                 model.UserConsumeRequests
}

// allocateWalletFunding 把钱包池拆成「充值」「测试」两行。
// 消耗拆分与剩余余额全部读原始数据：消耗看 logs.test_quota（写入时一次算定），
// 剩余看 users.quota / users.test_quota 两个子池；不再按「先扣测试额度」现场推算。
// 优惠券在计费侧已最先抵扣，这里把券消耗从 used_quota 中剔除，避免重复计入钱包消耗。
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

	// 已消耗：测试额度直接取日志原始列净额，其余归充值行；
	// clamp 到 [0, walletUsed] 兜底历史未清洗行与口径差异，绝不为负。
	testUsed := in.TestQuotaUsed
	if testUsed < 0 {
		testUsed = 0
	}
	if testUsed > walletUsed {
		testUsed = walletUsed
	}
	rechargeUsed := walletUsed - testUsed

	// 剩余：直接读两个子池余额，恒满足 rechargeRemaining + testRemaining == WalletBalance。
	testRemaining := in.TestQuotaRemaining
	if testRemaining < 0 {
		testRemaining = 0
	}
	if testRemaining > in.WalletBalance {
		testRemaining = in.WalletBalance
	}
	rechargeRemaining := in.WalletBalance - testRemaining

	// 次数：按行级 test_quota > 0 计数（model.CountUserConsumeRequests），不再按金额占比拆分。
	testRequests := in.Requests.Test
	if testRequests < 0 {
		testRequests = 0
	}
	if testRequests > in.Requests.Wallet {
		testRequests = in.Requests.Wallet
	}

	return WalletFundingSummary{
		Recharge: WalletRechargeBucket{
			WalletFundingBucket: WalletFundingBucket{
				Granted:   rechargeGranted,
				Used:      rechargeUsed,
				Remaining: rechargeRemaining,
				Requests:  in.Requests.Wallet - testRequests,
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
				Requests:  testRequests,
			},
			AdjustCount: in.Adjust.TestCount,
			NetQuota:    in.Adjust.TestQuota,
		},
		Coupon: WalletCouponBucket{
			WalletFundingBucket: WalletFundingBucket{
				Granted:   int(in.Coupon.GrantedQuota),
				Used:      int(in.Coupon.UsedQuota),
				Remaining: int(in.Coupon.UsableQuota),
				Requests:  in.Requests.Coupon,
			},
			UsableCount:   in.Coupon.UsableCount,
			TotalCount:    in.Coupon.TotalCount,
			ExpiredCount:  in.Coupon.ExpiredCount,
			ExpiredQuota:  int(in.Coupon.ExpiredQuota),
			RevokedQuota:  int(in.Coupon.RevokedQuota),
			NextExpiresAt: in.Coupon.NextExpiresAt,
		},
		WalletBalance:            in.WalletBalance,
		OtherDelta:               in.WalletBalance - (rechargeGranted - rechargeUsed) - (testGranted - testUsed),
		WalletUsed:               walletUsed,
		RequestCount:             in.RequestCount,
		SubscriptionRequestCount: in.SubscriptionRequestCount,
		WalletRequests:           in.Requests.Wallet,
		CouponRequests:           in.Requests.Coupon,
		SubscriptionRequests:     in.Requests.Subscription,
	}
}

// GetWalletFundingSummary 组装本人钱包资金三分视图。
// 单项聚合失败只降级该项为零并记日志，不让整个钱包页不可用。
func GetWalletFundingSummary(user *model.User) WalletFundingSummary {
	in := walletFundingInput{
		WalletBalance:            user.Quota,
		TestQuotaRemaining:       user.TestQuota,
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
	if used, err := model.SumUserTestQuotaUsed(user.Id); err != nil {
		common.SysError("failed to sum wallet test quota used: " + err.Error())
	} else {
		in.TestQuotaUsed = used
	}
	return allocateWalletFunding(in)
}
