package dto

import (
	"fmt"
	"math"
	"net/url"
	"strings"
)

// ChannelModelRouteConfig 描述渠道模型映射行参与 B 端视频 Key 创建时选路的配置。
// Priority 取值 1~100，数值越大越优先；空值表示不参与自动匹配。
type ChannelModelRouteConfig struct {
	Priority   *int `json:"priority,omitempty"`
	Supports4K bool `json:"supports_4k,omitempty"`
}

func (c ChannelModelRouteConfig) Validate(modelName string) error {
	if strings.TrimSpace(modelName) == "" {
		return fmt.Errorf("模型路由配置包含空模型名")
	}
	if c.Priority != nil && (*c.Priority < 1 || *c.Priority > 100) {
		return fmt.Errorf("模型 %s 的优先级必须在 1 到 100 之间", modelName)
	}
	return nil
}

type ChannelSettings struct {
	ForceFormat            bool   `json:"force_format,omitempty"`
	ThinkingToContent      bool   `json:"thinking_to_content,omitempty"`
	Proxy                  string `json:"proxy"`
	PassThroughBodyEnabled bool   `json:"pass_through_body_enabled,omitempty"`
	SystemPrompt           string `json:"system_prompt,omitempty"`
	SystemPromptOverride   bool   `json:"system_prompt_override,omitempty"`
	// ResolutionBlacklist 按模型列出该渠道不支持的分辨率，例如
	// {"doubao-seedance-2-0-260128": ["4k"]}。未列出的模型视为支持全部分辨率
	// （向后兼容）。选路阶段据此把不支持请求分辨率的渠道从候选集剔除，避免
	// 4K 请求打到做不了 4K 的渠道后才失败。分辨率比较大小写/空格不敏感。
	ResolutionBlacklist map[string][]string `json:"resolution_blacklist,omitempty"`
	// ModelRouteConfigs 按 model_mapping 的原始模型保存优先级和 4K 能力。
	// ResolutionBlacklist 仍供 C 端现有选路使用，表单保存时从 Supports4K 同步。
	ModelRouteConfigs map[string]ChannelModelRouteConfig `json:"model_route_configs,omitempty"`
}

// ResolutionSupported 依据「模型 → 不支持的分辨率」黑名单判断 model 能否服务
// resolution。resolution 为空（用户未指定，走上游默认档）时恒为 true；黑名单为空
// 或未包含该模型时视为支持全部分辨率。比较大小写/空格不敏感。
func ResolutionSupported(blacklist map[string][]string, model, resolution string) bool {
	res := strings.ToLower(strings.TrimSpace(resolution))
	if res == "" || len(blacklist) == 0 {
		return true
	}
	for _, blocked := range blacklist[model] {
		if strings.ToLower(strings.TrimSpace(blocked)) == res {
			return false
		}
	}
	return true
}

// SupportsResolution 是 ResolutionSupported 的方法形式，供持有完整 ChannelSettings
// 的调用方（如非内存缓存选路）直接使用。
func (s ChannelSettings) SupportsResolution(model, resolution string) bool {
	return ResolutionSupported(s.ResolutionBlacklist, model, resolution)
}

type VertexKeyType string

const (
	VertexKeyTypeJSON   VertexKeyType = "json"
	VertexKeyTypeAPIKey VertexKeyType = "api_key"
)

type AwsKeyType string

const (
	AwsKeyTypeAKSK   AwsKeyType = "ak_sk" // 默认
	AwsKeyTypeApiKey AwsKeyType = "api_key"
)

