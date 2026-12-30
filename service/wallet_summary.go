package service

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// WalletFundingBucket 是钱包页三行统计的统一口径：累计入账、已消耗、剩余、调用次数。
// 每行自洽：累计入账 = 已消耗 + 剩余。
type WalletFundingBucket struct {
	Granted   int `json:"granted"`
	Used      int `json:"used"`
	Remaining int `json:"remaining"`
	Requests  int `json:"requests"`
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

// WalletIdentityBucket 测试额度行按持有人身份拆出的子行，口径与 Test 行完全一致。
type WalletIdentityBucket struct {
	Identity string `json:"identity"`
	WalletFundingBucket
}

// WalletFundingSummary 钱包资金三分视图。
// Recharge / Test 的剩余直接读钱包两个子池余额（users.quota − users.test_quota 与
// users.test_quota），两者之和恒等于 WalletBalance；累计入账由「已消耗 + 剩余」推出，
// 因此每一行都自洽，不存在无法归类的残差。RequestCount 是三行次数与套餐次数之和。
// TestByIdentity 只在管理端返回（按身份拆测试额度的成本口径），本人钱包页恒为空。
type WalletFundingSummary struct {
	Recharge                 WalletFundingBucket    `json:"recharge"`
	Test                     WalletFundingBucket    `json:"test"`
	Coupon                   WalletCouponBucket     `json:"coupon"`
	TestByIdentity           []WalletIdentityBucket `json:"test_by_identity,omitempty"`
	WalletBalance            int                    `json:"wallet_balance"`
	RequestCount             int                    `json:"request_count"`
	SubscriptionRequestCount int                    `json:"subscription_request_count"`
}

// walletFundingInput 是分配所需的全部量，便于表驱动测试直接构造。
type walletFundingInput struct {
	WalletBalance int
	// TestQuotaRemaining 是钱包测试额度子池的实时余额（users.test_quota）。
	TestQuotaRemaining int
	UsedQuota          int
	CouponQuotaUsed    int
	// TestQuotaUsed 是 logs.test_quota 净额（consume − refund），由 model.SumUserTestQuotaUsed 给出。
	TestQuotaUsed int
	Requests      model.UserConsumeRequests
	Coupon        model.UserCouponSummary
}

// allocateWalletFunding 把钱包池拆成「充值」「测试」两行。
// 消耗拆分与剩余余额全部读原始数据：消耗看 logs.test_quota（写入时一次算定），
// 剩余看 users.quota / users.test_quota 两个子池；累计入账按「已消耗 + 剩余」推出，
// 不再按入账台账推算，因此无审计记录的历史入账不会被漏掉，也不会留下残差项。
// 优惠券在计费侧已最先抵扣，这里把券消耗从 used_quota 中剔除，避免重复计入钱包消耗。
func allocateWalletFunding(in walletFundingInput) WalletFundingSummary {
	walletUsed := in.UsedQuota - in.CouponQuotaUsed
	if walletUsed < 0 {
		walletUsed = 0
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

	return WalletFundingSummary{
		Recharge: WalletFundingBucket{
			Granted:   rechargeUsed + rechargeRemaining,
			Used:      rechargeUsed,
			Remaining: rechargeRemaining,
			Requests:  in.Requests.Recharge,
		},
		Test: WalletFundingBucket{
			Granted:   testUsed + testRemaining,
			Used:      testUsed,
			Remaining: testRemaining,
			Requests:  in.Requests.Test,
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
		RequestCount:             in.Requests.Recharge + in.Requests.Test + in.Requests.Coupon + in.Requests.Subscription,
		SubscriptionRequestCount: in.Requests.Subscription,
	}
}

// addWalletFunding 把 add 逐项累加进 total，券的最近到期时间取非零最小值。
// 身份子行不参与相加：它们是 Test 行的另一种切分，由调用方按身份另行归集。
func addWalletFunding(total *WalletFundingSummary, add WalletFundingSummary) {
	total.Recharge.Granted += add.Recharge.Granted
	total.Recharge.Used += add.Recharge.Used
	total.Recharge.Remaining += add.Recharge.Remaining
	total.Recharge.Requests += add.Recharge.Requests
	total.Test.Granted += add.Test.Granted
	total.Test.Used += add.Test.Used
	total.Test.Remaining += add.Test.Remaining
	total.Test.Requests += add.Test.Requests
	total.Coupon.Granted += add.Coupon.Granted
	total.Coupon.Used += add.Coupon.Used
	total.Coupon.Remaining += add.Coupon.Remaining
	total.Coupon.Requests += add.Coupon.Requests
	total.Coupon.UsableCount += add.Coupon.UsableCount
	total.Coupon.TotalCount += add.Coupon.TotalCount
	total.Coupon.ExpiredCount += add.Coupon.ExpiredCount
	total.Coupon.ExpiredQuota += add.Coupon.ExpiredQuota
	total.Coupon.RevokedQuota += add.Coupon.RevokedQuota
	if add.Coupon.NextExpiresAt > 0 &&
		(total.Coupon.NextExpiresAt == 0 || add.Coupon.NextExpiresAt < total.Coupon.NextExpiresAt) {
		total.Coupon.NextExpiresAt = add.Coupon.NextExpiresAt
	}
	total.WalletBalance += add.WalletBalance
	total.RequestCount += add.RequestCount
	total.SubscriptionRequestCount += add.SubscriptionRequestCount
}

// GetWalletFundingSummary 组装本人钱包资金三分视图。
// 单项聚合失败只降级该项为零并记日志，不让整个钱包页不可用。
func GetWalletFundingSummary(user *model.User) WalletFundingSummary {
	in := walletFundingInput{
		WalletBalance:      user.Quota,
		TestQuotaRemaining: user.TestQuota,
		UsedQuota:          user.UsedQuota,
		CouponQuotaUsed:    user.CouponQuotaUsed,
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
	if used, err := model.SumUserTestQuotaUsed(user.Id); err != nil {
		common.SysError("failed to sum wallet test quota used: " + err.Error())
	} else {
		in.TestQuotaUsed = used
	}
	return allocateWalletFunding(in)
}

// GetOperationsWalletFundingSummary 单个用户的管理端资金视图：在钱包三分视图之上
// 按身份标签拆出测试额度子行，用于区分内部成本与营销成本。
func GetOperationsWalletFundingSummary(user *model.User) WalletFundingSummary {
	summary := GetWalletFundingSummary(user)
	summary.TestByIdentity = identityTestBuckets(map[string]WalletFundingBucket{
		model.NormalizeIdentityTag(user.IdentityTag): summary.Test,
	})
	return summary
}

// identityTestBuckets 按身份标签固定顺序输出测试额度子行（未分类在末尾），零值也输出，
// 展示顺序稳定且子行之和恒等于 Test 行。
func identityTestBuckets(byIdentity map[string]WalletFundingBucket) []WalletIdentityBucket {
	order := model.IdentityTagOrder()
	buckets := make([]WalletIdentityBucket, 0, len(order))
	for _, identity := range order {
		buckets = append(buckets, WalletIdentityBucket{
			Identity:            identity,
			WalletFundingBucket: byIdentity[identity],
		})
	}
	return buckets
}

// GetAllUsersWalletFundingSummary 全部用户的钱包资金三分视图合计。
// 必须逐用户跑 allocateWalletFunding 再把输出相加：分配里的钳制不可加，
// 先把输入加总再分配一次会与「逐人结果之和」不一致。
// 单项聚合失败与单人接口一样降级为零并记日志，只有读用户表失败才返回错误。
func GetAllUsersWalletFundingSummary() (WalletFundingSummary, error) {
	pools, err := model.GetAllUserWalletPools()
	if err != nil {
		return WalletFundingSummary{}, err
	}
	requests := map[int]model.UserConsumeRequests{}
	if grouped, err := model.CountConsumeRequestsByUser(); err != nil {
		common.SysError("failed to count all users consume requests: " + err.Error())
	} else {
		requests = grouped
	}
	testUsed := map[int]int{}
	if grouped, err := model.SumTestQuotaUsedByUser(); err != nil {
		common.SysError("failed to sum all users test quota used: " + err.Error())
	} else {
		testUsed = grouped
	}
	coupons := map[int]model.UserCouponSummary{}
	if grouped, err := model.GetAllUsersCouponSummaries(common.GetTimestamp()); err != nil {
		common.SysError("failed to sum all users coupons: " + err.Error())
	} else {
		coupons = grouped
	}

	var total WalletFundingSummary
	testByIdentity := map[string]WalletFundingBucket{}
	for _, pool := range pools {
		summary := allocateWalletFunding(walletFundingInput{
			WalletBalance:      pool.Quota,
			TestQuotaRemaining: pool.TestQuota,
			UsedQuota:          pool.UsedQuota,
			CouponQuotaUsed:    pool.CouponQuotaUsed,
			TestQuotaUsed:      testUsed[pool.Id],
			Requests:           requests[pool.Id],
			Coupon:             coupons[pool.Id],
		})
		addWalletFunding(&total, summary)

		identity := model.NormalizeIdentityTag(pool.IdentityTag)
		bucket := testByIdentity[identity]
		bucket.Granted += summary.Test.Granted
		bucket.Used += summary.Test.Used
		bucket.Remaining += summary.Test.Remaining
		bucket.Requests += summary.Test.Requests
		testByIdentity[identity] = bucket
	}
	total.TestByIdentity = identityTestBuckets(testByIdentity)
	return total, nil
}
