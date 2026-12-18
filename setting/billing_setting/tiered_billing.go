package billing_setting

import (
	"fmt"
	"math"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/samber/lo"
	"github.com/shopspring/decimal"
)

const (
	BillingModeRatio      = "ratio"
	BillingModeTieredExpr = "tiered_expr"
	BillingModeWan        = "wan"
	BillingModeHappyWan   = "happywan"
	BillingModeSeedance   = "seedance"
	BillingModeSeedream   = "seedream"
	BillingModeField      = "billing_mode"
	BillingExprField      = "billing_expr"
	WanConfigField        = "wan_config"
	HappyWanConfigField   = "happywan_config"
	SeedanceConfigField   = "seedance_config"
	SeedreamConfigField   = "seedream_config"
)

// BillingSetting is managed by config.GlobalConfig.Register.
// DB keys: billing_setting.billing_mode, billing_setting.billing_expr,
// billing_setting.wan_config, billing_setting.happywan_config,
// billing_setting.seedance_config, billing_setting.seedream_config
type BillingSetting struct {
	BillingMode map[string]string `json:"billing_mode"`
	BillingExpr map[string]string `json:"billing_expr"`
	// WanConfig / HappyWanConfig / SeedanceConfig / SeedreamConfig 的 value 为 JSON 字符串，
	// 读取时手动反序列化，与 BillingExpr 同构，避免 config 框架处理嵌套结构。
	WanConfig      map[string]string `json:"wan_config"`
	HappyWanConfig map[string]string `json:"happywan_config"`
	SeedanceConfig map[string]string `json:"seedance_config"`
	SeedreamConfig map[string]string `json:"seedream_config"`
	// PublicModelDiscounts 网站按模型折扣 (0,1]，1 = 不打折；键为精确模型名。
	// 用户按模型折扣优先，未配置的模型回落 PublicDiscount。DB 键 billing_setting.public_model_discounts。
	PublicModelDiscounts map[string]float64 `json:"public_model_discounts"`
	// PublicDiscount 旧版全站统一公开折扣 (0,1]，现仅作未配置按模型折扣时的回落，
	// 管理端保存按模型折扣后会将其重置为 1。DB 键 billing_setting.public_discount。
	PublicDiscount float64 `json:"public_discount"`
}

var billingSetting = BillingSetting{
	BillingMode:          make(map[string]string),
	BillingExpr:          make(map[string]string),
	WanConfig:            make(map[string]string),
	HappyWanConfig:       make(map[string]string),
	SeedanceConfig:       make(map[string]string),
	SeedreamConfig:       make(map[string]string),
	PublicModelDiscounts: make(map[string]float64),
	PublicDiscount:       1,
}

// HappyWanTierPrice 是 happywan 单模型单分辨率档的每秒单价（与按次 ModelPrice 同量纲）。
// Input=输入视频（参考视频）每秒单价，Output=生成视频每秒单价。
// 上游按 usage.input_video_duration / output_video_duration 分别计价，
// 两者单价可以不同；输入单价允许为 0（表示该档不计输入时长）。
type HappyWanTierPrice struct {
	Input  float64 `json:"input"`
	Output float64 `json:"output"`
}

// SeedanceResolutionPrice 是 seedance 单模型单分辨率档的单价（元/百万 token，
// 与硬编码 videoPriceTable 同量纲）。WithVideo=含视频输入，WithoutVideo=不含视频输入。
type SeedanceResolutionPrice struct {
	WithVideo    float64 `json:"with_video"`
	WithoutVideo float64 `json:"without_video"`
}

// SeedreamConfig 是 seedream 单模型的按张单价（单位跟随系统币种设置，
// 与按次 ModelPrice 同量纲，经 QuotaPerUnit 换算为额度）。
type SeedreamConfig struct {
	InputImagePrice  float64 `json:"input_image_price"`
	OutputImagePrice float64 `json:"output_image_price"`
}

func init() {
	config.GlobalConfig.Register("billing_setting", &billingSetting)
}

// ---------------------------------------------------------------------------
// Read accessors (hot path, must be fast)
// ---------------------------------------------------------------------------

func GetBillingMode(model string) string {
	if mode, ok := billingSetting.BillingMode[model]; ok {
		return mode
	}
	return BillingModeRatio
}

