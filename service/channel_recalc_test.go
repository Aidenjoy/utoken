package service

import (
	"context"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// 渠道重算测试：按新口径从渠道第一条日志按序重放应收/抵扣/实收。
// 直连 handler（claim → run → reload），与冷迁移测试同款夹具。
// ---------------------------------------------------------------------------

func seedRecalcCredit(t *testing.T, channelId int, amount int64, startAt, endAt int64) {
	t.Helper()
	require.NoError(t, model.CreateChannelDiscountRecord(&model.ChannelDiscountRecord{
		ChannelId: channelId, AmountQuota: amount, StartAt: startAt, EndAt: endAt,
	}))
}

// seedRecalcLog 建消费/退款日志行；official≠0 时写入旧格式快照（paid/receivable
// 置 0，由重算重建），official=0 表示无快照老日志。
func seedRecalcLog(t *testing.T, createdAt int64, logType int, modelName string, quota int, official int, taskID string) *model.Log {
	t.Helper()
	other := map[string]interface{}{}
	if taskID != "" {
		other["task_id"] = taskID
	}
	if official != 0 {
		adminInfo := map[string]interface{}{}
		model.MergeUpstreamSnapshotIntoAdminInfo(adminInfo, 0, 0, official, 0, 0, false)
		other["admin_info"] = adminInfo
	}
	data, err := common.Marshal(other)
	require.NoError(t, err)
	log := &model.Log{
		CreatedAt: createdAt, Type: logType, UserId: 1, Username: "u1",
		ModelName: modelName, Quota: quota, ChannelId: 1, Other: string(data),
	}
	require.NoError(t, model.LOG_DB.Create(log).Error)
	return log
}

func executeChannelRecalc(t *testing.T, payload ChannelRecalcPayload) (*model.SystemTask, ChannelRecalcResult) {
	t.Helper()
	prev := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = prev })

	task, err := model.CreateSystemTask(model.SystemTaskTypeChannelRecalc, payload, ChannelRecalcState{})
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTaskWithLockGroup(task.ID, task.Type, model.SystemTaskTypeChannelRecalc, "runner-recalc", common.GetTimestamp()+120)
	require.NoError(t, err)
	require.True(t, ok)
	runChannelRecalcTask(context.Background(), claimed, "runner-recalc")
	reloaded, err := model.GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloaded)
	var result ChannelRecalcResult
	require.NoError(t, common.UnmarshalJsonStr(reloaded.Result, &result))
	return reloaded, result
}

func recalcLogSnapshot(t *testing.T, logId int) map[string]interface{} {
	t.Helper()
	var row model.Log
	require.NoError(t, model.LOG_DB.First(&row, logId).Error)
	other := map[string]interface{}{}
	require.NoError(t, common.UnmarshalJsonStr(row.Other, &other))
	adminInfo, _ := other["admin_info"].(map[string]interface{})
	require.NotNil(t, adminInfo)
	return adminInfo
}

func recalcChannelCounters(t *testing.T, channelId int) (int64, int64) {
	t.Helper()
	status, err := model.GetChannelCreditStatus(channelId)
	require.NoError(t, err)
	return status.ReceivableTotal, status.CreditUsedTotal
}

