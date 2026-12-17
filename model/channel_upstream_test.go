package model

import (
	"fmt"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedUpstreamTestChannel 创建启用上游测试期的渠道并配置费率卡：
// gpt-a 输入 $1/百万 tokens、输出 $0，便于用整数 tokens 构造精确美元成本。
func seedUpstreamTestChannel(t *testing.T, id int, cfg dto.UpstreamTestSettings) *Channel {
	t.Helper()
	channel := &Channel{Id: id, Name: fmt.Sprintf("upstream-%d", id), Key: "sk-test"}
	channel.SetOtherSettings(dto.ChannelOtherSettings{UpstreamTest: cfg})
	require.NoError(t, DB.Create(channel).Error)
	require.NoError(t, SaveChannelUpstreamPrices(id, ChannelUpstreamPrices{
		"gpt-a": {Input: 1, Output: 0},
	}))
	return channel
}

func upstreamCostState(t *testing.T, id int) (trial int64, paid int64, convertedAt int64) {
	t.Helper()
	var channel Channel
	require.NoError(t, DB.First(&channel, id).Error)
	return channel.UpstreamTrialCost, channel.UpstreamPaidCost, channel.UpstreamCommercialAt
}

// usdQuota 把美元金额换算成 micro（测试输入均为小额精确值）。
func usdQuota(usd float64) int64 {
	return common.QuotaFromFloat(usd * common.QuotaPerUnit)
}

// TestAccumulateChannelUpstreamCostQuotaSplit 锁定额度模式核心契约：
// 额度内记测试消耗，边界请求精确拆分，扣完自动记录转正时刻且只写一次。
func TestAccumulateChannelUpstreamCostQuotaSplit(t *testing.T) {
	tests := []struct {
		name          string
		trialUSD      float64
		requestsUSD   []float64 // 每次请求 promptTokens = usd * 1M
		wantTrialUSD  float64
		wantPaidUSD   float64
		wantConverted bool
	}{
		{
			name:         "额度内全部记测试消耗",
			trialUSD:     10,
			requestsUSD:  []float64{3, 4},
			wantTrialUSD: 7,
		},
		{
			name:          "恰好耗尽当次转正",
			trialUSD:      10,
			requestsUSD:   []float64{10},
			wantTrialUSD:  10,
			wantConverted: true,
		},
		{
			name:          "边界请求精确拆分",
			trialUSD:      10,
			requestsUSD:   []float64{6, 6},
			wantTrialUSD:  10,
			wantPaidUSD:   2,
			wantConverted: true,
		},
		{
			name:          "单次请求跨越额度",
			trialUSD:      10,
			requestsUSD:   []float64{18},
			wantTrialUSD:  10,
			wantPaidUSD:   8,
			wantConverted: true,
		},
		{
			name:          "零额度直接正式计费",
			trialUSD:      0,
			requestsUSD:   []float64{5},
			wantPaidUSD:   5,
			wantConverted: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			truncateTables(t)
			seedUpstreamTestChannel(t, 1, dto.UpstreamTestSettings{
				Mode: dto.UpstreamTestModeQuota, TrialQuotaUSD: tt.trialUSD,
			})
			for _, usd := range tt.requestsUSD {
				AccumulateChannelUpstreamCost(1, "gpt-a", int(usd*1e6), 0)
			}
			trial, paid, convertedAt := upstreamCostState(t, 1)
			assert.Equal(t, usdQuota(tt.wantTrialUSD), trial)
			assert.Equal(t, usdQuota(tt.wantPaidUSD), paid)
			if tt.wantConverted {
				assert.Greater(t, convertedAt, int64(0))
			} else {
				assert.Zero(t, convertedAt)
			}
		})
	}
}

// TestAccumulateChannelUpstreamCostTimeMode 锁定时间模式边界：转商用时刻前
// 记测试消耗，时刻后（含等于）记正式消耗。
func TestAccumulateChannelUpstreamCostTimeMode(t *testing.T) {
	now := time.Now().Unix()
	tests := []struct {
		name         string
		commercialAt int64
		wantTrialUSD float64
		wantPaidUSD  float64
	}{
		{name: "转商用前免费", commercialAt: now + 3600, wantTrialUSD: 2},
		{name: "转商用后计费", commercialAt: now - 3600, wantPaidUSD: 2},
		{name: "恰好到点计费", commercialAt: now, wantPaidUSD: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			truncateTables(t)
			seedUpstreamTestChannel(t, 1, dto.UpstreamTestSettings{
				Mode: dto.UpstreamTestModeTime, CommercialAt: tt.commercialAt,
			})
			AccumulateChannelUpstreamCost(1, "gpt-a", 2e6, 0)
			trial, paid, convertedAt := upstreamCostState(t, 1)
			assert.Equal(t, usdQuota(tt.wantTrialUSD), trial)
			assert.Equal(t, usdQuota(tt.wantPaidUSD), paid)
			assert.Zero(t, convertedAt, "时间模式转正时刻由配置决定，不写运行时列")
		})
	}
}