// 虚拟人像素材上传协议（仅对支持 asset:// 素材引用的视频渠道生效，如 ArkNative）
const (
	AssetUploadProtocolNone             = ""                  // 关闭
	AssetUploadProtocolRelay            = "relay"             // 中转站风格：POST {base}{asset_upload_path}
	AssetUploadProtocolArkOfficial      = "ark_official"      // 火山方舟官方：AK/SK 签名调 CreateAsset
	AssetUploadProtocolEcloud           = "ecloud"            // 移动云 MoMA 官方：query 参数签名调素材资产库 API
	AssetUploadProtocolBitOfficial      = "bit_official"      // TokenBit 官方：方舟兼容 V4 签名走 tokenbit 网关
	AssetUploadProtocolXswjOfficial     = "xswj_official"     // 星枢无极：方舟兼容 V4 签名走 mintel.591ll.com 网关
	AssetUploadProtocolByteplusOfficial = "byteplus_official" // BytePlus ModelArk（火山方舟海外版）：方舟兼容 V4 签名走 ark.ap-southeast-1.byteplusapi.com 网关
	AssetUploadProtocolBaiduDataBuilder = "baidu_databuilder" // 百度 DataBuilder：BCE V1 AK/SK 签名调素材库 Action API
	AssetUploadProtocolQihoo360         = "qihoo360"          // 360 智脑：Bearer 密钥调 /v1/images/generations（cmecloud 素材管理模型）
	AssetUploadProtocolTurboKZ          = "turbo_kz"          // Turbo API -kz 专用素材库：Bearer 渠道密钥调 /api/v1/assets
)

const (
	DefaultAssetUploadPath = "/api/assets/upload"
	DefaultAssetQueryPath  = "/api/assets/{id}"
	DefaultAssetRegion     = "cn-beijing"
)

// ark_official 协议的素材网关鉴权方式
const (
	// AssetAuthModeV4 火山 V4 签名（AK/SK），火山官方与 TokenBit/星枢无极等兼容网关使用。
	AssetAuthModeV4 = "v4"
	// AssetAuthModeBearer Authorization: Bearer <渠道密钥>。方舟兼容网关不一定照搬火山的
	// 鉴权方式，如百度智能云 aigw 的 /volc 路由只认 API Key，用 AK/SK 签名会一直
	// SignatureDoesNotMatch，故鉴权方式必须可配置而不能从 endpoint 推断。
	AssetAuthModeBearer = "bearer"
)

// 上游测试期模式：额度模式扣完上游赠送额度自动转商用；时间模式到达指定时刻转商用。
const (
	UpstreamTestModeQuota = "quota"
	UpstreamTestModeTime  = "time"
)

// MaxUpstreamAmountUSD 上游金额输入（测试额度/充值/对账余额）的统一上限，
// 防止极端输入换算成 quota 后溢出 int64 金额列。
const MaxUpstreamAmountUSD = 1e9

// UpstreamTestSettings 渠道上游测试期配置（存 settings JSON，管理员在渠道抽屉编辑）。
// 只影响上游成本核算（渠道账单中心），用户侧扣费完全不变。
// 运行时累计计数器是 channels 表独立列，不在本配置内，也不可被渠道编辑回写。
type UpstreamTestSettings struct {
	Mode          string  `json:"mode,omitempty"`            // ""(不启用) | quota | time
	TrialQuotaUSD float64 `json:"trial_quota_usd,omitempty"` // 额度模式：上游赠送的测试金额（美元）
	CommercialAt  int64   `json:"commercial_at,omitempty"`   // 时间模式：转商用时刻（秒级时间戳）
}

func (s UpstreamTestSettings) Validate() error {
	switch s.Mode {
	case "":
		return nil
	case UpstreamTestModeQuota:
		if s.TrialQuotaUSD < 0 || math.IsNaN(s.TrialQuotaUSD) || math.IsInf(s.TrialQuotaUSD, 0) || s.TrialQuotaUSD > MaxUpstreamAmountUSD {
			return fmt.Errorf("上游测试额度必须是 0 到 %g 之间的有限数（美元）", MaxUpstreamAmountUSD)
		}
		return nil
	case UpstreamTestModeTime:
		if s.CommercialAt <= 0 {
			return fmt.Errorf("时间模式必须设置转商用时间")
		}
		return nil
	default:
		return fmt.Errorf("上游测试期模式无效: %s", s.Mode)
	}
}

