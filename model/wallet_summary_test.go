package model

import (
	"fmt"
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

// 调用次数按 funding_source 真列分流（历史行回退 other JSON）：订阅与优惠券
// 都不能落进钱包次数，否则三行次数之和会超出真实调用；测试额度次数是钱包次数的子集。
func TestCountUserConsumeRequestsBySource(t *testing.T) {
	setupWalletSummary(t)
	insert := func(userId int, quota int, subscriptionQuota int, fundingSource string, testQuota int, other string) {
		t.Helper()
		require.NoError(t, DB.Create(&Log{
			UserId:            userId,
			Type:              LogTypeConsume,
			CreatedAt:         common.GetTimestamp(),
			Quota:             quota,
			SubscriptionQuota: subscriptionQuota,
			FundingSource:     fundingSource,
			TestQuota:         testQuota,
			Other:             other,
		}).Error)
	}
	// 真列：钱包三行（纯余额 / 纯测试 / 混合）。
	insert(7, 100, 0, FundingSourceBalance, 0, ``)
	insert(7, 100, 0, FundingSourceTestQuota, 100, ``)
	insert(7, 100, 0, FundingSourceMixed, 40, ``)
	// 真列：券与订阅。
	insert(7, 100, 0, FundingSourceCoupon, 0, ``)
	insert(7, 0, 100, FundingSourceSubscription, 0, ``)
	// 历史行：funding_source 为空，回退 other JSON（空白无关匹配）。
	insert(7, 100, 0, "", 0, `{"billing_source":"coupon"}`)
	insert(7, 100, 0, "", 0, `{"billing_source":"subscription"}`)
	insert(7, 100, 0, "", 0, `{}`)
	// 他人行不计入。
	insert(8, 100, 0, FundingSourceBalance, 0, ``)
	require.NoError(t, DB.Create(&Log{
		UserId: 7, Type: LogTypeTopup, CreatedAt: common.GetTimestamp(), Quota: 500,
	}).Error)

	counts, err := CountUserConsumeRequests(7)
	require.NoError(t, err)
	assert.Equal(t, 4, counts.Wallet)
	assert.Equal(t, 2, counts.Coupon)
	assert.Equal(t, 2, counts.Subscription)
	assert.Equal(t, 2, counts.Test)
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

// 调额时当场选择的资金性质随审计日志落库，无需 quota_adjust_marks 行即可分流；
// 该表只作为事后更正的覆盖层，空标记行表示显式改回测试额度。
func TestGetUserQuotaAdjustmentReadsAuditClassification(t *testing.T) {
	setupWalletSummary(t)
	seedAdjust := func(action string, params string) int {
		t.Helper()
		log := &Log{
			UserId:    1,
			Username:  "root",
			Type:      LogTypeManage,
			CreatedAt: common.GetTimestamp(),
			Other:     `{"op":{"action":"` + action + `","params":` + params + `}}`,
		}
		require.NoError(t, DB.Create(log).Error)
		return log.Id
	}

	seedAdjust("user.quota_add", `{"target_user_id":7,"quota_value":500,"mark":"offline_recharge"}`)
	seedAdjust("user.quota_add", `{"target_user_id":7,"quota_value":200}`)
	seedAdjust("user.quota_subtract", `{"target_user_id":7,"quota_value":100,"mark":"offline_refund"}`)
	revertedId := seedAdjust("user.quota_add", `{"target_user_id":7,"quota_value":300,"mark":"offline_recharge"}`)
	require.NoError(t, DB.Create(&QuotaAdjustMark{LogId: revertedId, Mark: ""}).Error)

	adjust, err := GetUserQuotaAdjustment(7)
	require.NoError(t, err)
	assert.Equal(t, 500, adjust.OfflineQuota)
	assert.Equal(t, 100, adjust.RefundQuota)
	assert.Equal(t, 500, adjust.TestQuota)
	assert.Equal(t, 1, adjust.OfflineCount)
	assert.Equal(t, 2, adjust.TestCount)
}

// 管理员调额按线下标记分流：已标记算真实充值/退款，未标记算测试额度。
// target_user_id 的 LIKE 粗过滤是超集，解析后必须精确校验，不能让 1 命中 12。
func TestGetUserQuotaAdjustmentSplitsByMark(t *testing.T) {
	setupWalletSummary(t)
	seedAdjust := func(target int, action string, params string) int {
		t.Helper()
		log := &Log{
			UserId:    1,
			Username:  "root",
			Type:      LogTypeManage,
			CreatedAt: common.GetTimestamp(),
			Other:     `{"op":{"action":"` + action + `","params":` + params + `}}`,
		}
		require.NoError(t, DB.Create(log).Error)
		return log.Id
	}

	offlineId := seedAdjust(7, "user.quota_add", `{"target_user_id":7,"quota_value":500}`)
	seedAdjust(7, "user.quota_add", `{"target_user_id":7,"quota_value":200}`)
	seedAdjust(7, "user.quota_subtract", `{"target_user_id":7,"quota_value":50}`)
	refundId := seedAdjust(7, "user.quota_subtract", `{"target_user_id":7,"quota_value":100}`)
	seedAdjust(12, "user.quota_add", `{"target_user_id":12,"quota_value":900}`)
	seedAdjust(70, "user.quota_add", `{"target_user_id":70,"quota_value":900}`)

	require.NoError(t, DB.Create(&QuotaAdjustMark{LogId: offlineId, Mark: QuotaAdjustMarkOfflineRecharge}).Error)
	require.NoError(t, DB.Create(&QuotaAdjustMark{LogId: refundId, Mark: QuotaAdjustMarkOfflineRefund}).Error)

	adjust, err := GetUserQuotaAdjustment(7)
	require.NoError(t, err)
	assert.Equal(t, 500, adjust.OfflineQuota)
	assert.Equal(t, 100, adjust.RefundQuota)
	assert.Equal(t, 150, adjust.TestQuota)
	assert.Equal(t, 1, adjust.OfflineCount)
	assert.Equal(t, 2, adjust.TestCount)
}

// 真实入账只认成功订单、个人钱包（企业池入账另计）与已使用的兑换码，
// 到账额度按支付渠道还原，与对账口径一致。
func TestGetUserRechargeInflow(t *testing.T) {
	setupWalletSummary(t)
	quotaPerUnit := common.QuotaPerUnit
	topUpSeq := 0
	seedTopUp := func(userId int, status string, provider string, amount int64, money float64, orgId int) {
		t.Helper()
		topUpSeq++
		require.NoError(t, DB.Create(&TopUp{
			TradeNo:         fmt.Sprintf("wallet-summary-%d", topUpSeq),
			UserId:          userId,
			Amount:          amount,
			Money:           money,
			PaymentProvider: provider,
			Status:          status,
			OrgId:           orgId,
			CreateTime:      common.GetTimestamp(),
		}).Error)
	}
	seedTopUp(7, common.TopUpStatusSuccess, PaymentProviderCreem, 300, 0, 0)
	seedTopUp(7, common.TopUpStatusSuccess, "epay", 2, 0, 0)
	seedTopUp(7, common.TopUpStatusPending, "epay", 5, 0, 0)
	seedTopUp(7, common.TopUpStatusSuccess, "epay", 5, 0, 9)
	seedTopUp(8, common.TopUpStatusSuccess, "epay", 5, 0, 0)

	require.NoError(t, DB.Create(&Redemption{
		UserId: 1, UsedUserId: 7, Quota: 400, Status: common.RedemptionCodeStatusUsed,
		Key: "wallet-summary-used", RedeemedTime: common.GetTimestamp(),
	}).Error)
	require.NoError(t, DB.Create(&Redemption{
		UserId: 1, UsedUserId: 0, Quota: 900, Status: common.RedemptionCodeStatusEnabled,
		Key: "wallet-summary-unused",
	}).Error)

	inflow, err := GetUserRechargeInflow(7)
	require.NoError(t, err)
	assert.Equal(t, 300+int(2*quotaPerUnit), inflow.OnlineQuota)
	assert.Equal(t, 2, inflow.OnlineCount)
	assert.Equal(t, 400, inflow.RedemptionQuota)
	assert.Equal(t, 1, inflow.RedemptionCount)
}
