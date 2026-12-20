package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seedFundingLog(t *testing.T, log *Log) {
	t.Helper()
	require.NoError(t, DB.Create(log).Error)
}

// 使用日志统计直接读 logs.funding_source + logs.test_quota 原始列：
// 测试额度消耗是写入时算定的金额，不再按「测试额度优先」现场推算，
// 因此授予多少测试额度与消耗归属完全解耦。
func TestSumUsedQuotaReadsFundingColumns(t *testing.T) {
	const base = int64(1_800_000_000)

	cases := []struct {
		name      string
		seed      func(t *testing.T)
		start     int64
		end       int64
		wantTest  int
		wantQuota int
	}{
		{
			name: "测试额度列直接汇总，不受授予金额影响",
			seed: func(t *testing.T) {
				seedFundingLog(t, &Log{UserId: 7, Username: "alice", Type: LogTypeConsume, CreatedAt: base - 100,
					Quota: 300, TestQuota: 120, FundingSource: FundingSourceMixed})
			},
			wantTest:  120,
			wantQuota: 300,
		},
		{
			name: "有测试额度授予但日志未标记测试消耗时不得推算",
			seed: func(t *testing.T) {
				seedFundingLog(t, &Log{UserId: 1, Username: "root", Type: LogTypeManage, CreatedAt: base - 1000,
					Other: `{"op":{"action":"user.quota_add","params":{"target_user_id":7,"quota_value":500}}}`})
				seedFundingLog(t, &Log{UserId: 7, Username: "alice", Type: LogTypeConsume, CreatedAt: base - 100,
					Quota: 300, FundingSource: FundingSourceBalance})
			},
			wantTest:  0,
			wantQuota: 300,
		},
		{
			name: "纯测试额度行全额计入",
			seed: func(t *testing.T) {
				seedFundingLog(t, &Log{UserId: 7, Username: "alice", Type: LogTypeConsume, CreatedAt: base - 100,
					Quota: 300, TestQuota: 300, FundingSource: FundingSourceTestQuota})
			},
			wantTest:  300,
			wantQuota: 300,
		},
		{
			name: "券/订阅/企业池行不产生测试额度消耗",
			seed: func(t *testing.T) {
				seedFundingLog(t, &Log{UserId: 7, Username: "alice", Type: LogTypeConsume, CreatedAt: base - 100,
					Quota: 200, FundingSource: FundingSourceCoupon})
				seedFundingLog(t, &Log{UserId: 7, Username: "alice", Type: LogTypeConsume, CreatedAt: base - 100,
					Quota: 100, FundingSource: FundingSourceOrganization})
			},
			wantTest:  0,
			wantQuota: 300,
		},
		{
			name: "时间范围只收窄日志行，与授予时刻无关",
			seed: func(t *testing.T) {
				seedFundingLog(t, &Log{UserId: 7, Username: "alice", Type: LogTypeConsume, CreatedAt: base - 500,
					Quota: 400, TestQuota: 400, FundingSource: FundingSourceTestQuota})
				seedFundingLog(t, &Log{UserId: 7, Username: "alice", Type: LogTypeConsume, CreatedAt: base - 100,
					Quota: 200, TestQuota: 200, FundingSource: FundingSourceTestQuota})
			},
			start:     base - 400,
			wantTest:  200,
			wantQuota: 200,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setupWalletSummary(t)
			tc.seed(t)

			stat, err := SumUsedQuota(LogTypeConsume, tc.start, tc.end, "", "", "", 0, "")
			require.NoError(t, err)
			assert.Equal(t, tc.wantTest, stat.TestQuota)
			assert.Equal(t, tc.wantQuota, stat.Quota)
		})
	}
}

