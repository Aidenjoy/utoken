package service

import (
	"context"
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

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
// 置 0，由重算重建），official=0 表示无快照老日志。快照按 micro 口径写入并打
// money_unit marker。
func seedRecalcLog(t *testing.T, createdAt int64, logType int, modelName string, quota int64, official int64, taskID string) *model.Log {
	t.Helper()
	other := map[string]interface{}{}
	if taskID != "" {
		other["task_id"] = taskID
	}
	if official != 0 {
		adminInfo := map[string]interface{}{}
		model.MergeUpstreamSnapshotIntoAdminInfo(adminInfo, 0, 0, official, 0, 0, false, false)
		other["admin_info"] = adminInfo
	}
	model.MarkLogMoneyMicro(other)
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
	claimed, ok, err := model.ClaimSystemTaskWithLockGroup(task.ID, task.Type, fmt.Sprintf("channel_recalc:%d", payload.ChannelId), "runner-recalc", common.GetTimestamp()+120)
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
	assert.Equal(t, int64(10000), row.Quota)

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
		model.MarkLogMoneyMicro(other)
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
	assert.Equal(t, float64(250_000_000), s["upstream_official_quota"], "100 tokens × 2.5 反推")
	assert.Equal(t, float64(125_000_000), s["channel_receivable_quota"], "250 × 0.5")
	assert.Equal(t, float64(125_000_000), s["upstream_paid_quota"], "无余额不抵扣")
	assert.Equal(t, true, s["official_backfilled"], "反推快照必须带可重推标记")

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
	model.MarkLogMoneyMicro(other)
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

// TestChannelRecalcContinuousRun 单次运行连续重放全部日志（无行数上限）：
// 超过旧版 5000 行限额的渠道一次跑完，不需要前端反复续跑。
func TestChannelRecalcContinuousRun(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.5)
	seedRecalcCredit(t, 1, 1000, 0, 0)

	prev := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = prev })

	const total = 5100
	adminInfo := map[string]interface{}{}
	model.MergeUpstreamSnapshotIntoAdminInfo(adminInfo, 0, 0, 1000, 0, 0, false, false)
	other := map[string]interface{}{"admin_info": adminInfo}
	model.MarkLogMoneyMicro(other)
	data, err := common.Marshal(other)
	require.NoError(t, err)
	logs := make([]*model.Log, 0, total)
	for i := 0; i < total; i++ {
		logs = append(logs, &model.Log{
			CreatedAt: int64(1000 + i), Type: model.LogTypeConsume, UserId: 1, Username: "u1",
			ModelName: "test-model", Quota: 10000, ChannelId: 1, Other: string(data),
		})
	}
	require.NoError(t, model.LOG_DB.CreateInBatches(logs, 500).Error)

	reloaded, result := executeChannelRecalc(t, ChannelRecalcPayload{ChannelId: 1})
	assert.Equal(t, ChannelRecalcPhaseCompleted, result.Phase, "一次运行连续完成，无 incomplete 触顶")
	assert.False(t, result.HasMore)
	assert.Equal(t, total, result.Processed)
	assert.Equal(t, total, result.Updated)
	assert.Equal(t, total, result.Total)
	var finalState ChannelRecalcState
	require.NoError(t, common.UnmarshalJsonStr(reloaded.State, &finalState))
	assert.Equal(t, 100, finalState.Progress)
	assert.Equal(t, 1, finalState.ChannelId)
	assert.NotZero(t, finalState.FinishedAt)

	receivable, used := recalcChannelCounters(t, 1)
	assert.Equal(t, int64(total)*500, receivable)
	assert.Equal(t, int64(1000), used)
}

