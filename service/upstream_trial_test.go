package service

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedTrialPlan 配置渠道×模型测试计划（折扣须已显式设为 0）。
func seedTrialPlan(t *testing.T, channelId int, modelName string, endCondition string, expireAt int64, quotaLimit int64, graduateDiscount float64) *model.UpstreamTrialPlan {
	t.Helper()
	plan := &model.UpstreamTrialPlan{
		ChannelId:        channelId,
		ModelName:        modelName,
		EndCondition:     endCondition,
		ExpireAt:         expireAt,
		QuotaLimit:       quotaLimit,
		GraduateDiscount: graduateDiscount,
	}
	require.NoError(t, model.UpsertUpstreamTrialPlan(plan))
	return plan
}

// TestTrialGraduationByQuota 锁定额度转正全链路：用量按官方价累计（测试期实付
// 恒 0，按实付计永远不会耗尽）；触达额度的边界请求先转正再按预填折扣计价；
// 转正记录恰好一条（CAS），折扣 map 落地预填值，之后的请求不再触发。
func TestTrialGraduationByQuota(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0)
	seedTrialPlan(t, 1, "test-model", model.UpstreamTrialEndQuota, 0, 10000, 0.8)

	t.Run("额度内维持 0 成本并累计官方价用量", func(t *testing.T) {
		paid, ratio, _, ok := upstreamPaidSnapshot(1, "test-model", decimal.NewFromInt(6000))
		require.True(t, ok)
		assert.Equal(t, 0, paid)
		assert.Equal(t, 0.0, ratio)

		plan, err := model.GetActiveUpstreamTrialPlan(1, "test-model")
		require.NoError(t, err)
		require.NotNil(t, plan)
		assert.Equal(t, int64(6000), plan.QuotaUsed)
	})

	t.Run("边界请求转正并按预填折扣计价", func(t *testing.T) {
		paid, ratio, _, ok := upstreamPaidSnapshot(1, "test-model", decimal.NewFromInt(6000))
		require.True(t, ok)
		// 累计 12000 ≥ 10000：本请求先转正，按 0.8 计价
		assert.Equal(t, 4800, paid)
		assert.Equal(t, 0.8, ratio)

		records, err := model.ListUpstreamGraduationRecords(1)
		require.NoError(t, err)
		require.Len(t, records, 1)
		assert.Equal(t, model.UpstreamTrialEndQuota, records[0].Trigger)
		assert.Equal(t, int64(12000), records[0].QuotaUsed)
		assert.Equal(t, 0.0, records[0].DiscountBefore)
		assert.Equal(t, 0.8, records[0].DiscountAfter)

		discounts, err := model.GetChannelUpstreamDiscountsRaw(1)
		require.NoError(t, err)
		assert.Equal(t, 0.8, discounts["test-model"])

		plan, err := model.GetActiveUpstreamTrialPlan(1, "test-model")
		require.NoError(t, err)
		assert.Nil(t, plan, "转正后计划不再 active")
	})

	t.Run("转正后不再重复写记录", func(t *testing.T) {
		paid, ratio, _, ok := upstreamPaidSnapshot(1, "test-model", decimal.NewFromInt(6000))
		require.True(t, ok)
		assert.Equal(t, 4800, paid)
		assert.Equal(t, 0.8, ratio)
		records, err := model.ListUpstreamGraduationRecords(1)
		require.NoError(t, err)
		assert.Len(t, records, 1)
	})
}