// funding_source 真列优先，历史行（列为空）回退 other JSON 兜底：
// 清洗任务完成前后口径一致，不会随清洗进度漂移。
func TestSumUsedQuotaFundingSourceColumnWithLegacyFallback(t *testing.T) {
	const base = int64(1_800_000_000)
	setupWalletSummary(t)

	// 真列：other 不含 billing_source，但 funding_source 已落库。
	seedFundingLog(t, &Log{UserId: 7, Username: "alice", Type: LogTypeConsume, CreatedAt: base - 100,
		Quota: 200, FundingSource: FundingSourceCoupon})
	// 历史行：funding_source 为空，回退 other JSON（空白无关匹配）。
	seedFundingLog(t, &Log{UserId: 7, Username: "alice", Type: LogTypeConsume, CreatedAt: base - 100,
		Quota: 100, Other: `{"billing_source": "coupon"}`})
	// 历史订阅行：点数仍在 quota，回退 other JSON 判定。
	seedFundingLog(t, &Log{UserId: 7, Username: "alice", Type: LogTypeConsume, CreatedAt: base - 100,
		Quota: 50, Other: `{"billing_source":"subscription"}`})
	// 真列与 other 冲突时以真列为准：other 仍带 coupon，但已清洗为余额行。
	seedFundingLog(t, &Log{UserId: 7, Username: "alice", Type: LogTypeConsume, CreatedAt: base - 100,
		Quota: 70, FundingSource: FundingSourceBalance, Other: `{"billing_source":"coupon"}`})

	stat, err := SumUsedQuota(LogTypeConsume, 0, 0, "", "", "", 0, "")
	require.NoError(t, err)
	assert.Equal(t, 300, stat.CouponQuota, "真列 200 + 历史兜底 100；被真列覆盖的 70 不计")
	assert.Equal(t, 50, stat.SubscriptionQuota)
	assert.Equal(t, 370, stat.Quota, "钱包口径 = 200 + 100 + 70，订阅点数 50 已剔除")
	assert.Equal(t, 0, stat.TestQuota)

	coupons, err := SumCouponQuotaByUserIds([]int{7})
	require.NoError(t, err)
	assert.Equal(t, 300, coupons[7])
}

// 授予侧汇总保留：钱包页/运营工作台展示平台发放了多少测试额度，
// 线下标记与 quota_adjust_marks 覆盖层口径不变。
func TestSumTestQuotaGrantedByUser(t *testing.T) {
	const base = int64(1_800_000_000)
	setupWalletSummary(t)

	seedAdjust := func(action string, params string, createdAt int64) int {
		t.Helper()
		log := &Log{
			UserId:    1,
			Username:  "root",
			Type:      LogTypeManage,
			CreatedAt: createdAt,
			Other:     `{"op":{"action":"` + action + `","params":` + params + `}}`,
		}
		require.NoError(t, DB.Create(log).Error)
		return log.Id
	}

	seedAdjust("user.quota_add", `{"target_user_id":7,"quota_value":500}`, base-1000)
	offlineId := seedAdjust("user.quota_add", `{"target_user_id":7,"quota_value":300,"mark":"offline_recharge"}`, base-900)
	seedAdjust("user.quota_subtract", `{"target_user_id":7,"quota_value":100}`, base-800)
	seedAdjust("user.quota_add", `{"target_user_id":8,"quota_value":900}`, base-700)

	granted, err := sumTestQuotaGrantedByUser([]int{7, 8}, 0, true)
	require.NoError(t, err)
	assert.Equal(t, 400, granted[7])
	assert.Equal(t, 900, granted[8])

	// 覆盖层把线下充值改回测试额度。
	require.NoError(t, DB.Create(&QuotaAdjustMark{LogId: offlineId, Mark: ""}).Error)
	granted, err = sumTestQuotaGrantedByUser([]int{7}, 0, true)
	require.NoError(t, err)
	assert.Equal(t, 700, granted[7])

	// cutoff 边界：inclusive=false 只含 cutoff 之前的授予。
	granted, err = sumTestQuotaGrantedByUser([]int{7}, base-900, false)
	require.NoError(t, err)
	assert.Equal(t, 500, granted[7])
}
