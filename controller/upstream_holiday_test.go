package controller

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNormalizeUpstreamYearCalendar 锁定节假日日历入参校验：日期必须是
// 该年份的合法 YYYY-MM-DD，去重排序、容忍空白项；同一日期不得同时出现在
// 放假与补班两列表；年份限定 2000~2100；两列表皆空合法（删除该年份）。
func TestNormalizeUpstreamYearCalendar(t *testing.T) {
	t.Run("合法输入去重排序并修剪空白", func(t *testing.T) {
		year, err := normalizeUpstreamYearCalendar(2026,
			[]string{"2026-10-02", "2026-10-01", "2026-10-02", " 2026-10-03 ", "", "  "},
			[]string{"2026-10-10", "2026-09-27", "2026-10-10"})
		require.NoError(t, err)
		assert.Equal(t, []string{"2026-10-01", "2026-10-02", "2026-10-03"}, year.Holidays)
		assert.Equal(t, []string{"2026-09-27", "2026-10-10"}, year.Workdays)
	})

	t.Run("两列表皆空合法", func(t *testing.T) {
		year, err := normalizeUpstreamYearCalendar(2026, nil, nil)
		require.NoError(t, err)
		assert.Empty(t, year.Holidays)
		assert.Empty(t, year.Workdays)
	})

	tests := []struct {
		name     string
		year     int
		holidays []string
		workdays []string
	}{
		{"年份过小", 1999, nil, nil},
		{"年份过大", 2101, nil, nil},
		{"非法格式缺前导零", 2026, []string{"2026-1-1"}, nil},
		{"非法格式带时间", 2026, []string{"2026-10-01 00:00"}, nil},
		{"非法日历日", 2026, []string{"2026-02-30"}, nil},
		{"放假日期跨年", 2026, []string{"2025-10-01"}, nil},
		{"补班日期跨年", 2026, nil, []string{"2027-01-01"}},
		{"同一日期双列表冲突", 2026, []string{"2026-10-01"}, []string{"2026-10-01"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := normalizeUpstreamYearCalendar(tt.year, tt.holidays, tt.workdays)
			require.Error(t, err)
		})
	}
}
