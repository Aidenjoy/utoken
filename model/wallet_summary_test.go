package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupWalletSummary(t *testing.T) {
	t.Helper()
	require.NoError(t, DB.AutoMigrate(&Redemption{}, &QuotaAdjustMark{}))
	t.Cleanup(func() {
		DB.Exec("DELETE FROM redemptions")
		DB.Exec("DELETE FROM quota_adjust_marks")
		DB.Exec("DELETE FROM coupons")
		DB.Exec("DELETE FROM top_ups")
		DB.Exec("DELETE FROM logs")
	})
	DB.Exec("DELETE FROM redemptions")
	DB.Exec("DELETE FROM quota_adjust_marks")
	DB.Exec("DELETE FROM coupons")
	DB.Exec("DELETE FROM top_ups")
	DB.Exec("DELETE FROM logs")
}

func seedWalletLog(t *testing.T, userId int, logType int, quota int, subscriptionQuota int, fundingSource string, testQuota int, balanceQuota int, other string) {
	t.Helper()
	require.NoError(t, DB.Create(&Log{
		UserId:            userId,
		Type:              logType,
		CreatedAt:         common.GetTimestamp(),
		Quota:             quota,
		SubscriptionQuota: subscriptionQuota,
		FundingSource:     fundingSource,
		TestQuota:         testQuota,
		BalanceQuota:      balanceQuota,
		Other:             other,
	}).Error)
}

// 券行必须平账：发放 = 已扣减 + 可用 + 过期作废 + 撤销作废，
// 且「已到期但状态还没被定时任务收敛」的券不能算进可用余额。
func TestGetUserCouponSummaryBuckets(t *testing.T) {
	setupWalletSummary(t)
	now := int64(1_800_000_000)

	seedCoupon(t, 7, 1000, 200, "", CouponStatusActive, now+3600) // 可用 800，最早到期
	seedCoupon(t, 7, 500, 0, "", CouponStatusActive, now+7200)    // 可用 500
	seedCoupon(t, 7, 300, 100, "", CouponStatusActive, now-10)    // 已过期未收敛，作废 200
	seedCoupon(t, 7, 400, 50, "", CouponStatusExpired, now-500)   // 作废 350
	seedCoupon(t, 7, 600, 100, "", CouponStatusRevoked, now+3600) // 撤销作废 500
	seedCoupon(t, 7, 200, 200, "", CouponStatusUsedUp, now+3600)  // 用尽
	seedCoupon(t, 8, 900, 0, "", CouponStatusActive, now+3600)    // 他人券，不计入

	summary, err := GetUserCouponSummary(7, now)
	require.NoError(t, err)
	assert.Equal(t, int64(3000), summary.GrantedQuota)
	assert.Equal(t, int64(650), summary.UsedQuota)
	assert.Equal(t, int64(1300), summary.UsableQuota)
	assert.Equal(t, int64(550), summary.ExpiredQuota)
	assert.Equal(t, int64(500), summary.RevokedQuota)
	assert.Equal(t, summary.GrantedQuota,
		summary.UsedQuota+summary.UsableQuota+summary.ExpiredQuota+summary.RevokedQuota)
	assert.Equal(t, 2, summary.UsableCount)
	assert.Equal(t, 2, summary.ExpiredCount)
	assert.Equal(t, 6, summary.TotalCount)
	assert.Equal(t, now+3600, summary.NextExpiresAt)
}

// 调用次数按「实际由哪个池扣费」分流（真列优先，历史行回退 other JSON）：
// 只有子列 > 0 的行才计数，企业池、渠道测试与未计费行不落进任何一项，
// 四项互不重叠，混合行归测试额度行。
func TestCountUserConsumeRequestsBySource(t *testing.T) {
	setupWalletSummary(t)
	// 真列：钱包三行（纯余额 / 纯测试 / 混合）。
	seedWalletLog(t, 7, LogTypeConsume, 100, 0, FundingSourceBalance, 0, 100, ``)
	seedWalletLog(t, 7, LogTypeConsume, 100, 0, FundingSourceTestQuota, 100, 0, ``)
	seedWalletLog(t, 7, LogTypeConsume, 100, 0, FundingSourceMixed, 40, 60, ``)
	// 真列：券与订阅。
	seedWalletLog(t, 7, LogTypeConsume, 100, 0, FundingSourceCoupon, 0, 0, ``)
	seedWalletLog(t, 7, LogTypeConsume, 0, 100, FundingSourceSubscription, 0, 0, ``)
	// 历史行：funding_source 为空，回退 other JSON（空白无关匹配）。
	seedWalletLog(t, 7, LogTypeConsume, 100, 0, "", 0, 0, `{"billing_source":"coupon"}`)
	seedWalletLog(t, 7, LogTypeConsume, 100, 0, "", 0, 0, `{"billing_source":"subscription"}`)
	seedWalletLog(t, 7, LogTypeConsume, 100, 0, "", 0, 100, `{}`)
	// 不扣个人钱包的行：企业池、渠道测试、上游未返回计费信息。
	seedWalletLog(t, 7, LogTypeConsume, 100, 0, FundingSourceOrganization, 100, 0, ``)
	seedWalletLog(t, 7, LogTypeConsume, 100, 0, FundingSourceChannelTest, 0, 0, ``)
	seedWalletLog(t, 7, LogTypeConsume, 0, 0, FundingSourceBalance, 0, 0, ``)
	// 他人行不计入。
	seedWalletLog(t, 8, LogTypeConsume, 100, 0, FundingSourceBalance, 0, 100, ``)
	require.NoError(t, DB.Create(&Log{
		UserId: 7, Type: LogTypeTopup, CreatedAt: common.GetTimestamp(), Quota: 500,
	}).Error)

	counts, err := CountUserConsumeRequests(7)
	require.NoError(t, err)
	assert.Equal(t, 2, counts.Recharge, "纯余额行 + 历史无来源行")
	assert.Equal(t, 2, counts.Test, "纯测试行 + 混合行")
	assert.Equal(t, 2, counts.Coupon)
	assert.Equal(t, 2, counts.Subscription)
}

