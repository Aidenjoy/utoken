package model

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestUpstreamTrialPlanRoundReset 重新保存计划=新一轮测试：状态回到 active、
// 用量清零；转正 CAS 恰好一次（并发触达只有胜者写记录）。
func TestUpstreamTrialPlanRoundReset(t *testing.T) {
	truncateTables(t)
	plan := &UpstreamTrialPlan{
		ChannelId:        1,
		ModelName:        "test-model",
		EndCondition:     UpstreamTrialEndQuota,
		QuotaLimit:       10000,
		GraduateDiscount: 0.8,
	}
	require.NoError(t, UpsertUpstreamTrialPlan(plan))
	assert.Equal(t, UpstreamTrialPlanActive, plan.Status)

	used, err := AddUpstreamTrialPlanUsage(plan.Id, 6000)
	require.NoError(t, err)
	assert.Equal(t, int64(6000), used)

	won, err := ClaimUpstreamTrialPlanGraduation(plan.Id, time.Now().Unix())
	require.NoError(t, err)
	assert.True(t, won)
	won, err = ClaimUpstreamTrialPlanGraduation(plan.Id, time.Now().Unix())
	require.NoError(t, err)
	assert.False(t, won, "CAS 转正恰好一次")

	round2 := &UpstreamTrialPlan{
		ChannelId:        1,
		ModelName:        "test-model",
		EndCondition:     UpstreamTrialEndExpire,
		ExpireAt:         time.Now().Unix() + 3600,
		GraduateDiscount: 1.0,
	}
	require.NoError(t, UpsertUpstreamTrialPlan(round2))
	reloaded, err := GetUpstreamTrialPlan(plan.Id)
	require.NoError(t, err)
	assert.Equal(t, UpstreamTrialPlanActive, reloaded.Status)
	assert.Equal(t, int64(0), reloaded.QuotaUsed)
	assert.Equal(t, int64(0), reloaded.GraduatedAt)
	assert.Equal(t, UpstreamTrialEndExpire, reloaded.EndCondition)

	active, err := GetActiveUpstreamTrialPlan(1, "test-model")
	require.NoError(t, err)
	require.NotNil(t, active)
	assert.Equal(t, plan.Id, active.Id)
}

// TestUpdateChannelUpstreamDiscountEntryPreservesOtherModels 转正落地只改目标
// 模型键，其他模型的折扣不受影响（行锁读改写，不整表覆盖）。
func TestUpdateChannelUpstreamDiscountEntryPreservesOtherModels(t *testing.T) {
	truncateTables(t)
	ch := &Channel{Id: 1, Name: "test_channel", Key: "sk-test", Status: common.ChannelStatusEnabled}
	require.NoError(t, DB.Create(ch).Error)
	require.NoError(t, SaveChannelUpstreamDiscounts(1, ChannelUpstreamDiscounts{
		"model-a": 0.5,
		"model-b": 0,
	}))

	require.NoError(t, UpdateChannelUpstreamDiscountEntry(1, "model-b", 0.8))
	discounts, err := GetChannelUpstreamDiscountsRaw(1)
	require.NoError(t, err)
	assert.Equal(t, 0.5, discounts["model-a"])
	assert.Equal(t, 0.8, discounts["model-b"])

	// 空配置渠道补写单键也成立
	ch2 := &Channel{Id: 2, Name: "test_channel_2", Key: "sk-test", Status: common.ChannelStatusEnabled}
	require.NoError(t, DB.Create(ch2).Error)
	require.NoError(t, UpdateChannelUpstreamDiscountEntry(2, "model-c", 1.0))
	discounts, err = GetChannelUpstreamDiscountsRaw(2)
	require.NoError(t, err)
	assert.Equal(t, 1.0, discounts["model-c"])
}

// TestListEffectiveUpstreamRebatesChain 返利生效值=原始记录叠加调整链最新值；
// 脏数据（非法 JSON/非正金额/倒置区间）跳过，不阻断展示。
func TestListEffectiveUpstreamRebatesChain(t *testing.T) {
	truncateTables(t)
	now := time.Now().Unix()
	mustValue := func(amount int64, start int64, end int64) string {
		data, err := common.Marshal(map[string]any{
			"amount_quota": amount,
			"start_at":     start,
			"end_at":       end,
		})
		require.NoError(t, err)
		return string(data)
	}
	original := &UpstreamAdjustmentRecord{
		ChannelId:  1,
		TargetType: UpstreamAdjustTargetRebate,
		NewValue:   mustValue(3, now-3600, now+3600),
	}
	require.NoError(t, CreateUpstreamAdjustmentRecord(original))
	require.NoError(t, CreateUpstreamAdjustmentRecord(&UpstreamAdjustmentRecord{
		ChannelId:  1,
		TargetType: UpstreamAdjustTargetRebate,
		TargetId:   original.Id,
		OldValue:   original.NewValue,
		NewValue:   mustValue(4, now-3600, now+3600),
	}))
	// 脏数据：非法 JSON、非正金额、倒置区间
	require.NoError(t, CreateUpstreamAdjustmentRecord(&UpstreamAdjustmentRecord{
		ChannelId: 1, TargetType: UpstreamAdjustTargetRebate, NewValue: `{bad json`,
	}))
	require.NoError(t, CreateUpstreamAdjustmentRecord(&UpstreamAdjustmentRecord{
		ChannelId: 1, TargetType: UpstreamAdjustTargetRebate, NewValue: mustValue(0, now-3600, now+3600),
	}))
	require.NoError(t, CreateUpstreamAdjustmentRecord(&UpstreamAdjustmentRecord{
		ChannelId: 1, TargetType: UpstreamAdjustTargetRebate, NewValue: mustValue(5, now+3600, now-3600),
	}))

	windows, err := ListEffectiveUpstreamRebates()
	require.NoError(t, err)
	require.Len(t, windows, 1)
	assert.Equal(t, original.Id, windows[0].RecordId)
	assert.Equal(t, int64(4), windows[0].AmountQuota, "生效值取调整链最新值")
	assert.Equal(t, 1, windows[0].ChannelId)
}