type ChannelOtherSettings struct {
	AzureResponsesVersion                 string                `json:"azure_responses_version,omitempty"`
	VertexKeyType                         VertexKeyType         `json:"vertex_key_type,omitempty"` // "json" or "api_key"
	OpenRouterEnterprise                  *bool                 `json:"openrouter_enterprise,omitempty"`
	ClaudeBetaQuery                       bool                  `json:"claude_beta_query,omitempty"`          // Claude 渠道是否强制追加 ?beta=true
	AllowServiceTier                      bool                  `json:"allow_service_tier,omitempty"`         // 是否允许 service_tier 透传（默认过滤以避免额外计费）
	AllowInferenceGeo                     bool                  `json:"allow_inference_geo,omitempty"`        // 是否允许 inference_geo 透传（仅 Claude，默认过滤以满足数据驻留合规
	AllowSpeed                            bool                  `json:"allow_speed,omitempty"`                // 是否允许 speed 透传（仅 Claude，默认过滤以避免意外切换推理速度模式）
	AllowSafetyIdentifier                 bool                  `json:"allow_safety_identifier,omitempty"`    // 是否允许 safety_identifier 透传（默认过滤以保护用户隐私）
	DisableStore                          bool                  `json:"disable_store,omitempty"`              // 是否禁用 store 透传（默认允许透传，禁用后可能导致 Codex 无法使用）
	AllowIncludeObfuscation               bool                  `json:"allow_include_obfuscation,omitempty"`  // 是否允许 stream_options.include_obfuscation 透传（默认过滤以避免关闭流混淆保护）
	DisableTaskPollingSleep               bool                  `json:"disable_task_polling_sleep,omitempty"` // 是否跳过异步任务轮询间隔
	AwsKeyType                            AwsKeyType            `json:"aws_key_type,omitempty"`
	UpstreamModelUpdateCheckEnabled       bool                  `json:"upstream_model_update_check_enabled,omitempty"`        // 是否检测上游模型更新
	UpstreamModelUpdateAutoSyncEnabled    bool                  `json:"upstream_model_update_auto_sync_enabled,omitempty"`    // 是否自动同步上游模型更新
	UpstreamModelUpdateLastCheckTime      int64                 `json:"upstream_model_update_last_check_time,omitempty"`      // 上次检测时间
	UpstreamModelUpdateLastDetectedModels []string              `json:"upstream_model_update_last_detected_models,omitempty"` // 上次检测到的可加入模型
	UpstreamModelUpdateLastRemovedModels  []string              `json:"upstream_model_update_last_removed_models,omitempty"`  // 上次检测到的可删除模型
	UpstreamModelUpdateIgnoredModels      []string              `json:"upstream_model_update_ignored_models,omitempty"`       // 手动忽略的模型
	AdvancedCustom                        *AdvancedCustomConfig `json:"advanced_custom,omitempty"`
	UpstreamTest                          UpstreamTestSettings  `json:"upstream_test,omitempty"` // 上游测试期（额度/时间模式），见 UpstreamTestSettings

	// 虚拟人像素材库（asset:// 引用）配置
	AssetUploadProtocol string `json:"asset_upload_protocol,omitempty"` // ""/relay/ark_official/ecloud/bit_official/xswj_official/byteplus_official/baidu_databuilder/qihoo360/turbo_kz
	AssetUploadPath     string `json:"asset_upload_path,omitempty"`     // relay 协议注册路径，默认 /api/assets/upload
	AssetQueryPath      string `json:"asset_query_path,omitempty"`      // relay 协议查询路径模板，默认 /api/assets/{id}
	AssetAK             string `json:"asset_ak,omitempty"`              // 官方协议 AccessKey
	AssetSK             string `json:"asset_sk,omitempty"`              // 官方协议 SecretKey
	AssetGroupID        string `json:"asset_group_id,omitempty"`        // 官方协议素材组 GroupId
	AssetProjectName    string `json:"asset_project_name,omitempty"`    // 官方协议 ProjectName
	AssetRegion         string `json:"asset_region,omitempty"`          // 官方协议区域，默认 cn-beijing
	// AssetEndpoint 素材网关地址（如百度智能云网关 https://aigw.bce.baidu.com/volc）。
	// ark_official、byteplus_official 与 turbo_kz 留空时分别使用各自的默认素材网关。
	// bit_official/xswj_official 的网关是各自固定服务，仍由代码内常量决定，不受该字段影响。
	AssetEndpoint string `json:"asset_endpoint,omitempty"`
	// AssetAuthMode ark_official 协议的鉴权方式：""/v4 走 AK/SK V4 签名，bearer 走渠道密钥。
	// 选 bearer 时 AssetAK/AssetSK/AssetRegion 一律不参与请求。
	AssetAuthMode string `json:"asset_auth_mode,omitempty"`
}