// 分组次数必须与逐用户次数一致：全部用户合计就是逐人相加，
// 两个调用方共用同一段 SELECT 与占位符顺序，错绑会让两处一起偏。
func TestCountConsumeRequestsByUserMatchesPerUser(t *testing.T) {
	setupWalletSummary(t)
	// 用户 7：真列四分流 + 历史行回退 other JSON + 不落任何一项的行。
	seedWalletLog(t, 7, LogTypeConsume, 100, 0, FundingSourceBalance, 0, 100, ``)
	seedWalletLog(t, 7, LogTypeConsume, 100, 0, FundingSourceTestQuota, 100, 0, ``)
	seedWalletLog(t, 7, LogTypeConsume, 100, 0, FundingSourceMixed, 40, 60, ``)
	seedWalletLog(t, 7, LogTypeConsume, 100, 0, FundingSourceCoupon, 0, 0, ``)
	seedWalletLog(t, 7, LogTypeConsume, 0, 100, FundingSourceSubscription, 0, 0, ``)
	seedWalletLog(t, 7, LogTypeConsume, 100, 0, "", 0, 0, `{"billing_source":"coupon"}`)
	seedWalletLog(t, 7, LogTypeConsume, 100, 0, FundingSourceOrganization, 100, 0, ``)
	seedWalletLog(t, 7, LogTypeConsume, 100, 0, FundingSourceChannelTest, 0, 0, ``)
	seedWalletLog(t, 7, LogTypeConsume, 0, 0, FundingSourceBalance, 0, 0, ``)
	// 用户 8：只有一行纯余额。
	seedWalletLog(t, 8, LogTypeConsume, 50, 0, FundingSourceBalance, 0, 50, ``)

	grouped, err := CountConsumeRequestsByUser()
	require.NoError(t, err)
	for _, userId := range []int{7, 8} {
		want, err := CountUserConsumeRequests(userId)
		require.NoError(t, err)
		assert.Equal(t, want, grouped[userId], "user %d", userId)
	}
	assert.Equal(t, 1, grouped[8].Recharge)
	// 用户 9 没有消费行：分组里没有这个 key，读取侧按零值处理。
	_, ok := grouped[9]
	assert.False(t, ok)
}

// 分组的测试额度已消耗净额必须与逐用户带符号求和一致（consume − refund）。
func TestSumTestQuotaUsedByUserMatchesPerUser(t *testing.T) {
	setupWalletSummary(t)
	seedWalletLog(t, 7, LogTypeConsume, 300, 0, FundingSourceMixed, 120, 180, ``)
	seedWalletLog(t, 7, LogTypeConsume, 200, 0, FundingSourceTestQuota, 200, 0, ``)
	seedWalletLog(t, 7, LogTypeRefund, 100, 0, FundingSourceMixed, 50, 50, ``)
	seedWalletLog(t, 8, LogTypeConsume, 900, 0, FundingSourceTestQuota, 900, 0, ``)

	grouped, err := SumTestQuotaUsedByUser()
	require.NoError(t, err)
	for _, userId := range []int{7, 8} {
		want, err := SumUserTestQuotaUsed(userId)
		require.NoError(t, err)
		assert.Equal(t, want, grouped[userId], "user %d", userId)
	}
	assert.Equal(t, 270, grouped[7], "120 + 200 − 50")
	_, ok := grouped[9]
	assert.False(t, ok)
}

