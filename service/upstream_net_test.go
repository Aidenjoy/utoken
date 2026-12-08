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

// seedRebateRecord 记录一条「上游优惠/返利」（金额 + 适用时间段）。
func seedRebateRecord(t *testing.T, channelId int, amountQuota int64, startAt int64, endAt int64) *model.UpstreamAdjustmentRecord {
	t.Helper()
	value, err := common.Marshal(map[string]any{
		"amount_quota": amountQuota,
		"start_at":     startAt,
		"end_at":       endAt,
	})
	require.NoError(t, err)
	record := &model.UpstreamAdjustmentRecord{
		ChannelId:  channelId,
		TargetType: model.UpstreamAdjustTargetRebate,
		TargetId:   0,
		NewValue:   string(value),
		Reason:     "上游返利",
	}
	require.NoError(t, model.CreateUpstreamAdjustmentRecord(record))
	return record
}

// seedUpstreamPaidBucket 落一条渠道上游实付聚合行（quota_data，工作台同源口径）。
func seedUpstreamPaidBucket(t *testing.T, channelId int, createdAt int64, paid int) {
	t.Helper()
	require.NoError(t, model.DB.Create(&model.QuotaData{
		ChannelID:         channelId,
		ModelName:         "test-model",
		CreatedAt:         createdAt,
		Username:          "test_user",
		UpstreamPaidQuota: paid,
	}).Error)
}

func logWithUpstreamPaid(channelId int, createdAt int64, paid int) *model.Log {
	return &model.Log{
		ChannelId: channelId,
		CreatedAt: createdAt,
		Other:     fmt.Sprintf(`{"admin_info":{"upstream_paid_quota":%d}}`, paid),
	}
}

func netFromLog(t *testing.T, log *model.Log) (int, bool) {
	t.Helper()
	other := map[string]interface{}{}
	require.NoError(t, common.UnmarshalJsonStr(log.Other, &other))
	adminInfo, _ := other["admin_info"].(map[string]interface{})
	require.NotNil(t, adminInfo)
	switch v := adminInfo["upstream_net_quota"].(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	}
	return 0, false
}

// TestUpstreamNetRebateAllocation 锁定关键验证「优惠抵扣后净值」：窗口内渠道
// 上游实付合计 5、返利 3 → 每行按占比 60% 分摊，实付 5 的行净值 2；退款冲销行
// 对称回补（-5 → -2）。窗口外/无快照/无聚合数据（DataExport 关闭）不注入净值，
// 前端回退展示实付原值；多窗口重叠最多抵扣到 0，不允许倒贴。
func TestUpstreamNetRebateAllocation(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	now := time.Now().Unix()
	start, end := now-3600, now+3600
	seedUpstreamPaidBucket(t, 1, now-100, 3)
	seedUpstreamPaidBucket(t, 1, now-50, 2)
	seedRebateRecord(t, 1, 3, start, end)

	t.Run("实付 5 返利 3 净值 2", func(t *testing.T) {
		logs := []*model.Log{logWithUpstreamPaid(1, now-100, 5)}
		EnrichLogsUpstreamNet(logs)
		net, ok := netFromLog(t, logs[0])
		require.True(t, ok, "应注入净值字段")
		assert.Equal(t, 2, net)
		// 原始实付快照不会被改写
		assert.Contains(t, logs[0].Other, `"upstream_paid_quota":5`)
	})

	t.Run("退款冲销行对称回补", func(t *testing.T) {
		logs := []*model.Log{logWithUpstreamPaid(1, now-100, -5)}
		EnrichLogsUpstreamNet(logs)
		net, ok := netFromLog(t, logs[0])
		require.True(t, ok)
		assert.Equal(t, -2, net)
	})

	t.Run("窗口外不注入", func(t *testing.T) {
		logs := []*model.Log{logWithUpstreamPaid(1, end+10, 5)}
		EnrichLogsUpstreamNet(logs)
		_, ok := netFromLog(t, logs[0])
		assert.False(t, ok)
	})

	t.Run("无快照不注入", func(t *testing.T) {
		log := &model.Log{ChannelId: 1, CreatedAt: now, Other: `{"admin_info":{"request_url":"https://upstream"}}`}
		EnrichLogsUpstreamNet([]*model.Log{log})
		assert.NotContains(t, log.Other, "upstream_net_quota")
	})

	t.Run("测试渠道 0 成本不注入", func(t *testing.T) {
		logs := []*model.Log{logWithUpstreamPaid(1, now-100, 0)}
		EnrichLogsUpstreamNet(logs)
		_, ok := netFromLog(t, logs[0])
		assert.False(t, ok)
	})

	t.Run("其他渠道不受影响", func(t *testing.T) {
		seedChannel(t, 2)
		logs := []*model.Log{logWithUpstreamPaid(2, now-100, 5)}
		EnrichLogsUpstreamNet(logs)
		_, ok := netFromLog(t, logs[0])
		assert.False(t, ok)
	})
}

