package service

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setupLogExportCurrency 固定 CNY/汇率 1/QuotaPerUnit 500000，
// 使导出金额可断言精确字符串（quota 10000 → 0.02000000）。
func setupLogExportCurrency(t *testing.T) {
	t.Helper()
	gs := operation_setting.GetGeneralSetting()
	oldType, oldRate, oldUnit := gs.QuotaDisplayType, operation_setting.USDExchangeRate, common.QuotaPerUnit
	gs.QuotaDisplayType = operation_setting.QuotaDisplayTypeCNY
	operation_setting.USDExchangeRate = 1
	common.QuotaPerUnit = 500000
	t.Cleanup(func() {
		gs.QuotaDisplayType = oldType
		operation_setting.USDExchangeRate = oldRate
		common.QuotaPerUnit = oldUnit
	})
}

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

// TestLogExportUsageCSV 使用日志导出口径：表头（tokens 八列 + 费率列 + 金额带币种表头）、
// 快照金额纯数字（Excel 货币自动格式回归）、利润=下游实付−渠道实收、
// 退款行带符号、无快照行留空（绝不现算）、原始 tokens 回退缩放快照。
func TestLogExportUsageCSV(t *testing.T) {
	truncate(t)
	setupLogExportCurrency(t)
	seedChannel(t, 1)

	// 消费行：下游实付 10000，应收 5000，抵扣 1000，实收 4000 → 利润 6000。
	consumeOther := map[string]interface{}{
		"cache_tokens":             256,
		"cache_creation_tokens_5m": 60,
		"cache_creation_tokens_1h": 70,
		"admin_info": map[string]interface{}{
			"upstream_paid_quota": 4000, "upstream_discount": 0.8,
			"upstream_official_quota": 5000, "channel_receivable_quota": 5000,
			"channel_credit_deducted": 1000,
		},
	}
	data, err := common.Marshal(consumeOther)
	require.NoError(t, err)
	require.NoError(t, model.LOG_DB.Create(&model.Log{
		CreatedAt: 1700000000, Type: model.LogTypeConsume, UserId: 1, ModelName: "m1",
		Quota: 10000 * common.MicroPerQuota, PromptTokens: 100, CompletionTokens: 50, ChannelId: 1,
		RequestId: "req-1", UpstreamRequestId: "up-1", Other: string(data),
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
		Quota: 10000 * common.MicroPerQuota, ChannelId: 1, RequestId: "req-2", Other: string(data),
	}).Error)

	// 无快照行：金额留空。
	require.NoError(t, model.LOG_DB.Create(&model.Log{
		CreatedAt: 1700000200, Type: model.LogTypeConsume, UserId: 1, ModelName: "m2",
		Quota: 700 * common.MicroPerQuota, ChannelId: 1, RequestId: "req-3", Other: `{}`,
	}).Error)

	// 费率缩放行：upstream 列缺失输出时回退缩放快照；缓存不被缩放，两口径同值。
	scaledOther := map[string]interface{}{
		"cache_tokens":             250,
		"cache_creation_tokens":    100,
		"cache_creation_tokens_5m": 60,
		"cache_creation_tokens_1h": 70,
		"admin_info": map[string]interface{}{
			"token_rate_scale": map[string]interface{}{"rate": 0.3, "original_completion_tokens": 100},
		},
	}
	data, err = common.Marshal(scaledOther)
	require.NoError(t, err)
	require.NoError(t, model.LOG_DB.Create(&model.Log{
		CreatedAt: 1700000300, Type: model.LogTypeConsume, UserId: 1, ModelName: "m3",
		Quota: 900 * common.MicroPerQuota, PromptTokens: 400, CompletionTokens: 30, ChannelId: 1,
		UpstreamPromptTokens: 400, RequestId: "req-4", Other: string(data),
	}).Error)

	task, result := executeLogExport(t, LogExportPayload{Kind: LogExportKindUsage, Filename: "usage.csv"})
	assert.Equal(t, model.SystemTaskStatusSucceeded, task.Status)
	assert.Equal(t, LogExportPhaseCompleted, result.Phase)
	assert.Equal(t, 4, result.Rows)
	assert.Positive(t, result.Size)
	assert.Equal(t, "usage.csv", result.Filename)
	assert.Greater(t, result.ExpiresAt, common.GetTimestamp(), "24h 下载有效期")

	_, rows := readExportCSV(t, task.TaskID)
	require.Len(t, rows, 5)
	assert.Equal(t, []string{"请求 ID", "上游请求 ID", "时间", "渠道", "模型", "原始 Tokens 输入", "原始 Tokens 输出", "原始 Tokens 缓存", "原始 Tokens 缓存写入", "费率", "Tokens 输入", "Tokens 输出", "Tokens 缓存", "Tokens 缓存写入", "费用(¥)", "渠道应收(¥)", "渠道实收(¥)", "利润(¥)", "优惠状态"}, rows[0], "表头列名与日志页表格列名一致")
	assert.Equal(t, "req-1", rows[1][0], "请求 ID 在时间列前")
	assert.Equal(t, "up-1", rows[1][1], "上游请求 ID 紧随请求 ID")
	assert.Equal(t, []string{"100", "50", "256", "130", "1", "100", "50", "256", "130"}, rows[1][5:14], "无缩放行原始=计费、费率 1，缓存读 256 写 130（5m+1h）")
	assert.Equal(t, "0.02000000", rows[1][14])
	assert.Equal(t, "0.01000000", rows[1][15])
	assert.Equal(t, "0.00800000", rows[1][16])
	assert.Equal(t, "0.01200000", rows[1][17], "利润=费用−渠道实收")
	assert.NotContains(t, rows[1][14], "¥", "金额单元格不带符号（Excel 货币自动格式仅 2 位小数）")
	assert.Contains(t, rows[1][18], "余额抵扣")
	assert.Equal(t, "-0.02000000", rows[2][14], "退款行费用带负号")
	assert.Contains(t, rows[2][18], "余额回补")
	assert.Equal(t, "req-3", rows[3][0])
	assert.Empty(t, rows[3][15], "无快照应收留空")
	assert.Empty(t, rows[3][16], "无快照实收留空")
	assert.Empty(t, rows[3][17], "无快照利润留空")
	assert.Equal(t, "—", rows[3][18])
	assert.Equal(t, "req-4", rows[4][0])
	assert.Equal(t, []string{"400", "100", "250", "130", "0.3", "400", "30", "250", "130"}, rows[4][5:14], "原始输出回退缩放快照、费率 0.3，缓存读写两口径同值；写入取 max(总量100, 拆分130)")
}