// AssetUploadPathOrDefault 返回 relay 协议素材注册路径。
func (s *ChannelOtherSettings) AssetUploadPathOrDefault() string {
	if s == nil || strings.TrimSpace(s.AssetUploadPath) == "" {
		return DefaultAssetUploadPath
	}
	return strings.TrimSpace(s.AssetUploadPath)
}

// AssetQueryPathOrDefault 返回 relay 协议素材查询路径模板（{id} 为占位符）。
func (s *ChannelOtherSettings) AssetQueryPathOrDefault() string {
	if s == nil || strings.TrimSpace(s.AssetQueryPath) == "" {
		return DefaultAssetQueryPath
	}
	return strings.TrimSpace(s.AssetQueryPath)
}

// AssetRegionOrDefault 返回官方协议区域。
func (s *ChannelOtherSettings) AssetRegionOrDefault() string {
	if s == nil || strings.TrimSpace(s.AssetRegion) == "" {
		return DefaultAssetRegion
	}
	return strings.TrimSpace(s.AssetRegion)
}

// AssetAuthModeOrDefault 返回 ark_official 协议的鉴权方式，留空按 V4 签名处理，
// 保证已有渠道（火山官方 / TokenBit / 星枢无极）升级后行为不变。
// 无法识别的取值同样回落 V4：宁可报签名错误也不要把 AK/SK 当 Bearer 明文发出去。
func (s *ChannelOtherSettings) AssetAuthModeOrDefault() string {
	if s == nil {
		return AssetAuthModeV4
	}
	switch strings.TrimSpace(s.AssetAuthMode) {
	case AssetAuthModeBearer:
		return AssetAuthModeBearer
	default:
		return AssetAuthModeV4
	}
}

func (s *ChannelOtherSettings) IsOpenRouterEnterprise() bool {
	if s == nil || s.OpenRouterEnterprise == nil {
		return false
	}
	return *s.OpenRouterEnterprise
}

const (
	AdvancedCustomConverterNone                                         = "none"
	AdvancedCustomConverterAnthropicMessagesToOpenAIChatCompletions     = "anthropic_messages_to_openai_chat_completions"
	AdvancedCustomConverterOpenAIChatCompletionsToAnthropicMessages     = "openai_chat_completions_to_anthropic_messages"
	AdvancedCustomConverterOpenAIChatCompletionsToOpenAIResponses       = "openai_chat_completions_to_openai_responses"
	AdvancedCustomConverterOpenAIResponsesToOpenAIChatCompletions       = "openai_responses_to_openai_chat_completions"
	AdvancedCustomConverterGeminiGenerateContentToOpenAIChatCompletions = "gemini_generate_content_to_openai_chat_completions"
	AdvancedCustomConverterOpenAIChatCompletionsToGeminiGenerateContent = "openai_chat_completions_to_gemini_generate_content"
)

const (
	AdvancedCustomAuthTypeNone   = "none"
	AdvancedCustomAuthTypeHeader = "header"
	AdvancedCustomAuthTypeQuery  = "query"
)

type AdvancedCustomConfig struct {
	Routes []AdvancedCustomRoute `json:"advanced_routes,omitempty"`
}

type AdvancedCustomRoute struct {
	IncomingPath string                   `json:"incoming_path,omitempty"`
	UpstreamPath string                   `json:"upstream_path,omitempty"`
	Converter    string                   `json:"converter,omitempty"`
	Auth         *AdvancedCustomRouteAuth `json:"auth,omitempty"`
}