func GetBillingExpr(model string) (string, bool) {
	expr, ok := billingSetting.BillingExpr[model]
	return expr, ok
}

// GetWanConfig 返回模型 wan 按秒单价配置（key 为分辨率，已归一化为小写去空格，
// value 为每秒绝对单价，与按次 ModelPrice 同量纲）。未配置该模型或解析失败时返回 ok=false。
func GetWanConfig(model string) (map[string]float64, bool) {
	raw, ok := billingSetting.WanConfig[model]
	if !ok || raw == "" {
		return nil, false
	}
	var parsed map[string]float64
	if err := common.UnmarshalJsonStr(raw, &parsed); err != nil {
		common.SysError(fmt.Sprintf("billing_setting: parse wan_config for %q failed: %v", model, err))
		return nil, false
	}
	normalized := make(map[string]float64, len(parsed))
	for res, price := range parsed {
		key := strings.ToLower(strings.TrimSpace(res))
		if key == "" {
			continue
		}
		normalized[key] = price
	}
	if len(normalized) == 0 {
		return nil, false
	}
	return normalized, true
}

// GetWanTierPrice 返回模型指定分辨率档的每秒绝对单价（与按次 ModelPrice 同量纲，
// 经 QuotaPerUnit 换算为额度，再乘秒数与分组倍率）。不区分是否含视频输入。
// resolution 为空（用户未指定，走上游默认档）时返回已配置的最高档单价作为预扣兜底，
// 结算时按响应分辨率重算。未配置该模型、所请求分辨率不在配置内或对应档单价无效（<=0）
// 时返回 ok=false（即该档不支持）。
func GetWanTierPrice(model, resolution string) (float64, bool) {
	cfg, ok := GetWanConfig(model)
	if !ok {
		return 0, false
	}
	res := strings.ToLower(strings.TrimSpace(resolution))
	if res != "" {
		if price, found := cfg[res]; found && price > 0 {
			return price, true
		}
		return 0, false
	}
	maxPrice := 0.0
	for _, price := range cfg {
		if price > maxPrice {
			maxPrice = price
		}
	}
	if maxPrice <= 0 {
		return 0, false
	}
	return maxPrice, true
}

// happyWanHDRResolutionKey 是 happywan 4K HDR 输出档的键名；上游只在 resolution=4K
// 且 parameters.dynamic_range=hdr 时输出 HDR，对应独立价档。
const happyWanHDRResolutionKey = "4k-hdr"

// GetHappyWanConfig 返回模型 happywan 按秒单价配置（key 为分辨率档，已归一化为小写去空格，
// value 为 {input, output} 每秒绝对单价，与按次 ModelPrice 同量纲）。
// 未配置该模型或解析失败时返回 ok=false。
func GetHappyWanConfig(model string) (map[string]HappyWanTierPrice, bool) {
	raw, ok := billingSetting.HappyWanConfig[model]
	if !ok || raw == "" {
		return nil, false
	}
	var parsed map[string]HappyWanTierPrice
	if err := common.UnmarshalJsonStr(raw, &parsed); err != nil {
		common.SysError(fmt.Sprintf("billing_setting: parse happywan_config for %q failed: %v", model, err))
		return nil, false
	}
	normalized := make(map[string]HappyWanTierPrice, len(parsed))
	for res, tier := range parsed {
		key := strings.ToLower(strings.TrimSpace(res))
		if key == "" {
			continue
		}
		// 输入单价允许为 0（不计输入时长），但负数/NaN/Inf 属于配置错误，按 0 处理。
		if tier.Input < 0 || math.IsNaN(tier.Input) || math.IsInf(tier.Input, 0) {
			tier.Input = 0
		}
		if math.IsNaN(tier.Output) || math.IsInf(tier.Output, 0) {
			tier.Output = 0
		}
		normalized[key] = tier
	}
	if len(normalized) == 0 {
		return nil, false
	}
	return normalized, true
}