// TestLogExportChannelDashboardScope 渠道看板计费导出口径：仅 consume/refund
// 行（退款冲销为负）× 多渠道 IN × 时间闭区间；失败行、API 审计行（type=8
// 但 http_status=200，仅靠 status=success 会误纳）、充值行、他渠道与区间外
// 行均不导出，与看板 quota_data 聚合同源。
func TestLogExportChannelDashboardScope(t *testing.T) {
	truncate(t)
	setupLogExportCurrency(t)
	seedChannel(t, 3)
	seedChannel(t, 4)

	seed := []model.Log{
		{CreatedAt: 1700000000, Type: model.LogTypeConsume, UserId: 1, ModelName: "m1", Quota: 10000 * common.MicroPerQuota, ChannelId: 3, RequestId: "req-ok", Other: `{}`},
		{CreatedAt: 1700000100, Type: model.LogTypeRefund, UserId: 1, ModelName: "m1", Quota: 10000 * common.MicroPerQuota, ChannelId: 3, RequestId: "req-refund", Other: `{}`},
		{CreatedAt: 1700000200, Type: model.LogTypeConsume, UserId: 1, ModelName: "m1", Quota: 500 * common.MicroPerQuota, ChannelId: 4, RequestId: "req-ch4", Other: `{}`},
		{CreatedAt: 1700000300, Type: model.LogTypeError, UserId: 1, ModelName: "m1", ChannelId: 3, HttpStatus: 500, RequestId: "req-error", Other: `{}`},
		{CreatedAt: 1700000400, Type: model.LogTypeApiCall, UserId: 1, ModelName: "asset", ChannelId: 3, HttpStatus: 200, RequestId: "req-audit", Other: `{}`},
		{CreatedAt: 1700000500, Type: model.LogTypeTopup, UserId: 1, Quota: 90000 * common.MicroPerQuota, RequestId: "req-topup", Other: `{}`},
		{CreatedAt: 1699999999, Type: model.LogTypeConsume, UserId: 1, ModelName: "m1", Quota: 700 * common.MicroPerQuota, ChannelId: 3, RequestId: "req-before", Other: `{}`},
		{CreatedAt: 1700001000, Type: model.LogTypeConsume, UserId: 1, ModelName: "m1", Quota: 700 * common.MicroPerQuota, ChannelId: 3, RequestId: "req-after", Other: `{}`},
	}
	for i := range seed {
		require.NoError(t, model.LOG_DB.Create(&seed[i]).Error)
	}

	payload := LogExportPayload{
		Kind: LogExportKindUsage,
		LogFilter: model.LogListFilter{
			LogTypes:       []int{model.LogTypeConsume, model.LogTypeRefund},
			ChannelIDs:     []int{3, 4},
			Status:         "success",
			StartTimestamp: 1700000000,
			EndTimestamp:   1700000999,
		},
	}
	task, result := executeLogExport(t, payload)
	assert.Equal(t, model.SystemTaskStatusSucceeded, task.Status)
	assert.Equal(t, 3, result.Rows)

	_, rows := readExportCSV(t, task.TaskID)
	require.Len(t, rows, 4)
	assert.Equal(t, "req-ok", rows[1][0])
	assert.Equal(t, "0.02000000", rows[1][14])
	assert.Equal(t, "req-refund", rows[2][0])
	assert.Equal(t, "-0.02000000", rows[2][14], "退款冲销为负，与看板实收口径一致")
	assert.Equal(t, "req-ch4", rows[3][0], "多渠道 IN 筛选")
}