// seedPausedRecalcTask 造一个已暂停的终态任务行（断点留痕），供续跑测试。
func seedPausedRecalcTask(t *testing.T, payload ChannelRecalcPayload, state ChannelRecalcState) {
	t.Helper()
	payloadText, err := common.Marshal(payload)
	require.NoError(t, err)
	stateText, err := common.Marshal(state)
	require.NoError(t, err)
	resultText, err := common.Marshal(ChannelRecalcResult{Phase: state.Phase, LastId: state.LastId})
	require.NoError(t, err)
	taskID, err := model.GenerateSystemTaskID()
	require.NoError(t, err)
	require.NoError(t, model.DB.Create(&model.SystemTask{
		TaskID:  taskID,
		Type:    model.SystemTaskTypeChannelRecalc,
		Status:  model.SystemTaskStatusSucceeded,
		Payload: string(payloadText),
		State:   string(stateText),
		Result:  string(resultText),
	}).Error)
}

// TestChannelRecalcPauseResumeFromCursor 暂停后从断点续跑：游标之前的行
// 不重放，累计值接续推进，收尾计数器与全程一次重放完全一致。
func TestChannelRecalcPauseResumeFromCursor(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.5)
	seedRecalcCredit(t, 1, 1000, 0, 0)

	prev := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = prev })

	seedSnapshotLog := func(createdAt int64, paid, receivable, deducted int64) *model.Log {
		t.Helper()
		adminInfo := map[string]interface{}{}
		model.MergeUpstreamSnapshotIntoAdminInfo(adminInfo, paid, 0.5, 1000, receivable, deducted, false, false)
		other := map[string]interface{}{"admin_info": adminInfo}
		model.MarkLogMoneyMicro(other)
		data, err := common.Marshal(other)
		require.NoError(t, err)
		log := &model.Log{
			CreatedAt: createdAt, Type: model.LogTypeConsume, UserId: 1, Username: "u1",
			ModelName: "test-model", Quota: 10000, ChannelId: 1, Other: string(data),
		}
		require.NoError(t, model.LOG_DB.Create(log).Error)
		return log
	}
	// 前两行已按序重放并写回（B=1000 恰好覆盖两行应收 500+500）。
	l1 := seedSnapshotLog(1000, 0, 500, 500)
	l2 := seedSnapshotLog(2000, 0, 500, 500)
	l3 := seedRecalcLog(t, 3000, model.LogTypeConsume, "test-model", 10000, 1000, "")

	seedPausedRecalcTask(t, ChannelRecalcPayload{ChannelId: 1}, ChannelRecalcState{
		Phase: ChannelRecalcPhasePaused, ChannelId: 1, LastId: l2.Id, SourceMaxId: l3.Id,
		Total: 3, Processed: 2, Updated: 2, ReceivableCum: 1000, DeductedCum: 1000, StartedAt: 1,
	})

	resumed, err := StartChannelRecalc(1, 0, 0, false, "op-resume")
	require.NoError(t, err)
	var seeded ChannelRecalcState
	require.NoError(t, resumed.DecodeState(&seeded))
	assert.Equal(t, l2.Id, seeded.LastId, "续跑任务继承断点游标")

	claimed, ok, err := model.ClaimSystemTaskWithLockGroup(resumed.ID, resumed.Type, "channel_recalc:1", "runner-recalc", common.GetTimestamp()+120)
	require.NoError(t, err)
	require.True(t, ok)
	runChannelRecalcTask(context.Background(), claimed, "runner-recalc")
	reloaded, err := model.GetSystemTaskByTaskID(resumed.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloaded)
	var result ChannelRecalcResult
	require.NoError(t, common.UnmarshalJsonStr(reloaded.Result, &result))
	assert.Equal(t, ChannelRecalcPhaseCompleted, result.Phase)
	assert.Equal(t, 3, result.Processed)
	assert.Equal(t, 3, result.Updated)

	s3 := recalcLogSnapshot(t, l3.Id)
	assert.Equal(t, float64(500), s3["channel_receivable_quota"])
	assert.Equal(t, float64(500), s3["upstream_paid_quota"], "余额耗尽后实收=应收")
	assert.Equal(t, float64(0), recalcLogSnapshot(t, l1.Id)["upstream_paid_quota"], "游标前行不重放")

	receivable, used := recalcChannelCounters(t, 1)
	assert.Equal(t, int64(1500), receivable)
	assert.Equal(t, int64(1000), used)
}

