package service

import (
	"context"
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedUpstreamDiscount 配置渠道进货折扣并强制走查库路径（快照读取口径与缓存
// 路径的一致性由 model 层测试锁定）。
func seedUpstreamDiscount(t *testing.T, channelId int, modelName string, ratio float64) {
	t.Helper()
	prev := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = prev })
	require.NoError(t, model.SaveChannelUpstreamDiscounts(channelId, model.ChannelUpstreamDiscounts{modelName: ratio}))
}

func adminInfoOf(t *testing.T, other map[string]any) map[string]any {
	t.Helper()
	adminInfo, ok := other["admin_info"].(map[string]any)
	require.True(t, ok, "other 缺少 admin_info: %v", other)
	return adminInfo
}

// TestAttachUpstreamPaid 锁定快照写入口径：官方价×折扣、未配置/零官方价不记录、
// 负官方价（退款冲销）保留符号、既有 admin_info 键不丢失、饱和钳制可审计。
func TestAttachUpstreamPaid(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.8)
	seedChannel(t, 2) // 未配置折扣

	t.Run("正常快照", func(t *testing.T) {
		other := model.NewLogOther()
		attachUpstreamPaid(other, 1, "test-model", decimal.NewFromInt(5000))
		adminInfo := adminInfoOf(t, other.Snapshot())
		assert.Equal(t, int64(4_000_000_000), adminInfo["upstream_paid_quota"])
		assert.Equal(t, 0.8, adminInfo["upstream_discount"])
		assert.Equal(t, int64(5_000_000_000), adminInfo["upstream_official_quota"])
	})

	t.Run("未配置折扣不记录", func(t *testing.T) {
		other := model.NewLogOther()
		attachUpstreamPaid(other, 2, "test-model", decimal.NewFromInt(5000))
		assert.NotContains(t, other.Snapshot(), "admin_info")
	})

	t.Run("未配置模型不记录", func(t *testing.T) {
		other := model.NewLogOther()
		attachUpstreamPaid(other, 1, "other-model", decimal.NewFromInt(5000))
		assert.NotContains(t, other.Snapshot(), "admin_info")
	})

	t.Run("零官方价不记录", func(t *testing.T) {
		other := model.NewLogOther()
		attachUpstreamPaid(other, 1, "test-model", decimal.Zero)
		assert.NotContains(t, other.Snapshot(), "admin_info")
	})

	t.Run("退款冲销保留负号", func(t *testing.T) {
		other := model.NewLogOther()
		attachUpstreamPaid(other, 1, "test-model", decimal.NewFromInt(-5000))
		adminInfo := adminInfoOf(t, other.Snapshot())
		assert.Equal(t, int64(-4_000_000_000), adminInfo["upstream_paid_quota"])
		assert.Equal(t, int64(-5_000_000_000), adminInfo["upstream_official_quota"])
	})

	t.Run("保留既有 admin_info 键", func(t *testing.T) {
		other := model.NewLogOther()
		other.SetAdmin("request_url", "https://upstream")
		attachUpstreamPaid(other, 1, "test-model", decimal.NewFromInt(5000))
		adminInfo := adminInfoOf(t, other.Snapshot())
		assert.Equal(t, "https://upstream", adminInfo["request_url"])
		assert.Equal(t, int64(4_000_000_000), adminInfo["upstream_paid_quota"])
	})

	t.Run("nil other 不 panic", func(t *testing.T) {
		assert.NotPanics(t, func() {
			attachUpstreamPaid(nil, 1, "test-model", decimal.NewFromInt(5000))
		})
	})

	t.Run("超大官方价饱和钳制并审计", func(t *testing.T) {
		other := model.NewLogOther()
		attachUpstreamPaid(other, 1, "test-model", decimal.NewFromInt(1<<40))
		adminInfo := adminInfoOf(t, other.Snapshot())
		// 官方价钳到 MaxQuota 后，应收由钳后整数×折扣复算（饱和审计保留）。
		assert.Equal(t, common.MaxQuota, adminInfo["upstream_official_quota"])
		assert.Equal(t, common.QuotaScale(common.MaxQuota, 0.8), adminInfo["upstream_paid_quota"])
		assert.Contains(t, adminInfo, "quota_saturation")
	})

	t.Run("应收与下游折扣同基数同取整", func(t *testing.T) {
		seedUpstreamDiscount(t, 1, "test-model", 0.31)
		other := model.NewLogOther()
		// 官方价 5037.48 quota 落成 micro 整数 5037480000，应收必须由落库整数
		// 乘折扣得出（与下游扣费同一个函数、同一基数），而非另行按 decimal 重算。
		attachUpstreamPaid(other, 1, "test-model", decimal.RequireFromString("5037.48"))
		adminInfo := adminInfoOf(t, other.Snapshot())
		official := adminInfo["upstream_official_quota"].(int64)
		assert.Equal(t, int64(5_037_480_000), official)
		assert.Equal(t, common.QuotaScale(official, 0.31), adminInfo["channel_receivable_quota"])
		assert.Equal(t, common.ApplyModelDiscount(official, 0.31), adminInfo["channel_receivable_quota"], "同折扣时应收==下游扣费，利润恒 0")
		assert.Equal(t, adminInfo["channel_receivable_quota"], adminInfo["upstream_paid_quota"], "无余额不抵扣")
		// 快照自洽：落库整数官方价×落库折扣可精确复算应收。
		assert.Equal(t, common.QuotaScale(adminInfo["upstream_official_quota"].(int64), adminInfo["upstream_discount"].(float64)), adminInfo["channel_receivable_quota"])
	})
}

