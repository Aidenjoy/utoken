package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFormatUserLogsStripsQuotaSaturation verifies the admin-only quota
// saturation marker (nested under other.admin_info) is removed for non-admin
// log views, since formatUserLogs strips the whole admin_info object.
func TestFormatUserLogsStripsQuotaSaturation(t *testing.T) {
	other := common.MapToJsonStr(map[string]any{
		"model_price": 0.004,
		"task_id":     "public-task",
		"admin_info": map[string]any{
			"quota_saturation": map[string]any{
				"op":      "QuotaFromDecimal",
				"kind":    "overflow",
				"clamped": common.MaxQuota,
			},
		},
	})
	logs := []*Log{{Other: other}}

	formatUserLogs(logs, 0)

	parsed, err := common.StrToMap(logs[0].Other)
	require.NoError(t, err)
	_, hasAdminInfo := parsed["admin_info"]
	require.False(t, hasAdminInfo, "admin_info (and nested quota_saturation) must be stripped for non-admin views")
	// model_price 是内部单价，现对非管理员视图一并剥离；非费率字段仍保留。
	require.NotContains(t, parsed, "model_price")
	require.Equal(t, "public-task", parsed["task_id"])
}

func TestFormatUserLogsStripsUpstreamAndChannelFields(t *testing.T) {
	logs := []*Log{{
		UserId:                   119,
		ChannelId:                14,
		ChannelName:              "internal-channel",
		TokenId:                  23,
		UpstreamRequestId:        "upstream-request",
		UpstreamPromptTokens:     100,
		UpstreamCompletionTokens: 200,
		Other: common.MapToJsonStr(map[string]interface{}{
			"model_price":         0.004,
			"task_id":             "public-task",
			"channel_id":          14,
			"channel_name":        "internal-channel",
			"channel_type":        59,
			"request_url":         "https://internal-upstream.example.com/tasks",
			"request_conversion":  []string{"openai -> ark"},
			"is_model_mapped":     true,
			"upstream_model_name": "internal-model",
		}),
	}}

	formatUserLogs(logs, 0)

	require.Zero(t, logs[0].ChannelId)
	require.Empty(t, logs[0].ChannelName)
	require.Zero(t, logs[0].TokenId)
	require.Empty(t, logs[0].UpstreamRequestId)
	require.Zero(t, logs[0].UpstreamPromptTokens)
	require.Zero(t, logs[0].UpstreamCompletionTokens)
	require.Equal(t, 119, logs[0].UserId, "代理商仍需用户 ID 区分成员")

	parsed, err := common.StrToMap(logs[0].Other)
	require.NoError(t, err)
	for _, key := range []string{"channel_id", "channel_name", "channel_type", "request_url", "request_conversion", "is_model_mapped", "upstream_model_name", "model_price"} {
		require.NotContains(t, parsed, key)
	}
	require.Equal(t, "public-task", parsed["task_id"])
}

