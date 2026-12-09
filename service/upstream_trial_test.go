package service

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedChannelTrialPlan 配置渠道级测试计划（ModelName 空串 = 全部模型）。
func seedChannelTrialPlan(t *testing.T, channelId int, endCondition string, expireAt int64, quotaLimit int64) *model.UpstreamTrialPlan {
	t.Helper()
	plan := &model.UpstreamTrialPlan{
		ChannelId:    channelId,
		ModelName:    "",
		EndCondition: endCondition,
		ExpireAt:     expireAt,
		QuotaLimit:   quotaLimit,
	}
	require.NoError(t, model.UpsertUpstreamTrialPlan(plan))
	return plan
}

// TestTrialGraduationByQuota 锁定渠道级额度转正全链路：测试期内渠道全部模型
// 上游成本按 0 计（即使已配置商用折扣），用量按官方价累计到同一计划；触达
// 额度的边界请求转正后按渠道配置折扣计价；转正记录恰好一条（CAS）且不写
// 任何折扣，之后的请求不再触发。
func TestTrialGraduationByQuota(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.8)
	require.NoError(t, model.SaveChannelUpstreamDiscounts(1, model.ChannelUpstreamDiscounts{
		"test-model":  0.8,
		"other-model": 0.5,
	}))
	seedChannelTrialPlan(t, 1, model.UpstreamTrialEndQuota, 0, 10000)

	t.Run("额度内全部模型 0 成本并累计官方价用量", func(t *testing.T) {
		paid, ratio, _, ok := upstreamPaidSnapshot(1, "test-model", decimal.NewFromInt(6000))
		require.True(t, ok)
		assert.Equal(t, 0, paid)
		assert.Equal(t, 0.0, ratio)

		paid, ratio, _, ok = upstreamPaidSnapshot(1, "other-model", decimal.NewFromInt(1000))
		require.True(t, ok)
		assert.Equal(t, 0, paid, "渠道级计划覆盖全部模型")
		assert.Equal(t, 0.0, ratio)

		plan, err := model.GetActiveUpstreamTrialPlan(1, "")
		require.NoError(t, err)
		require.NotNil(t, plan)
		assert.Equal(t, int64(7000), plan.QuotaUsed)
	})

	t.Run("边界请求转正并按渠道配置折扣计价", func(t *testing.T) {
		paid, ratio, _, ok := upstreamPaidSnapshot(1, "test-model", decimal.NewFromInt(6000))
		require.True(t, ok)
		// 累计 13000 ≥ 10000：本请求转正，按渠道配置的 0.8 计价
		assert.Equal(t, 4800, paid)
		assert.Equal(t, 0.8, ratio)

		records, err := model.ListUpstreamGraduationRecords(1)
		require.NoError(t, err)
		require.Len(t, records, 1)
		assert.Equal(t, model.UpstreamTrialEndQuota, records[0].Trigger)
		assert.Equal(t, int64(13000), records[0].QuotaUsed)
		assert.Equal(t, "", records[0].ModelName, "渠道级记录")
		assert.Equal(t, 0.0, records[0].DiscountBefore)
		assert.Equal(t, 0.0, records[0].DiscountAfter, "转正不再写折扣")

		discounts, err := model.GetChannelUpstreamDiscountsRaw(1)
		require.NoError(t, err)
		assert.Equal(t, 0.8, discounts["test-model"], "折扣 map 不被转正改写")
		assert.Equal(t, 0.5, discounts["other-model"])

		plan, err := model.GetActiveUpstreamTrialPlan(1, "")
		require.NoError(t, err)
		assert.Nil(t, plan, "转正后计划不再 active")
	})

	t.Run("转正后不再重复写记录", func(t *testing.T) {
		paid, ratio, _, ok := upstreamPaidSnapshot(1, "other-model", decimal.NewFromInt(6000))
		require.True(t, ok)
		assert.Equal(t, 3000, paid)
		assert.Equal(t, 0.5, ratio)
		records, err := model.ListUpstreamGraduationRecords(1)
		require.NoError(t, err)
		assert.Len(t, records, 1)
	})
}

