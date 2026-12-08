package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 上游对账本地数据源：渠道 + 时间范围过滤、consume 口径排除、无 request_id 计数。

func TestGetUpstreamReconLogs_FilterAndExclusions(t *testing.T) {
	truncateTables(t)

	seed := func(id int, channelId int, createdAt int64, logType int, rid string, taskSettle, cacheHit bool) {
		t.Helper()
		require.NoError(t, DB.Create(&Log{
			Id: id, UserId: 1, ChannelId: channelId, CreatedAt: createdAt, Type: logType,
			RequestId: rid, ModelName: "m", PromptTokens: 10, CompletionTokens: 2,
			TaskSettle: taskSettle, CacheHit: cacheHit, Other: `{"cache_tokens":1}`,
		}).Error)
	}
	// 范围内、目标渠道的 consume 行（含闭区间边界）
	seed(1, 1, 1500, LogTypeConsume, "r-mid", false, false)
	seed(2, 1, 1000, LogTypeConsume, "r-start", false, false)
	seed(3, 1, 2000, LogTypeConsume, "r-end", false, false)
	// 范围外
	seed(4, 1, 999, LogTypeConsume, "r-before", false, false)
	seed(5, 1, 2001, LogTypeConsume, "r-after", false, false)
	// 其他渠道
	seed(6, 2, 1500, LogTypeConsume, "r-other-channel", false, false)
	// 非 consume 行
	seed(7, 1, 1500, LogTypeRefund, "r-refund", false, false)
	// 任务差额结算行 / 缓存回放行：上游对账必须排除，避免双计
	seed(8, 1, 1500, LogTypeConsume, "r-settle", true, false)
	seed(9, 1, 1500, LogTypeConsume, "r-cache", false, true)
	// 无 request_id：无法匹配，单独计数
	seed(10, 1, 1500, LogTypeConsume, "", false, false)
	seed(11, 1, 1500, LogTypeConsume, "", false, false)

	logs, noRID, err := GetUpstreamReconLogs(1, 1000, 2000)
	require.NoError(t, err)
	assert.EqualValues(t, 2, noRID)
	require.Len(t, logs, 3)
	// created_at 升序，边界行都在
	assert.Equal(t, "r-start", logs[0].RequestId)
	assert.Equal(t, "r-mid", logs[1].RequestId)
	assert.Equal(t, "r-end", logs[2].RequestId)
	assert.Equal(t, "m", logs[0].ModelName)
	assert.Equal(t, 10, logs[0].PromptTokens)
	assert.Equal(t, `{"cache_tokens":1}`, logs[0].Other)

	// 其他渠道单独查询不受影响
	logs, noRID, err = GetUpstreamReconLogs(2, 1000, 2000)
	require.NoError(t, err)
	assert.EqualValues(t, 0, noRID)
	require.Len(t, logs, 1)
	assert.Equal(t, "r-other-channel", logs[0].RequestId)
}

func TestGetUpstreamReconChannelOptions(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Create(&Channel{Id: 2, Name: "渠道乙", Key: "sk-2", Status: common.ChannelStatusEnabled}).Error)
	require.NoError(t, DB.Create(&Channel{Id: 1, Name: "渠道甲", Key: "sk-1", Status: common.ChannelStatusAutoDisabled}).Error)

	options, err := GetUpstreamReconChannelOptions()
	require.NoError(t, err)
	require.Len(t, options, 2)
	// 按 id 升序，禁用渠道也可选（历史对账）
	assert.Equal(t, 1, options[0].ID)
	assert.Equal(t, "渠道甲", options[0].Name)
	assert.Equal(t, 2, options[1].ID)
	assert.Equal(t, "渠道乙", options[1].Name)
}