// TestStripAdminOnlyLogFieldsRemovesBillingRates 守护非管理员日志视图不泄露内部费率：
// 所有 *_ratio/*_price 倍率与单价、resolution-* 档倍率、
// 分层计费表达式，以及任务 OtherRatios 展开到顶层的时长/尺寸/张数等倍率均被剥离；
// 用户自身的零售折扣与折前原价（discount/original_quota）保留，供「原价 / 折扣」列展示，
// 非费率的用量/标识字段也保留。
func TestStripAdminOnlyLogFieldsRemovesBillingRates(t *testing.T) {
	logs := []*Log{{Other: common.MapToJsonStr(map[string]interface{}{
		// 后缀规则：*_ratio / *_price
		"model_ratio":             15.0,
		"group_ratio":             2.0,
		"completion_ratio":        4.0,
		"cache_ratio":             0.5,
		"user_group_ratio":        1.5,
		"audio_ratio":             3.0,
		"audio_completion_ratio":  6.0,
		"cache_creation_ratio_5m": 1.25,
		"image_ratio":             2.0,
		"model_price":             0.004,
		"web_search_price":        0.01,
		// 前缀规则：resolution-<档>
		"resolution-720p": 1.666667,
		// 用户自身零售价格：应保留（前端「原价 / 折扣」列依赖）
		"discount":       0.8,
		"original_quota": 12500,
		// 显式黑名单：分层计费/任务倍率
		"billing_mode":  "tiered_expr",
		"expr_b64":      "c29tZS1leHBy",
		"matched_tier":  "tier-2",
		"user_discount": 0.8,
		"seconds":       4.0,
		"size":          1.666667,
		"n":             4.0,
		"duration":      5.0,
		"video_input":   1.5,
		"prompt_extend": 2.0,
		// 非费率字段：应保留
		"task_id":      "public-task",
		"request_path": "/v1/video/generations",
		"cache_tokens": 128,
		"frt":          350.0,
	})}}

	StripAdminOnlyLogFields(logs)

	parsed, err := common.StrToMap(logs[0].Other)
	require.NoError(t, err)
	for _, key := range []string{
		"model_ratio", "group_ratio", "completion_ratio", "cache_ratio", "user_group_ratio",
		"audio_ratio", "audio_completion_ratio", "cache_creation_ratio_5m", "image_ratio",
		"model_price", "web_search_price", "resolution-720p",
		"billing_mode", "expr_b64", "matched_tier",
		"user_discount", "seconds", "size", "n", "duration", "video_input", "prompt_extend",
	} {
		assert.NotContains(t, parsed, key, "rate key %q must be stripped for non-admin views", key)
	}
	assert.EqualValues(t, 0.8, parsed["discount"], "用户自身零售折扣必须保留，供「折扣」列展示")
	assert.EqualValues(t, 12500*common.MicroPerQuota, parsed["original_quota"], "折前原价必须保留，供「原价」列展示")
	assert.Equal(t, "public-task", parsed["task_id"])
	assert.Equal(t, "/v1/video/generations", parsed["request_path"])
	assert.Contains(t, parsed, "cache_tokens")
	assert.Contains(t, parsed, "frt")
}

// TestSanitizeUserLogContent 守护任务计费日志正文不泄露费率公式：
// 剥离提交日志的「计算参数：...」与差额结算的「modelRatio=... otherMultiplier=...」，
// 保留对用户有意义的动作标签；无费率标记的正文原样返回。
func TestSanitizeUserLogContent(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{"submit with calc params", "操作 video_generate, 计算参数：seconds: 4.00, size: 1.67", "操作 video_generate"},
		{"submit per-call", "操作 imagine，按次计费", "操作 imagine，按次计费"},
		{"settle token recount", "token重算：tokens=1234, modelRatio=5.00, groupRatio=1.00, otherMultiplier=1.5000", "token重算"},
		{"settle adaptor label", "adaptor计费调整", "adaptor计费调整"},
		{"marker without separator", "内部模型 modelRatio=2.50", "内部模型"},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, sanitizeUserLogContent(tt.content))
		})
	}
}

func TestUserConsumeLogHidesStoredStreamConnectionErrors(t *testing.T) {
	logs := []*Log{{Type: LogTypeConsume, Other: `{"stream_status":{"status":"error","end_reason":"scanner_error","end_error":"read tcp backend.test:8080: i/o timeout","errors":["dial tcp backend.test:8080: i/o timeout","Overloaded"]}}`}}
	formatUserLogs(logs, 0)
	// 本分支对普通用户整体剥离 stream_status（含上游地址/连接错误），比上游仅脱敏
	// 错误文本更严格：用户视图不得残留任何流状态诊断。money_unit 为 micro 金额标记。
	parsed, err := common.StrToMap(logs[0].Other)
	require.NoError(t, err)
	assert.NotContains(t, parsed, "stream_status")
	assert.Equal(t, "micro", parsed["money_unit"])
}