// TestLogExportTaskCSV 任务日志导出：任务维度快照列、老任务应收回退实收。
func TestLogExportTaskCSV(t *testing.T) {
	truncate(t)
	setupLogExportCurrency(t)
	seedChannel(t, 1)
	task := makeTask(1, 1, 8000*common.MicroPerQuota, 0, BillingSourceWallet, 0)
	task.SubmitTime = 1700000000
	task.UpstreamPaidQuota = 3000 * common.MicroPerQuota
	task.UpstreamDiscount = 0.6
	task.UpstreamSnapshotted = true
	require.NoError(t, model.DB.Create(task).Error)

	exported, result := executeLogExport(t, LogExportPayload{Kind: LogExportKindTask})
	assert.Equal(t, model.SystemTaskStatusSucceeded, exported.Status)
	assert.Equal(t, 1, result.Rows)

	_, rows := readExportCSV(t, exported.TaskID)
	require.Len(t, rows, 2)
	assert.Equal(t, []string{"提交时间", "任务 ID", "平台", "操作", "渠道", "模型", "状态", "费用(¥)", "渠道应收(¥)", "渠道实收(¥)", "利润(¥)", "优惠状态"}, rows[0], "表头列名与任务日志页表格列名一致")
	assert.Equal(t, task.TaskID, rows[1][1])
	assert.Equal(t, "0.01600000", rows[1][7])
	assert.Equal(t, "0.00600000", rows[1][8], "老任务无应收列回退实收")
	assert.Equal(t, "0.00600000", rows[1][9])
	assert.Equal(t, "0.01000000", rows[1][10])
}

// TestLogExportAmountPrecision 金额保留 8 位小数：汇率 7.3 下存在 7 位小数
// 金额（1 micro = 1e-6 quota → 0.0000146），不得按 6 位舍入成 0.000015。
func TestLogExportAmountPrecision(t *testing.T) {
	setupLogExportCurrency(t)
	operation_setting.USDExchangeRate = 7.3
	assert.Equal(t, "0.00001460", logExportAmount(1*common.MicroPerQuota))
	assert.Equal(t, "-0.00001460", logExportAmount(-1*common.MicroPerQuota))
	assert.Equal(t, "0.14600000", logExportAmount(10000*common.MicroPerQuota))
}

// TestLogExportAmountIncidentAmount 事故金额逐位对齐上游账单：渠道应收
// 4463.48 quota（micro 4_463_480_000）必须导出 0.00892696，
// 而不是整数 quota 口径舍入后的 0.00892800。
func TestLogExportAmountIncidentAmount(t *testing.T) {
	setupLogExportCurrency(t)
	assert.Equal(t, "0.00892696", logExportAmount(4_463_480_000))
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