// TestTrialGraduationByExpire 到期自动转正：过期后的首个请求转正留档并按
// 渠道配置折扣计价；惰性清扫（GET 测试数据）在无新请求时也按时转正，
// 均不写任何折扣。
func TestTrialGraduationByExpire(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.8)
	seedChannelTrialPlan(t, 1, model.UpstreamTrialEndExpire, time.Now().Unix()-10, 0)

	paid, ratio, _, ok := upstreamPaidSnapshot(1, "test-model", decimal.NewFromInt(5000))
	require.True(t, ok)
	assert.Equal(t, 4000, paid)
	assert.Equal(t, 0.8, ratio)

	records, err := model.ListUpstreamGraduationRecords(1)
	require.NoError(t, err)
	require.Len(t, records, 1)
	assert.Equal(t, model.UpstreamTrialEndExpire, records[0].Trigger)
	assert.Equal(t, int64(5000), records[0].QuotaUsed)
	assert.Equal(t, 0.0, records[0].DiscountAfter)

	t.Run("清扫对未到期计划不动作", func(t *testing.T) {
		seedChannel(t, 2)
		seedUpstreamDiscount(t, 2, "test-model", 0.8)
		seedChannelTrialPlan(t, 2, model.UpstreamTrialEndExpire, time.Now().Unix()+3600, 0)
		SweepChannelTrialExpiry(2)
		records, err := model.ListUpstreamGraduationRecords(2)
		require.NoError(t, err)
		assert.Empty(t, records)
	})

	t.Run("清扫到期计划无需新请求且不写折扣", func(t *testing.T) {
		seedChannel(t, 3)
		seedUpstreamDiscount(t, 3, "test-model", 0.6)
		seedChannelTrialPlan(t, 3, model.UpstreamTrialEndExpire, time.Now().Unix()-10, 0)
		SweepChannelTrialExpiry(3)
		records, err := model.ListUpstreamGraduationRecords(3)
		require.NoError(t, err)
		require.Len(t, records, 1)
		assert.Equal(t, 0.0, records[0].DiscountAfter)
		discounts, err := model.GetChannelUpstreamDiscountsRaw(3)
		require.NoError(t, err)
		assert.Equal(t, 0.6, discounts["test-model"], "清扫不写折扣")
	})
}

// TestGraduateTrialChannelManual 手动转正（渠道级）：无生效计划拒绝；有生效
// 计划（含历史按模型计划）则全部置 graduated 并逐条留档，不写任何折扣，
// 之后的请求按渠道配置折扣计价、不再触发自动转正记录。
func TestGraduateTrialChannelManual(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.8)

	t.Run("无生效计划拒绝", func(t *testing.T) {
		err := GraduateTrialChannel(1, 9, "admin")
		require.Error(t, err)
	})

	t.Run("渠道级与历史按模型计划一并转正", func(t *testing.T) {
		channelPlan := seedChannelTrialPlan(t, 1, model.UpstreamTrialEndQuota, 0, 100000)
		legacy := &model.UpstreamTrialPlan{
			ChannelId:    1,
			ModelName:    "legacy-model",
			EndCondition: model.UpstreamTrialEndExpire,
			ExpireAt:     time.Now().Unix() + 3600,
		}
		require.NoError(t, model.UpsertUpstreamTrialPlan(legacy))

		require.NoError(t, GraduateTrialChannel(1, 9, "admin"))

		records, err := model.ListUpstreamGraduationRecords(1)
		require.NoError(t, err)
		require.Len(t, records, 2)
		for _, record := range records {
			assert.Equal(t, model.UpstreamTrialEndManual, record.Trigger)
			assert.Equal(t, 0.0, record.DiscountAfter, "手动转正不写折扣")
			assert.Equal(t, 9, record.OperatorId)
			assert.Equal(t, "admin", record.OperatorName)
		}

		for _, id := range []int{channelPlan.Id, legacy.Id} {
			plan, err := model.GetUpstreamTrialPlan(id)
			require.NoError(t, err)
			assert.Equal(t, model.UpstreamTrialPlanGraduated, plan.Status)
		}

		discounts, err := model.GetChannelUpstreamDiscountsRaw(1)
		require.NoError(t, err)
		assert.Equal(t, 0.8, discounts["test-model"], "折扣 map 不被手动转正改写")

		// 计划已关闭：后续请求按配置折扣计价，不再触发自动转正记录
		paid, ratio, _, ok := upstreamPaidSnapshot(1, "test-model", decimal.NewFromInt(200000))
		require.True(t, ok)
		assert.Equal(t, 160000, paid)
		assert.Equal(t, 0.8, ratio)
		records, err = model.ListUpstreamGraduationRecords(1)
		require.NoError(t, err)
		assert.Len(t, records, 2)
	})
}