// TestUpstreamSnapshotKeepsSubQuotaPrecision 复现上游账单对不上的事故：
// 官方价 8926.96 quota、进货折扣 0.5 时，渠道应收必须是 4463.48 quota
// （micro 4_463_480_000）。整数 quota 口径下官方价先舍入成 8927、再乘折扣得
// 4463.5 后又舍入成 4464，两次半入取整累计误差 0.52 quota（对上游 0.012%）。
func TestUpstreamSnapshotKeepsSubQuotaPrecision(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.5)

	snapshot, ok := computeUpstreamSnapshot(1, "test-model", decimal.RequireFromString("8926.96"))
	require.True(t, ok)
	assert.Equal(t, int64(8_926_960_000), snapshot.Official)
	assert.Equal(t, int64(4_463_480_000), snapshot.Receivable)
	assert.Equal(t, int64(4_463_480_000), snapshot.Paid, "无余额不抵扣，实收=应收")
	assert.Nil(t, snapshot.Clamp)
}

// TestTrialChannelZeroUpstreamCostAndUnchangedDownstream 锁定测试渠道两条不变量：
// 显式 0% 折扣的上游成本快照记 0（有记录，区别于未配置的「—」）；下游钱包/令牌
// 扣费走真实 PostConsumeQuota，与未配置渠道扣费完全一致（上游折扣不参与售价侧）。
func TestTrialChannelZeroUpstreamCostAndUnchangedDownstream(t *testing.T) {
	truncate(t)
	seedChannel(t, 1) // 测试渠道：显式 0
	seedChannel(t, 2) // 对照：未配置
	seedUpstreamDiscount(t, 1, "test-model", 0)

	t.Run("上游成本按 0 快照", func(t *testing.T) {
		other := model.NewLogOther()
		attachUpstreamPaid(other, 1, "test-model", decimal.NewFromInt(5000))
		adminInfo := adminInfoOf(t, other.Snapshot())
		assert.Equal(t, int64(0), adminInfo["upstream_paid_quota"])
		assert.Equal(t, 0.0, adminInfo["upstream_discount"])
		assert.Equal(t, int64(5_000_000_000), adminInfo["upstream_official_quota"])
	})

	t.Run("下游扣费与未配置渠道一致", func(t *testing.T) {
		seedDiscountUser(t, 1, "trial_user", 10000)
		seedDiscountUser(t, 2, "plain_user", 10000)
		seedToken(t, 1, 1, "sk-trial", 10000)
		seedToken(t, 2, 2, "sk-plain", 10000)

		for _, c := range []struct {
			userId, tokenId, channelId int
			key                        string
		}{
			{1, 1, 1, "sk-trial"},
			{2, 2, 2, "sk-plain"},
		} {
			info := &relaycommon.RelayInfo{
				UserId:        c.userId,
				TokenId:       c.tokenId,
				TokenKey:      c.key,
				BillingSource: BillingSourceWallet,
				ChannelMeta:   &relaycommon.ChannelMeta{ChannelId: c.channelId},
			}
			require.NoError(t, PostConsumeQuota(info, 3000, 0, false))
		}

		for _, id := range []int{1, 2} {
			user, err := model.GetUserById(id, false)
			require.NoError(t, err)
			assert.Equal(t, int64(7000), user.Quota, "user %d 钱包扣费", id)
			token, err := model.GetTokenById(id)
			require.NoError(t, err)
			assert.Equal(t, int64(7000), token.RemainQuota, "token %d 令牌扣费", id)
		}
	})
}

