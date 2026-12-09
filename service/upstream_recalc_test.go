package service

import (
	"fmt"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedRecalcLog 落一条带上游快照的日志（official/paid 带符号，ratio 为快照折扣）。
func seedRecalcLog(t *testing.T, logType int, channelId int, modelName string, createdAt int64, quota, official, paid int, ratio float64, taskID string) *model.Log {
	t.Helper()
	other := fmt.Sprintf(`{"admin_info":{"upstream_paid_quota":%d,"upstream_discount":%v,"upstream_official_quota":%d}}`, paid, ratio, official)
	if taskID != "" {
		other = fmt.Sprintf(`{"task_id":%q,"admin_info":{"upstream_paid_quota":%d,"upstream_discount":%v,"upstream_official_quota":%d}}`, taskID, paid, ratio, official)
	}
	log := &model.Log{
		Type:      logType,
		UserId:    1,
		Username:  "test_user",
		ModelName: modelName,
		ChannelId: channelId,
		CreatedAt: createdAt,
		Quota:     quota,
		Group:     "default",
		TokenId:   1,
		Other:     other,
	}
	require.NoError(t, model.DB.Create(log).Error)
	return log
}

func recalcAdminInfo(t *testing.T, log *model.Log) map[string]interface{} {
	t.Helper()
	var reloaded model.Log
	require.NoError(t, model.LOG_DB.First(&reloaded, log.Id).Error)
	other := map[string]interface{}{}
	require.NoError(t, common.UnmarshalJsonStr(reloaded.Other, &other))
	adminInfo, _ := other["admin_info"].(map[string]interface{})
	require.NotNil(t, adminInfo)
	return adminInfo
}

// TestRecalculateChannelUpstreamCost 重算核心口径：按渠道当前折扣从官方价
// 基准重算上游实付（退款冲销对称）；测试期 0 快照/未配置模型不动；下游计费
// 字段与官方价基准不变；任务快照与 quota_data 聚合同步修正；重复执行幂等；
// 渠道折扣回到 0（重新测试）时不清零历史商用成本。
func TestRecalculateChannelUpstreamCost(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	require.NoError(t, model.SaveChannelUpstreamDiscounts(1, model.ChannelUpstreamDiscounts{"m": 0.8}))
	now := time.Now().Unix()
	hour := now - now%3600 - 3600

	commercial := seedRecalcLog(t, model.LogTypeConsume, 1, "m", hour+10, 20000, 10000, 10000, 1, "")
	trial := seedRecalcLog(t, model.LogTypeConsume, 1, "m", hour+11, 9000, 5000, 0, 0, "")
	refund := seedRecalcLog(t, model.LogTypeRefund, 1, "m", hour+12, -20000, -10000, -10000, 1, "")
	unconfigured := seedRecalcLog(t, model.LogTypeConsume, 1, "other", hour+13, 16000, 8000, 8000, 1, "")
	taskLog := seedRecalcLog(t, model.LogTypeConsume, 1, "m", hour+20, 8000, 4000, 4000, 1, "task_recalc")
	require.NoError(t, model.DB.Create(&model.Task{
		TaskID:              "task_recalc",
		ChannelId:           1,
		SubmitTime:          hour + 20,
		UpstreamPaidQuota:   4000,
		UpstreamDiscount:    1,
		UpstreamSnapshotted: true,
	}).Error)
	require.NoError(t, model.DB.Create(&model.QuotaData{
		UserID:            1,
		Username:          "test_user",
		ModelName:         "m",
		CreatedAt:         hour,
		UseGroup:          "default",
		TokenID:           1,
		ChannelID:         1,
		Quota:             28000,
		UpstreamPaidQuota: 4000, // 10000 - 10000 + 4000
	}).Error)

	result, err := RecalculateChannelUpstreamCost(1, 0, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 5, result.Processed)
	assert.Equal(t, 3, result.Updated)
	assert.Equal(t, 1, result.TasksUpdated)
	assert.Equal(t, 1, result.StatsUpdated)
	assert.False(t, result.HasMore)

	info := recalcAdminInfo(t, commercial)
	assert.EqualValues(t, 8000, info["upstream_paid_quota"])
	assert.EqualValues(t, 0.8, info["upstream_discount"])
	assert.EqualValues(t, 10000, info["upstream_official_quota"], "官方价基准不变")
	var reloaded model.Log
	require.NoError(t, model.LOG_DB.First(&reloaded, commercial.Id).Error)
	assert.Equal(t, 20000, reloaded.Quota, "下游计费金额不变")

	info = recalcAdminInfo(t, trial)
	assert.EqualValues(t, 0, info["upstream_paid_quota"], "测试期 0 成本不追溯计费")
	assert.EqualValues(t, 0, info["upstream_discount"])

	info = recalcAdminInfo(t, refund)
	assert.EqualValues(t, -8000, info["upstream_paid_quota"], "退款冲销对称重算")

	info = recalcAdminInfo(t, unconfigured)
	assert.EqualValues(t, 8000, info["upstream_paid_quota"], "未配置折扣的模型不动")

	info = recalcAdminInfo(t, taskLog)
	assert.EqualValues(t, 3200, info["upstream_paid_quota"])
	var task model.Task
	require.NoError(t, model.DB.Where("task_id = ?", "task_recalc").First(&task).Error)
	assert.Equal(t, 3200, task.UpstreamPaidQuota)
	assert.Equal(t, 0.8, task.UpstreamDiscount)
	assert.True(t, task.UpstreamSnapshotted)

	var bucket model.QuotaData
	require.NoError(t, model.DB.Where("channel_id = ? AND model_name = ?", 1, "m").First(&bucket).Error)
	assert.Equal(t, 3200, bucket.UpstreamPaidQuota, "聚合统计同步修正（-2000+2000-800）")
	assert.Equal(t, 28000, bucket.Quota, "聚合行下游额度不变")

	// 幂等：重复执行不再有变化。
	result, err = RecalculateChannelUpstreamCost(1, 0, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 5, result.Processed)
	assert.Equal(t, 0, result.Updated)
	assert.Equal(t, 0, result.TasksUpdated)
	assert.Equal(t, 0, result.StatsUpdated)

	// 时间范围：只处理范围内日志。
	result, err = RecalculateChannelUpstreamCost(1, hour+15, hour+25, 0)
	require.NoError(t, err)
	assert.Equal(t, 1, result.Processed)
	assert.Equal(t, 0, result.Updated)

	// 渠道折扣回到 0（重新测试）：历史商用成本不清零。
	require.NoError(t, model.SaveChannelUpstreamDiscounts(1, model.ChannelUpstreamDiscounts{"m": 0}))
	result, err = RecalculateChannelUpstreamCost(1, 0, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 0, result.Updated)
	info = recalcAdminInfo(t, commercial)
	assert.EqualValues(t, 8000, info["upstream_paid_quota"])
}

// TestRecalculateZeroCostWindows 重算新口径：落在渠道 0 成本窗口（测试计划
// 轮次 / 补录优惠窗口）内的行重算为 0（退款冲销对称），窗口外按渠道当前折扣
// 重算；渠道级窗口覆盖全部模型，历史按模型窗口仅对该模型生效；重复执行幂等。
func TestRecalculateZeroCostWindows(t *testing.T) {
	truncate(t)
	now := time.Now().Unix()

	// 渠道 1：已转正的渠道级计划，窗口 [now-3600, now-1800]
	seedChannel(t, 1)
	require.NoError(t, model.SaveChannelUpstreamDiscounts(1, model.ChannelUpstreamDiscounts{"m": 0.8}))
	plan := &model.UpstreamTrialPlan{ChannelId: 1, ModelName: "", EndCondition: model.UpstreamTrialEndQuota, QuotaLimit: 10000}
	require.NoError(t, model.UpsertUpstreamTrialPlan(plan))
	require.NoError(t, model.DB.Model(&model.UpstreamTrialPlan{}).Where("id = ?", plan.Id).
		Update("created_at", now-3600).Error)
	won, err := model.ClaimUpstreamTrialPlanGraduation(plan.Id, now-1800)
	require.NoError(t, err)
	require.True(t, won)

	inWindow := seedRecalcLog(t, model.LogTypeConsume, 1, "m", now-2700, 20000, 10000, 8000, 0.8, "")
	outWindow := seedRecalcLog(t, model.LogTypeConsume, 1, "m", now-900, 20000, 10000, 10000, 1, "")
	refund := seedRecalcLog(t, model.LogTypeRefund, 1, "m", now-2700, -20000, -10000, -8000, 0.8, "")

	result, err := RecalculateChannelUpstreamCost(1, 0, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 3, result.Updated)

	info := recalcAdminInfo(t, inWindow)
	assert.EqualValues(t, 0, info["upstream_paid_quota"], "计划窗口内重算为 0")
	assert.EqualValues(t, 0, info["upstream_discount"])
	assert.EqualValues(t, 10000, info["upstream_official_quota"], "官方价基准不变")
	var reloaded model.Log
	require.NoError(t, model.LOG_DB.First(&reloaded, inWindow.Id).Error)
	assert.Equal(t, 20000, reloaded.Quota, "下游计费金额不变")

	info = recalcAdminInfo(t, outWindow)
	assert.EqualValues(t, 8000, info["upstream_paid_quota"], "窗口外按渠道当前折扣重算")
	assert.EqualValues(t, 0.8, info["upstream_discount"])

	info = recalcAdminInfo(t, refund)
	assert.EqualValues(t, 0, info["upstream_paid_quota"], "窗口内退款冲销对称归零")

	// 幂等：重复执行不再有变化
	result, err = RecalculateChannelUpstreamCost(1, 0, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 0, result.Updated)

	// 渠道 2：渠道级补录开放窗口（至今），全部模型 0 成本
	seedChannel(t, 2)
	require.NoError(t, model.SaveChannelUpstreamDiscounts(2, model.ChannelUpstreamDiscounts{"m": 0.5, "other": 0.5}))
	require.NoError(t, model.CreateUpstreamGraduationRecord(&model.UpstreamGraduationRecord{
		ChannelId:   2,
		ModelName:   "",
		Trigger:     model.UpstreamGraduationTriggerRetro,
		EffectiveAt: now - 1200,
	}))
	retroM := seedRecalcLog(t, model.LogTypeConsume, 2, "m", now-600, 20000, 10000, 5000, 1, "")
	retroOther := seedRecalcLog(t, model.LogTypeConsume, 2, "other", now-600, 20000, 10000, 5000, 1, "")
	result, err = RecalculateChannelUpstreamCost(2, 0, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 2, result.Updated)
	for _, log := range []*model.Log{retroM, retroOther} {
		info = recalcAdminInfo(t, log)
		assert.EqualValues(t, 0, info["upstream_paid_quota"], "渠道级补录窗口覆盖全部模型")
	}

	// 渠道 3：历史按模型补录窗口仅对该模型生效
	seedChannel(t, 3)
	require.NoError(t, model.SaveChannelUpstreamDiscounts(3, model.ChannelUpstreamDiscounts{"m": 0.8, "other": 0.5}))
	require.NoError(t, model.CreateUpstreamGraduationRecord(&model.UpstreamGraduationRecord{
		ChannelId:   3,
		ModelName:   "m",
		Trigger:     model.UpstreamGraduationTriggerRetro,
		EffectiveAt: now - 1200,
	}))
	legacyM := seedRecalcLog(t, model.LogTypeConsume, 3, "m", now-600, 20000, 10000, 8000, 1, "")
	legacyOther := seedRecalcLog(t, model.LogTypeConsume, 3, "other", now-600, 20000, 10000, 5000, 0.5, "")
	result, err = RecalculateChannelUpstreamCost(3, 0, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 1, result.Updated)
	info = recalcAdminInfo(t, legacyM)
	assert.EqualValues(t, 0, info["upstream_paid_quota"])
	info = recalcAdminInfo(t, legacyOther)
	assert.EqualValues(t, 5000, info["upstream_paid_quota"], "其他模型不受历史按模型窗口影响")
}

// TestRecalculateSyncsPendingQuotaDataCache 当前小时桶尚未落库（聚合行只在
// 内存缓存）时，重算修正量折叠进缓存行，不丢失。
func TestRecalculateSyncsPendingQuotaDataCache(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	require.NoError(t, model.SaveChannelUpstreamDiscounts(1, model.ChannelUpstreamDiscounts{"m": 0.5}))
	t.Cleanup(func() {
		model.CacheQuotaDataLock.Lock()
		model.CacheQuotaData = make(map[string]*model.QuotaData)
		model.CacheQuotaDataLock.Unlock()
	})
	now := time.Now().Unix()
	seedRecalcLog(t, model.LogTypeConsume, 1, "m", now, 20000, 10000, 10000, 1, "")
	model.LogQuotaData(model.QuotaDataLogParams{
		UserID:            1,
		Username:          "test_user",
		ModelName:         "m",
		CreatedAt:         now,
		UseGroup:          "default",
		TokenID:           1,
		ChannelID:         1,
		Quota:             20000,
		UpstreamPaidQuota: 10000,
	})

	result, err := RecalculateChannelUpstreamCost(1, 0, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 1, result.Updated)
	assert.Equal(t, 1, result.StatsUpdated)

	model.CacheQuotaDataLock.Lock()
	defer model.CacheQuotaDataLock.Unlock()
	found := false
	for _, cached := range model.CacheQuotaData {
		if cached.ChannelID == 1 && cached.ModelName == "m" {
			assert.Equal(t, 5000, cached.UpstreamPaidQuota)
			found = true
		}
	}
	require.True(t, found, "修正量应折叠进未落库的缓存聚合行")
}