// TestChannelRecalcCancelPreservesCounters 取消在批间立即生效：不收尾、
// 不重置计数器、不写回任何行，断点保留可续跑。
func TestChannelRecalcCancelPreservesCounters(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.5)
	seedRecalcCredit(t, 1, 1000, 0, 0)
	l1 := seedRecalcLog(t, 1000, model.LogTypeConsume, "test-model", 10000, 1000, "")

	_, result := executeChannelRecalc(t, ChannelRecalcPayload{ChannelId: 1, Control: ChannelRecalcControlCancel})
	assert.Equal(t, ChannelRecalcPhaseCancelled, result.Phase)
	assert.Equal(t, 0, result.Processed)

	var row model.Log
	require.NoError(t, model.LOG_DB.First(&row, l1.Id).Error)
	s := recalcLogSnapshot(t, l1.Id)
	assert.Equal(t, float64(0), s["upstream_paid_quota"], "取消不写回")
	assert.Equal(t, float64(0), s["channel_receivable_quota"])
	receivable, used := recalcChannelCounters(t, 1)
	assert.Equal(t, int64(0), receivable, "取消不重置计数器")
	assert.Equal(t, int64(0), used)
}

// TestChannelRecalcDuplicateActiveIdempotent 同渠道重复提交被活动任务去重
// 拦截（返回同一任务）；创建接口只建任务行，绝不在请求内处理数据。
func TestChannelRecalcDuplicateActiveIdempotent(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.5)
	seedRecalcCredit(t, 1, 1000, 0, 0)
	l1 := seedRecalcLog(t, 1000, model.LogTypeConsume, "test-model", 10000, 1000, "")

	first, err := StartChannelRecalc(1, 0, 0, false, "op")
	require.NoError(t, err)
	assert.Equal(t, model.SystemTaskStatusPending, first.Status)

	second, err := StartChannelRecalc(1, 0, 0, false, "op")
	require.NoError(t, err)
	assert.Equal(t, first.TaskID, second.TaskID, "重复提交返回同一活动任务")

	restart, err := StartChannelRecalc(1, 0, 0, true, "op")
	require.NoError(t, err)
	assert.Equal(t, first.TaskID, restart.TaskID, "活动任务存在时全量重跑也幂等返回")

	s := recalcLogSnapshot(t, l1.Id)
	assert.Equal(t, float64(0), s["upstream_paid_quota"], "创建任务不处理数据")
	assert.Equal(t, float64(0), s["channel_receivable_quota"])
}

// TestChannelRecalcPostCutoffRowsCountedOnce cutoff 之后新增的行参与重放
// 且只计一次：收尾 tail 只合计游标之后的行，不与重放累计重复。
func TestChannelRecalcPostCutoffRowsCountedOnce(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.5)
	seedRecalcCredit(t, 1, 1000, 0, 0)

	prev := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = prev })

	l1 := seedRecalcLog(t, 1000, model.LogTypeConsume, "test-model", 10000, 1000, "")
	seedRecalcLog(t, 2000, model.LogTypeConsume, "test-model", 10000, 1000, "")
	seedRecalcLog(t, 3000, model.LogTypeConsume, "test-model", 10000, 1000, "")

	// cutoff 预置为第一行 id：后两行是「cutoff 之后」的行。
	task, err := model.CreateSystemTask(model.SystemTaskTypeChannelRecalc, ChannelRecalcPayload{ChannelId: 1}, ChannelRecalcState{SourceMaxId: l1.Id})
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTaskWithLockGroup(task.ID, task.Type, "channel_recalc:1", "runner-recalc", common.GetTimestamp()+120)
	require.NoError(t, err)
	require.True(t, ok)
	runChannelRecalcTask(context.Background(), claimed, "runner-recalc")
	reloaded, err := model.GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloaded)
	var result ChannelRecalcResult
	require.NoError(t, common.UnmarshalJsonStr(reloaded.Result, &result))
	assert.Equal(t, ChannelRecalcPhaseCompleted, result.Phase)
	assert.Equal(t, 3, result.Processed, "cutoff 后的行照常重放")
	assert.Equal(t, 1, result.Total, "进度分母只数 cutoff 内的行")

	receivable, used := recalcChannelCounters(t, 1)
	assert.Equal(t, int64(1500), receivable, "三行各计一次，不重不漏")
	assert.Equal(t, int64(1000), used)
}