// TestUpstreamNetNoAggregationData DataExportEnabled 关闭时 quota_data 无行，
// 窗口实付合计为 0，跳过分摊（净值=实付，不注入字段），绝不按返利金额硬扣。
func TestUpstreamNetNoAggregationData(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	now := time.Now().Unix()
	seedRebateRecord(t, 1, 3, now-3600, now+3600)

	logs := []*model.Log{logWithUpstreamPaid(1, now, 5)}
	EnrichLogsUpstreamNet(logs)
	_, ok := netFromLog(t, logs[0])
	assert.False(t, ok)
}

// TestUpstreamNetOverlappingWindowsCap 多窗口重叠分摊比例合计封顶 1：
// 两条返利各 5、窗口实付合计 5 → 净值最多抵扣到 0，不允许倒贴。
func TestUpstreamNetOverlappingWindowsCap(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	now := time.Now().Unix()
	seedUpstreamPaidBucket(t, 1, now, 5)
	seedRebateRecord(t, 1, 5, now-3600, now+3600)
	seedRebateRecord(t, 1, 5, now-1800, now+1800)

	logs := []*model.Log{logWithUpstreamPaid(1, now, 5)}
	EnrichLogsUpstreamNet(logs)
	net, ok := netFromLog(t, logs[0])
	require.True(t, ok)
	assert.Equal(t, 0, net)
}

// TestUpstreamNetRebateAdjustmentChain 返利修改走调整链：生效值取链上最新值，
// 原始记录不被覆写，净值按修正后的金额分摊。
func TestUpstreamNetRebateAdjustmentChain(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	now := time.Now().Unix()
	seedUpstreamPaidBucket(t, 1, now, 5)
	original := seedRebateRecord(t, 1, 3, now-3600, now+3600)

	newValue, err := common.Marshal(map[string]any{
		"amount_quota": int64(1),
		"start_at":     now - 3600,
		"end_at":       now + 3600,
	})
	require.NoError(t, err)
	require.NoError(t, model.CreateUpstreamAdjustmentRecord(&model.UpstreamAdjustmentRecord{
		ChannelId:  1,
		TargetType: model.UpstreamAdjustTargetRebate,
		TargetId:   original.Id,
		OldValue:   original.NewValue,
		NewValue:   string(newValue),
		Reason:     "返利金额修正",
	}))

	logs := []*model.Log{logWithUpstreamPaid(1, now, 5)}
	EnrichLogsUpstreamNet(logs)
	net, ok := netFromLog(t, logs[0])
	require.True(t, ok)
	// 生效返利 1 / 实付 5 = 20% → 净值 4
	assert.Equal(t, 4, net)

	reloaded, err := model.GetUpstreamAdjustmentRecord(original.Id)
	require.NoError(t, err)
	assert.Equal(t, original.NewValue, reloaded.NewValue, "原始记录不得覆写")
}

// TestUpstreamNetForTasks 管理端任务列表净值：已快照任务按 SubmitTime 匹配窗口
// （quota_data 落桶口径）；测试渠道 0 快照与未快照任务不注入。
func TestUpstreamNetForTasks(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	now := time.Now().Unix()
	seedUpstreamPaidBucket(t, 1, now, 5)
	seedRebateRecord(t, 1, 3, now-3600, now+3600)

	paidTask := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
	paidTask.SubmitTime = now
	paidTask.UpstreamPaidQuota = 5
	paidTask.UpstreamDiscount = 0.5
	paidTask.UpstreamSnapshotted = true
	require.NoError(t, model.DB.Create(paidTask).Error)

	trialTask := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
	trialTask.SubmitTime = now
	trialTask.UpstreamSnapshotted = true // 测试渠道：paid=0/ratio=0 也是有效快照
	require.NoError(t, model.DB.Create(trialTask).Error)

	plainTask := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
	plainTask.SubmitTime = now
	require.NoError(t, model.DB.Create(plainTask).Error)

	nets := UpstreamNetForTasks([]*model.Task{paidTask, trialTask, plainTask})
	assert.Equal(t, 2, nets[paidTask.ID])
	_, hasTrial := nets[trialTask.ID]
	assert.False(t, hasTrial, "0 成本无需注入净值")
	_, hasPlain := nets[plainTask.ID]
	assert.False(t, hasPlain, "未快照任务不注入")
}