func TestTaskPluginLogVisibilityIsRoleSeparated(t *testing.T) {
	other := common.MapToJsonStr(map[string]any{
		"model_price": 1.25,
		"admin_info": map[string]any{
			"task_plugin": map[string]any{
				"key":     "document-parser",
				"name":    "Document Parser",
				"version": "1.2.3",
			},
		},
		"root_info": map[string]any{
			"upstream_task_id": "upstream-private",
			"task_plugin": map[string]any{
				"generation": 42,
			},
		},
	})

	t.Run("user", func(t *testing.T) {
		logs := []*Log{{Other: other}}
		formatUserLogs(logs, 0)

		parsed, err := common.StrToMap(logs[0].Other)
		require.NoError(t, err)
		assert.NotContains(t, parsed, "admin_info")
		assert.NotContains(t, parsed, "root_info")
		// 本分支把内部单价 model_price 也对普通用户剥离（非管理员视图不得反推成本）。
		assert.NotContains(t, parsed, "model_price")
	})

	t.Run("admin", func(t *testing.T) {
		logs := []*Log{{Other: other}}
		FormatAdminLogs(logs)

		parsed, err := common.StrToMap(logs[0].Other)
		require.NoError(t, err)
		assert.Contains(t, parsed, "admin_info")
		assert.NotContains(t, parsed, "root_info")
	})

	t.Run("root", func(t *testing.T) {
		logs := []*Log{{Other: other}}
		FormatRootLogs(logs)

		parsed, err := common.StrToMap(logs[0].Other)
		require.NoError(t, err)
		assert.Contains(t, parsed, "admin_info")
		assert.Contains(t, parsed, "root_info")
	})
}

func TestLegacyLogOtherVisibilityIsRoleSeparated(t *testing.T) {
	other := common.MapToJsonStr(map[string]any{
		"request_path":  "/v1/chat/completions",
		"channel_id":    202,
		"channel_name":  "legacy-secret-channel",
		"channel_type":  1,
		"reject_reason": "legacy-policy-rejection",
		"admin_info": map[string]any{
			"existing_admin_field": "preserved",
		},
		"root_info": map[string]any{
			"upstream_request_id": "upstream-private",
		},
		"audit_info": map[string]any{
			"method": "POST",
		},
	})

	t.Run("user", func(t *testing.T) {
		logs := []*Log{{
			Id:          99,
			ChannelId:   77,
			ChannelName: "resolved-secret-channel",
			Other:       other,
		}}

		formatUserLogs(logs, 10)

		assert.Equal(t, 11, logs[0].Id)
		// 本分支对普通用户/代理商视图整体清零 ChannelId（不保留渠道归属）。
		assert.Zero(t, logs[0].ChannelId)
		assert.Empty(t, logs[0].ChannelName)
		parsed, err := common.StrToMap(logs[0].Other)
		require.NoError(t, err)
		assert.Equal(t, "/v1/chat/completions", parsed["request_path"])
		for _, key := range []string{
			"channel_id",
			"channel_name",
			"channel_type",
			"reject_reason",
			"admin_info",
			"root_info",
			"audit_info",
		} {
			assert.NotContains(t, parsed, key)
		}
	})

	t.Run("admin", func(t *testing.T) {
		logs := []*Log{{Other: other}}

		FormatAdminLogs(logs)

		parsed, err := common.StrToMap(logs[0].Other)
		require.NoError(t, err)
		assert.Equal(t, "legacy-secret-channel", parsed["channel_name"])
		assert.NotContains(t, parsed, "reject_reason")
		assert.NotContains(t, parsed, "root_info")
		assert.Contains(t, parsed, "audit_info")
		adminInfo, ok := parsed["admin_info"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "preserved", adminInfo["existing_admin_field"])
		assert.Equal(t, "legacy-policy-rejection", adminInfo["reject_reason"])
	})

	t.Run("root", func(t *testing.T) {
		logs := []*Log{{Other: other}}

		FormatRootLogs(logs)

		parsed, err := common.StrToMap(logs[0].Other)
		require.NoError(t, err)
		assert.Equal(t, "legacy-secret-channel", parsed["channel_name"])
		assert.NotContains(t, parsed, "reject_reason")
		assert.Contains(t, parsed, "root_info")
		assert.Contains(t, parsed, "audit_info")
		adminInfo, ok := parsed["admin_info"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "preserved", adminInfo["existing_admin_field"])
		assert.Equal(t, "legacy-policy-rejection", adminInfo["reject_reason"])
	})
}

