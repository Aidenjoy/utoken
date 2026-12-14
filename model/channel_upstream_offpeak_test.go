package model

import (
	"encoding/json"
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestChannelUpstreamOffpeakModelsStorage 锁定分时模型集合存储契约：
// 往返一致、nil/空清空、历史行 NULL 容忍、MaskedJSON 序列化恒空不泄露。
func TestChannelUpstreamOffpeakModelsStorage(t *testing.T) {
	truncateTables(t)
	seedChannelBillingChannel(t, 1, "offpeak-storage")

	t.Run("未配置返回 nil", func(t *testing.T) {
		models, err := GetChannelUpstreamOffpeakModelsRaw(1)
		require.NoError(t, err)
		assert.Nil(t, models)
	})

	t.Run("保存往返一致", func(t *testing.T) {
		require.NoError(t, SaveChannelUpstreamOffpeakModels(1, []string{"deepseek-v4", "gpt-a"}))
		models, err := GetChannelUpstreamOffpeakModelsRaw(1)
		require.NoError(t, err)
		assert.Equal(t, []string{"deepseek-v4", "gpt-a"}, models)
	})

	t.Run("nil 清空", func(t *testing.T) {
		require.NoError(t, SaveChannelUpstreamOffpeakModels(1, nil))
		models, err := GetChannelUpstreamOffpeakModelsRaw(1)
		require.NoError(t, err)
		assert.Nil(t, models)
	})

	t.Run("历史行 NULL 容忍", func(t *testing.T) {
		require.NoError(t, DB.Exec("UPDATE channels SET upstream_offpeak_models = NULL WHERE id = ?", 1).Error)
		models, err := GetChannelUpstreamOffpeakModelsRaw(1)
		require.NoError(t, err)
		assert.Nil(t, models)
	})

	t.Run("MaskedJSON 序列化恒空", func(t *testing.T) {
		require.NoError(t, SaveChannelUpstreamOffpeakModels(1, []string{"deepseek-v4"}))
		var channel Channel
		require.NoError(t, DB.First(&channel, 1).Error)
		data, err := json.Marshal(channel)
		require.NoError(t, err)
		assert.NotContains(t, string(data), "deepseek-v4")
		assert.Contains(t, string(data), `"upstream_offpeak_models":""`)
	})
}

// TestIsChannelUpstreamOffpeakModelFallback 缓存关闭时回退单列查库，
// 命中/未命中/非法入参口径与缓存路径一致。
func TestIsChannelUpstreamOffpeakModelFallback(t *testing.T) {
	truncateTables(t)
	seedChannelBillingChannel(t, 1, "offpeak-fallback")
	prev := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = prev })

	require.NoError(t, SaveChannelUpstreamOffpeakModels(1, []string{"deepseek-v4"}))
	assert.True(t, IsChannelUpstreamOffpeakModel(1, "deepseek-v4"))
	assert.False(t, IsChannelUpstreamOffpeakModel(1, "other-model"))
	assert.False(t, IsChannelUpstreamOffpeakModel(999, "deepseek-v4"))
	assert.False(t, IsChannelUpstreamOffpeakModel(0, "deepseek-v4"))
	assert.False(t, IsChannelUpstreamOffpeakModel(1, ""))
}