// TestChannelRecalcBackfillOfficialCacheAware 锁定老日志官方价反推的缓存口径：
// 缓存读按 cache_ratio 折价、缓存写按写入倍率计价（Claude 支持 5m/1h 拆分），
// 非 Claude prompt 剔除缓存；脏数据不得推出负价。回归历史缺陷：漏算缓存折扣
// 会把缓存密集型流量官方价放大数量级（应收虚高十倍）。
func TestChannelRecalcBackfillOfficialCacheAware(t *testing.T) {
	loadOfficialQuotaConfig(t, map[string]string{}, `{"test-model":2}`)
	savedCompletion := ratio_setting.CompletionRatio2JSONString()
	savedPrice := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateCompletionRatioByJSONString(savedCompletion))
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(savedPrice))
	})
	require.NoError(t, ratio_setting.UpdateCompletionRatioByJSONString(`{"test-model":4}`))
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{}`))

	cases := []struct {
		name       string
		prompt     int
		completion int
		other      string
		want       int64
		wantOK     bool
	}{
		{
			name:   "缓存读折价（非 Claude 剔除）",
			prompt: 100000, completion: 100,
			other: `{"cache_tokens":90000,"cache_ratio":0.02}`,
			// ((100000−90000) + 90000×0.02 + 100×4) × 2 = 24400 quota
			want: 24_400_000_000, wantOK: true,
		},
		{
			name:   "无缓存行保持原口径",
			prompt: 100, completion: 10, other: `{}`,
			want: 280_000_000, wantOK: true,
		},
		{
			name:   "缓存写入计价（非 Claude 剔除）",
			prompt: 200000, completion: 0,
			other: `{"cache_tokens":1000,"cache_ratio":0.1,"cache_creation_tokens":150000,"cache_creation_ratio":1.25}`,
			// (49000 + 100 + 150000×1.25) × 2 = 473200 quota
			want: 473_200_000_000, wantOK: true,
		},
		{
			name:   "Claude 语义 5m/1h 拆分倍率",
			prompt: 5000, completion: 0,
			other: `{"claude":true,"cache_tokens":2000,"cache_ratio":0.1,"cache_creation_tokens":1000,"cache_creation_ratio":1.25,"cache_creation_tokens_5m":600,"cache_creation_ratio_5m":1.25,"cache_creation_tokens_1h":400,"cache_creation_ratio_1h":2}`,
			// prompt 不剔除：(5000 + 200 + 0×1.25 + 600×1.25 + 400×2) × 2 = 13500 quota
			want: 13_500_000_000, wantOK: true,
		},
		{
			name:   "usage_semantic anthropic 不剔除",
			prompt: 5000, completion: 0,
			other: `{"usage_semantic":"anthropic","cache_tokens":2000,"cache_ratio":0.1}`,
			want:  10_400_000_000, wantOK: true,
		},
		{
			name:   "脏数据缓存大于 prompt 钳零不出负价",
			prompt: 100, completion: 0,
			other: `{"cache_tokens":500,"cache_ratio":0.02}`,
			want:  20_000_000, wantOK: true,
		},
		{
			name:   "归一化 cache_write_tokens 优先于拆分字段",
			prompt: 1000, completion: 0,
			other: `{"cache_write_tokens":50,"cache_creation_tokens":100,"cache_creation_tokens_5m":60,"cache_creation_tokens_1h":70}`,
			// ((1000−50) + 50×1) × 2 = 2000 quota，写入倍率缺失默认 1
			want: 2_000_000_000, wantOK: true,
		},
		{
			name:   "缺 tokens 不凭空补记",
			prompt: 0, completion: 0, other: `{}`,
			want: 0, wantOK: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := channelRecalcBackfillOfficial(&model.Log{
				ModelName: "test-model", PromptTokens: tc.prompt, CompletionTokens: tc.completion, Other: tc.other,
			})
			assert.Equal(t, tc.wantOK, ok)
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("按次价优先于 token 反推", func(t *testing.T) {
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"test-model":0.5}`))
		got, ok := channelRecalcBackfillOfficial(&model.Log{
			ModelName: "test-model", PromptTokens: 100000, Other: `{"cache_tokens":90000,"cache_ratio":0.02}`,
		})
		require.True(t, ok)
		assert.Equal(t, int64(250_000_000_000), got, "0.5 × QuotaPerUnit，换算成 micro")
	})
}

