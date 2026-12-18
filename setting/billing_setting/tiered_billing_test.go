package billing_setting

import (
	"testing"

	"github.com/QuantumNous/new-api/setting/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedanceTierFixture 覆盖：多档分辨率、含/不含视频输入变体、零价档、大写分辨率键归一化。
func loadSeedanceTierFixture(t *testing.T) {
	t.Helper()
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.seedance_config": `{"abs-model":"{\"1080P\":{\"with_video\":33.12,\"without_video\":55.44},\"480p\":{\"with_video\":0,\"without_video\":10}}","empty-model":"{}"}`,
	}))
}

func TestGetSeedanceTierPrice(t *testing.T) {
	loadSeedanceTierFixture(t)

	tests := []struct {
		name       string
		model      string
		resolution string
		hasVideo   bool
		wantPrice  float64
		wantOK     bool
	}{
		{name: "命中档-不含视频", model: "abs-model", resolution: "1080p", hasVideo: false, wantPrice: 55.44, wantOK: true},
		{name: "命中档-含视频", model: "abs-model", resolution: "1080p", hasVideo: true, wantPrice: 33.12, wantOK: true},
		{name: "命中低档", model: "abs-model", resolution: "480p", hasVideo: false, wantPrice: 10, wantOK: true},
		{name: "变体零价视为未配置", model: "abs-model", resolution: "480p", hasVideo: true, wantOK: false},
		{name: "分辨率不在配置内", model: "abs-model", resolution: "720p", hasVideo: false, wantOK: false},
		{name: "空分辨率取不含视频最高档", model: "abs-model", resolution: "", hasVideo: false, wantPrice: 55.44, wantOK: true},
		{name: "空分辨率取含视频最高档", model: "abs-model", resolution: "", hasVideo: true, wantPrice: 33.12, wantOK: true},
		{name: "模型未配置", model: "other-model", resolution: "1080p", wantOK: false},
		{name: "模型配置为空", model: "empty-model", resolution: "1080p", wantOK: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			price, ok := GetSeedanceTierPrice(tt.model, tt.resolution, tt.hasVideo)
			assert.Equal(t, tt.wantOK, ok)
			if tt.wantOK {
				assert.InDelta(t, tt.wantPrice, price, 1e-9)
			}
		})
	}
}

func TestGetSeedanceConfigNormalizesResolutionKeys(t *testing.T) {
	loadSeedanceTierFixture(t)

	cfg, ok := GetSeedanceConfig("abs-model")
	require.True(t, ok)
	// 配置键 "1080P" 归一化为小写
	tier, found := cfg["1080p"]
	require.True(t, found)
	assert.InDelta(t, 55.44, tier.WithoutVideo, 1e-9)
}

// happyWanTierFixture 覆盖：多档输入/输出每秒单价、输入零价档（只计生成视频）、
// 输出零价档（该档不支持）、大写/带空格分辨率键归一化、4k-hdr 独立档与回落、负输入价归零。
func loadHappyWanTierFixture(t *testing.T) {
	t.Helper()
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.happywan_config": `{"hw-model":"{\"1080P\":{\"input\":1.08,\"output\":1.8},\"480p\":{\"input\":0,\"output\":0.3},\"720p\":{\"input\":0.54,\"output\":0},\"4k\":{\"input\":1.98,\"output\":3.3},\"4k-hdr\":{\"input\":1.98,\"output\":3.8},\"bad-input\":{\"input\":-1,\"output\":0.5}}","hw-no-hdr-model":"{\"4k\":{\"input\":1.98,\"output\":3.3}}","empty-model":"{}"}`,
	}))
}

func TestGetHappyWanTierPrice(t *testing.T) {
	loadHappyWanTierFixture(t)

	tests := []struct {
		name       string
		model      string
		resolution string
		wantInput  float64
		wantOutput float64
		wantOK     bool
	}{
		{name: "命中档", model: "hw-model", resolution: "1080p", wantInput: 1.08, wantOutput: 1.8, wantOK: true},
		{name: "大写带空格键归一化", model: "hw-model", resolution: " 1080P ", wantInput: 1.08, wantOutput: 1.8, wantOK: true},
		{name: "输入零价档仍然有效", model: "hw-model", resolution: "480p", wantInput: 0, wantOutput: 0.3, wantOK: true},
		{name: "输出零价档视为不支持", model: "hw-model", resolution: "720p", wantOK: false},
		{name: "分辨率不在配置内", model: "hw-model", resolution: "2k", wantOK: false},
		{name: "4k-hdr独立档", model: "hw-model", resolution: "4k-hdr", wantInput: 1.98, wantOutput: 3.8, wantOK: true},
		{name: "4k-hdr未配置回落4k", model: "hw-no-hdr-model", resolution: "4k-hdr", wantInput: 1.98, wantOutput: 3.3, wantOK: true},
		{name: "负输入价归零", model: "hw-model", resolution: "bad-input", wantInput: 0, wantOutput: 0.5, wantOK: true},
		{name: "空分辨率取最高输出档预扣兜底", model: "hw-model", resolution: "", wantInput: 1.98, wantOutput: 3.8, wantOK: true},
		{name: "模型未配置", model: "other-model", resolution: "1080p", wantOK: false},
		{name: "模型配置为空", model: "empty-model", resolution: "1080p", wantOK: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tier, ok := GetHappyWanTierPrice(tt.model, tt.resolution)
			assert.Equal(t, tt.wantOK, ok)
			if tt.wantOK {
				assert.InDelta(t, tt.wantInput, tier.Input, 1e-9)
				assert.InDelta(t, tt.wantOutput, tier.Output, 1e-9)
			}
		})
	}
}

func TestGetHappyWanConfigNormalizesResolutionKeys(t *testing.T) {
	loadHappyWanTierFixture(t)

	cfg, ok := GetHappyWanConfig("hw-model")
	require.True(t, ok)
	// 配置键 "1080P" 归一化为小写
	tier, found := cfg["1080p"]
	require.True(t, found)
	assert.InDelta(t, 1.08, tier.Input, 1e-9)
	assert.InDelta(t, 1.8, tier.Output, 1e-9)
}

// wanTierFixture 覆盖：多档每秒单价、零价档（不支持）、大写/带空格分辨率键归一化。
func loadWanTierFixture(t *testing.T) {
	t.Helper()
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.wan_config": `{"wan-model":"{\"1080P\":0.14,\"480p\":0.04,\"720p\":0,\"4k\":0.3}","empty-model":"{}"}`,
	}))
}

func TestGetWanTierPrice(t *testing.T) {
	loadWanTierFixture(t)

	tests := []struct {
		name       string
		model      string
		resolution string
		wantPrice  float64
		wantOK     bool
	}{
		{name: "命中档", model: "wan-model", resolution: "480p", wantPrice: 0.04, wantOK: true},
		{name: "大写键归一化", model: "wan-model", resolution: "1080p", wantPrice: 0.14, wantOK: true},
		{name: "带空格分辨率归一化", model: "wan-model", resolution: " 1080P ", wantPrice: 0.14, wantOK: true},
		{name: "零价档视为不支持", model: "wan-model", resolution: "720p", wantOK: false},
		{name: "分辨率不在配置内", model: "wan-model", resolution: "2k", wantOK: false},
		{name: "空分辨率取最高档预扣兜底", model: "wan-model", resolution: "", wantPrice: 0.3, wantOK: true},
		{name: "模型未配置", model: "other-model", resolution: "480p", wantOK: false},
		{name: "模型配置为空", model: "empty-model", resolution: "480p", wantOK: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			price, ok := GetWanTierPrice(tt.model, tt.resolution)
			assert.Equal(t, tt.wantOK, ok)
			if tt.wantOK {
				assert.InDelta(t, tt.wantPrice, price, 1e-9)
			}
		})
	}
}