type AdvancedCustomRouteAuth struct {
	Type  string `json:"type,omitempty"`
	Name  string `json:"name,omitempty"`
	Value string `json:"value,omitempty"`
}

const advancedCustomModelPlaceholder = "{model}"

// MatchPath returns the first route whose IncomingPath matches requestPath.
// Matching mirrors the relay adaptor: exact match, {model} placeholder, and
// :generateContent <-> :streamGenerateContent equivalence.
func (c *AdvancedCustomConfig) MatchPath(requestPath string) (AdvancedCustomRoute, bool) {
	if c == nil {
		return AdvancedCustomRoute{}, false
	}
	for _, route := range c.Routes {
		if matchAdvancedCustomIncomingPath(strings.TrimSpace(route.IncomingPath), requestPath) {
			return route, true
		}
	}
	return AdvancedCustomRoute{}, false
}

// SupportsPath reports whether any route matches requestPath.
func (c *AdvancedCustomConfig) SupportsPath(requestPath string) bool {
	_, ok := c.MatchPath(requestPath)
	return ok
}

func matchAdvancedCustomIncomingPath(configuredPath string, requestPath string) bool {
	if matchAdvancedCustomIncomingPathTemplate(configuredPath, requestPath) {
		return true
	}
	if strings.Contains(configuredPath, ":generateContent") {
		streamPath := strings.Replace(configuredPath, ":generateContent", ":streamGenerateContent", 1)
		return matchAdvancedCustomIncomingPathTemplate(streamPath, requestPath)
	}
	return false
}

func matchAdvancedCustomIncomingPathTemplate(configuredPath string, requestPath string) bool {
	if !strings.Contains(configuredPath, advancedCustomModelPlaceholder) {
		return configuredPath == requestPath
	}

	parts := strings.Split(configuredPath, advancedCustomModelPlaceholder)
	if len(parts) != 2 {
		return false
	}
	if !strings.HasPrefix(requestPath, parts[0]) || !strings.HasSuffix(requestPath, parts[1]) {
		return false
	}

	model := strings.TrimSuffix(strings.TrimPrefix(requestPath, parts[0]), parts[1])
	return model != "" && !strings.Contains(model, "/")
}

func IsAdvancedCustomConverterAllowed(converter string) bool {
	switch converter {
	case AdvancedCustomConverterNone,
		AdvancedCustomConverterAnthropicMessagesToOpenAIChatCompletions,
		AdvancedCustomConverterOpenAIChatCompletionsToAnthropicMessages,
		AdvancedCustomConverterOpenAIChatCompletionsToOpenAIResponses,
		AdvancedCustomConverterOpenAIResponsesToOpenAIChatCompletions,
		AdvancedCustomConverterGeminiGenerateContentToOpenAIChatCompletions,
		AdvancedCustomConverterOpenAIChatCompletionsToGeminiGenerateContent:
		return true
	default:
		return false
	}
}

