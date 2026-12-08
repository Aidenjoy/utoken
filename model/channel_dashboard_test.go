package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestChannelDashboardCaliber 锁定渠道看板口径：用户实收 = SUM(quota) 全口径
// （含券/订阅/企业池支付部分，退款负行冲销）；上游实付 = SUM(upstream_paid_quota)；
// 利润 = 实收 − 上游实付；时间范围按 created_at 收窄。
func TestChannelDashboardCaliber(t *testing.T) {
	truncateTables(t)
	hour := int64(1_700_000_000) - (int64(1_700_000_000) % 3600)
	seed := []QuotaData{
		// 券/订阅/企业池支付部分都计入实收（quota 全口径）。
		{UserID: 1, ModelName: "m1", CreatedAt: hour, ChannelID: 3, Quota: 1000, CouponQuota: 200, SubscriptionQuota: 50, Count: 3, TokenUsed: 300, UpstreamPaidQuota: 80},
		{UserID: 1, OrgId: 7, ModelName: "m1", CreatedAt: hour, ChannelID: 3, Quota: 400, OrgPaidQuota: 400, Count: 2, TokenUsed: 200, UpstreamPaidQuota: 30},
		// 退款冲销行：quota 与上游快照均为负。
		{UserID: 1, ModelName: "m1", CreatedAt: hour, ChannelID: 3, Quota: -100, Count: 0, UpstreamPaidQuota: -10},
		// 测试渠道：上游实付为 0。
		{UserID: 2, ModelName: "m2", CreatedAt: hour, ChannelID: 4, Quota: 500, Count: 1, TokenUsed: 100},
		// 范围外行。
		{UserID: 1, ModelName: "m1", CreatedAt: hour - 86400, ChannelID: 3, Quota: 999, Count: 9, UpstreamPaidQuota: 999},
	}
	for i := range seed {
		require.NoError(t, DB.Create(&seed[i]).Error)
	}

	row, err := GetChannelDashboardTotals(WorkbenchFilter{Start: hour, End: hour + 3600})
	require.NoError(t, err)
	assert.Equal(t, ChannelDashboardMetricsRow{
		RevenueQuota: 1800, UpstreamPaidQuota: 100, RequestCount: 6, TokenUsed: 600,
	}, row)
	assert.Equal(t, int64(1700), ChannelDashboardProfit(row.RevenueQuota, row.UpstreamPaidQuota))

	// 无界范围包含历史行。
	all, err := GetChannelDashboardTotals(WorkbenchFilter{})
	require.NoError(t, err)
	assert.Equal(t, int64(2799), all.RevenueQuota)
	assert.Equal(t, int64(1099), all.UpstreamPaidQuota)
}

// TestChannelDashboardByChannel 渠道表只统计真实渠道（channel_id>0），
// 无渠道行仍计入全站合计；渠道过滤与时间过滤可叠加。
func TestChannelDashboardByChannel(t *testing.T) {
	truncateTables(t)
	hour := int64(1_700_000_000) - (int64(1_700_000_000) % 3600)
	seed := []QuotaData{
		{UserID: 1, ModelName: "m1", CreatedAt: hour, ChannelID: 3, Quota: 1000, Count: 2, TokenUsed: 10, UpstreamPaidQuota: 80},
		{UserID: 1, ModelName: "m2", CreatedAt: hour, ChannelID: 3, Quota: 200, Count: 1, TokenUsed: 20, UpstreamPaidQuota: 20},
		{UserID: 2, ModelName: "m1", CreatedAt: hour, ChannelID: 4, Quota: 500, Count: 1, TokenUsed: 30},
		{UserID: 2, ModelName: "m1", CreatedAt: hour, ChannelID: 0, Quota: 700, Count: 1},
	}
	for i := range seed {
		require.NoError(t, DB.Create(&seed[i]).Error)
	}

	rows, err := GetChannelDashboardByChannel(WorkbenchFilter{Start: hour, End: hour + 3600})
	require.NoError(t, err)
	require.Len(t, rows, 2)
	byChannel := make(map[int]ChannelDashboardChannelRow, len(rows))
	for _, row := range rows {
		byChannel[row.ChannelID] = row
	}
	assert.Equal(t, ChannelDashboardChannelRow{
		ChannelID: 3,
		ChannelDashboardMetricsRow: ChannelDashboardMetricsRow{
			RevenueQuota: 1200, UpstreamPaidQuota: 100, RequestCount: 3, TokenUsed: 30,
		},
	}, byChannel[3])
	assert.Equal(t, int64(500), byChannel[4].RevenueQuota)
	assert.Equal(t, int64(0), byChannel[4].UpstreamPaidQuota)
}

