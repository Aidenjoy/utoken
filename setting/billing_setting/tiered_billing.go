package billing_setting

import (
	"fmt"
	"maps"
	"math"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/samber/lo"
	"github.com/shopspring/decimal"
)

const (
	BillingModeRatio      = "ratio"
	BillingModeTieredExpr = "tiered_expr"
	BillingModeWan        = "wan"
	BillingModeSeedance   = "seedance"
	BillingModeSeedream   = "seedream"
	BillingModeField      = "billing_mode"
	BillingExprField      = "billing_expr"
	WanConfigField        = "wan_config"
	SeedanceConfigField   = "seedance_config"
	SeedreamConfigField   = "seedream_config"

	PluginBillingExprOption = "billing_setting.plugin_billing_expr"
	maxTaskExprSmokeTests   = 64
)

// BillingSetting is managed by config.GlobalConfig.Register.
// DB keys: billing_setting.billing_mode, billing_setting.billing_expr,
// billing_setting.wan_config, billing_setting.seedance_config, billing_setting.seedream_config,
// billing_setting.plugin_billing_expr
type BillingSetting struct {
	BillingMode       map[string]string `json:"billing_mode"`
	BillingExpr       map[string]string `json:"billing_expr"`
	PluginBillingExpr map[string]string `json:"plugin_billing_expr"`
	// WanConfig / SeedanceConfig / SeedreamConfig 的 value 为 JSON 字符串，读取时手动反序列化，
	// 与 BillingExpr 同构，避免 config 框架处理嵌套结构。
	WanConfig      map[string]string `json:"wan_config"`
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
	PluginBillingExpr:    make(map[string]string),
	WanConfig:            make(map[string]string),
	SeedanceConfig:       make(map[string]string),
	SeedreamConfig:       make(map[string]string),
	PublicModelDiscounts: make(map[string]float64),
	PublicDiscount:       1,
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
	if _, ok := builtinBillingExpr[model]; ok {
		// Existing administrator-configured legacy prices take precedence over
		// a newly introduced built-in expression unless a mode was explicit.
		if ratio_setting.HasConfiguredModelRatio(model) {
			return BillingModeRatio
		}
		if _, configured := ratio_setting.GetModelPrice(model, false); configured {
			return BillingModeRatio
		}
		return BillingModeTieredExpr
	}
	return BillingModeRatio
}

func GetBillingExpr(model string) (string, bool) {
	if expr, ok := billingSetting.BillingExpr[model]; ok {
		return expr, true
	}
	if GetBillingMode(model) == BillingModeTieredExpr {
		expr, ok := builtinBillingExpr[model]
		return expr, ok
	}
	return "", false
}

func GetBuiltinBillingExpr(model string) (string, bool) {
	expression, ok := builtinBillingExpr[model]
	return expression, ok
}

func PluginBillingExprKey(pluginKey, model string) string {
	return pluginKey + "::" + model
}

func SplitPluginBillingExprKey(key string) (plugin, model string, ok bool) {
	plugin, model, ok = strings.Cut(key, "::")
	if !ok || !jsplugin.ValidPluginKey(plugin) || strings.TrimSpace(model) == "" {
		return "", "", false
	}
	return plugin, model, true
}

func GetPluginBillingExprCopy() map[string]string {
	return maps.Clone(billingSetting.PluginBillingExpr)
}

func GetPluginBillingExpr(pluginKey, model string) (string, bool) {
	expression, ok := billingSetting.PluginBillingExpr[PluginBillingExprKey(pluginKey, model)]
	return expression, ok
}

// ResolveTaskBillingExpr selects the executing plugin's override before the
// model expression, retaining the model alias fallback and explicit modes.
// overridden reports that the expression is the plugin's own price.
func ResolveTaskBillingExpr(pluginKey, model, mappedModel string) (expression string, overridden, ok bool) {
	if pluginKey != "" {
		if expr, found := GetPluginBillingExpr(pluginKey, model); found {
			return expr, true, true
		}
		if mappedModel != "" && mappedModel != model {
			if expr, found := GetPluginBillingExpr(pluginKey, mappedModel); found {
				return expr, true, true
			}
		}
	}
	if GetBillingMode(model) == BillingModeTieredExpr {
		expression, ok = GetBillingExpr(model)
		return expression, false, ok
	}
	if mappedModel != "" && mappedModel != model && GetBillingMode(mappedModel) == BillingModeTieredExpr {
		expression, ok = GetBillingExpr(mappedModel)
		return expression, false, ok && strings.TrimSpace(expression) != ""
	}
	return "", false, false
}