// TestAccumulateChannelUpstreamCostSkips 锁定零开销旁路：未启用测试期或
// 模型未配价时不产生任何计数（与账单中心「未配价不估算」口径一致）。
func TestAccumulateChannelUpstreamCostSkips(t *testing.T) {
	truncateTables(t)
	seedUpstreamTestChannel(t, 1, dto.UpstreamTestSettings{})
	seedUpstreamTestChannel(t, 2, dto.UpstreamTestSettings{Mode: dto.UpstreamTestModeQuota, TrialQuotaUSD: 10})

	AccumulateChannelUpstreamCost(1, "gpt-a", 2e6, 0)
	AccumulateChannelUpstreamCost(2, "unpriced-model", 2e6, 0)
	AccumulateChannelUpstreamCost(999, "gpt-a", 2e6, 0)

	for _, id := range []int{1, 2} {
		trial, paid, convertedAt := upstreamCostState(t, id)
		assert.Zero(t, trial)
		assert.Zero(t, paid)
		assert.Zero(t, convertedAt)
	}
}

// TestGetChannelUpstreamBillingStatus 锁定推算余额公式与阶段判定：
// 额度模式 = 测试额度 + Σ充值 − 测试消耗 − 正式消耗；时间模式测试期免费不扣余额。
func TestGetChannelUpstreamBillingStatus(t *testing.T) {
	truncateTables(t)
	seedUpstreamTestChannel(t, 1, dto.UpstreamTestSettings{Mode: dto.UpstreamTestModeQuota, TrialQuotaUSD: 10})

	AccumulateChannelUpstreamCost(1, "gpt-a", 6e6, 0)
	status, err := GetChannelUpstreamBillingStatus(1)
	require.NoError(t, err)
	assert.Equal(t, UpstreamPhaseTrial, status.Phase)
	assert.True(t, status.PriceConfigured)
	assert.Equal(t, usdQuota(4), status.ExpectedBalanceQuota)

	// 耗尽后转正式，充值纳入推算。
	AccumulateChannelUpstreamCost(1, "gpt-a", 6e6, 0)
	require.NoError(t, CreateChannelUpstreamRecharge(&ChannelUpstreamRecharge{
		ChannelId: 1, UserId: 900, AmountQuota: usdQuota(20),
	}))
	status, err = GetChannelUpstreamBillingStatus(1)
	require.NoError(t, err)
	assert.Equal(t, UpstreamPhaseCommercial, status.Phase)
	assert.Greater(t, status.ConvertedAt, int64(0))
	assert.Equal(t, usdQuota(20)-usdQuota(2), status.ExpectedBalanceQuota)
	assert.Equal(t, usdQuota(20), status.RechargeTotalQuota)

	// 时间模式：测试期内免费消耗不扣余额，转商用后只扣正式消耗。
	future := time.Now().Unix() + 3600
	seedUpstreamTestChannel(t, 2, dto.UpstreamTestSettings{Mode: dto.UpstreamTestModeTime, CommercialAt: future})
	AccumulateChannelUpstreamCost(2, "gpt-a", 3e6, 0)
	status, err = GetChannelUpstreamBillingStatus(2)
	require.NoError(t, err)
	assert.Equal(t, UpstreamPhaseTrial, status.Phase)
	assert.Equal(t, int64(0), status.ExpectedBalanceQuota)
	assert.Equal(t, usdQuota(3), status.TrialCostQuota)
}

// TestUpdateTaskConsumeLogUsageFirstBackfillOnly 锁定任务成本「恰好累计一次」
// 依赖的回填契约：SUCCESS→SUCCESS 漏结算补偿重放时返回 0，不再触发累计。
func TestUpdateTaskConsumeLogUsageFirstBackfillOnly(t *testing.T) {
	truncateTables(t)
	seedChannelBillingLog(t, &Log{
		Type: LogTypeConsume, ChannelId: 1, ModelName: "gpt-a",
		CreatedAt: time.Now().Unix(),
		Other:     `{"task_id":"task-backfill-once"}`,
	})

	n, err := UpdateTaskConsumeLogUsage("task-backfill-once", 100, 50, 3, 0, 0, 0, nil)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)

	n, err = UpdateTaskConsumeLogUsage("task-backfill-once", 100, 50, 9, 0, 0, 0, nil)
	require.NoError(t, err)
	assert.Zero(t, n, "重放不得再次回填，否则上游成本会双计")

	var log Log
	require.NoError(t, DB.Where("type = ?", LogTypeConsume).First(&log).Error)
	assert.Equal(t, 3, log.UseTime, "重放不得改写首次回填的耗时")
}

