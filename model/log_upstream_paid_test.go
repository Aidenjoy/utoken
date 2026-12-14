package model

import (
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMergeUpstreamPaidIntoOther 锁定快照合并契约：写入 admin_info 快照键
// （应收恒写、抵扣仅非零、窗口标记仅 true）、保留既有键、既有饱和标记优先、
// 空/非法 other 不阻断回填。
func TestMergeUpstreamPaidIntoOther(t *testing.T) {
	t.Run("空 other 新建对象", func(t *testing.T) {
		merged := mergeUpstreamPaidIntoOther("", 4000, 0.8, 5000, 5000, 0, false, false, nil)
		other, err := common.StrToMap(merged)
		require.NoError(t, err)
		adminInfo, ok := other["admin_info"].(map[string]interface{})
		require.True(t, ok)
		assert.Equal(t, float64(4000), adminInfo["upstream_paid_quota"])
		assert.Equal(t, 0.8, adminInfo["upstream_discount"])
		assert.Equal(t, float64(5000), adminInfo["upstream_official_quota"])
		assert.Equal(t, float64(5000), adminInfo["channel_receivable_quota"])
		assert.NotContains(t, adminInfo, "channel_credit_deducted", "零抵扣不写键")
		assert.NotContains(t, adminInfo, "channel_full_price", "非窗口不写键")
	})

	t.Run("抵扣与窗口标记", func(t *testing.T) {
		merged := mergeUpstreamPaidIntoOther("", 1000, 1, 5000, 5000, 4000, true, false, nil)
		other, err := common.StrToMap(merged)
		require.NoError(t, err)
		adminInfo := other["admin_info"].(map[string]interface{})
		assert.Equal(t, float64(1000), adminInfo["upstream_paid_quota"])
		assert.Equal(t, float64(5000), adminInfo["channel_receivable_quota"])
		assert.Equal(t, float64(4000), adminInfo["channel_credit_deducted"])
		assert.Equal(t, true, adminInfo["channel_full_price"])

		// 重算归零时清除旧标记（幂等写回不残留）。
		merged = mergeUpstreamPaidIntoOther(merged, 5000, 0.8, 5000, 4000, 0, false, false, nil)
		other, err = common.StrToMap(merged)
		require.NoError(t, err)
		adminInfo = other["admin_info"].(map[string]interface{})
		assert.NotContains(t, adminInfo, "channel_credit_deducted")
		assert.NotContains(t, adminInfo, "channel_full_price")
	})

	t.Run("保留既有键", func(t *testing.T) {
		src := `{"task_id":"t1","group_ratio":2,"admin_info":{"request_url":"https://upstream"}}`
		merged := mergeUpstreamPaidIntoOther(src, 4000, 0.8, 5000, 5000, 0, false, false, nil)
		other, err := common.StrToMap(merged)
		require.NoError(t, err)
		assert.Equal(t, "t1", other["task_id"])
		assert.Equal(t, float64(2), other["group_ratio"])
		adminInfo := other["admin_info"].(map[string]interface{})
		assert.Equal(t, "https://upstream", adminInfo["request_url"])
		assert.Equal(t, float64(4000), adminInfo["upstream_paid_quota"])
	})

	t.Run("clamp 补记且不覆盖既有饱和标记", func(t *testing.T) {
		clamp := &common.QuotaClamp{Op: "test", Kind: common.QuotaClampOverflow, Original: 1e18, Clamped: common.MaxQuota}
		merged := mergeUpstreamPaidIntoOther("", 1, 0.5, 2, 2, 0, false, false, clamp)
		other, err := common.StrToMap(merged)
		require.NoError(t, err)
		adminInfo := other["admin_info"].(map[string]interface{})
		require.Contains(t, adminInfo, "quota_saturation")

		src := `{"admin_info":{"quota_saturation":{"op":"submit"}}}`
		merged = mergeUpstreamPaidIntoOther(src, 1, 0.5, 2, 2, 0, false, false, clamp)
		other, err = common.StrToMap(merged)
		require.NoError(t, err)
		adminInfo = other["admin_info"].(map[string]interface{})
		saturation := adminInfo["quota_saturation"].(map[string]interface{})
		assert.Equal(t, "submit", saturation["op"])
	})

	t.Run("非法 other 不阻断", func(t *testing.T) {
		merged := mergeUpstreamPaidIntoOther("not-json", 4000, 0.8, 5000, 5000, 0, false, false, nil)
		other, err := common.StrToMap(merged)
		require.NoError(t, err)
		adminInfo, ok := other["admin_info"].(map[string]interface{})
		require.True(t, ok)
		assert.Equal(t, float64(4000), adminInfo["upstream_paid_quota"])
	})
}

// TestUpdateTaskConsumeLogUpstreamPaid 锁定回填目标行：只更新最早的预扣消费行
// （上游对账唯一计入行），同任务的结算差额行与退款行不得被触碰。
func TestUpdateTaskConsumeLogUpstreamPaid(t *testing.T) {
	truncateTables(t)

	taskID := "task_upstream_backfill"
	other := fmt.Sprintf(`{"task_id":"%s","admin_info":{"keep":"yes"}}`, taskID)
	pre := &Log{Type: LogTypeConsume, UserId: 1, ModelName: "m", Other: other}
	require.NoError(t, LOG_DB.Create(pre).Error)
	settle := &Log{Type: LogTypeConsume, TaskSettle: true, UserId: 1, ModelName: "m", Other: other}
	require.NoError(t, LOG_DB.Create(settle).Error)
	refund := &Log{Type: LogTypeRefund, UserId: 1, ModelName: "m", Other: other}
	require.NoError(t, LOG_DB.Create(refund).Error)

	affected, err := UpdateTaskConsumeLogUpstreamPaid(taskID, 4000, 0.8, 5000, 5000, 0, false, false, nil)
	require.NoError(t, err)
	assert.Equal(t, int64(1), affected)

	var reloadedPre Log
	require.NoError(t, LOG_DB.First(&reloadedPre, pre.Id).Error)
	otherMap, err := common.StrToMap(reloadedPre.Other)
	require.NoError(t, err)
	adminInfo := otherMap["admin_info"].(map[string]interface{})
	assert.Equal(t, float64(4000), adminInfo["upstream_paid_quota"])
	assert.Equal(t, 0.8, adminInfo["upstream_discount"])
	assert.Equal(t, float64(5000), adminInfo["upstream_official_quota"])
	assert.Equal(t, float64(5000), adminInfo["channel_receivable_quota"])
	assert.Equal(t, "yes", adminInfo["keep"])

	for _, id := range []int{settle.Id, refund.Id} {
		var row Log
		require.NoError(t, LOG_DB.First(&row, id).Error)
		assert.Equal(t, other, row.Other, "非预扣行不得被回填")
	}

	affected, err = UpdateTaskConsumeLogUpstreamPaid("task_missing", 1, 0.5, 2, 2, 0, false, false, nil)
	require.NoError(t, err)
	assert.Equal(t, int64(0), affected)

	affected, err = UpdateTaskConsumeLogUpstreamPaid("", 1, 0.5, 2, 2, 0, false, false, nil)
	require.NoError(t, err)
	assert.Equal(t, int64(0), affected)
}

// TestStripAdminOnlyLogFieldsHidesUpstreamPaid 回归敏感信息剥离：上游支付快照
// 全部挂在 admin_info 下，普通用户/代理商视图必须一个键都拿不到。
func TestStripAdminOnlyLogFieldsHidesUpstreamPaid(t *testing.T) {
	log := &Log{
		Other: `{"task_id":"t1","admin_info":{"upstream_paid_quota":4000,"upstream_discount":0.8,"upstream_official_quota":5000,"channel_receivable_quota":5000,"channel_credit_deducted":1000,"channel_full_price":true,"quota_saturation":{"op":"x"}}}`,
	}
	StripAdminOnlyLogFields([]*Log{log})
	assert.NotContains(t, log.Other, "admin_info")
	assert.NotContains(t, log.Other, "upstream_paid_quota")
	assert.NotContains(t, log.Other, "upstream_discount")
	assert.NotContains(t, log.Other, "upstream_official_quota")
	assert.NotContains(t, log.Other, "channel_receivable_quota")
	assert.NotContains(t, log.Other, "channel_credit_deducted")
	assert.NotContains(t, log.Other, "channel_full_price")
	assert.Contains(t, log.Other, "task_id")
}
