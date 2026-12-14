package operation_setting

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/setting/config"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// loadPeakCalendar 设置节假日日历并在测试结束后恢复原值（配置对象为
// 全局单例，直接经 ConfigToMap/UpdateConfigFromMap 快照恢复，不触库）。
func loadPeakCalendar(t *testing.T, calendar map[string]UpstreamYearCalendar) {
	t.Helper()
	cfg := config.GlobalConfig.Get("upstream_peak_setting")
	require.NotNil(t, cfg)
	saved, err := config.ConfigToMap(cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, config.UpdateConfigFromMap(cfg, saved))
	})
	data, err := json.Marshal(calendar)
	require.NoError(t, err)
	require.NoError(t, config.UpdateConfigFromMap(cfg, map[string]string{"calendar": string(data)}))
}

// bjUnix 构造北京时间（UTC+8）时刻的秒级时间戳。
func bjUnix(year int, month time.Month, day, hour, minute int) int64 {
	return time.Date(year, month, day, hour, minute, 0, 0, time.FixedZone("", 8*3600)).Unix()
}

// TestUpstreamOffpeakAt 表驱动锁定忙闲判定：工作日 [9:00,12:00) 与
// [14:00,18:00) 高峰（含起点不含终点），周末/放假日期全天空闲，
// 调休补班的周末按工作日判定，未配置年份回退纯周一~五。
// 基准日：2026-12-11 周五、2026-12-12 周六、2026-10-01 周四（放假）、
// 2026-10-10 周六（补班）、2027-01-04 周一（未配置年份）。
func TestUpstreamOffpeakAt(t *testing.T) {
	loadPeakCalendar(t, map[string]UpstreamYearCalendar{
		"2026": {
			Holidays: []string{"2026-10-01"},
			Workdays: []string{"2026-10-10"},
		},
	})

	tests := []struct {
		name string
		at   int64
		want bool // true=空闲
	}{
		{"工作日 8:59 空闲", bjUnix(2026, 12, 11, 8, 59), true},
		{"工作日 9:00 高峰（含起点）", bjUnix(2026, 12, 11, 9, 0), false},
		{"工作日 11:59 高峰", bjUnix(2026, 12, 11, 11, 59), false},
		{"工作日 12:00 空闲（不含终点）", bjUnix(2026, 12, 11, 12, 0), true},
		{"工作日 13:59 午休空闲", bjUnix(2026, 12, 11, 13, 59), true},
		{"工作日 14:00 高峰（含起点）", bjUnix(2026, 12, 11, 14, 0), false},
		{"工作日 17:59 高峰", bjUnix(2026, 12, 11, 17, 59), false},
		{"工作日 18:00 空闲（不含终点）", bjUnix(2026, 12, 11, 18, 0), true},
		{"工作日 0:00 空闲", bjUnix(2026, 12, 11, 0, 0), true},
		{"工作日 23:59 空闲", bjUnix(2026, 12, 11, 23, 59), true},
		{"周六高峰钟点仍空闲", bjUnix(2026, 12, 12, 10, 0), true},
		{"周日高峰钟点仍空闲", bjUnix(2026, 12, 13, 15, 0), true},
		{"法定节假日工作日全天空闲", bjUnix(2026, 10, 1, 10, 0), true},
		{"法定节假日晚间空闲", bjUnix(2026, 10, 1, 20, 0), true},
		{"补班周六按工作日高峰", bjUnix(2026, 10, 10, 10, 0), false},
		{"补班周六午休空闲", bjUnix(2026, 10, 10, 12, 30), true},
		{"补班周六 18:00 空闲", bjUnix(2026, 10, 10, 18, 0), true},
		{"未配置年份周一回退高峰", bjUnix(2027, 1, 4, 10, 0), false},
		{"未配置年份周六回退空闲", bjUnix(2027, 1, 2, 10, 0), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, UpstreamOffpeakAt(tt.at))
		})
	}
}

// TestUpstreamOffpeakAtEmptyCalendar 未配置任何年份：纯周一~五判定，
// 不视为错误（前端另行提示「XXXX 年节假日未配置」）。
func TestUpstreamOffpeakAtEmptyCalendar(t *testing.T) {
	loadPeakCalendar(t, map[string]UpstreamYearCalendar{})
	assert.False(t, UpstreamOffpeakAt(bjUnix(2026, 12, 11, 10, 0)), "周五上午高峰")
	assert.True(t, UpstreamOffpeakAt(bjUnix(2026, 12, 12, 10, 0)), "周六空闲")
	assert.False(t, UpstreamOffpeakAt(bjUnix(2026, 10, 1, 10, 0)), "未配置节假日按纯工作日判定为高峰")
}

// TestUpstreamOffpeakAtFixedZone 判定只认北京时间：同一物理时刻无论用
// 哪个时区构造（UTC 02:00 == 北京 10:00），结果一致；不依赖服务器时区。
func TestUpstreamOffpeakAtFixedZone(t *testing.T) {
	loadPeakCalendar(t, map[string]UpstreamYearCalendar{})
	utcInstant := time.Date(2026, 12, 11, 2, 0, 0, 0, time.UTC).Unix()
	assert.Equal(t, bjUnix(2026, 12, 11, 10, 0), utcInstant)
	assert.False(t, UpstreamOffpeakAt(utcInstant), "UTC 构造的北京高峰时刻仍判高峰")

	// 北京 18:00 == UTC 10:00：若误用服务器本地时区判定会得出相反结论。
	utcEvening := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC).Unix()
	assert.True(t, UpstreamOffpeakAt(utcEvening), "北京 18:00 起空闲")
}
