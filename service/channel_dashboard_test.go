package service

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestChannelDashboardPrevRange 环比窗口 = 上一等长半开窗口 [start-duration, start)；
// 无界或空范围不计算环比；上期早于纪元时 clamp 到 0。
func TestChannelDashboardPrevRange(t *testing.T) {
	cases := []struct {
		name      string
		start     int64
		end       int64
		wantStart int64
		wantEnd   int64
		wantOK    bool
	}{
		{
			name:  "one day compares to previous day",
			start: 86400 * 100, end: 86400 * 101,
			wantStart: 86400 * 99, wantEnd: 86400 * 100, wantOK: true,
		},
		{
			name:  "seven days compares to previous seven days",
			start: 86400 * 100, end: 86400 * 107,
			wantStart: 86400 * 93, wantEnd: 86400 * 100, wantOK: true,
		},
		{
			name:  "calendar month compares to previous window of equal length",
			start: 86400 * 100, end: 86400 * 131,
			wantStart: 86400 * 69, wantEnd: 86400 * 100, wantOK: true,
		},
		{
			name:  "unbounded start has no comparison",
			start: 0, end: 86400 * 107,
			wantOK: false,
		},
		{
			name:  "unbounded end has no comparison",
			start: 86400 * 100, end: 0,
			wantOK: false,
		},
		{
			name:  "empty range has no comparison",
			start: 86400 * 100, end: 86400 * 100,
			wantOK: false,
		},
		{
			name:  "previous window clamps at epoch",
			start: 3600, end: 86400,
			wantStart: 0, wantEnd: 3600, wantOK: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start, end, ok := channelDashboardPrevRange(tc.start, tc.end)
			assert.Equal(t, tc.wantOK, ok)
			if tc.wantOK {
				assert.Equal(t, tc.wantStart, start)
				assert.Equal(t, tc.wantEnd, end)
			}
		})
	}
}

// TestChannelDashboardGranularity 趋势自动粒度阈值：≤31 天按天，≤180 天按周，更长按月。
func TestChannelDashboardGranularity(t *testing.T) {
	cases := []struct {
		spanDays int64
		want     string
	}{
		{1, "day"},
		{31, "day"},
		{32, "week"},
		{180, "week"},
		{181, "month"},
		{3650, "month"},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, channelDashboardGranularity(tc.spanDays), "span %d", tc.spanDays)
	}
}

// TestChannelDashboardSpanDays 有界范围按半开边界推算（不足一天按一天）；
// 无界范围用日桶首尾；无数据按 1 天。
func TestChannelDashboardSpanDays(t *testing.T) {
	day := int64(86400)
	assert.Equal(t, int64(7), channelDashboardSpanDays(day*100, day*107, nil))
	assert.Equal(t, int64(31), channelDashboardSpanDays(day*100, day*131, nil))
	assert.Equal(t, int64(1), channelDashboardSpanDays(day*100, day*100+3600, nil))
	daily := []model.ChannelDashboardDailyRow{{Day: day * 100}, {Day: day * 103}}
	assert.Equal(t, int64(4), channelDashboardSpanDays(0, 0, daily))
	assert.Equal(t, int64(1), channelDashboardSpanDays(0, 0, nil))
}

// TestBucketChannelDashboardTrend 周桶对齐 UTC 周一、月桶对齐 UTC 月首；
// 桶内金额求和后利润 = 实收 − 上游实付，桶升序输出。
func TestBucketChannelDashboardTrend(t *testing.T) {
	utcDay := func(y int, m time.Month, d int) int64 {
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix()
	}
	// 2026-11-30 是周一；12-05/12-06 与 11-30 同周，12-07 是下一周周一。
	daily := []model.ChannelDashboardDailyRow{
		{Day: utcDay(2026, time.November, 30), ChannelDashboardMetricsRow: model.ChannelDashboardMetricsRow{RevenueQuota: 100, UpstreamPaidQuota: 40, RequestCount: 1, TokenUsed: 10}},
		{Day: utcDay(2026, time.December, 5), ChannelDashboardMetricsRow: model.ChannelDashboardMetricsRow{RevenueQuota: 200, UpstreamPaidQuota: 60, RequestCount: 2, TokenUsed: 20}},
		{Day: utcDay(2026, time.December, 6), ChannelDashboardMetricsRow: model.ChannelDashboardMetricsRow{RevenueQuota: 300, UpstreamPaidQuota: 90, RequestCount: 3, TokenUsed: 30}},
		{Day: utcDay(2026, time.December, 7), ChannelDashboardMetricsRow: model.ChannelDashboardMetricsRow{RevenueQuota: 400, UpstreamPaidQuota: 100, RequestCount: 4, TokenUsed: 40}},
	}

	weekly := bucketChannelDashboardTrend(daily, "week")
	require.Len(t, weekly, 2)
	assert.Equal(t, utcDay(2026, time.November, 30), weekly[0].Bucket)
	assert.Equal(t, dto.ChannelDashboardMetrics{
		RevenueQuota: 600, UpstreamPaidQuota: 190, Profit: 410, RequestCount: 6, TokenUsed: 60,
	}, weekly[0].ChannelDashboardMetrics)
	assert.Equal(t, utcDay(2026, time.December, 7), weekly[1].Bucket)
	assert.Equal(t, int64(300), weekly[1].Profit)

	monthly := bucketChannelDashboardTrend(daily, "month")
	require.Len(t, monthly, 2)
	assert.Equal(t, utcDay(2026, time.November, 1), monthly[0].Bucket)
	assert.Equal(t, int64(60), monthly[0].Profit)
	assert.Equal(t, utcDay(2026, time.December, 1), monthly[1].Bucket)
	assert.Equal(t, dto.ChannelDashboardMetrics{
		RevenueQuota: 900, UpstreamPaidQuota: 250, Profit: 650, RequestCount: 9, TokenUsed: 90,
	}, monthly[1].ChannelDashboardMetrics)

	dailyPoints := bucketChannelDashboardTrend(daily, "day")
	require.Len(t, dailyPoints, 4)
	assert.Equal(t, daily[0].Day, dailyPoints[0].Bucket)
	assert.Equal(t, int64(60), dailyPoints[0].Profit)
}