// TestAttachUpstreamPaidPerCall 锁定按次计费官方价口径：模型固定价格×QuotaPerUnit，
// 不含分组倍率（0.02 × 500000 = 10000，折扣 0.5 → 上游支付 5000）。
func TestAttachUpstreamPaidPerCall(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.5)

	other := model.NewLogOther()
	AttachUpstreamPaidPerCall(other, 1, "test-model", 0.02)
	adminInfo := adminInfoOf(t, other.Snapshot())
	assert.Equal(t, int64(5_000_000_000), adminInfo["upstream_paid_quota"])
	assert.Equal(t, int64(10_000_000_000), adminInfo["upstream_official_quota"])

	snapshot, ok := UpstreamPaidPerCallSnapshot(1, "test-model", 0.02)
	require.True(t, ok)
	assert.Equal(t, int64(5_000_000_000), snapshot.Paid)
	assert.Equal(t, 0.5, snapshot.Ratio)
	assert.Equal(t, int64(5_000_000_000), snapshot.Receivable)
	assert.Equal(t, int64(0), snapshot.Deducted)

	_, ok = UpstreamPaidPerCallSnapshot(2, "test-model", 0.02)
	assert.False(t, ok)
}

// loadOfficialQuotaConfig 保存/恢复全局计费配置与模型倍率，供官方价推导测试。
func loadOfficialQuotaConfig(t *testing.T, kv map[string]string, modelRatioJSON string) {
	t.Helper()
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	savedRatio := ratio_setting.ModelRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(savedRatio))
	})
	require.NoError(t, config.GlobalConfig.LoadFromDB(kv))
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(modelRatioJSON))
}