// TestChannelRecalcWindowPricingAndBalanceReplay 核心口径：窗口内 100% 官方价、
// 窗口外进货折扣；余额按序跨行抵扣、边界行部分抵扣、耗尽后实收=应收；
// 重复执行幂等（写回 0 行、计数器不变）。
func TestChannelRecalcWindowPricingAndBalanceReplay(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.5)
	seedRecalcCredit(t, 1, 1000, 2000, 3000)

	l1 := seedRecalcLog(t, 1000, model.LogTypeConsume, "test-model", 10000, 1000, "")
	l2 := seedRecalcLog(t, 2500, model.LogTypeConsume, "test-model", 10000, 1000, "")
	l3 := seedRecalcLog(t, 4000, model.LogTypeConsume, "test-model", 10000, 1000, "")

	_, result := executeChannelRecalc(t, ChannelRecalcPayload{ChannelId: 1})
	assert.Equal(t, ChannelRecalcPhaseCompleted, result.Phase)
	assert.Equal(t, 3, result.Updated)

	s1 := recalcLogSnapshot(t, l1.Id)
	assert.Equal(t, float64(500), s1["channel_receivable_quota"], "窗口外：官方价×0.5")
	assert.Equal(t, float64(500), s1["channel_credit_deducted"])
	assert.Equal(t, float64(0), s1["upstream_paid_quota"])
	assert.Equal(t, 0.5, s1["upstream_discount"])
	assert.NotContains(t, s1, "channel_full_price")

	s2 := recalcLogSnapshot(t, l2.Id)
	assert.Equal(t, float64(1000), s2["channel_receivable_quota"], "窗口内：100% 官方价")
	assert.Equal(t, float64(500), s2["channel_credit_deducted"], "边界行部分抵扣")
	assert.Equal(t, float64(500), s2["upstream_paid_quota"])
	assert.Equal(t, float64(1), s2["upstream_discount"])
	assert.Equal(t, true, s2["channel_full_price"])

	s3 := recalcLogSnapshot(t, l3.Id)
	assert.Equal(t, float64(500), s3["channel_receivable_quota"])
	assert.Equal(t, float64(500), s3["upstream_paid_quota"], "余额耗尽后实收=应收")
	assert.NotContains(t, s3, "channel_credit_deducted")

	receivable, used := recalcChannelCounters(t, 1)
	assert.Equal(t, int64(2000), receivable)
	assert.Equal(t, int64(1000), used)

	// 下游计费金额绝不触碰。
	var row model.Log
	require.NoError(t, model.LOG_DB.First(&row, l1.Id).Error)
	assert.Equal(t, 10000, row.Quota)

	// 幂等：再跑一遍写回 0 行，计数器不变。
	_, again := executeChannelRecalc(t, ChannelRecalcPayload{ChannelId: 1})
	assert.Equal(t, ChannelRecalcPhaseCompleted, again.Phase)
	assert.Equal(t, 0, again.Updated)
	receivable, used = recalcChannelCounters(t, 1)
	assert.Equal(t, int64(2000), receivable)
	assert.Equal(t, int64(1000), used)
}

// TestChannelRecalcRangeLimitedWriteback 时间范围只限制写回：累计始终从
// 渠道第一条日志起，范围外行保留旧展示值但参与累计与计数器重建。
func TestChannelRecalcRangeLimitedWriteback(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.5)
	seedRecalcCredit(t, 1, 1000, 0, 0)

	l1 := seedRecalcLog(t, 1000, model.LogTypeConsume, "test-model", 10000, 1000, "")
	l2 := seedRecalcLog(t, 2000, model.LogTypeConsume, "test-model", 10000, 1000, "")
	l3 := seedRecalcLog(t, 4000, model.LogTypeConsume, "test-model", 10000, 1000, "")
	// 范围外行预置错误旧值：重算不得写回。
	for _, id := range []int{l1.Id, l2.Id} {
		other := map[string]interface{}{"admin_info": map[string]interface{}{
			"upstream_paid_quota": 999, "upstream_discount": 0.9,
			"upstream_official_quota": 1000, "channel_receivable_quota": 999,
		}}
		data, err := common.Marshal(other)
		require.NoError(t, err)
		require.NoError(t, model.LOG_DB.Model(&model.Log{}).Where("id = ?", id).Update("other", string(data)).Error)
	}

	_, result := executeChannelRecalc(t, ChannelRecalcPayload{ChannelId: 1, StartAt: 3000})
	assert.Equal(t, ChannelRecalcPhaseCompleted, result.Phase)
	assert.Equal(t, 1, result.Updated, "只写回范围内行")

	assert.Equal(t, float64(999), recalcLogSnapshot(t, l1.Id)["upstream_paid_quota"], "范围外保留旧值")
	assert.Equal(t, float64(999), recalcLogSnapshot(t, l2.Id)["upstream_paid_quota"])
	assert.Equal(t, float64(500), recalcLogSnapshot(t, l3.Id)["upstream_paid_quota"])

	// 累计从第一条日志起：500+500+500=1500 应收，抵扣 1000（B 耗尽）。
	receivable, used := recalcChannelCounters(t, 1)
	assert.Equal(t, int64(1500), receivable)
	assert.Equal(t, int64(1000), used)
}