func (c *AdvancedCustomConfig) Validate() error {
	if c == nil {
		return fmt.Errorf("advanced_custom is required")
	}
	if len(c.Routes) == 0 {
		return fmt.Errorf("advanced_custom requires at least one route")
	}

	seenPaths := make(map[string]struct{}, len(c.Routes))
	for i := range c.Routes {
		route := c.Routes[i]
		route.IncomingPath = strings.TrimSpace(route.IncomingPath)
		upstreamPath := strings.TrimSpace(route.UpstreamPath)
		route.Converter = strings.TrimSpace(route.Converter)
		if route.Converter == "" {
			route.Converter = AdvancedCustomConverterNone
		}

		if route.IncomingPath == "" {
			return fmt.Errorf("advanced_custom.advanced_routes[%d].incoming_path is required", i)
		}
		if !strings.HasPrefix(route.IncomingPath, "/") {
			return fmt.Errorf("advanced_custom.advanced_routes[%d].incoming_path must start with /", i)
		}
		if strings.Contains(route.IncomingPath, "?") {
			return fmt.Errorf("advanced_custom.advanced_routes[%d].incoming_path must not include query", i)
		}
		if _, exists := seenPaths[route.IncomingPath]; exists {
			return fmt.Errorf("advanced_custom.advanced_routes[%d].incoming_path must be unique: %s", i, route.IncomingPath)
		}
		seenPaths[route.IncomingPath] = struct{}{}

		if upstreamPath == "" {
			return fmt.Errorf("advanced_custom.advanced_routes[%d].upstream_path is required", i)
		}
		if err := validateAdvancedCustomUpstreamTarget(i, upstreamPath); err != nil {
			return err
		}

		if !IsAdvancedCustomConverterAllowed(route.Converter) {
			return fmt.Errorf("advanced_custom.advanced_routes[%d].converter is not registered: %s", i, route.Converter)
		}
		if err := validateAdvancedCustomConverterPath(i, route.IncomingPath, route.Converter); err != nil {
			return err
		}
		if err := validateAdvancedCustomRouteAuth(i, route.Auth); err != nil {
			return err
		}
	}

	return nil
}

func validateAdvancedCustomUpstreamTarget(index int, upstreamPath string) error {
	if strings.HasPrefix(upstreamPath, "/") {
		if strings.HasPrefix(upstreamPath, "//") {
			return fmt.Errorf("advanced_custom.advanced_routes[%d].upstream_path must be a full URL or a path starting with /", index)
		}
		return nil
	}

	parsedURL, err := url.Parse(upstreamPath)
	if err != nil || parsedURL.Scheme == "" || parsedURL.Host == "" {
		return fmt.Errorf("advanced_custom.advanced_routes[%d].upstream_path must be a full URL or a path starting with /", index)
	}
	if !strings.EqualFold(parsedURL.Scheme, "http") && !strings.EqualFold(parsedURL.Scheme, "https") {
		return fmt.Errorf("advanced_custom.advanced_routes[%d].upstream_path must use http or https", index)
	}
	return nil
}

func validateAdvancedCustomConverterPath(index int, incomingPath string, converter string) error {
	switch converter {
	case AdvancedCustomConverterNone:
		return nil
	case AdvancedCustomConverterAnthropicMessagesToOpenAIChatCompletions:
		if incomingPath == "/v1/messages" {
			return nil
		}
	case AdvancedCustomConverterOpenAIChatCompletionsToAnthropicMessages,
		AdvancedCustomConverterOpenAIChatCompletionsToOpenAIResponses,
		AdvancedCustomConverterOpenAIChatCompletionsToGeminiGenerateContent:
		if incomingPath == "/v1/chat/completions" {
			return nil
		}
	case AdvancedCustomConverterOpenAIResponsesToOpenAIChatCompletions:
		if incomingPath == "/v1/responses" {
			return nil
		}
	case AdvancedCustomConverterGeminiGenerateContentToOpenAIChatCompletions:
		if strings.Contains(incomingPath, ":generateContent") || strings.Contains(incomingPath, ":streamGenerateContent") {
			return nil
		}
	}
	return fmt.Errorf("advanced_custom.advanced_routes[%d].converter does not match incoming_path: %s", index, converter)
}

func validateAdvancedCustomRouteAuth(index int, auth *AdvancedCustomRouteAuth) error {
	if auth == nil {
		return nil
	}
	authType := strings.TrimSpace(auth.Type)
	switch authType {
	case AdvancedCustomAuthTypeNone:
		return nil
	case AdvancedCustomAuthTypeHeader, AdvancedCustomAuthTypeQuery:
		if strings.TrimSpace(auth.Name) == "" {
			return fmt.Errorf("advanced_custom.advanced_routes[%d].auth.name is required", index)
		}
		if strings.TrimSpace(auth.Value) == "" {
			return fmt.Errorf("advanced_custom.advanced_routes[%d].auth.value is required", index)
		}
		return nil
	default:
		return fmt.Errorf("advanced_custom.advanced_routes[%d].auth.type is invalid: %s", index, auth.Type)
	}
}