// TestChannelRecalcBackfillMarkerRederive 带 official_backfilled 标记的受损
// 快照重算时按缓存口径重新反推修正；无标记的实时快照保持权威不被重写；
// 修正后重复执行幂等零写入，下游计费金额绝不触碰。
func TestChannelRecalcBackfillMarkerRederive(t *testing.T) {
	truncate(t)
	loadOfficialQuotaConfig(t, map[string]string{}, `{"test-model":2}`)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.5)

	seedOtherLog := func(createdAt int64, other string) *model.Log {
		t.Helper()
		log := &model.Log{
			CreatedAt: createdAt, Type: model.LogTypeConsume, UserId: 1, Username: "u1",
			ModelName: "test-model", Quota: 500, ChannelId: 1,
			PromptTokens: 100000, Other: other,
		}
		require.NoError(t, model.LOG_DB.Create(log).Error)
		return log
	}
	// 历史受损行：漏缓存折扣的反推快照 200000（=100000×2）+ 可重推标记。
	damaged := seedOtherLog(1000, `{"money_unit":"micro","cache_tokens":90000,"cache_ratio":0.02,"admin_info":{"upstream_official_quota":200000,"official_backfilled":true,"upstream_paid_quota":100000,"upstream_discount":0.5,"channel_receivable_quota":100000}}`)
	// 实时快照行：无标记，官方价 1000 为计费时权威值，不得被反推覆盖。
	live := seedOtherLog(2000, `{"money_unit":"micro","cache_tokens":90000,"cache_ratio":0.02,"admin_info":{"upstream_official_quota":1000}}`)

	_, result := executeChannelRecalc(t, ChannelRecalcPayload{ChannelId: 1})
	assert.Equal(t, ChannelRecalcPhaseCompleted, result.Phase)
	assert.Equal(t, 2, result.Updated)

	sd := recalcLogSnapshot(t, damaged.Id)
	assert.Equal(t, float64(23_600_000_000), sd["upstream_official_quota"], "((100000−90000)+90000×0.02)×2 重新反推")
	assert.Equal(t, float64(11_800_000_000), sd["channel_receivable_quota"], "23600 × 0.5")
	assert.Equal(t, float64(11_800_000_000), sd["upstream_paid_quota"], "无余额不抵扣")
	assert.Equal(t, true, sd["official_backfilled"], "修正后仍是估算值，保留标记")

	sl := recalcLogSnapshot(t, live.Id)
	assert.Equal(t, float64(1000), sl["upstream_official_quota"], "实时快照不被重写")
	assert.Equal(t, float64(500), sl["channel_receivable_quota"])
	assert.NotContains(t, sl, "official_backfilled")

	receivable, used := recalcChannelCounters(t, 1)
	assert.Equal(t, int64(11_800_000_500), receivable)
	assert.Equal(t, int64(0), used)

	var row model.Log
	require.NoError(t, model.LOG_DB.First(&row, damaged.Id).Error)
	assert.Equal(t, int64(500), row.Quota, "下游计费金额绝不触碰")

	// 幂等：已标记行重新反推结果一致，不再写回。
	_, again := executeChannelRecalc(t, ChannelRecalcPayload{ChannelId: 1})
	assert.Equal(t, ChannelRecalcPhaseCompleted, again.Phase)
	assert.Equal(t, 0, again.Updated)
	receivable, used = recalcChannelCounters(t, 1)
	assert.Equal(t, int64(11_800_000_500), receivable)
	assert.Equal(t, int64(0), used)
}