// TestGetChannelBillingRecordsTrialSplit 锁定账单展示分类：行时间早于渠道
// 转正截点记测试期免费成本，之后记正式成本；未启用渠道全部正式。
func TestGetChannelBillingRecordsTrialSplit(t *testing.T) {
	truncateTables(t)
	cutoff := int64(1700000000)
	seedUpstreamTestChannel(t, 1, dto.UpstreamTestSettings{Mode: dto.UpstreamTestModeTime, CommercialAt: cutoff})
	seedChannelBillingChannel(t, 2, "plain")
	require.NoError(t, SaveChannelUpstreamPrices(2, ChannelUpstreamPrices{"gpt-a": {Input: 1, Output: 0}}))

	// 渠道 1：截点前后各 1M input（$1）；渠道 2：未启用，全部正式。
	seedChannelBillingLog(t, &Log{Type: LogTypeConsume, ChannelId: 1, ModelName: "gpt-a", CreatedAt: cutoff - 10, PromptTokens: 1e6})
	seedChannelBillingLog(t, &Log{Type: LogTypeConsume, ChannelId: 1, ModelName: "gpt-a", CreatedAt: cutoff + 10, PromptTokens: 1e6})
	seedChannelBillingLog(t, &Log{Type: LogTypeConsume, ChannelId: 2, ModelName: "gpt-a", CreatedAt: cutoff - 10, PromptTokens: 1e6})

	records, stat, err := GetChannelBillingRecords(ChannelBillingFilter{})
	require.NoError(t, err)
	require.Len(t, records, 2)

	trialRecord := findChannelBillingRecord(records, 1, "gpt-a")
	require.NotNil(t, trialRecord)
	assert.Equal(t, common.QuotaFromFloat(1.0*common.QuotaPerUnit), trialRecord.TrialCostQuota)
	assert.Equal(t, common.QuotaFromFloat(1.0*common.QuotaPerUnit), trialRecord.EstimatedCostQuota)

	plainRecord := findChannelBillingRecord(records, 2, "gpt-a")
	require.NotNil(t, plainRecord)
	assert.Zero(t, plainRecord.TrialCostQuota)
	assert.Equal(t, common.QuotaFromFloat(1.0*common.QuotaPerUnit), plainRecord.EstimatedCostQuota)

	assert.Equal(t, int64(common.QuotaFromFloat(1.0*common.QuotaPerUnit)), stat.TrialCost)
	assert.Equal(t, int64(common.QuotaFromFloat(2.0*common.QuotaPerUnit)), stat.EstimatedCost)
}

// TestGetChannelBillingRecordsTrialSplitQuotaMode 锁定额度模式的展示分类：
// 未转正渠道全部行记测试期免费成本（截点为 MaxInt64）；已转正渠道按实际
// 转正时刻拆分，同日跨截点的两个子桶合并进同一条记录。
func TestGetChannelBillingRecordsTrialSplitQuotaMode(t *testing.T) {
	truncateTables(t)
	cutoff := int64(1700000000)
	seedUpstreamTestChannel(t, 1, dto.UpstreamTestSettings{Mode: dto.UpstreamTestModeQuota, TrialQuotaUSD: 10})
	seedUpstreamTestChannel(t, 2, dto.UpstreamTestSettings{Mode: dto.UpstreamTestModeQuota, TrialQuotaUSD: 10})
	require.NoError(t, DB.Table("channels").Where("id = ?", 2).
		Update("upstream_commercial_at", cutoff).Error)

	seedChannelBillingLog(t, &Log{Type: LogTypeConsume, ChannelId: 1, ModelName: "gpt-a", CreatedAt: cutoff - 10, PromptTokens: 1e6})
	seedChannelBillingLog(t, &Log{Type: LogTypeConsume, ChannelId: 2, ModelName: "gpt-a", CreatedAt: cutoff - 10, PromptTokens: 1e6})
	seedChannelBillingLog(t, &Log{Type: LogTypeConsume, ChannelId: 2, ModelName: "gpt-a", CreatedAt: cutoff + 10, PromptTokens: 1e6})

	records, _, err := GetChannelBillingRecords(ChannelBillingFilter{})
	require.NoError(t, err)
	require.Len(t, records, 2)

	unconverted := findChannelBillingRecord(records, 1, "gpt-a")
	require.NotNil(t, unconverted)
	assert.Equal(t, common.QuotaFromFloat(1.0*common.QuotaPerUnit), unconverted.TrialCostQuota)
	assert.Zero(t, unconverted.EstimatedCostQuota)

	converted := findChannelBillingRecord(records, 2, "gpt-a")
	require.NotNil(t, converted)
	assert.Equal(t, int64(2), converted.RequestCount)
	assert.Equal(t, common.QuotaFromFloat(1.0*common.QuotaPerUnit), converted.TrialCostQuota)
	assert.Equal(t, common.QuotaFromFloat(1.0*common.QuotaPerUnit), converted.EstimatedCostQuota)
}