// TaskExprCompatible checks the schema contract even for usage references in
// branches that the current request would not evaluate. Chat request
// quantities never price a task: tasks have none, so token counts would read 0
// and image_count 1.
func TaskExprCompatible(expression string, schema map[string]jsplugin.UsageFieldSchema) bool {
	if strings.TrimSpace(expression) == "" {
		return false
	}
	if _, err := billingexpr.CompileFromCache(expression); err != nil {
		return false
	}
	for key := range billingexpr.UsedUsageKeys(expression) {
		if _, exists := schema[key]; !exists {
			return false
		}
	}
	return !billingexpr.UsesFixedPricing(expression) && !billingexpr.UsesChatQuantities(expression)
}

// TaskPriceExpr reports whether expression can be a plugin's task price. An
// expression reading chat request quantities cannot. A plugin's own price
// always is one; a model-level expression without u() is the chat price of a
// model the plugin also relays, so that plugin's tasks need their own price.
func TaskPriceExpr(expression string, overridden, relaysModel bool) bool {
	if billingexpr.UsesChatQuantities(expression) {
		return false
	}
	return overridden || !relaysModel || billingexpr.UsedVars(expression)["u"]
}

func GetBuiltinBillingExprCopy() map[string]string {
	return lo.Assign(builtinBillingExpr)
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
func ComputeSeedreamQuota(model string, inputImages, generatedImages int, groupRatio float64) (int64, *common.QuotaClamp, bool) {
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
	modes := lo.Assign(billingSetting.BillingMode)
	for model := range builtinBillingExpr {
		if _, configured := modes[model]; !configured && GetBillingMode(model) == BillingModeTieredExpr {
			modes[model] = BillingModeTieredExpr
		}
	}
	return modes
}

func GetBillingExprCopy() map[string]string {
	expressions := lo.Assign(billingSetting.BillingExpr)
	for model := range builtinBillingExpr {
		if _, configured := expressions[model]; configured {
			continue
		}
		if expression, ok := GetBillingExpr(model); ok {
			expressions[model] = expression
		}
	}
	return expressions
}

func GetWanConfigCopy() map[string]string {
	return lo.Assign(billingSetting.WanConfig)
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
	if _, err := billingexpr.CompileFromCache(exprStr); err != nil {
		return err
	}
	usageKeys := billingexpr.UsedUsageKeys(exprStr)
	if len(usageKeys) > 0 {
		sortedKeys := make([]string, 0, len(usageKeys))
		for key := range usageKeys {
			sortedKeys = append(sortedKeys, key)
		}
		sort.Strings(sortedKeys)
		return fmt.Errorf("expression references usage keys %v but the model has no task plugin usage schema", sortedKeys)
	}

	vectors := []billingexpr.TokenParams{
		{P: 0, C: 0, Len: 0},
		{P: 1000, C: 1000, Len: 1000},
		{P: 100000, C: 100000, Len: 100000},
		{P: 1000000, C: 1000000, Len: 1000000},
		{P: 300, C: 100, Len: 1000, CR: 100, Img: 400, ImgCR: 200},
		{P: 800, C: 50, Len: 1000, AI: 200, AO: 50},
		{Len: math.MaxInt32, ImgCR: math.MaxInt32},
	}

	for _, v := range vectors {
		for _, request := range billingExprSmokeRequests() {
			result, _, err := billingexpr.RunExprWithRequest(exprStr, v, request)
			if err != nil {
				return fmt.Errorf("vector {p=%g, c=%g}: run failed: %w", v.P, v.C, err)
			}
			if math.IsNaN(result) || math.IsInf(result, 0) || result < 0 {
				return fmt.Errorf("vector {p=%g, c=%g}: result must be finite and non-negative, got %f", v.P, v.C, result)
			}
		}
	}
	return nil
}

// SmokeTestTaskExpr validates a task usage expression against the usage facts
// declared by its plugin. Literal u() keys must be declared; dynamic calls are
// still exercised by the generated runtime vectors when possible.
func SmokeTestTaskExpr(exprStr string, schema map[string]jsplugin.UsageFieldSchema) error {
	if _, err := billingexpr.CompileFromCache(exprStr); err != nil {
		return err
	}
	if billingexpr.UsesFixedPricing(exprStr) {
		return fmt.Errorf("fixed pricing is not supported for task usage expressions")
	}
	if billingexpr.UsesChatQuantities(exprStr) {
		return fmt.Errorf("task usage expressions cannot read chat request quantities such as token counts or image_count")
	}
	for key := range billingexpr.UsedUsageKeys(exprStr) {
		if _, declared := schema[key]; !declared {
			return fmt.Errorf("usage key %q is not declared by the task plugin", key)
		}
	}

	for _, usage := range taskUsageSmokeVectors(schema) {
		for _, request := range billingExprSmokeRequests() {
			request.Usage = usage
			result, _, err := billingexpr.RunExprWithRequest(exprStr, billingexpr.TokenParams{}, request)
			if err != nil {
				return fmt.Errorf("usage vector %v: run failed: %w", usage, err)
			}
			if math.IsNaN(result) || math.IsInf(result, 0) || result < 0 {
				return fmt.Errorf("usage vector %v: result must be finite and non-negative, got %f", usage, result)
			}
		}
	}
	return nil
}

type usageSmokeDimension struct {
	name   string
	values []any
}

func taskUsageSmokeVectors(schema map[string]jsplugin.UsageFieldSchema) []map[string]any {
	names := make([]string, 0, len(schema))
	for name := range schema {
		names = append(names, name)
	}
	sort.Strings(names)

	dimensions := make([]usageSmokeDimension, 0, len(names))
	for _, name := range names {
		field := schema[name]
		if len(field.Enum) > 0 {
			values := make([]any, len(field.Enum))
			for index, value := range field.Enum {
				values[index] = value
			}
			dimensions = append(dimensions, usageSmokeDimension{name: name, values: values})
			continue
		}
		if field.Type == "boolean" {
			dimensions = append(dimensions, usageSmokeDimension{name: name, values: []any{false, true}})
			continue
		}
		var limit int64 = common.MaxTaskDurationSeconds
		if field.Unit == "count" {
			limit = dto.MaxImageN
		}
		if field.Unit == "token" || field.Unit == "credit" {
			limit = common.MaxQuota
		}
		dimensions = append(dimensions, usageSmokeDimension{
			name:   name,
			values: []any{float64(0), float64(1), float64(limit)},
		})
	}

	if usageSmokeCombinationCount(dimensions, maxTaskExprSmokeTests) > maxTaskExprSmokeTests {
		for index := range dimensions {
			field := schema[dimensions[index].name]
			if len(field.Enum) <= 2 {
				continue
			}
			dimensions[index].values = []any{field.Enum[0], field.Enum[len(field.Enum)-1]}
		}
	}

	vectors := make([]map[string]any, 0, maxTaskExprSmokeTests)
	var appendVectors func(int, map[string]any)
	appendVectors = func(index int, current map[string]any) {
		if len(vectors) >= maxTaskExprSmokeTests {
			return
		}
		if index == len(dimensions) {
			vector := make(map[string]any, len(current))
			maps.Copy(vector, current)
			vectors = append(vectors, vector)
			return
		}
		for _, value := range dimensions[index].values {
			current[dimensions[index].name] = value
			appendVectors(index+1, current)
		}
		delete(current, dimensions[index].name)
	}
	appendVectors(0, make(map[string]any, len(dimensions)))

	combinationCount := usageSmokeCombinationCount(dimensions, maxTaskExprSmokeTests)
	if combinationCount > maxTaskExprSmokeTests && len(vectors) > 0 {
		last := make(map[string]any, len(dimensions))
		for _, dimension := range dimensions {
			last[dimension.name] = dimension.values[len(dimension.values)-1]
		}
		vectors[len(vectors)-1] = last
	}
	return vectors
}

func usageSmokeCombinationCount(dimensions []usageSmokeDimension, stopAfter int) int {
	count := 1
	for _, dimension := range dimensions {
		if len(dimension.values) == 0 {
			return 0
		}
		if count > stopAfter/len(dimension.values) {
			return stopAfter + 1
		}
		count *= len(dimension.values)
	}
	return count
}

func billingExprSmokeRequests() []billingexpr.RequestInput {
	return []billingexpr.RequestInput{
		{},
		{
			Headers: map[string]string{
				"anthropic-beta": "fast-mode-2026-02-01",
			},
			Body: []byte(`{"service_tier":"fast","stream_options":{"include_usage":true},"messages":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21]}`),
		},
	}
}
