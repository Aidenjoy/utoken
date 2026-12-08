package controller

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newChannelDashboardContext 构造仅带查询串的 gin.Context，驱动看板筛选解析。
func newChannelDashboardContext(query string) *gin.Context {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	target := "/api/operations/channel-dashboard/overview"
	if query != "" {
		target += "?" + query
	}
	c.Request = httptest.NewRequest(http.MethodGet, target, nil)
	return c
}

// TestParseChannelDashboardChannelIDs 锁定 channel_ids 契约：逗号分隔与重复参数
// 均可、去重排序、空表示全部渠道；非法 ID 拒绝而非静默忽略。
func TestParseChannelDashboardChannelIDs(t *testing.T) {
	tests := []struct {
		name   string
		query  string
		want   []int
		wantOK bool
	}{
		{"unset means all channels", "", []int{}, true},
		{"single id", "channel_ids=7", []int{7}, true},
		{"comma list dedupes and sorts", "channel_ids=9,3,9", []int{3, 9}, true},
		{"repeated params merge", "channel_ids=5&channel_ids=2", []int{2, 5}, true},
		{"blank parts ignored", "channel_ids=,4,", []int{4}, true},
		{"zero rejected", "channel_ids=0", nil, false},
		{"negative rejected", "channel_ids=-2", nil, false},
		{"non numeric rejected", "channel_ids=abc", nil, false},
		{"mixed valid and invalid rejected", "channel_ids=3,abc", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseChannelDashboardChannelIDs(newChannelDashboardContext(tt.query))
			assert.Equal(t, tt.wantOK, ok)
			if tt.wantOK {
				assert.Equal(t, tt.want, got)
			}
		})
	}

	t.Run("at cap accepted", func(t *testing.T) {
		parts := make([]string, 0, channelDashboardMaxChannelIDs)
		for i := 1; i <= channelDashboardMaxChannelIDs; i++ {
			parts = append(parts, strconv.Itoa(i))
		}
		got, ok := parseChannelDashboardChannelIDs(newChannelDashboardContext("channel_ids=" + strings.Join(parts, ",")))
		require.True(t, ok)
		assert.Len(t, got, channelDashboardMaxChannelIDs)
	})

	t.Run("over cap rejected", func(t *testing.T) {
		parts := make([]string, 0, channelDashboardMaxChannelIDs+1)
		for i := 1; i <= channelDashboardMaxChannelIDs+1; i++ {
			parts = append(parts, strconv.Itoa(i))
		}
		_, ok := parseChannelDashboardChannelIDs(newChannelDashboardContext("channel_ids=" + strings.Join(parts, ",")))
		assert.False(t, ok)
	})
}

// TestParseChannelDashboardRange 看板时间为半开区间 [start, end)：
// start==end 是合法空区间；start>end 拒绝；负值归一为 0（无界）。
func TestParseChannelDashboardRange(t *testing.T) {
	tests := []struct {
		name      string
		query     string
		wantStart int64
		wantEnd   int64
		wantOK    bool
	}{
		{"unset is unbounded", "", 0, 0, true},
		{"bounded half open range", "start=100&end=200", 100, 200, true},
		{"empty range allowed", "start=100&end=100", 100, 100, true},
		{"start after end rejected", "start=200&end=100", 0, 0, false},
		{"negative normalized to unbounded", "start=-5&end=-9", 0, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, end, ok := parseChannelDashboardRange(newChannelDashboardContext(tt.query))
			assert.Equal(t, tt.wantOK, ok)
			if tt.wantOK {
				assert.Equal(t, tt.wantStart, start)
				assert.Equal(t, tt.wantEnd, end)
			}
		})
	}
}