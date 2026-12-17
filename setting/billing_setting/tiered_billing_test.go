package billing_setting

import (
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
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

// TestSmokeTestTaskExprValidatesDeclaredUsageVectors locks the task-expression
// guardrails: fixed pricing / chat-only variables are refused, undeclared u()
// keys are refused, and the smoke run probes the boundary of every declared
// numeric / enum dimension (zero, one, and the type's limit).
func TestSmokeTestTaskExprValidatesDeclaredUsageVectors(t *testing.T) {
	videoSchema := map[string]jsplugin.UsageFieldSchema{
		"seconds": {Type: "number", Unit: "second"},
		"mode":    {Enum: []string{"std", "pro"}},
		"quality": {Enum: []string{"sd", "hd"}},
	}

	tests := []struct {
		name          string
		schema        map[string]jsplugin.UsageFieldSchema
		expression    string
		expectedError string
	}{
		{
			name:          "fixed prices are not task usage prices",
			schema:        videoSchema,
			expression:    `true ? tier("normal", u("seconds") * 0.4) : tier("fixed", fixed(0.01))`,
			expectedError: "fixed pricing is not supported for task usage expressions",
		},
		{
			// Tasks have no token counts: the expression would bill 0.
			name:          "token counts are not task usage prices",
			schema:        videoSchema,
			expression:    `tier("base", u("seconds") * 0.4 + (len > 1000 ? c * 8 : 0))`,
			expectedError: "task usage expressions cannot read chat request quantities",
		},
		{
			// image_count is the chat request's image count: a task would read 1.
			name:          "image count is not a task usage price",
			schema:        map[string]jsplugin.UsageFieldSchema{"image_count": {Type: "number", Unit: "count"}},
			expression:    `tier("images", image_count * 0.04)`,
			expectedError: "task usage expressions cannot read chat request quantities",
		},
		{
			name:       "task image counts come from usage facts",
			schema:     map[string]jsplugin.UsageFieldSchema{"image_count": {Type: "number", Unit: "count"}},
			expression: `tier("images", u("image_count") * 0.04)`,
		},
		{
			name:       "declared numeric and enum facts",
			schema:     videoSchema,
			expression: `u("mode") == "pro" ? tier("pro", u("seconds") * 0.8) : tier("std", u("seconds") * 0.4)`,
		},
		{
			name:          "undeclared literal key",
			schema:        videoSchema,
			expression:    `tier("base", u("clips") * 0.1)`,
			expectedError: `usage key "clips" is not declared`,
		},
		{
			name:          "negative duration boundary",
			schema:        videoSchema,
			expression:    fmt.Sprintf(`u("seconds") == %d ? -1 : 0`, common.MaxTaskDurationSeconds),
			expectedError: "result must be finite and non-negative",
		},
		{
			name:          "negative count boundary",
			schema:        map[string]jsplugin.UsageFieldSchema{"clips": {Type: "number", Unit: "count"}},
			expression:    fmt.Sprintf(`u("clips") == %d ? -1 : 0`, dto.MaxImageN),
			expectedError: "result must be finite and non-negative",
		},
		{
			name:          "negative token boundary",
			schema:        map[string]jsplugin.UsageFieldSchema{"tokens": {Type: "number", Unit: "token"}},
			expression:    fmt.Sprintf(`u("tokens") == %d ? -1 : 0`, common.MaxQuota),
			expectedError: "result must be finite and non-negative",
		},
		{
			name:          "negative credit boundary",
			schema:        map[string]jsplugin.UsageFieldSchema{"units": {Type: "number", Unit: "credit"}},
			expression:    fmt.Sprintf(`u("units") == %d ? -1 : 0`, common.MaxQuota),
			expectedError: "result must be finite and non-negative",
		},
		{
			name:          "negative enum combination",
			schema:        videoSchema,
			expression:    `u("mode") == "pro" && u("quality") == "hd" ? -1 : 0`,
			expectedError: "result must be finite and non-negative",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			err := SmokeTestTaskExpr(testCase.expression, testCase.schema)
			if testCase.expectedError == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, testCase.expectedError)
		})
	}
}

// TestSmokeTestTaskExprCapsOversizedEnumProductsAtLastCombination ensures the
// smoke runner prunes oversized enum cross-products (3^7 > maxTaskExprSmokeTests)
// down to first+last per dimension while still reaching the last combination,
// so a negative priced tail expression is still caught.
func TestSmokeTestTaskExprCapsOversizedEnumProductsAtLastCombination(t *testing.T) {
	schema := make(map[string]jsplugin.UsageFieldSchema, 7)
	condition := ""
	for index := range 7 {
		schema[fmt.Sprintf("enum_%d", index)] = jsplugin.UsageFieldSchema{Enum: []string{"first", "middle", "last"}}
		if condition != "" {
			condition += " && "
		}
		condition += fmt.Sprintf(`u("enum_%d") == "last"`, index)
	}

	err := SmokeTestTaskExpr(condition+" ? -1 : 0", schema)
	require.ErrorContains(t, err, "result must be finite and non-negative")
}

// TestSmokeTestExprRejectsTaskUsageWithoutSchema locks that the chat-side smoke
// tester refuses expressions that reach for u() usage keys without an attached
// task plugin schema, while still accepting pure token-priced expressions.
func TestSmokeTestExprRejectsTaskUsageWithoutSchema(t *testing.T) {
	err := SmokeTestExpr(`u("mode") == "std" ? 1 : 2`)
	require.Error(t, err)
	assert.ErrorContains(t, err, "mode")
	assert.ErrorContains(t, err, "no task plugin usage schema")

	require.NoError(t, SmokeTestExpr(`tier("base", p * 2 + c * 8)`))
}
