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

// TestGraduationZeroCostWindows 补录/转正优惠窗口口径（0 成本判定用）：
// 生效值=原始记录叠加调整链最新值；credit_end_at 缺省为开放窗口（EndAt=0）；
// 删除墓碑使窗口失效（档案行保留留痕）；effective_at 缺省回退记录创建时刻；
// 补录记录即使优惠金额为 0 也产生窗口（金额仅存档）；无优惠字段的普通转正
// 记录不产生窗口；历史按模型记录保留模型范围。
func TestGraduationZeroCostWindows(t *testing.T) {
	truncateTables(t)
	now := time.Now().Unix()
	retro := &UpstreamGraduationRecord{
		ChannelId:   7,
		ModelName:   "",
		Trigger:     UpstreamGraduationTriggerRetro,
		CreditQuota: 0,
		EffectiveAt: now - 7200,
	}
	require.NoError(t, CreateUpstreamGraduationRecord(retro))
	require.NoError(t, CreateUpstreamGraduationRecord(&UpstreamGraduationRecord{
		ChannelId:     7,
		ModelName:     "",
		Trigger:       UpstreamTrialEndQuota,
		DiscountAfter: 0,
	}))

	windows, err := ListChannelUpstreamZeroCostWindows(7)
	require.NoError(t, err)
	require.Len(t, windows, 1, "无优惠字段的普通转正记录不产生窗口")
	assert.Equal(t, "", windows[0].ModelName)
	assert.Equal(t, now-7200, windows[0].StartAt)
	assert.Equal(t, int64(0), windows[0].EndAt, "结束时间缺省为开放窗口")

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
	windows, err = ListChannelUpstreamZeroCostWindows(7)
	require.NoError(t, err)
	require.Len(t, windows, 1)
	assert.Equal(t, now-3600, windows[0].StartAt, "生效时间取调整链最新值")
	assert.Equal(t, now+3600, windows[0].EndAt)

	deleted, err := common.Marshal(map[string]any{"deleted": true})
	require.NoError(t, err)
	require.NoError(t, CreateUpstreamAdjustmentRecord(&UpstreamAdjustmentRecord{
		ChannelId:  7,
		TargetType: UpstreamAdjustTargetGraduation,
		TargetId:   retro.Id,
		NewValue:   string(deleted),
	}))
	windows, err = ListChannelUpstreamZeroCostWindows(7)
	require.NoError(t, err)
	assert.Empty(t, windows, "删除墓碑使优惠窗口失效")

	fallback := &UpstreamGraduationRecord{
		ChannelId:   8,
		ModelName:   "m",
		Trigger:     UpstreamGraduationTriggerRetro,
		CreditQuota: 50,
	}
	require.NoError(t, CreateUpstreamGraduationRecord(fallback))
	windows, err = ListChannelUpstreamZeroCostWindows(8)
	require.NoError(t, err)
	require.Len(t, windows, 1)
	assert.Equal(t, "m", windows[0].ModelName, "历史按模型记录保留模型范围")
	assert.Equal(t, fallback.CreatedAt, windows[0].StartAt, "生效时间缺省回退记录创建时刻")

	// 其他渠道不受影响
	windows, err = ListChannelUpstreamZeroCostWindows(9)
	require.NoError(t, err)
	assert.Empty(t, windows)
}

// TestChannelTrialPlanZeroCostWindows 测试计划轮次窗口：active 计划从本轮
// updated_at 起开放至今（重新保存=新一轮，不回溯上一轮之前的商用行）；
// graduated 计划窗口为 created_at → graduated_at。
func TestChannelTrialPlanZeroCostWindows(t *testing.T) {
	truncateTables(t)
	plan := &UpstreamTrialPlan{
		ChannelId:    1,
		ModelName:    "",
		EndCondition: UpstreamTrialEndQuota,
		QuotaLimit:   10000,
	}
	require.NoError(t, UpsertUpstreamTrialPlan(plan))

	windows, err := ListChannelUpstreamZeroCostWindows(1)
	require.NoError(t, err)
	require.Len(t, windows, 1)
	assert.Equal(t, "", windows[0].ModelName)
	assert.Equal(t, plan.UpdatedAt, windows[0].StartAt)
	assert.Equal(t, int64(0), windows[0].EndAt, "active 计划开放至今")

	graduatedAt := time.Now().Unix()
	won, err := ClaimUpstreamTrialPlanGraduation(plan.Id, graduatedAt)
	require.NoError(t, err)
	require.True(t, won)
	windows, err = ListChannelUpstreamZeroCostWindows(1)
	require.NoError(t, err)
	require.Len(t, windows, 1)
	assert.Equal(t, plan.CreatedAt, windows[0].StartAt)
	assert.Equal(t, graduatedAt, windows[0].EndAt)

	// 重新保存 = 新一轮：窗口起点回到本轮 updated_at
	round2 := &UpstreamTrialPlan{
		ChannelId:    1,
		ModelName:    "",
		EndCondition: UpstreamTrialEndExpire,
		ExpireAt:     time.Now().Unix() + 3600,
	}
	require.NoError(t, UpsertUpstreamTrialPlan(round2))
	windows, err = ListChannelUpstreamZeroCostWindows(1)
	require.NoError(t, err)
	require.Len(t, windows, 1)
	reloaded, err := GetUpstreamTrialPlan(plan.Id)
	require.NoError(t, err)
	assert.Equal(t, reloaded.UpdatedAt, windows[0].StartAt)
	assert.Equal(t, int64(0), windows[0].EndAt)
}