// TestChannelRecalcLegacyBackfillAndSkipped 老日志官方价反推：tokens×当前
// 模型倍率；缺 tokens/价格的行留空 + 清单，绝不凭空补记。
func TestChannelRecalcLegacyBackfillAndSkipped(t *testing.T) {
	truncate(t)
	loadOfficialQuotaConfig(t, map[string]string{}, `{"test-model":2.5}`)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.5)

	backfill := seedRecalcLog(t, 1000, model.LogTypeConsume, "test-model", 500, 0, "")
	require.NoError(t, model.LOG_DB.Model(&model.Log{}).Where("id = ?", backfill.Id).
		Updates(map[string]any{"prompt_tokens": 100, "completion_tokens": 0}).Error)
	missing := seedRecalcLog(t, 2000, model.LogTypeConsume, "test-model", 500, 0, "")

	_, result := executeChannelRecalc(t, ChannelRecalcPayload{ChannelId: 1})
	assert.Equal(t, ChannelRecalcPhaseCompleted, result.Phase)

	s := recalcLogSnapshot(t, backfill.Id)
	assert.Equal(t, float64(250), s["upstream_official_quota"], "100 tokens × 2.5 反推")
	assert.Equal(t, float64(125), s["channel_receivable_quota"], "250 × 0.5")
	assert.Equal(t, float64(125), s["upstream_paid_quota"], "无余额不抵扣")

	require.Equal(t, 1, result.SkippedTotal)
	require.Len(t, result.Skipped, 1)
	assert.Equal(t, missing.Id, result.Skipped[0].LogId)
	var untouched model.Log
	require.NoError(t, model.LOG_DB.First(&untouched, missing.Id).Error)
	assert.NotContains(t, untouched.Other, "upstream_paid_quota", "缺依据行绝不补记")
}

// TestChannelRecalcRefundRestore 退款冲销按原消费行快照精确回补抵扣，
// 净额归零（应收/抵扣计数器同步冲减）。
func TestChannelRecalcRefundRestore(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.5)
	seedRecalcCredit(t, 1, 1000, 0, 0)

	consume := seedRecalcLog(t, 1000, model.LogTypeConsume, "test-model", 10000, 1000, "t-refund")
	refund := seedRecalcLog(t, 2000, model.LogTypeRefund, "test-model", 10000, -1000, "t-refund")

	_, result := executeChannelRecalc(t, ChannelRecalcPayload{ChannelId: 1})
	assert.Equal(t, ChannelRecalcPhaseCompleted, result.Phase)

	sc := recalcLogSnapshot(t, consume.Id)
	assert.Equal(t, float64(500), sc["channel_credit_deducted"])
	sr := recalcLogSnapshot(t, refund.Id)
	assert.Equal(t, float64(-500), sr["channel_receivable_quota"])
	assert.Equal(t, float64(-500), sr["channel_credit_deducted"], "精确回补原行抵扣")
	assert.Equal(t, float64(0), sr["upstream_paid_quota"])

	receivable, used := recalcChannelCounters(t, 1)
	assert.Equal(t, int64(0), receivable)
	assert.Equal(t, int64(0), used)
}