// GetHappyWanTierPrice 返回模型指定分辨率档的输入/输出每秒绝对单价（与按次 ModelPrice
// 同量纲，经 QuotaPerUnit 换算为额度，再乘秒数与分组倍率）。
// resolution 为空（用户未指定，走上游默认档）时返回已配置的最高输出档作预扣兜底，
// 结算时按响应分辨率重算。4K HDR 档未单独配置时回落到 4K 档。
// 未配置该模型、所请求分辨率不在配置内或对应档输出单价无效（<=0）时返回 ok=false
// （即该档不支持）；输入单价为 0 仍然有效。
func GetHappyWanTierPrice(model, resolution string) (HappyWanTierPrice, bool) {
	cfg, ok := GetHappyWanConfig(model)
	if !ok {
		return HappyWanTierPrice{}, false
	}
	res := strings.ToLower(strings.TrimSpace(resolution))
	if res != "" {
		tier, found := cfg[res]
		if !found && res == happyWanHDRResolutionKey {
			tier, found = cfg["4k"]
		}
		if !found || tier.Output <= 0 {
			return HappyWanTierPrice{}, false
		}
		return tier, true
	}
	var best HappyWanTierPrice
	for _, tier := range cfg {
		if tier.Output > best.Output {
			best = tier
		}
	}
	if best.Output <= 0 {
		return HappyWanTierPrice{}, false
	}
	return best, true
}

// GetSeedanceConfig 返回模型 seedance 分辨率单价配置（key 为分辨率，已归一化为小写去空格）。
// 未配置该模型或解析失败时返回 ok=false，调用方据此回退硬编码单价表。
func GetSeedanceConfig(model string) (map[string]SeedanceResolutionPrice, bool) {
	raw, ok := billingSetting.SeedanceConfig[model]
	if !ok || raw == "" {
		return nil, false
	}
	var parsed map[string]SeedanceResolutionPrice
	if err := common.UnmarshalJsonStr(raw, &parsed); err != nil {
		common.SysError(fmt.Sprintf("billing_setting: parse seedance_config for %q failed: %v", model, err))
		return nil, false
	}
	normalized := make(map[string]SeedanceResolutionPrice, len(parsed))
	for res, price := range parsed {
		key := strings.ToLower(strings.TrimSpace(res))
		if key == "" {
			continue
		}
		normalized[key] = price
	}
	if len(normalized) == 0 {
		return nil, false
	}
	return normalized, true
}

// GetSeedanceTierPrice 返回模型指定分辨率档（含/不含视频输入）的每百万 token 绝对单价，
// 单位与硬编码 videoPriceTable 同量纲。档价即最终计费单价（合成 modelRatio = 档价/2 后
// 走既有 token 计费公式），不再依赖基准档与 ModelRatio。
// resolution 为空（用户未指定，走上游默认档）时返回该「含/不含视频」变体下已配置的最高
// 档单价作为预扣兜底，结算时按响应分辨率重算。未配置该模型、所请求分辨率不在配置内或
// 对应档单价无效（<=0）时返回 ok=false。
func GetSeedanceTierPrice(model, resolution string, hasVideo bool) (float64, bool) {
	cfg, ok := GetSeedanceConfig(model)
	if !ok {
		return 0, false
	}
	pick := func(tier SeedanceResolutionPrice) float64 {
		if hasVideo {
			return tier.WithVideo
		}
		return tier.WithoutVideo
	}
	res := strings.ToLower(strings.TrimSpace(resolution))
	if res != "" {
		tier, found := cfg[res]
		if !found {
			return 0, false
		}
		if price := pick(tier); price > 0 {
			return price, true
		}
		return 0, false
	}
	maxPrice := 0.0
	for _, tier := range cfg {
		if price := pick(tier); price > maxPrice {
			maxPrice = price
		}
	}
	if maxPrice <= 0 {
		return 0, false
	}
	return maxPrice, true
}

// GetSeedreamConfig 返回模型 seedream 按张单价配置；未配置该模型或解析失败时返回 ok=false。
func GetSeedreamConfig(model string) (SeedreamConfig, bool) {
	raw, ok := billingSetting.SeedreamConfig[model]
	if !ok || raw == "" {
		return SeedreamConfig{}, false
	}
	var parsed SeedreamConfig
	if err := common.UnmarshalJsonStr(raw, &parsed); err != nil {
		common.SysError(fmt.Sprintf("billing_setting: parse seedream_config for %q failed: %v", model, err))
		return SeedreamConfig{}, false
	}
	return parsed, true
}