// TestChannelRecalcRoundingBaseConvergence 锁定统一取整基数后的重算收敛：
// 历史实时快照的应收若由旧 decimal 乘法写入（恰 .5 边界多 1 quota），重算
// 按 QuotaScale(落库整数官方价, 折扣) 收敛到与下游扣费逐 quota 相等，利润归 0；
// 官方价实时快照不被重写，收敛后幂等零写入。
func TestChannelRecalcRoundingBaseConvergence(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.29)

	// 50×0.29：旧 decimal 路径 round(14.5)=15，下游 float 路径 round(14.4999…)=14。
	live := &model.Log{
		CreatedAt: 1000, Type: model.LogTypeConsume, UserId: 1, Username: "u1",
		ModelName: "test-model", Quota: 14, ChannelId: 1, PromptTokens: 100,
		Other: `{"money_unit":"micro","admin_info":{"upstream_official_quota":50,"upstream_discount":0.29,"channel_receivable_quota":15,"upstream_paid_quota":15}}`,
	}
	require.NoError(t, model.LOG_DB.Create(live).Error)

	_, result := executeChannelRecalc(t, ChannelRecalcPayload{ChannelId: 1})
	assert.Equal(t, ChannelRecalcPhaseCompleted, result.Phase)
	assert.Equal(t, 1, result.Updated)

	s := recalcLogSnapshot(t, live.Id)
	assert.Equal(t, float64(50), s["upstream_official_quota"], "实时官方价快照不被重写")
	assert.Equal(t, float64(14), s["channel_receivable_quota"], "QuotaScale(50,0.29)=14，与下游同舍入")
	assert.Equal(t, float64(14), s["upstream_paid_quota"], "无余额不抵扣")
	assert.NotContains(t, s, "official_backfilled")
	assert.Equal(t, common.ApplyModelDiscount(50, 0.29), int64(s["channel_receivable_quota"].(float64)), "同折扣应收==下游扣费")

	var row model.Log
	require.NoError(t, model.LOG_DB.First(&row, live.Id).Error)
	assert.Equal(t, int64(14), row.Quota, "下游计费金额绝不触碰")
	assert.Equal(t, row.Quota, int64(s["upstream_paid_quota"].(float64)), "利润恒 0")

	receivable, used := recalcChannelCounters(t, 1)
	assert.Equal(t, int64(14), receivable)
	assert.Equal(t, int64(0), used)

	_, again := executeChannelRecalc(t, ChannelRecalcPayload{ChannelId: 1})
	assert.Equal(t, ChannelRecalcPhaseCompleted, again.Phase)
	assert.Equal(t, 0, again.Updated, "收敛后幂等零写入")
}

