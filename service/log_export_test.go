package service

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// 日志异步导出测试：状态机（排队→生成→完成/失败/取消）、CSV 口径
// （BOM、带符号退款、利润、无快照留空）、重试/删除守卫、定时清理。
// ---------------------------------------------------------------------------

func executeLogExport(t *testing.T, payload LogExportPayload) (*model.SystemTask, LogExportResult) {
	t.Helper()
	task, err := model.CreateSystemTaskWithActiveKey(model.SystemTaskTypeLogExport, "log_export:test-"+common.GetRandomString(8), payload, LogExportState{})
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTaskWithLockGroup(task.ID, task.Type, model.SystemTaskTypeLogExport, "runner-export", common.GetTimestamp()+120)
	require.NoError(t, err)
	require.True(t, ok)
	runLogExportTask(context.Background(), claimed, "runner-export")
	reloaded, err := model.GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloaded)
	t.Cleanup(func() { _ = os.Remove(LogExportFilePath(task.TaskID)) })
	var result LogExportResult
	if reloaded.Result != "" {
		require.NoError(t, common.UnmarshalJsonStr(reloaded.Result, &result))
	}
	return reloaded, result
}

func readExportCSV(t *testing.T, taskID string) (string, [][]string) {
	t.Helper()
	data, err := os.ReadFile(LogExportFilePath(taskID))
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(string(data), "\uFEFF"), "UTF-8 BOM（Excel 直接打开）")
	lines := strings.Split(strings.TrimPrefix(string(data), "\uFEFF"), "\n")
	rows := make([][]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		rows = append(rows, strings.Split(line, ","))
	}
	return string(data), rows
}

// TestLogExportUsageCSV 使用日志导出口径：表头、快照金额、利润=下游实付−渠道
// 实收、退款行带符号、无快照行留空（绝不现算）。
func TestLogExportUsageCSV(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)

	// 消费行：下游实付 10000，应收 5000，抵扣 1000，实收 4000 → 利润 6000。
	consumeOther := map[string]interface{}{"admin_info": map[string]interface{}{
		"upstream_paid_quota": 4000, "upstream_discount": 0.8,
		"upstream_official_quota": 5000, "channel_receivable_quota": 5000,
		"channel_credit_deducted": 1000,
	}}
	data, err := common.Marshal(consumeOther)
	require.NoError(t, err)
	require.NoError(t, model.LOG_DB.Create(&model.Log{
		CreatedAt: 1700000000, Type: model.LogTypeConsume, UserId: 1, ModelName: "m1",
		Quota: 10000, PromptTokens: 100, CompletionTokens: 50, ChannelId: 1,
		RequestId: "req-1", Other: string(data),
	}).Error)

	// 退款行：下游实付 −10000，快照带符号（应收 −5000、回补 −1000、实收 −4000）。
	refundOther := map[string]interface{}{"admin_info": map[string]interface{}{
		"upstream_paid_quota": -4000, "upstream_discount": 0.8,
		"upstream_official_quota": -5000, "channel_receivable_quota": -5000,
		"channel_credit_deducted": -1000,
	}}
	data, err = common.Marshal(refundOther)
	require.NoError(t, err)
	require.NoError(t, model.LOG_DB.Create(&model.Log{
		CreatedAt: 1700000100, Type: model.LogTypeRefund, UserId: 1, ModelName: "m1",
		Quota: 10000, ChannelId: 1, RequestId: "req-2", Other: string(data),
	}).Error)

	// 无快照行：金额留空。
	require.NoError(t, model.LOG_DB.Create(&model.Log{
		CreatedAt: 1700000200, Type: model.LogTypeConsume, UserId: 1, ModelName: "m2",
		Quota: 700, ChannelId: 1, RequestId: "req-3", Other: `{}`,
	}).Error)

	task, result := executeLogExport(t, LogExportPayload{Kind: LogExportKindUsage, Filename: "usage.csv"})
	assert.Equal(t, model.SystemTaskStatusSucceeded, task.Status)
	assert.Equal(t, LogExportPhaseCompleted, result.Phase)
	assert.Equal(t, 3, result.Rows)
	assert.Positive(t, result.Size)
	assert.Equal(t, "usage.csv", result.Filename)
	assert.Greater(t, result.ExpiresAt, common.GetTimestamp(), "24h 下载有效期")

	_, rows := readExportCSV(t, task.TaskID)
	require.Len(t, rows, 4)
	assert.Equal(t, []string{"时间", "请求ID", "渠道", "模型", "tokens", "下游实付", "渠道应收", "渠道实收", "利润", "优惠状态"}, rows[0])
	assert.Equal(t, "req-1", rows[1][1])
	assert.Equal(t, "150", rows[1][4])
	assert.NotEmpty(t, rows[1][5])
	assert.NotEmpty(t, rows[1][6])
	assert.NotEmpty(t, rows[1][7])
	assert.NotEmpty(t, rows[1][8])
	assert.Contains(t, rows[1][9], "余额抵扣")
	assert.Contains(t, rows[2][9], "余额回补")
	assert.True(t, strings.HasPrefix(rows[2][5], "-") || strings.Contains(rows[2][5], "-"), "退款行下游实付带负号")
	assert.Equal(t, "req-3", rows[3][1])
	assert.Empty(t, rows[3][6], "无快照应收留空")
	assert.Empty(t, rows[3][7], "无快照实收留空")
	assert.Empty(t, rows[3][8], "无快照利润留空")
	assert.Equal(t, "—", rows[3][9])
}