// TestGetTaskConsumeLogUpstreamPaid 快照读取口径：键存在即 Present（测试渠道
// paid=0 也是有效快照）；无快照/无日志返回 Present=false，退款不得据此冲销。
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
		Other:     `{"task_id":"task-trial","admin_info":{"upstream_paid_quota":0,"upstream_discount":0,"upstream_official_quota":2500}}`,
	}).Error)
	require.NoError(t, LOG_DB.Create(&Log{
		Type:      LogTypeConsume,
		UserId:    1,
		ModelName: "test-model",
		Other:     `{"task_id":"task-plain"}`,
	}).Error)

	snapshot, err := GetTaskConsumeLogUpstreamPaid("task-1")
	require.NoError(t, err)
	require.True(t, snapshot.Present)
	assert.Equal(t, 2000, snapshot.Paid)
	assert.Equal(t, 0.8, snapshot.Ratio)
	assert.Equal(t, 2500, snapshot.Official)

	snapshot, err = GetTaskConsumeLogUpstreamPaid("task-trial")
	require.NoError(t, err)
	assert.True(t, snapshot.Present, "测试渠道 0 快照也是有效快照")
	assert.Equal(t, 0, snapshot.Paid)

	snapshot, err = GetTaskConsumeLogUpstreamPaid("task-plain")
	require.NoError(t, err)
	assert.False(t, snapshot.Present)

	snapshot, err = GetTaskConsumeLogUpstreamPaid("task-absent")
	require.NoError(t, err)
	assert.False(t, snapshot.Present)
}

// TestGraduationCreditWindows 补录优惠窗口口径：生效值=原始记录叠加调整链
// 最新值；credit_end_at 缺省至今；删除墓碑使窗口失效（档案行保留留痕）；
// effective_at 缺省回退记录创建时刻。无优惠金额的转正记录不产生窗口。
func TestGraduationCreditWindows(t *testing.T) {
	truncateTables(t)
	now := time.Now().Unix()
	retro := &UpstreamGraduationRecord{
		ChannelId:      7,
		ModelName:      "m",
		Trigger:        UpstreamGraduationTriggerRetro,
		DiscountBefore: 0.8,
		DiscountAfter:  0.8,
		CreditQuota:    100,
		EffectiveAt:    now - 7200,
	}
	require.NoError(t, CreateUpstreamGraduationRecord(retro))
	require.NoError(t, CreateUpstreamGraduationRecord(&UpstreamGraduationRecord{
		ChannelId:     7,
		ModelName:     "m2",
		Trigger:       UpstreamTrialEndQuota,
		DiscountAfter: 1,
	}))

	windows, err := ListEffectiveUpstreamRebates()
	require.NoError(t, err)
	require.Len(t, windows, 1, "无优惠金额的转正记录不产生窗口")
	assert.Equal(t, retro.Id, windows[0].RecordId)
	assert.Equal(t, int64(100), windows[0].AmountQuota)
	assert.Equal(t, now-7200, windows[0].StartAt)
	assert.GreaterOrEqual(t, windows[0].EndAt, now, "结束时间缺省至今")

	newValue, err := common.Marshal(map[string]any{
		"credit_quota":  int64(200),
		"effective_at":  now - 3600,
		"credit_end_at": now + 3600,
	})
	require.NoError(t, err)
	require.NoError(t, CreateUpstreamAdjustmentRecord(&UpstreamAdjustmentRecord{
		ChannelId:  7,
		TargetType: UpstreamAdjustTargetGraduation,
		TargetId:   retro.Id,
		NewValue:   string(newValue),
	}))
	windows, err = ListEffectiveUpstreamRebates()
	require.NoError(t, err)
	require.Len(t, windows, 1)
	assert.Equal(t, int64(200), windows[0].AmountQuota, "金额取调整链最新值")
	assert.Equal(t, now-3600, windows[0].StartAt)
	assert.Equal(t, now+3600, windows[0].EndAt)

	deleted, err := common.Marshal(map[string]any{"deleted": true})
	require.NoError(t, err)
	require.NoError(t, CreateUpstreamAdjustmentRecord(&UpstreamAdjustmentRecord{
		ChannelId:  7,
		TargetType: UpstreamAdjustTargetGraduation,
		TargetId:   retro.Id,
		NewValue:   string(deleted),
	}))
	windows, err = ListEffectiveUpstreamRebates()
	require.NoError(t, err)
	assert.Empty(t, windows, "删除墓碑使优惠窗口失效")

	fallback := &UpstreamGraduationRecord{
		ChannelId:   8,
		ModelName:   "m",
		Trigger:     UpstreamGraduationTriggerRetro,
		CreditQuota: 50,
	}
	require.NoError(t, CreateUpstreamGraduationRecord(fallback))
	windows, err = ListEffectiveUpstreamRebates()
	require.NoError(t, err)
	require.Len(t, windows, 1)
	assert.Equal(t, fallback.Id, windows[0].RecordId)
	assert.Equal(t, fallback.CreatedAt, windows[0].StartAt, "生效时间缺省回退记录创建时刻")
}
