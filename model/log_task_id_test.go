package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestCreateLogDerivesTaskIDColumn 锁定写入派生契约：写任务日志的各路径只往 other 塞
// task_id，真列必须由 createLog 落列，否则按任务定位日志行（结算回填/退款拆分/请求 ID
// 复用）走索引时查不到行。
func TestCreateLogDerivesTaskIDColumn(t *testing.T) {
	truncateTables(t)

	require.NoError(t, createLog(&Log{UserId: 1, Type: LogTypeConsume,
		Other: `{"task_id":"t-derive","is_task":true}`}))

	var derived Log
	require.NoError(t, LOG_DB.Where("task_id = ?", "t-derive").First(&derived).Error)
	assert.Equal(t, "t-derive", derived.TaskID)

	// 无 task_id 的普通行不落列。
	require.NoError(t, createLog(&Log{UserId: 1, Type: LogTypeConsume, Other: `{"model_ratio":2}`}))
	var plain Log
	require.NoError(t, LOG_DB.Where("other LIKE ?", `%"model_ratio":2%`).First(&plain).Error)
	assert.Empty(t, plain.TaskID)
}

// TestTaskPreConsumeLog 保护预扣行定位口径（结算回填与退款拆分都依赖它）：
// 历史行未回填真列时必须回退命中；结算行（task_settle）绝不能被当成预扣行——否则用量、
// 秒数与上游快照会被写进错误的行，退款按错误口径冲销。
func TestTaskPreConsumeLog(t *testing.T) {
	truncateTables(t)

	// 仅历史预扣行（真列未回填）：回退 other LIKE 命中。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 1, Type: LogTypeConsume,
		Other: `{"task_id":"t-legacy","is_task":true}`}).Error)
	legacy, err := taskPreConsumeLog("t-legacy")
	require.NoError(t, err)
	assert.Equal(t, "t-legacy", logOtherTaskID(legacy.Other))

	// 回填后走真列命中同一行。
	require.NoError(t, backfillLogTaskID())
	backfilled, err := taskPreConsumeLog("t-legacy")
	require.NoError(t, err)
	assert.Equal(t, legacy.Id, backfilled.Id)

	// 预扣行未回填、结算行已带真列：必须仍定位到预扣行。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 1, Type: LogTypeConsume,
		Other: `{"task_id":"t-mixed","is_task":true}`}).Error)
	require.NoError(t, LOG_DB.Create(&Log{UserId: 1, Type: LogTypeConsume, TaskSettle: true,
		TaskID: "t-mixed", Other: `{"task_id":"t-mixed"}`}).Error)
	mixed, err := taskPreConsumeLog("t-mixed")
	require.NoError(t, err)
	assert.False(t, mixed.TaskSettle)

	// 只有结算行时无预扣行可定位。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 1, Type: LogTypeConsume, TaskSettle: true,
		TaskID: "t-settle-only", Other: `{"task_id":"t-settle-only"}`}).Error)
	_, err = taskPreConsumeLog("t-settle-only")
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

// TestBackfillLogTaskID 保护历史行回填：只补 other 含 task_id 且真列为空的行，
// 已有真列的行与普通行不动，且重复执行结果不变（幂等）。
func TestBackfillLogTaskID(t *testing.T) {
	truncateTables(t)

	require.NoError(t, LOG_DB.Create(&Log{UserId: 1, Type: LogTypeConsume, Other: `{"task_id":"t1"}`}).Error)
	require.NoError(t, LOG_DB.Create(&Log{UserId: 1, Type: LogTypeConsume, Other: `{"model_ratio":2}`}).Error)
	require.NoError(t, LOG_DB.Create(&Log{UserId: 1, Type: LogTypeRefund, TaskID: "t2", Other: `{"task_id":"t2"}`}).Error)

	require.NoError(t, backfillLogTaskID())
	assert.Equal(t, []string{"t1", "", "t2"}, logTaskIDColumn(t))

	require.NoError(t, backfillLogTaskID())
	assert.Equal(t, []string{"t1", "", "t2"}, logTaskIDColumn(t))
}

// TestGetTaskConsumeLogTestQuotaNetLegacyRows 保护退款拆分口径：历史行未回填真列时
// 仍须按 other.task_id 汇总测试额度净额，否则退款会全额回余额池、测试额度被虚增。
func TestGetTaskConsumeLogTestQuotaNetLegacyRows(t *testing.T) {
	truncateTables(t)

	require.NoError(t, LOG_DB.Create(&Log{UserId: 1, Type: LogTypeConsume, Quota: 100,
		TestQuota: 40, Other: `{"task_id":"t-net"}`}).Error)
	require.NoError(t, LOG_DB.Create(&Log{UserId: 1, Type: LogTypeRefund, Quota: 30,
		TestQuota: 10, Other: `{"task_id":"t-net"}`}).Error)

	net, err := GetTaskConsumeLogTestQuotaNet("t-net")
	require.NoError(t, err)
	assert.Equal(t, 30, net)

	require.NoError(t, backfillLogTaskID())
	net, err = GetTaskConsumeLogTestQuotaNet("t-net")
	require.NoError(t, err)
	assert.Equal(t, 30, net)
}

func logTaskIDColumn(t *testing.T) []string {
	t.Helper()
	var logs []Log
	require.NoError(t, LOG_DB.Order("id ASC").Find(&logs).Error)
	ids := make([]string, 0, len(logs))
	for _, log := range logs {
		ids = append(ids, log.TaskID)
	}
	return ids
}