// TestChannelRecalcUnconfiguredAndExcludedRows 未配置折扣模型不重定价
// （按既有快照参与累计）；差额结算行与缓存命中行不参与累计、不写回。
func TestChannelRecalcUnconfiguredAndExcludedRows(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.5)
	seedRecalcCredit(t, 1, 1000, 0, 0)

	// 未配置模型：旧快照 paid=300/receivable=300，保留原值并参与累计。
	other := map[string]interface{}{"admin_info": map[string]interface{}{
		"upstream_paid_quota": 300, "upstream_discount": 0.5,
		"upstream_official_quota": 600, "channel_receivable_quota": 300,
	}}
	data, err := common.Marshal(other)
	require.NoError(t, err)
	unconfigured := &model.Log{CreatedAt: 1000, Type: model.LogTypeConsume, UserId: 1, ModelName: "other-model", Quota: 500, ChannelId: 1, Other: string(data)}
	require.NoError(t, model.LOG_DB.Create(unconfigured).Error)

	configured := seedRecalcLog(t, 2000, model.LogTypeConsume, "test-model", 10000, 1000, "")

	settle := seedRecalcLog(t, 3000, model.LogTypeConsume, "test-model", 10000, 1000, "")
	require.NoError(t, model.LOG_DB.Model(&model.Log{}).Where("id = ?", settle.Id).Update("task_settle", true).Error)
	cacheHit := seedRecalcLog(t, 4000, model.LogTypeConsume, "test-model", 0, 1000, "")
	require.NoError(t, model.LOG_DB.Model(&model.Log{}).Where("id = ?", cacheHit.Id).Update("cache_hit", true).Error)

	_, result := executeChannelRecalc(t, ChannelRecalcPayload{ChannelId: 1})
	assert.Equal(t, ChannelRecalcPhaseCompleted, result.Phase)

	assert.Equal(t, float64(300), recalcLogSnapshot(t, unconfigured.Id)["upstream_paid_quota"], "未配置模型不重定价")
	// 配置行：余额 1000−300=700 ≥ 应收 500 → 全额抵扣。
	sc := recalcLogSnapshot(t, configured.Id)
	assert.Equal(t, float64(500), sc["channel_credit_deducted"])
	assert.Equal(t, float64(0), sc["upstream_paid_quota"])

	for _, excluded := range []*model.Log{settle, cacheHit} {
		var row model.Log
		require.NoError(t, model.LOG_DB.First(&row, excluded.Id).Error)
		s := recalcLogSnapshot(t, excluded.Id)
		assert.Equal(t, float64(0), s["upstream_paid_quota"], "结算/缓存行不写回")
	}

	receivable, used := recalcChannelCounters(t, 1)
	assert.Equal(t, int64(800), receivable, "300 + 500，排除行不参与")
	assert.Equal(t, int64(500), used, "未配置行旧抵扣 0 + 配置行抵扣 500")
}

// TestChannelRecalcResumeRunCap 单次运行限额按「本次运行」计数：续跑从断点
// 继续推进整段限额并正常完成，而不是累计 Processed 触顶后每批即停。
func TestChannelRecalcResumeRunCap(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.5)
	seedRecalcCredit(t, 1, 1000, 0, 0)

	prev := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = prev })

	const total = channelRecalcMaxRows + 100
	adminInfo := map[string]interface{}{}
	model.MergeUpstreamSnapshotIntoAdminInfo(adminInfo, 0, 0, 1000, 0, 0, false)
	data, err := common.Marshal(map[string]interface{}{"admin_info": adminInfo})
	require.NoError(t, err)
	logs := make([]*model.Log, 0, total)
	for i := 0; i < total; i++ {
		logs = append(logs, &model.Log{
			CreatedAt: int64(1000 + i), Type: model.LogTypeConsume, UserId: 1, Username: "u1",
			ModelName: "test-model", Quota: 10000, ChannelId: 1, Other: string(data),
		})
	}
	require.NoError(t, model.LOG_DB.CreateInBatches(logs, 500).Error)

	_, result := executeChannelRecalc(t, ChannelRecalcPayload{ChannelId: 1})
	require.Equal(t, ChannelRecalcPhaseIncomplete, result.Phase)
	assert.True(t, result.HasMore)
	assert.Equal(t, channelRecalcMaxRows, result.Processed)

	resumed, err := StartChannelRecalc(1, 0, 0, false)
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTaskWithLockGroup(resumed.ID, resumed.Type, model.SystemTaskTypeChannelRecalc, "runner-recalc", common.GetTimestamp()+120)
	require.NoError(t, err)
	require.True(t, ok)
	runChannelRecalcTask(context.Background(), claimed, "runner-recalc")
	reloaded, err := model.GetSystemTaskByTaskID(resumed.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloaded)
	var resumedResult ChannelRecalcResult
	require.NoError(t, common.UnmarshalJsonStr(reloaded.Result, &resumedResult))
	assert.Equal(t, ChannelRecalcPhaseCompleted, resumedResult.Phase, "续跑应推进剩余行并完成")
	assert.Equal(t, total, resumedResult.Processed)
	assert.Equal(t, total, resumedResult.Updated)

	receivable, used := recalcChannelCounters(t, 1)
	assert.Equal(t, int64(total)*500, receivable)
	assert.Equal(t, int64(1000), used)
}
