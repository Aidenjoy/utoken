package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGetTaskConsumeLogUpstreamPaid 锁定任务消费行上游快照的解析口径：
// 显式 0 快照（测试渠道）也是有效快照；无 admin_info 快照的行 Present=false；
// 历史行缺 channel_receivable_quota 时应收回退实付原值（不凭空补记）。
func TestGetTaskConsumeLogUpstreamPaid(t *testing.T) {
	truncateTables(t)
	require.NoError(t, LOG_DB.Create(&Log{
		Type:      LogTypeConsume,
		UserId:    1,
		ModelName: "test-model",
		Other:     `{"task_id":"task-1","admin_info":{"upstream_paid_quota":2000,"upstream_discount":0.8,"upstream_official_quota":2500}}`,
	}).Error)
	require.NoError(t, LOG_DB.Create(&Log{
		Type:      LogTypeConsume,
		UserId:    1,
		ModelName: "test-model",
		Other:     `{"money_unit":"micro","task_id":"task-trial","admin_info":{"upstream_paid_quota":0,"upstream_discount":0,"upstream_official_quota":2500}}`,
	}).Error)
	require.NoError(t, LOG_DB.Create(&Log{
		Type:      LogTypeConsume,
		UserId:    1,
		ModelName: "test-model",
		Other:     `{"task_id":"task-plain"}`,
	}).Error)
	require.NoError(t, LOG_DB.Create(&Log{
		Type:      LogTypeConsume,
		UserId:    1,
		ModelName: "test-model",
		Other:     `{"money_unit":"micro","task_id":"task-new","admin_info":{"upstream_paid_quota":1500,"upstream_discount":0.8,"upstream_official_quota":2500,"channel_receivable_quota":2000,"channel_credit_deducted":500}}`,
	}).Error)

	snapshot, err := GetTaskConsumeLogUpstreamPaid("task-1")
	require.NoError(t, err)
	require.True(t, snapshot.Present)
	// 无 money_unit 标记的历史行按整数 quota 读入，读时换算为 micro。
	assert.Equal(t, int64(2000*common.MicroPerQuota), snapshot.Paid)
	assert.Equal(t, 0.8, snapshot.Ratio)
	assert.Equal(t, int64(2500*common.MicroPerQuota), snapshot.Official)
	assert.Equal(t, int64(2000*common.MicroPerQuota), snapshot.Receivable, "历史行应收回退实付")
	assert.Equal(t, int64(0), snapshot.Deducted)

	snapshot, err = GetTaskConsumeLogUpstreamPaid("task-trial")
	require.NoError(t, err)
	assert.True(t, snapshot.Present, "测试渠道 0 快照也是有效快照")
	assert.Equal(t, int64(0), snapshot.Paid)

	snapshot, err = GetTaskConsumeLogUpstreamPaid("task-plain")
	require.NoError(t, err)
	assert.False(t, snapshot.Present)

	snapshot, err = GetTaskConsumeLogUpstreamPaid("task-absent")
	require.NoError(t, err)
	assert.False(t, snapshot.Present)

	snapshot, err = GetTaskConsumeLogUpstreamPaid("task-new")
	require.NoError(t, err)
	require.True(t, snapshot.Present)
	assert.Equal(t, int64(1500), snapshot.Paid)
	assert.Equal(t, int64(2000), snapshot.Receivable)
	assert.Equal(t, int64(500), snapshot.Deducted)
}