// TestComputeTaskOfficialQuota 锁定任务官方价推导：分组倍率取 1、剔除
// user_discount、保留官方附加倍率；seedance 用结算快照倍率；token 费率缩放
// 任务用缩放前原始用量；wan 按秒档价且跳过 seconds 键；无法纯算时放弃。
func TestComputeTaskOfficialQuota(t *testing.T) {
	loadOfficialQuotaConfig(t, map[string]string{
		"billing_setting.billing_mode":    `{"wan-official-model":"wan","seedance-official-model":"seedance"}`,
		"billing_setting.wan_config":      `{"wan-official-model":"{\"480p\":0.04}"}`,
		"billing_setting.seedance_config": `{"seedance-official-model":"{\"1080p\":{\"with_video\":33.12,\"without_video\":55.44}}"}`,
	}, `{"test-model":2.5}`)

	t.Run("token 模式剔除分组与用户折扣", func(t *testing.T) {
		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		bc := task.PrivateData.BillingContext
		bc.GroupRatio = 2 // 售价侧分组倍率，不得进入官方价
		bc.OtherRatios = map[string]float64{"user_discount": 0.5, "size": 2}
		official, ok := computeTaskOfficialQuota(task, &relaycommon.TaskInfo{TotalTokens: 1000})
		require.True(t, ok)
		// 1000 × 2.5 × 2(size) = 5000；分组 2 与 user_discount 0.5 均不参与
		assert.True(t, decimal.NewFromInt(5000).Equal(official), "got %s", official)
	})

	t.Run("token 费率缩放任务用原始用量", func(t *testing.T) {
		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		task.TokenRateScale = &model.TaskTokenRateScale{Rate: 0.5, OriginalTotalTokens: 2000}
		official, ok := computeTaskOfficialQuota(task, &relaycommon.TaskInfo{TotalTokens: 1000})
		require.True(t, ok)
		assert.True(t, decimal.NewFromInt(5000).Equal(official), "got %s", official)
	})

	t.Run("seedance 用结算快照倍率", func(t *testing.T) {
		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		task.Properties.OriginModelName = "seedance-official-model"
		bc := task.PrivateData.BillingContext
		bc.OriginModelName = "seedance-official-model"
		bc.ModelRatio = 27.72 // 1080p 档价 55.44 / 2，结算时按响应分辨率覆盖
		official, ok := computeTaskOfficialQuota(task, &relaycommon.TaskInfo{TotalTokens: 1_000_000})
		require.True(t, ok)
		assert.True(t, decimal.NewFromInt(27_720_000).Equal(official), "got %s", official)
	})

	t.Run("wan 按秒档价跳过 seconds 与用户折扣", func(t *testing.T) {
		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		task.Properties.OriginModelName = "wan-official-model"
		bc := task.PrivateData.BillingContext
		bc.OriginModelName = "wan-official-model"
		bc.GroupRatio = 3
		bc.OtherRatios = map[string]float64{"seconds": 5, "user_discount": 0.5, "quality": 2}
		official, ok := computeTaskOfficialQuota(task, &relaycommon.TaskInfo{Resolution: "480p", Duration: 5})
		require.True(t, ok)
		// 5s × $0.04/s × 500000 × 2(quality) = 200000
		assert.True(t, decimal.NewFromInt(200_000).Equal(official), "got %s", official)
	})

	t.Run("wan 超长时长钳制", func(t *testing.T) {
		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		task.Properties.OriginModelName = "wan-official-model"
		task.PrivateData.BillingContext.OriginModelName = "wan-official-model"
		official, ok := computeTaskOfficialQuota(task, &relaycommon.TaskInfo{Resolution: "480p", Duration: 1e9})
		require.True(t, ok)
		// 钳制 3600s：3600 × 0.04 × 500000 = 72000000
		assert.True(t, decimal.NewFromInt(72_000_000).Equal(official), "got %s", official)
	})

	t.Run("无法纯算时放弃", func(t *testing.T) {
		perCall := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		perCall.PrivateData.BillingContext.PerCallBilling = true
		_, ok := computeTaskOfficialQuota(perCall, &relaycommon.TaskInfo{TotalTokens: 1000})
		assert.False(t, ok, "按次任务提交时已快照")

		noContext := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		noContext.PrivateData.BillingContext = nil
		_, ok = computeTaskOfficialQuota(noContext, &relaycommon.TaskInfo{TotalTokens: 1000})
		assert.False(t, ok)

		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		_, ok = computeTaskOfficialQuota(task, nil)
		assert.False(t, ok)

		_, ok = computeTaskOfficialQuota(task, &relaycommon.TaskInfo{TotalTokens: 0})
		assert.False(t, ok)

		task.Properties.OriginModelName = "wan-official-model"
		task.PrivateData.BillingContext.OriginModelName = "wan-official-model"
		_, ok = computeTaskOfficialQuota(task, &relaycommon.TaskInfo{Resolution: "", Duration: 5})
		assert.False(t, ok, "wan 缺分辨率不得兜底最高档")
		_, ok = computeTaskOfficialQuota(task, &relaycommon.TaskInfo{Resolution: "480p", Duration: 0})
		assert.False(t, ok)
		_, ok = computeTaskOfficialQuota(task, &relaycommon.TaskInfo{Resolution: "2k", Duration: 5})
		assert.False(t, ok, "分辨率不在档价配置内")
	})
}

// TestBackfillTaskUpstreamPaid 端到端锁定终态回填：官方价×折扣写入预扣消费行
// admin_info（保留既有键）并落任务独立列；未配置折扣时两处都不记录。
func TestBackfillTaskUpstreamPaid(t *testing.T) {
	truncate(t)
	loadOfficialQuotaConfig(t, map[string]string{}, `{"test-model":2.5}`)
	ctx := context.Background()

	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.8)

	task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
	task.PrivateData.BillingContext.GroupRatio = 2
	require.NoError(t, model.DB.Create(task).Error)

	other := fmt.Sprintf(`{"task_id":"%s","admin_info":{"keep":"yes"}}`, task.TaskID)
	pre := &model.Log{Type: model.LogTypeConsume, UserId: 1, ModelName: "test-model", Other: other}
	require.NoError(t, model.LOG_DB.Create(pre).Error)

	backfillTaskUpstreamPaid(ctx, task, &relaycommon.TaskInfo{TotalTokens: 1000})

	var reloadedPre model.Log
	require.NoError(t, model.LOG_DB.First(&reloadedPre, pre.Id).Error)
	otherMap, err := common.StrToMap(reloadedPre.Other)
	require.NoError(t, err)
	adminInfo := adminInfoOf(t, otherMap)
	// 官方价 1000×2.5=2500（分组 2 不参与），上游支付 2500×0.8=2000（quota）
	assert.Equal(t, float64(2_000_000_000), adminInfo["upstream_paid_quota"])
	assert.Equal(t, 0.8, adminInfo["upstream_discount"])
	assert.Equal(t, float64(2_500_000_000), adminInfo["upstream_official_quota"])
	assert.Equal(t, "yes", adminInfo["keep"])

	var reloadedTask model.Task
	require.NoError(t, model.DB.First(&reloadedTask, task.ID).Error)
	assert.Equal(t, int64(2_000_000_000), reloadedTask.UpstreamPaidQuota)
	assert.Equal(t, 0.8, reloadedTask.UpstreamDiscount)
}