// 分组券汇总必须逐字段等于逐用户汇总：active 但已过期归作废、剩余额不为负、
// 最近到期时间取最小——任一口径漂移都会让「全部用户」与逐人对不上。
func TestGetAllUsersCouponSummariesMatchesPerUser(t *testing.T) {
	setupWalletSummary(t)
	now := int64(1_800_000_000)

	seedCoupon(t, 7, 1000, 200, "", CouponStatusActive, now+3600)
	seedCoupon(t, 7, 500, 0, "", CouponStatusActive, now+7200)
	seedCoupon(t, 7, 300, 100, "", CouponStatusActive, now-10) // active 但已过期
	seedCoupon(t, 7, 400, 50, "", CouponStatusExpired, now-500)
	seedCoupon(t, 7, 600, 100, "", CouponStatusRevoked, now+3600)
	seedCoupon(t, 7, 200, 200, "", CouponStatusUsedUp, now+3600)
	seedCoupon(t, 7, 700, 900, "", CouponStatusActive, 0) // 剩余额为负，钳制为 0；无到期时间
	seedCoupon(t, 8, 900, 0, "", CouponStatusActive, now+60)

	grouped, err := GetAllUsersCouponSummaries(now)
	require.NoError(t, err)
	for _, userId := range []int{7, 8} {
		want, err := GetUserCouponSummary(userId, now)
		require.NoError(t, err)
		assert.Equal(t, want, grouped[userId], "user %d", userId)
	}
	assert.Equal(t, int64(1300), grouped[7].UsableQuota, "800 + 500 + 负剩余额钳制为 0")
	assert.Equal(t, now+3600, grouped[7].NextExpiresAt)
}

// 全部用户的钱包池快照必须包含软删除用户：logs 不能与 users join，
// 软删除用户的消费日志仍在统计里，钱包侧漏掉他们会让合计对不上。
// 快照同时要带上身份标签，否则按身份拆测试额度时会把金额全落到未分类。
func TestGetAllUserWalletPoolsIncludesSoftDeleted(t *testing.T) {
	t.Cleanup(func() { DB.Exec("DELETE FROM users WHERE id IN (9021, 9022)") })
	require.NoError(t, DB.Create(&User{
		Id: 9021, Username: "wallet_pool_alive", AffCode: "wallet-pool-alive",
		Quota: 700, TestQuota: 200, UsedQuota: 300, CouponQuotaUsed: 100,
		IdentityTag: IdentityTagEmployee,
	}).Error)
	gone := &User{Id: 9022, Username: "wallet_pool_gone", AffCode: "wallet-pool-gone", Quota: 50, UsedQuota: 400}
	require.NoError(t, DB.Create(gone).Error)
	require.NoError(t, DB.Delete(gone).Error)

	pools, err := GetAllUserWalletPools()
	require.NoError(t, err)
	byId := make(map[int]UserWalletPool, len(pools))
	for _, pool := range pools {
		byId[pool.Id] = pool
	}
	assert.Equal(t, UserWalletPool{
		Id: 9021, Quota: 700, TestQuota: 200, UsedQuota: 300, CouponQuotaUsed: 100,
		IdentityTag: IdentityTagEmployee,
	}, byId[9021])
	assert.Equal(t, UserWalletPool{Id: 9022, Quota: 50, UsedQuota: 400}, byId[9022])
}

// 测试额度已消耗金额直接汇总 logs.test_quota：退款行存正数故按类型带符号求和，
// 券/订阅/企业池行恒为 0，历史未清洗行不参与推算。
func TestSumUserTestQuotaUsed(t *testing.T) {
	setupWalletSummary(t)
	now := common.GetTimestamp()
	require.NoError(t, DB.Create(&Log{UserId: 7, Type: LogTypeConsume, CreatedAt: now,
		Quota: 300, TestQuota: 120, FundingSource: FundingSourceMixed}).Error)
	require.NoError(t, DB.Create(&Log{UserId: 7, Type: LogTypeConsume, CreatedAt: now,
		Quota: 200, TestQuota: 200, FundingSource: FundingSourceTestQuota}).Error)
	require.NoError(t, DB.Create(&Log{UserId: 7, Type: LogTypeRefund, CreatedAt: now,
		Quota: 100, TestQuota: 50, FundingSource: FundingSourceMixed}).Error)
	require.NoError(t, DB.Create(&Log{UserId: 7, Type: LogTypeConsume, CreatedAt: now,
		Quota: 100, FundingSource: FundingSourceCoupon}).Error)
	require.NoError(t, DB.Create(&Log{UserId: 7, Type: LogTypeConsume, CreatedAt: now,
		Quota: 100, FundingSource: FundingSourceBalance}).Error)
	require.NoError(t, DB.Create(&Log{UserId: 8, Type: LogTypeConsume, CreatedAt: now,
		Quota: 900, TestQuota: 900, FundingSource: FundingSourceTestQuota}).Error)

	used, err := SumUserTestQuotaUsed(7)
	require.NoError(t, err)
	assert.Equal(t, 270, used, "120 + 200 − 50")

	used, err = SumUserTestQuotaUsed(0)
	require.NoError(t, err)
	assert.Equal(t, 0, used)
}
