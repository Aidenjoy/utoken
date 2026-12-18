package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seedTestQuotaConsume(t *testing.T, userId int, username string, quota int, subscriptionQuota int, createdAt int64, modelName string, other string) {
	t.Helper()
	require.NoError(t, DB.Create(&Log{
		UserId:            userId,
		Username:          username,
		Type:              LogTypeConsume,
		Quota:             quota,
		SubscriptionQuota: subscriptionQuota,
		CreatedAt:         createdAt,
		ModelName:         modelName,
		Other:             other,
	}).Error)
}

func seedTestQuotaAdjust(t *testing.T, params string, createdAt int64) int {
	t.Helper()
	log := &Log{
		UserId:    1,
		Username:  "root",
		Type:      LogTypeManage,
		CreatedAt: createdAt,
		Other:     `{"op":{"action":"user.quota_add","params":` + params + `}}`,
	}
	require.NoError(t, DB.Create(log).Error)
	return log.Id
}

// 测试额度消耗按「测试额度优先」累计推算：先扣测试额度、用尽才扣充值，
// 范围内取两个时间截点的差值，因此时间范围不会重复计入历史已消耗的测试额度。
func TestSumUsedQuotaTestQuotaImputation(t *testing.T) {
	const base = int64(1_800_000_000)

	cases := []struct {
		name  string
		seed  func(t *testing.T)
		start int64
		end   int64
		want  int
	}{
		{
			name: "消耗未超出测试额度时全部归属测试额度",
			seed: func(t *testing.T) {
				seedTestQuotaAdjust(t, `{"target_user_id":7,"quota_value":500}`, base-1000)
				seedTestQuotaConsume(t, 7, "alice", 300, 0, base-100, "", `{}`)
			},
			want: 300,
		},
		{
			name: "消耗超出测试额度时封顶于测试额度净额",
			seed: func(t *testing.T) {
				seedTestQuotaAdjust(t, `{"target_user_id":7,"quota_value":500}`, base-1000)
				seedTestQuotaConsume(t, 7, "alice", 800, 0, base-100, "", `{}`)
			},
			want: 500,
		},
		{
			name: "范围前已消耗的测试额度不重复计入",
			seed: func(t *testing.T) {
				seedTestQuotaAdjust(t, `{"target_user_id":7,"quota_value":500}`, base-1000)
				seedTestQuotaConsume(t, 7, "alice", 300, 0, base-500, "", `{}`)
				seedTestQuotaConsume(t, 7, "alice", 400, 0, base-100, "", `{}`)
			},
			start: base - 400,
			want:  200,
		},
		{
			name: "已标记线下充值的调额不算测试额度",
			seed: func(t *testing.T) {
				seedTestQuotaAdjust(t, `{"target_user_id":7,"quota_value":500,"mark":"offline_recharge"}`, base-1000)
				seedTestQuotaConsume(t, 7, "alice", 300, 0, base-100, "", `{}`)
			},
			want: 0,
		},
		{
			name: "覆盖层把线下充值改回测试额度",
			seed: func(t *testing.T) {
				logId := seedTestQuotaAdjust(t, `{"target_user_id":7,"quota_value":500,"mark":"offline_recharge"}`, base-1000)
				require.NoError(t, DB.Create(&QuotaAdjustMark{LogId: logId, Mark: ""}).Error)
				seedTestQuotaConsume(t, 7, "alice", 300, 0, base-100, "", `{}`)
			},
			want: 300,
		},
		{
			name: "优惠券、订阅点数与企业池支付不参与推算",
			seed: func(t *testing.T) {
				seedTestQuotaAdjust(t, `{"target_user_id":7,"quota_value":500}`, base-1000)
				seedTestQuotaConsume(t, 7, "alice", 200, 0, base-100, "", `{"billing_source":"coupon"}`)
				seedTestQuotaConsume(t, 7, "alice", 0, 100, base-100, "", `{"billing_source":"subscription"}`)
				seedTestQuotaConsume(t, 7, "alice", 100, 0, base-100, "", `{"billing_source":"organization"}`)
				seedTestQuotaConsume(t, 7, "alice", 50, 0, base-100, "", `{}`)
			},
			want: 50,
		},
		{
			name: "范围结束之后发放的测试额度不追溯",
			seed: func(t *testing.T) {
				seedTestQuotaAdjust(t, `{"target_user_id":7,"quota_value":500}`, base+100)
				seedTestQuotaConsume(t, 7, "alice", 300, 0, base-100, "", `{}`)
			},
			end:  base,
			want: 0,
		},
		{
			name: "净额为负的未标记调减不产生测试额度消耗",
			seed: func(t *testing.T) {
				log := &Log{
					UserId:    1,
					Username:  "root",
					Type:      LogTypeManage,
					CreatedAt: base - 1000,
					Other:     `{"op":{"action":"user.quota_subtract","params":{"target_user_id":7,"quota_value":100}}}`,
				}
				require.NoError(t, DB.Create(log).Error)
				seedTestQuotaConsume(t, 7, "alice", 300, 0, base-100, "", `{}`)
			},
			want: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setupWalletSummary(t)
			tc.seed(t)

			stat, err := SumUsedQuota(LogTypeConsume, tc.start, tc.end, "", "", "", 0, "")
			require.NoError(t, err)
			assert.Equal(t, tc.want, stat.TestQuota)
		})
	}
}

// 推算按用户各自进行：测试额度不是全局资金池，用户名筛选与其他筛选都必须作用于
// 参与推算的累计消耗。
func TestSumUsedQuotaTestQuotaScopesByUserAndModel(t *testing.T) {
	const base = int64(1_800_000_000)
	setupWalletSummary(t)

	seedTestQuotaAdjust(t, `{"target_user_id":7,"quota_value":500}`, base-1000)
	seedTestQuotaConsume(t, 7, "alice", 300, 0, base-100, "model-a", `{}`)
	seedTestQuotaConsume(t, 7, "alice", 200, 0, base-100, "model-b", `{}`)
	seedTestQuotaConsume(t, 8, "bob", 100, 0, base-100, "model-a", `{}`)

	stat, err := SumUsedQuota(LogTypeConsume, 0, 0, "", "", "", 0, "")
	require.NoError(t, err)
	assert.Equal(t, 500, stat.TestQuota, "alice 封顶于测试额度，bob 无测试额度")

	stat, err = SumUsedQuota(LogTypeConsume, 0, 0, "", "alice", "", 0, "")
	require.NoError(t, err)
	assert.Equal(t, 500, stat.TestQuota)

	stat, err = SumUsedQuota(LogTypeConsume, 0, 0, "", "bob", "", 0, "")
	require.NoError(t, err)
	assert.Equal(t, 0, stat.TestQuota, "他人测试额度不得跨用户共享")

	stat, err = SumUsedQuota(LogTypeConsume, 0, 0, "model-b", "", "", 0, "")
	require.NoError(t, err)
	assert.Equal(t, 200, stat.TestQuota, "累计消耗按模型筛选，只推算该模型的消耗")
}