// TestChannelDashboardDailyUTC 日桶按 UTC 午夜切分；带 ChannelID 过滤时
// 即渠道下钻的按天拆分，跨渠道行不混入。
func TestChannelDashboardDailyUTC(t *testing.T) {
	truncateTables(t)
	day1 := int64(86400 * 100)
	day2 := int64(86400 * 101)
	require.NoError(t, DB.Create(&QuotaData{UserID: 1, CreatedAt: day1 + 23*3600, ChannelID: 3, Quota: 100, Count: 1, UpstreamPaidQuota: 10}).Error)
	require.NoError(t, DB.Create(&QuotaData{UserID: 1, CreatedAt: day2 + 3600, ChannelID: 3, Quota: 200, Count: 1, UpstreamPaidQuota: 20}).Error)
	require.NoError(t, DB.Create(&QuotaData{UserID: 1, CreatedAt: day2 + 3600, ChannelID: 4, Quota: 500, Count: 1, UpstreamPaidQuota: 5}).Error)

	rows, err := GetChannelDashboardDaily(WorkbenchFilter{})
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, day1, rows[0].Day)
	assert.Equal(t, int64(100), rows[0].RevenueQuota)
	assert.Equal(t, day2, rows[1].Day)
	assert.Equal(t, int64(700), rows[1].RevenueQuota)
	assert.Equal(t, int64(25), rows[1].UpstreamPaidQuota)

	drilldown, err := GetChannelDashboardDaily(WorkbenchFilter{ChannelID: 3})
	require.NoError(t, err)
	require.Len(t, drilldown, 2)
	assert.Equal(t, int64(200), drilldown[1].RevenueQuota)
	assert.Equal(t, int64(20), drilldown[1].UpstreamPaidQuota)
}

// TestChannelDashboardChannelModels 渠道下钻按模型拆分：只认指定渠道，
// 模型内合并券/企业池/退款全口径，时间过滤生效。
func TestChannelDashboardChannelModels(t *testing.T) {
	truncateTables(t)
	hour := int64(1_700_000_000) - (int64(1_700_000_000) % 3600)
	seed := []QuotaData{
		{UserID: 1, ModelName: "m1", CreatedAt: hour, ChannelID: 3, Quota: 1000, CouponQuota: 200, Count: 2, TokenUsed: 10, UpstreamPaidQuota: 80},
		{UserID: 1, ModelName: "m1", CreatedAt: hour, ChannelID: 3, Quota: -100, Count: 0, UpstreamPaidQuota: -10},
		{UserID: 1, ModelName: "m2", CreatedAt: hour, ChannelID: 3, Quota: 300, Count: 1, TokenUsed: 5, UpstreamPaidQuota: 30},
		{UserID: 1, ModelName: "m1", CreatedAt: hour, ChannelID: 4, Quota: 900, Count: 1},
		{UserID: 1, ModelName: "m1", CreatedAt: hour - 86400, ChannelID: 3, Quota: 999, Count: 1},
	}
	for i := range seed {
		require.NoError(t, DB.Create(&seed[i]).Error)
	}

	rows, err := GetChannelDashboardChannelModels(WorkbenchFilter{Start: hour, End: hour + 3600, ChannelID: 3})
	require.NoError(t, err)
	require.Len(t, rows, 2)
	byModel := make(map[string]ChannelDashboardModelRow, len(rows))
	for _, row := range rows {
		byModel[row.ModelName] = row
	}
	assert.Equal(t, ChannelDashboardModelRow{
		ModelName: "m1",
		ChannelDashboardMetricsRow: ChannelDashboardMetricsRow{
			RevenueQuota: 900, UpstreamPaidQuota: 70, RequestCount: 2, TokenUsed: 10,
		},
	}, byModel["m1"])
	assert.Equal(t, int64(300), byModel["m2"].RevenueQuota)
}

// TestChannelDashboardChannelBriefs 渠道名/类型回填：已删除渠道返回空 brief，
// 由上层回退 #id 展示；空 id 列表不查库。
func TestChannelDashboardChannelBriefs(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Create(&Channel{Id: 3, Name: "openai-main", Type: 1}).Error)

	briefs, err := GetChannelDashboardChannelBriefs([]int{3, 99})
	require.NoError(t, err)
	assert.Equal(t, ChannelDashboardChannelBrief{Id: 3, Name: "openai-main", Type: 1}, briefs[3])
	_, ok := briefs[99]
	assert.False(t, ok)

	empty, err := GetChannelDashboardChannelBriefs(nil)
	require.NoError(t, err)
	assert.Empty(t, empty)
}