// TestRetroCreditWindowZeroCost 手工补录优惠窗口（渠道级）：窗口内全部模型
// 上游成本按 0 计，优惠金额仅存档（0 金额也生效）；窗口结束后回落到渠道
// 配置折扣。历史按模型补录仅对该模型生效。
func TestRetroCreditWindowZeroCost(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.8)
	require.NoError(t, model.SaveChannelUpstreamDiscounts(1, model.ChannelUpstreamDiscounts{
		"test-model":  0.8,
		"other-model": 0.5,
	}))
	now := time.Now().Unix()

	t.Run("窗口内全部模型 0 成本", func(t *testing.T) {
		require.NoError(t, model.CreateUpstreamGraduationRecord(&model.UpstreamGraduationRecord{
			ChannelId:   1,
			ModelName:   "",
			Trigger:     model.UpstreamGraduationTriggerRetro,
			CreditQuota: 0, // 金额仅存档，0 也产生窗口
			EffectiveAt: now - 3600,
			CreditEndAt: now + 3600,
		}))
		for _, name := range []string{"test-model", "other-model"} {
			paid, ratio, _, ok := upstreamPaidSnapshot(1, name, decimal.NewFromInt(5000))
			require.True(t, ok)
			assert.Equal(t, 0, paid, name)
			assert.Equal(t, 0.0, ratio)
		}
	})

	t.Run("窗口结束后按渠道配置折扣计价", func(t *testing.T) {
		seedChannel(t, 2)
		seedUpstreamDiscount(t, 2, "test-model", 0.8)
		require.NoError(t, model.CreateUpstreamGraduationRecord(&model.UpstreamGraduationRecord{
			ChannelId:   2,
			ModelName:   "",
			Trigger:     model.UpstreamGraduationTriggerRetro,
			EffectiveAt: now - 7200,
			CreditEndAt: now - 3600,
		}))
		paid, ratio, _, ok := upstreamPaidSnapshot(2, "test-model", decimal.NewFromInt(5000))
		require.True(t, ok)
		assert.Equal(t, 4000, paid)
		assert.Equal(t, 0.8, ratio)
	})

	t.Run("历史按模型补录仅对该模型生效", func(t *testing.T) {
		seedChannel(t, 3)
		require.NoError(t, model.SaveChannelUpstreamDiscounts(3, model.ChannelUpstreamDiscounts{
			"test-model":  0.8,
			"other-model": 0.5,
		}))
		require.NoError(t, model.CreateUpstreamGraduationRecord(&model.UpstreamGraduationRecord{
			ChannelId:   3,
			ModelName:   "test-model",
			Trigger:     model.UpstreamGraduationTriggerRetro,
			EffectiveAt: now - 3600,
		}))
		paid, _, _, ok := upstreamPaidSnapshot(3, "test-model", decimal.NewFromInt(5000))
		require.True(t, ok)
		assert.Equal(t, 0, paid, "历史按模型窗口对该模型 0 成本")
		paid, _, _, ok = upstreamPaidSnapshot(3, "other-model", decimal.NewFromInt(5000))
		require.True(t, ok)
		assert.Equal(t, 2500, paid, "其他模型不受历史按模型窗口影响")
	})
}

// TestLegacyPerModelTrialCompat 历史按模型计划兼容：折扣 map 显式 0 的模型
// 仍按官方价累计用量、触达额度自动转正留档；转正不写折扣，维持 0 成本直到
// 用户重新配置渠道折扣。
func TestLegacyPerModelTrialCompat(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "legacy-model", 0)
	legacy := &model.UpstreamTrialPlan{
		ChannelId:    1,
		ModelName:    "legacy-model",
		EndCondition: model.UpstreamTrialEndQuota,
		QuotaLimit:   10000,
	}
	require.NoError(t, model.UpsertUpstreamTrialPlan(legacy))

	paid, ratio, _, ok := upstreamPaidSnapshot(1, "legacy-model", decimal.NewFromInt(6000))
	require.True(t, ok)
	assert.Equal(t, 0, paid)
	assert.Equal(t, 0.0, ratio)
	plan, err := model.GetActiveUpstreamTrialPlan(1, "legacy-model")
	require.NoError(t, err)
	require.NotNil(t, plan)
	assert.Equal(t, int64(6000), plan.QuotaUsed)

	// 边界请求转正留档；折扣 map 显式 0 维持 0 成本（不写折扣）
	paid, _, _, ok = upstreamPaidSnapshot(1, "legacy-model", decimal.NewFromInt(6000))
	require.True(t, ok)
	assert.Equal(t, 0, paid)
	records, err := model.ListUpstreamGraduationRecords(1)
	require.NoError(t, err)
	require.Len(t, records, 1)
	assert.Equal(t, "legacy-model", records[0].ModelName)
	assert.Equal(t, model.UpstreamTrialEndQuota, records[0].Trigger)
	assert.Equal(t, 0.0, records[0].DiscountAfter)
	discounts, err := model.GetChannelUpstreamDiscountsRaw(1)
	require.NoError(t, err)
	assert.Equal(t, 0.0, discounts["legacy-model"], "转正不写折扣")
}