// ComputeSeedreamQuota 按张计费：
//
//	(inputImages × InputImagePrice + generatedImages × OutputImagePrice) × QuotaPerUnit × groupRatio
//
// 单价单位与按次 ModelPrice 一致。图张数无论来自请求估算还是上游 usage，都先钳制到
// [0, dto.MaxImageN]，防止上游上报的异常张数把额度算成溢出/负数；额度换算经
// common.QuotaFromDecimalChecked 饱和，返回的 clamp 供调用方审计。模型未配置 seedream
// 单价时返回 ok=false，调用方据此回退常规计费。
func ComputeSeedreamQuota(model string, inputImages, generatedImages int, groupRatio float64) (int, *common.QuotaClamp, bool) {
	cfg, ok := GetSeedreamConfig(model)
	if !ok {
		return 0, nil, false
	}
	in := min(max(inputImages, 0), dto.MaxImageN)
	out := min(max(generatedImages, 0), dto.MaxImageN)
	quotaDecimal := decimal.NewFromFloat(cfg.InputImagePrice).Mul(decimal.NewFromInt(int64(in))).
		Add(decimal.NewFromFloat(cfg.OutputImagePrice).Mul(decimal.NewFromInt(int64(out)))).
		Mul(decimal.NewFromFloat(common.QuotaPerUnit)).
		Mul(decimal.NewFromFloat(groupRatio))
	quota, clamp := common.QuotaFromDecimalChecked(quotaDecimal)
	return quota, clamp, true
}

func GetBillingModeCopy() map[string]string {
	return lo.Assign(billingSetting.BillingMode)
}

func GetBillingExprCopy() map[string]string {
	return lo.Assign(billingSetting.BillingExpr)
}

func GetWanConfigCopy() map[string]string {
	return lo.Assign(billingSetting.WanConfig)
}

func GetHappyWanConfigCopy() map[string]string {
	return lo.Assign(billingSetting.HappyWanConfig)
}

func GetSeedanceConfigCopy() map[string]string {
	return lo.Assign(billingSetting.SeedanceConfig)
}

func GetSeedreamConfigCopy() map[string]string {
	return lo.Assign(billingSetting.SeedreamConfig)
}

func GetPricingSyncData(base map[string]any) map[string]any {
	extra := make(map[string]any, 5)
	if modes := GetBillingModeCopy(); len(modes) > 0 {
		extra[BillingModeField] = modes
	}
	if exprs := GetBillingExprCopy(); len(exprs) > 0 {
		extra[BillingExprField] = exprs
	}
	if cfg := GetWanConfigCopy(); len(cfg) > 0 {
		extra[WanConfigField] = cfg
	}
	if cfg := GetHappyWanConfigCopy(); len(cfg) > 0 {
		extra[HappyWanConfigField] = cfg
	}
	if cfg := GetSeedanceConfigCopy(); len(cfg) > 0 {
		extra[SeedanceConfigField] = cfg
	}
	if cfg := GetSeedreamConfigCopy(); len(cfg) > 0 {
		extra[SeedreamConfigField] = cfg
	}
	return lo.Assign(base, extra)
}

// ---------------------------------------------------------------------------
// Smoke test (called externally for validation before save)
// ---------------------------------------------------------------------------

func SmokeTestExpr(exprStr string) error {
	return smokeTestExpr(exprStr)
}

func smokeTestExpr(exprStr string) error {
	vectors := []billingexpr.TokenParams{
		{P: 0, C: 0, Len: 0},
		{P: 1000, C: 1000, Len: 1000},
		{P: 100000, C: 100000, Len: 100000},
		{P: 1000000, C: 1000000, Len: 1000000},
	}
	requests := []billingexpr.RequestInput{
		{},
		{
			Headers: map[string]string{
				"anthropic-beta": "fast-mode-2026-02-01",
			},
			Body: []byte(`{"service_tier":"fast","stream_options":{"include_usage":true},"messages":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21]}`),
		},
	}

	for _, v := range vectors {
		for _, request := range requests {
			result, _, err := billingexpr.RunExprWithRequest(exprStr, v, request)
			if err != nil {
				return fmt.Errorf("vector {p=%g, c=%g}: run failed: %w", v.P, v.C, err)
			}
			if result < 0 {
				return fmt.Errorf("vector {p=%g, c=%g}: result %f < 0", v.P, v.C, result)
			}
		}
	}
	return nil
}