// TestChannelRecalcOffpeakPricing 锁定分时重算口径：按行时间判定忙闲，
// 空闲行因子 = 基础因子 × 0.5（窗口内同样生效），upstream_offpeak 标记
// 写回；重复执行幂等零写入；标记被篡改（多加/丢失）时重算修正写回。
// 基准日：2026-12-11 周五、2026-12-12 周六（未配置日历，纯周一~五判定）。
func TestChannelRecalcOffpeakPricing(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.5)
	require.NoError(t, model.SaveChannelUpstreamOffpeakModels(1, []string{"test-model"}))
	seedOffpeakCalendar(t, map[string]operation_setting.UpstreamYearCalendar{})
	// 窗口覆盖周五 19:00~21:00（空闲钟点），验证窗口内仍分忙闲。
	require.NoError(t, model.CreateChannelDiscountRecord(&model.ChannelDiscountRecord{
		ChannelId: 1,
		StartAt:   offpeakBJUnix(2026, 12, 11, 19, 0),
		EndAt:     offpeakBJUnix(2026, 12, 11, 21, 0),
	}))

	peak := seedRecalcLog(t, offpeakBJUnix(2026, 12, 11, 10, 0), model.LogTypeConsume, "test-model", 10000, 1000, "")
	windowOffpeak := seedRecalcLog(t, offpeakBJUnix(2026, 12, 11, 20, 0), model.LogTypeConsume, "test-model", 10000, 1000, "")
	weekend := seedRecalcLog(t, offpeakBJUnix(2026, 12, 12, 10, 0), model.LogTypeConsume, "test-model", 10000, 1000, "")
	afternoon := seedRecalcLog(t, offpeakBJUnix(2026, 12, 11, 15, 0), model.LogTypeConsume, "test-model", 10000, 1000, "")

	_, result := executeChannelRecalc(t, ChannelRecalcPayload{ChannelId: 1})
	assert.Equal(t, ChannelRecalcPhaseCompleted, result.Phase)
	assert.Equal(t, 4, result.Updated)

	s := recalcLogSnapshot(t, peak.Id)
	assert.Equal(t, 0.5, s["upstream_discount"], "高峰行折扣不变")
	assert.Equal(t, float64(500), s["channel_receivable_quota"])
	assert.NotContains(t, s, "upstream_offpeak")
	assert.NotContains(t, s, "channel_full_price")

	s = recalcLogSnapshot(t, windowOffpeak.Id)
	assert.Equal(t, 0.5, s["upstream_discount"], "窗口因子 1 × 空闲 0.5")
	assert.Equal(t, float64(500), s["channel_receivable_quota"])
	assert.Equal(t, true, s["upstream_offpeak"])
	assert.Equal(t, true, s["channel_full_price"])

	s = recalcLogSnapshot(t, weekend.Id)
	assert.Equal(t, 0.25, s["upstream_discount"], "周末窗口外 0.5 × 0.5")
	assert.Equal(t, float64(250), s["channel_receivable_quota"])
	assert.Equal(t, true, s["upstream_offpeak"])

	s = recalcLogSnapshot(t, afternoon.Id)
	assert.Equal(t, 0.5, s["upstream_discount"], "下午高峰窗口外按折扣")
	assert.Equal(t, float64(500), s["channel_receivable_quota"])
	assert.NotContains(t, s, "upstream_offpeak")

	receivable, used := recalcChannelCounters(t, 1)
	assert.Equal(t, int64(1750), receivable)
	assert.Equal(t, int64(0), used)

	_, again := executeChannelRecalc(t, ChannelRecalcPayload{ChannelId: 1})
	assert.Equal(t, ChannelRecalcPhaseCompleted, again.Phase)
	assert.Equal(t, 0, again.Updated, "分时重算幂等零写入")
	receivable, used = recalcChannelCounters(t, 1)
	assert.Equal(t, int64(1750), receivable)
	assert.Equal(t, int64(0), used)

	// 篡改标记：高峰行多加 offpeak、空闲行丢失 offpeak → 重算修正写回。
	tamperOffpeakMarker(t, peak.Id, true)
	tamperOffpeakMarker(t, weekend.Id, nil)
	_, fixed := executeChannelRecalc(t, ChannelRecalcPayload{ChannelId: 1})
	assert.Equal(t, ChannelRecalcPhaseCompleted, fixed.Phase)
	assert.Equal(t, 2, fixed.Updated, "标记变更纳入幂等比较")
	assert.NotContains(t, recalcLogSnapshot(t, peak.Id), "upstream_offpeak")
	assert.Equal(t, true, recalcLogSnapshot(t, weekend.Id)["upstream_offpeak"])
}

// tamperOffpeakMarker 直接改日志快照的 upstream_offpeak 标记（value=nil 删除键）。
func tamperOffpeakMarker(t *testing.T, logId int, value interface{}) {
	t.Helper()
	var row model.Log
	require.NoError(t, model.LOG_DB.First(&row, logId).Error)
	other := map[string]interface{}{}
	require.NoError(t, common.UnmarshalJsonStr(row.Other, &other))
	adminInfo, _ := other["admin_info"].(map[string]interface{})
	require.NotNil(t, adminInfo)
	if value == nil {
		delete(adminInfo, "upstream_offpeak")
	} else {
		adminInfo["upstream_offpeak"] = value
	}
	data, err := common.Marshal(other)
	require.NoError(t, err)
	require.NoError(t, model.LOG_DB.Model(&model.Log{}).Where("id = ?", logId).Update("other", string(data)).Error)
}