func TestLegacyRejectReasonDoesNotOverrideScopedValue(t *testing.T) {
	other := common.MapToJsonStr(map[string]any{
		"reject_reason": "legacy-value",
		"admin_info": map[string]any{
			"reject_reason": "scoped-value",
		},
	})
	logs := []*Log{{Other: other}}

	FormatRootLogs(logs)

	parsed, err := common.StrToMap(logs[0].Other)
	require.NoError(t, err)
	assert.NotContains(t, parsed, "reject_reason")
	adminInfo, ok := parsed["admin_info"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "scoped-value", adminInfo["reject_reason"])
}

func TestLegacyRejectReasonHandlesNullAdminInfo(t *testing.T) {
	logs := []*Log{{Other: `{"reject_reason":"legacy-value","admin_info":null}`}}

	FormatAdminLogs(logs)

	parsed, err := common.StrToMap(logs[0].Other)
	require.NoError(t, err)
	assert.NotContains(t, parsed, "reject_reason")
	adminInfo, ok := parsed["admin_info"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "legacy-value", adminInfo["reject_reason"])
}

func TestLogFormattingPreservesLargeIntegerLexemes(t *testing.T) {
	const other = `{"public_id":9007199254740993,"admin_info":{"admin_id":9007199254740995},"root_info":{"generation":18446744073709551615}}`

	t.Run("user", func(t *testing.T) {
		logs := []*Log{{Other: other}}

		formatUserLogs(logs, 0)

		assert.Contains(t, logs[0].Other, `"public_id":9007199254740993`)
		assert.NotContains(t, logs[0].Other, "admin_id")
		assert.NotContains(t, logs[0].Other, "generation")
		assert.Contains(t, logs[0].Other, `"money_unit":"micro"`)
	})

	t.Run("admin", func(t *testing.T) {
		logs := []*Log{{Other: other}}

		FormatAdminLogs(logs)

		assert.Contains(t, logs[0].Other, `"public_id":9007199254740993`)
		assert.Contains(t, logs[0].Other, `"admin_id":9007199254740995`)
		assert.NotContains(t, logs[0].Other, "generation")
		assert.Contains(t, logs[0].Other, `"money_unit":"micro"`)
	})

	t.Run("root", func(t *testing.T) {
		logs := []*Log{{Other: other}}

		FormatRootLogs(logs)

		// 归一化只追加 money_unit 标记，大整数词法文本必须逐字保留（不经 float64 往返）。
		assert.Contains(t, logs[0].Other, `"public_id":9007199254740993`)
		assert.Contains(t, logs[0].Other, `"admin_id":9007199254740995`)
		assert.Contains(t, logs[0].Other, `"generation":18446744073709551615`)
		assert.Contains(t, logs[0].Other, `"money_unit":"micro"`)
	})

	t.Run("unprivileged", func(t *testing.T) {
		const unprivileged = `{"public_id":9007199254740993,"model_price":0.004}`

		userLogs := []*Log{{Other: unprivileged}}
		formatUserLogs(userLogs, 0)
		assert.Contains(t, userLogs[0].Other, `"public_id":9007199254740993`)
		assert.NotContains(t, userLogs[0].Other, "model_price")
		assert.Contains(t, userLogs[0].Other, `"money_unit":"micro"`)

		adminLogs := []*Log{{Other: unprivileged}}
		FormatAdminLogs(adminLogs)
		assert.Contains(t, adminLogs[0].Other, `"public_id":9007199254740993`)
		assert.Contains(t, adminLogs[0].Other, `"model_price":0.004`)
		assert.Contains(t, adminLogs[0].Other, `"money_unit":"micro"`)
	})
}