// TestBackfillTaskUpstreamPaidUnconfigured 未配置折扣：日志与任务列都不记录，
// 前端显示「—」，不得写 0 冒充免费。
func TestBackfillTaskUpstreamPaidUnconfigured(t *testing.T) {
	truncate(t)
	loadOfficialQuotaConfig(t, map[string]string{}, `{"test-model":2.5}`)
	ctx := context.Background()

	seedChannel(t, 1)
	task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
	require.NoError(t, model.DB.Create(task).Error)
	other := fmt.Sprintf(`{"task_id":"%s"}`, task.TaskID)
	pre := &model.Log{Type: model.LogTypeConsume, UserId: 1, ModelName: "test-model", Other: other}
	require.NoError(t, model.LOG_DB.Create(pre).Error)

	backfillTaskUpstreamPaid(ctx, task, &relaycommon.TaskInfo{TotalTokens: 1000})

	var reloadedPre model.Log
	require.NoError(t, model.LOG_DB.First(&reloadedPre, pre.Id).Error)
	assert.Equal(t, other, reloadedPre.Other)
	var reloadedTask model.Task
	require.NoError(t, model.DB.First(&reloadedTask, task.ID).Error)
	assert.Equal(t, int64(0), reloadedTask.UpstreamPaidQuota)
	assert.Equal(t, 0.0, reloadedTask.UpstreamDiscount)
}

// TestRefundTaskQuotaUpstreamReversal 锁定按次任务退款冲销：退款日志记负向
// 上游支付（对账净额归零），任务独立列清零；token 任务失败无真实用量不记录。
func TestRefundTaskQuotaUpstreamReversal(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	seedUser(t, 1, 10000)
	seedChannel(t, 1)
	seedUpstreamDiscount(t, 1, "test-model", 0.5)

	t.Run("按次任务负向冲销并清零任务列", func(t *testing.T) {
		task := makeTask(1, 1, 3000, 0, BillingSourceWallet, 0)
		task.PrivateData.BillingContext.PerCallBilling = true
		task.UpstreamPaidQuota = 5_000_000_000 // 提交快照：0.02×500000×0.5（micro）
		task.UpstreamDiscount = 0.5
		require.NoError(t, model.DB.Create(task).Error)

		RefundTaskQuota(ctx, task, "task failed")

		log := getLastLog(t)
		require.NotNil(t, log)
		require.Equal(t, model.LogTypeRefund, log.Type)
		otherMap, err := common.StrToMap(log.Other)
		require.NoError(t, err)
		adminInfo := adminInfoOf(t, otherMap)
		assert.Equal(t, float64(-5_000_000_000), adminInfo["upstream_paid_quota"])
		assert.Equal(t, float64(-10_000_000_000), adminInfo["upstream_official_quota"])

		var reloaded model.Task
		require.NoError(t, model.DB.First(&reloaded, task.ID).Error)
		assert.Equal(t, int64(0), reloaded.UpstreamPaidQuota)
		assert.Equal(t, 0.0, reloaded.UpstreamDiscount)
	})

	t.Run("token 任务退款不记录上游成本", func(t *testing.T) {
		task := makeTask(1, 1, 3000, 0, BillingSourceWallet, 0)
		require.NoError(t, model.DB.Create(task).Error)

		RefundTaskQuota(ctx, task, "task failed")

		log := getLastLog(t)
		require.NotNil(t, log)
		require.Equal(t, model.LogTypeRefund, log.Type)
		assert.NotContains(t, log.Other, "upstream_paid_quota")
	})
}