// TestTrialGraduationByExpire 到期自动转正：即使没有额度条件，过期后的首个
// 请求即转正留档；惰性清扫（GET 测试数据）在无新请求时也按时转正。
func TestTrialGraduationByExpire(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0)
	seedTrialPlan(t, 1, "test-model", model.UpstreamTrialEndExpire, time.Now().Unix()-10, 0, 1.0)

	paid, ratio, _, ok := upstreamPaidSnapshot(1, "test-model", decimal.NewFromInt(5000))
	require.True(t, ok)
	assert.Equal(t, 5000, paid)
	assert.Equal(t, 1.0, ratio)

	records, err := model.ListUpstreamGraduationRecords(1)
	require.NoError(t, err)
	require.Len(t, records, 1)
	assert.Equal(t, model.UpstreamTrialEndExpire, records[0].Trigger)
	assert.Equal(t, int64(5000), records[0].QuotaUsed)

	t.Run("清扫对未到期计划不动作", func(t *testing.T) {
		seedChannel(t, 2)
		seedUpstreamDiscount(t, 2, "test-model", 0)
		seedTrialPlan(t, 2, "test-model", model.UpstreamTrialEndExpire, time.Now().Unix()+3600, 0, 1.0)
		SweepChannelTrialExpiry(2)
		records, err := model.ListUpstreamGraduationRecords(2)
		require.NoError(t, err)
		assert.Empty(t, records)
		discounts, err := model.GetChannelUpstreamDiscountsRaw(2)
		require.NoError(t, err)
		assert.Equal(t, 0.0, discounts["test-model"])
	})

	t.Run("清扫到期计划无需新请求", func(t *testing.T) {
		seedChannel(t, 3)
		seedUpstreamDiscount(t, 3, "test-model", 0)
		seedTrialPlan(t, 3, "test-model", model.UpstreamTrialEndExpire, time.Now().Unix()-10, 0, 0.6)
		SweepChannelTrialExpiry(3)
		records, err := model.ListUpstreamGraduationRecords(3)
		require.NoError(t, err)
		require.Len(t, records, 1)
		discounts, err := model.GetChannelUpstreamDiscountsRaw(3)
		require.NoError(t, err)
		assert.Equal(t, 0.6, discounts["test-model"])
	})
}

// TestGraduateTrialModelManual 手动转正：无计划也可转正（plan_id=0）；
// 有 active 计划则一并置 graduated，阻止自动触发再写记录；落地值以操作人
// 输入为准（覆盖预填）；非测试期（折扣非 0）与未配置模型拒绝。
func TestGraduateTrialModelManual(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0)

	t.Run("无计划手动转正", func(t *testing.T) {
		require.NoError(t, GraduateTrialModel(1, "test-model", 0.7, 9, "admin"))
		records, err := model.ListUpstreamGraduationRecords(1)
		require.NoError(t, err)
		require.Len(t, records, 1)
		assert.Equal(t, model.UpstreamTrialEndManual, records[0].Trigger)
		assert.Equal(t, 0, records[0].PlanId)
		assert.Equal(t, 0.7, records[0].DiscountAfter)
		assert.Equal(t, 9, records[0].OperatorId)
		assert.Equal(t, "admin", records[0].OperatorName)
		discounts, err := model.GetChannelUpstreamDiscountsRaw(1)
		require.NoError(t, err)
		assert.Equal(t, 0.7, discounts["test-model"])
	})

	t.Run("非测试期拒绝", func(t *testing.T) {
		err := GraduateTrialModel(1, "test-model", 0.9, 9, "admin")
		require.Error(t, err)
	})

	t.Run("未配置模型拒绝", func(t *testing.T) {
		err := GraduateTrialModel(1, "absent-model", 0.9, 9, "admin")
		require.Error(t, err)
	})

	t.Run("有计划时手动转正覆盖预填并关闭计划", func(t *testing.T) {
		seedChannel(t, 2)
		seedUpstreamDiscount(t, 2, "test-model", 0)
		plan := seedTrialPlan(t, 2, "test-model", model.UpstreamTrialEndQuota, 0, 100000, 0.5)
		require.NoError(t, GraduateTrialModel(2, "test-model", 0.9, 9, "admin"))
		discounts, err := model.GetChannelUpstreamDiscountsRaw(2)
		require.NoError(t, err)
		assert.Equal(t, 0.9, discounts["test-model"])
		reloaded, err := model.GetUpstreamTrialPlan(plan.Id)
		require.NoError(t, err)
		assert.Equal(t, model.UpstreamTrialPlanGraduated, reloaded.Status)
		// 计划已关闭：后续请求不再触发自动转正记录
		_, _, _, ok := upstreamPaidSnapshot(2, "test-model", decimal.NewFromInt(200000))
		require.True(t, ok)
		records, err := model.ListUpstreamGraduationRecords(2)
		require.NoError(t, err)
		assert.Len(t, records, 1)
	})
}