// TestLogExportTaskCSV 任务日志导出：任务维度快照列、老任务应收回退实收。
func TestLogExportTaskCSV(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	task := makeTask(1, 1, 8000, 0, BillingSourceWallet, 0)
	task.SubmitTime = 1700000000
	task.UpstreamPaidQuota = 3000
	task.UpstreamDiscount = 0.6
	task.UpstreamSnapshotted = true
	require.NoError(t, model.DB.Create(task).Error)

	exported, result := executeLogExport(t, LogExportPayload{Kind: LogExportKindTask})
	assert.Equal(t, model.SystemTaskStatusSucceeded, exported.Status)
	assert.Equal(t, 1, result.Rows)

	_, rows := readExportCSV(t, exported.TaskID)
	require.Len(t, rows, 2)
	assert.Equal(t, []string{"提交时间", "任务ID", "平台", "动作", "渠道", "模型", "状态", "下游实付", "渠道应收", "渠道实收", "利润", "优惠状态"}, rows[0])
	assert.Equal(t, task.TaskID, rows[1][1])
	assert.NotEmpty(t, rows[1][8], "老任务无应收列回退实收")
	assert.NotEmpty(t, rows[1][10])
}

// TestLogExportCancel 取消控制：每批重读 payload，取消后任务失败、半成品回收。
func TestLogExportCancel(t *testing.T) {
	truncate(t)
	payload := LogExportPayload{Kind: LogExportKindUsage, Control: LogExportControlCancel}
	task, err := model.CreateSystemTaskWithActiveKey(model.SystemTaskTypeLogExport, "log_export:cancel-test", payload, LogExportState{})
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTaskWithLockGroup(task.ID, task.Type, model.SystemTaskTypeLogExport, "runner-export", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, ok)
	runLogExportTask(context.Background(), claimed, "runner-export")

	reloaded, err := model.GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	assert.Equal(t, model.SystemTaskStatusFailed, reloaded.Status)
	assert.Contains(t, reloaded.Error, "取消")
	_, statErr := os.Stat(LogExportFilePath(task.TaskID))
	assert.True(t, os.IsNotExist(statErr), "取消后半成品文件回收")
}

// TestLogExportRetryDeleteGuards 重试仅限失败任务；删除仅限终态任务。
func TestLogExportRetryDeleteGuards(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	require.NoError(t, model.LOG_DB.Create(&model.Log{
		CreatedAt: 1700000000, Type: model.LogTypeConsume, UserId: 1, ModelName: "m", Quota: 100, ChannelId: 1, Other: `{}`,
	}).Error)

	task, _ := executeLogExport(t, LogExportPayload{Kind: LogExportKindUsage})
	_, err := RetryLogExport(task.TaskID)
	assert.Error(t, err, "完成任务不可重试")
	require.NoError(t, DeleteLogExport(task.TaskID))
	_, statErr := os.Stat(LogExportFilePath(task.TaskID))
	assert.True(t, os.IsNotExist(statErr), "删除任务同时回收文件")

	// 失败任务可重试：原参数新建任务。
	failed, err := model.CreateSystemTaskWithActiveKey(model.SystemTaskTypeLogExport, "log_export:failed-test", LogExportPayload{Kind: LogExportKindUsage}, LogExportState{})
	require.NoError(t, err)
	require.NoError(t, model.DB.Model(&model.SystemTask{}).Where("task_id = ?", failed.TaskID).
		Updates(map[string]any{"status": model.SystemTaskStatusFailed, "error": "boom", "active_key": nil}).Error)
	retried, err := RetryLogExport(failed.TaskID)
	require.NoError(t, err)
	assert.Equal(t, model.SystemTaskStatusPending, retried.Status)
	assert.NotEqual(t, failed.TaskID, retried.TaskID)
}

// TestLogExportCleanup 定时清理：超 24h 文件回收、新文件保留、
// 7 天前终态任务行删除。
func TestLogExportCleanup(t *testing.T) {
	truncate(t)
	require.NoError(t, os.MkdirAll(LogExportDir, 0o755))

	oldPath := LogExportFilePath("systask_cleanup_old")
	newPath := LogExportFilePath("systask_cleanup_new")
	require.NoError(t, os.WriteFile(oldPath, []byte("old"), 0o644))
	require.NoError(t, os.WriteFile(newPath, []byte("new"), 0o644))
	t.Cleanup(func() {
		_ = os.Remove(oldPath)
		_ = os.Remove(newPath)
	})
	past := time.Now().Add(-25 * time.Hour)
	require.NoError(t, os.Chtimes(oldPath, past, past))

	// 7 天前的终态任务行（文件已不存在也要能删行）。
	stale, err := model.CreateSystemTaskWithActiveKey(model.SystemTaskTypeLogExport, "log_export:stale-row", LogExportPayload{Kind: LogExportKindUsage}, LogExportState{})
	require.NoError(t, err)
	require.NoError(t, model.DB.Model(&model.SystemTask{}).Where("task_id = ?", stale.TaskID).
		Updates(map[string]any{"status": model.SystemTaskStatusSucceeded, "active_key": nil, "updated_at": common.GetTimestamp() - 8*24*3600}).Error)

	cleanup, err := model.CreateSystemTask(model.SystemTaskTypeLogExportCleanup, LogExportCleanupPayload{}, nil)
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTaskWithLockGroup(cleanup.ID, cleanup.Type, model.SystemTaskTypeLogExport, "runner-cleanup", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, ok)
	runLogExportCleanupTask(context.Background(), claimed, "runner-cleanup")

	_, statErr := os.Stat(oldPath)
	assert.True(t, os.IsNotExist(statErr), "超 24h 文件回收")
	_, statErr = os.Stat(newPath)
	assert.NoError(t, statErr, "新文件保留")
	deleted, err := model.GetSystemTaskByTaskID(stale.TaskID)
	require.NoError(t, err)
	assert.Nil(t, deleted, "陈旧终态任务行删除")
}