package helper

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

func modelPriceNotConfiguredError(modelName string, userId int) error {
	if model.IsAdmin(userId) {
		return fmt.Errorf(
			"模型 %s 的价格未配置。请前往「系统设置 → 运营设置」开启自用模式，或在「系统设置 → 分组与模型定价设置」中为该模型配置价格；"+
				"Model %s price not configured. Go to System Settings → Operation Settings to enable self-use mode, or configure the model price in System Settings → Group & Model Pricing.",
			modelName, modelName,
		)
	}
	return fmt.Errorf(
		"模型 %s 的价格尚未由管理员配置，暂时无法使用，请联系站点管理员开启该模型；"+
			"Model %s has not been priced by the administrator yet. Please contact the site administrator to enable this model.",
		modelName, modelName,
	)
}

// https://docs.claude.com/en/docs/build-with-claude/prompt-caching#1-hour-cache-duration
const claudeCacheCreation1hMultiplier = 6 / 3.75

// defaultTieredPreConsumeMaxTokens is the fallback completion-token estimate
// used for tiered expression pre-consume when the client omits max_tokens, so
// the pre-consumed quota still reflects a plausible output cost in paid groups.
const defaultTieredPreConsumeMaxTokens = 8192

// HandleGroupRatio checks for "auto_group" in the context and updates the group ratio and relayInfo.UsingGroup if present
func HandleGroupRatio(ctx *gin.Context, relayInfo *relaycommon.RelayInfo) types.GroupRatioInfo {
	groupRatioInfo := types.GroupRatioInfo{
		GroupRatio:        1.0, // default ratio
		GroupSpecialRatio: -1,
	}

	// check auto group
	autoGroup, exists := ctx.Get("auto_group")
	if exists {
		logger.LogDebug(ctx, "final group: %s", autoGroup)
		relayInfo.UsingGroup = autoGroup.(string)
	}

	// check user group special ratio
	userGroupRatio, ok := ratio_setting.GetGroupGroupRatio(relayInfo.UserGroup, relayInfo.UsingGroup)
	if ok {
		// user group special ratio
		groupRatioInfo.GroupSpecialRatio = userGroupRatio
		groupRatioInfo.GroupRatio = userGroupRatio
		groupRatioInfo.HasSpecialRatio = true
	} else {
		// normal group ratio
		groupRatioInfo.GroupRatio = ratio_setting.GetGroupRatio(relayInfo.UsingGroup)
	}

	return groupRatioInfo
}

func ModelPriceHelper(c *gin.Context, info *relaycommon.RelayInfo, promptTokens int, meta *types.TokenCountMeta) (types.PriceData, error) {
	modelPrice, usePrice := ratio_setting.GetModelPrice(info.OriginModelName, false)

	groupRatioInfo := HandleGroupRatio(c, info)

	// Check if this model uses tiered_expr billing
	if billing_setting.GetBillingMode(info.OriginModelName) == billing_setting.BillingModeTieredExpr {
		return modelPriceHelperTiered(c, info, promptTokens, meta, groupRatioInfo)
	}

	// seedream：同步图片按张计费，用请求侧估算预扣（输出≈n，输入≈参考图张数），
	// 响应后由 service.calculateTextQuotaSummary 按上游 usage 的真实张数差额结算。
	if billing_setting.GetBillingMode(info.OriginModelName) == billing_setting.BillingModeSeedream {
		return modelPriceHelperSeedream(c, info, groupRatioInfo)
	}

	var preConsumedQuota int
	var modelRatio float64
	var completionRatio float64
	var cacheRatio float64
	var imageRatio float64
	var cacheCreationRatio float64
	var cacheCreationRatio5m float64
	var cacheCreationRatio1h float64
	var audioRatio float64
	var audioCompletionRatio float64
	var freeModel bool
	if !usePrice {
		preConsumedTokens := common.Max(promptTokens, common.PreConsumedQuota)
		if meta.MaxTokens != 0 {
			preConsumedTokens += meta.MaxTokens
		}
		var success bool
		var matchName string
		modelRatio, success, matchName = ratio_setting.GetModelRatio(info.OriginModelName)
		if !success {
			acceptUnsetRatio := false
			if info.UserSetting.AcceptUnsetRatioModel {
				acceptUnsetRatio = true
			}
			if !acceptUnsetRatio {
				return types.PriceData{}, modelPriceNotConfiguredError(matchName, info.UserId)
			}
		}
		completionRatio = ratio_setting.GetCompletionRatio(info.OriginModelName)
		cacheRatio, _ = ratio_setting.GetCacheRatio(info.OriginModelName)
		cacheCreationRatio, _ = ratio_setting.GetCreateCacheRatio(info.OriginModelName)
		cacheCreationRatio5m = cacheCreationRatio
		// 固定1h和5min缓存写入价格的比例
		cacheCreationRatio1h = cacheCreationRatio * claudeCacheCreation1hMultiplier
		imageRatio, _ = ratio_setting.GetImageRatio(info.OriginModelName)
		audioRatio = ratio_setting.GetAudioRatio(info.OriginModelName)
		audioCompletionRatio = ratio_setting.GetAudioCompletionRatio(info.OriginModelName)
		ratio := modelRatio * groupRatioInfo.GroupRatio
		preConsumedQuota = common.QuotaFromFloat(float64(preConsumedTokens) * ratio)
	} else {
		if meta.ImagePriceRatio != 0 {
			modelPrice = modelPrice * meta.ImagePriceRatio
		}
		preConsumedQuota = common.QuotaFromFloat(modelPrice * common.QuotaPerUnit * groupRatioInfo.GroupRatio)
	}

	// 用户按模型折扣：预扣与结算同比例下调，避免余额刚好够用的用户被超额冻结。
	preConsumedQuota = common.ApplyModelDiscount(preConsumedQuota, info.ModelDiscountRatio())

	// check if free model pre-consume is disabled
	if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
		// if model price or ratio is 0, do not pre-consume quota
		if groupRatioInfo.GroupRatio == 0 {
			preConsumedQuota = 0
			freeModel = true
		} else if usePrice {
			if modelPrice == 0 {
				preConsumedQuota = 0
				freeModel = true
			}
		} else {
			if modelRatio == 0 {
				preConsumedQuota = 0
				freeModel = true
			}
		}
	}

	priceData := types.PriceData{
		FreeModel:            freeModel,
		ModelPrice:           modelPrice,
		ModelRatio:           modelRatio,
		CompletionRatio:      completionRatio,
		GroupRatioInfo:       groupRatioInfo,
		UsePrice:             usePrice,
		CacheRatio:           cacheRatio,
		ImageRatio:           imageRatio,
		AudioRatio:           audioRatio,
		AudioCompletionRatio: audioCompletionRatio,
		CacheCreationRatio:   cacheCreationRatio,
		CacheCreation5mRatio: cacheCreationRatio5m,
		CacheCreation1hRatio: cacheCreationRatio1h,
		QuotaToPreConsume:    preConsumedQuota,
	}

	if common.DebugEnabled {
		logger.LogDebug(c, "model_price_helper result: %s", priceData.ToSetting())
	}
	info.PriceData = priceData
	return priceData, nil
}

// ModelPriceHelperPerCall 按次/按量计费的 PriceHelper (MJ、Task)
func ModelPriceHelperPerCall(c *gin.Context, info *relaycommon.RelayInfo) (types.PriceData, error) {
	groupRatioInfo := HandleGroupRatio(c, info)

	// wan 绝对单价模式：管理员按分辨率档配置了每秒单价（wan_config）时，档价即
	// 每秒实际单价（与按次 ModelPrice 同量纲），基础额度按 1 秒计，提交侧由适配器
	// EstimateBilling 注入 seconds 倍率乘上真实秒数；分辨率未指定时取已配置最高档价
	// 作预扣兜底，结算时按响应分辨率与真实时长重算。未配置档价的模型落入下方常规
	// ModelPrice/ModelRatio 逻辑。
	// UsePrice 必须为 false（对齐 seedance）：true 会被控制器标为 PerCallBilling，
	// 轮询结算据此跳过差额结算，最终扣费将永远停在预扣的预估秒数（如 5 秒），
	// 无法按上游真实 usage.duration（输入+输出总时长）重算。
	if billing_setting.GetBillingMode(info.OriginModelName) == billing_setting.BillingModeWan {
		if tierPrice, ok := billing_setting.GetWanTierPrice(info.OriginModelName, info.WanResolution); ok {
			quota := common.QuotaFromFloat(tierPrice * common.QuotaPerUnit * groupRatioInfo.GroupRatio)
			freeModel := false
			if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
				if groupRatioInfo.GroupRatio == 0 {
					quota = 0
					freeModel = true
				}
			}
			return types.PriceData{
				FreeModel:      freeModel,
				ModelPrice:     tierPrice,
				UsePrice:       false,
				Quota:          quota,
				GroupRatioInfo: groupRatioInfo,
			}, nil
		}
	}

	// happywan 绝对单价模式：与 wan 同构，但每档分辨率有输入/输出两个每秒单价。
	// 提交时输入视频时长未知，预扣按输出档价 × 1 秒计（提交侧由适配器注入 seconds 倍率），
	// 终态由 AdjustBillingOnComplete 按上游 usage.input_video_duration /
	// output_video_duration 分别计价后差额结算。输入单价允许为 0。
	if billing_setting.GetBillingMode(info.OriginModelName) == billing_setting.BillingModeHappyWan {
		if tier, ok := billing_setting.GetHappyWanTierPrice(info.OriginModelName, info.WanResolution); ok {
			quota := common.QuotaFromFloat(tier.Output * common.QuotaPerUnit * groupRatioInfo.GroupRatio)
			freeModel := false
			if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
				if groupRatioInfo.GroupRatio == 0 {
					quota = 0
					freeModel = true
				}
			}
			return types.PriceData{
				FreeModel:      freeModel,
				ModelPrice:     tier.Output,
				UsePrice:       false,
				Quota:          quota,
				GroupRatioInfo: groupRatioInfo,
			}, nil
		}
	}

	// seedance 绝对单价模式：管理员配置了分辨率档单价（seedance_config）时，档价即每
	// 百万 token 实际单价，按档价/2 合成模型倍率后沿用既有按量计费公式，无需再配置
	// ModelRatio。分辨率未指定时取该「含/不含视频」变体最高档价作预扣兜底，结算时按
	// 响应分辨率重算。未配置档价的 legacy 模型落入下方常规 ModelPrice/ModelRatio 逻辑。
	if billing_setting.GetBillingMode(info.OriginModelName) == billing_setting.BillingModeSeedance {
		if tierPrice, ok := billing_setting.GetSeedanceTierPrice(info.OriginModelName, info.SeedanceResolution, info.HasVideoInput); ok {
			modelRatio := tierPrice / 2
			// 按量计费：以模型倍率的一半作为预扣额度
			quota := common.QuotaFromFloat(modelRatio / 2 * common.QuotaPerUnit * groupRatioInfo.GroupRatio)
			freeModel := false
			if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
				if groupRatioInfo.GroupRatio == 0 {
					quota = 0
					freeModel = true
				}
			}
			return types.PriceData{
				FreeModel:      freeModel,
				ModelPrice:     -1,
				ModelRatio:     modelRatio,
				UsePrice:       false,
				Quota:          quota,
				GroupRatioInfo: groupRatioInfo,
			}, nil
		}
	}

	modelPrice, success := ratio_setting.GetModelPrice(info.OriginModelName, true)
	usePrice := success
	var modelRatio float64

	if !success {
		defaultPrice, ok := ratio_setting.GetDefaultModelPriceMap()[info.OriginModelName]
		if ok {
			modelPrice = defaultPrice
			usePrice = true
		} else {
			var ratioSuccess bool
			var matchName string
			modelRatio, ratioSuccess, matchName = ratio_setting.GetModelRatio(info.OriginModelName)
			acceptUnsetRatio := false
			if info.UserSetting.AcceptUnsetRatioModel {
				acceptUnsetRatio = true
			}
			if !ratioSuccess && !acceptUnsetRatio {
				return types.PriceData{}, modelPriceNotConfiguredError(matchName, info.UserId)
			}
		}
	}

	var quota int
	freeModel := false

	if usePrice {
		quota = common.QuotaFromFloat(modelPrice * common.QuotaPerUnit * groupRatioInfo.GroupRatio)
		if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
			if groupRatioInfo.GroupRatio == 0 || modelPrice == 0 {
				quota = 0
				freeModel = true
			}
		}
	} else {
		// 按量计费：以模型倍率的一半作为预扣额度
		quota = common.QuotaFromFloat(modelRatio / 2 * common.QuotaPerUnit * groupRatioInfo.GroupRatio)
		modelPrice = -1
		if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
			if groupRatioInfo.GroupRatio == 0 || modelRatio == 0 {
				quota = 0
				freeModel = true
			}
		}
	}

	priceData := types.PriceData{
		FreeModel:      freeModel,
		ModelPrice:     modelPrice,
		ModelRatio:     modelRatio,
		UsePrice:       usePrice,
		Quota:          quota,
		GroupRatioInfo: groupRatioInfo,
	}
	return priceData, nil
}

func HasModelBillingConfig(modelName string) bool {
	if _, ok := ratio_setting.GetModelPrice(modelName, false); ok {
		return true
	}
	if _, ok, _ := ratio_setting.GetModelRatio(modelName); ok {
		return true
	}
	// seedance/seedream/wan/happywan 绝对单价配置同样是有效计费配置（无需 ModelRatio/ModelPrice）
	if _, ok := billing_setting.GetSeedanceConfig(modelName); ok {
		return true
	}
	if _, ok := billing_setting.GetSeedreamConfig(modelName); ok {
		return true
	}
	if _, ok := billing_setting.GetWanConfig(modelName); ok {
		return true
	}
	if _, ok := billing_setting.GetHappyWanConfig(modelName); ok {
		return true
	}
	if billing_setting.GetBillingMode(modelName) != billing_setting.BillingModeTieredExpr {
		return false
	}
	expr, ok := billing_setting.GetBillingExpr(modelName)
	return ok && strings.TrimSpace(expr) != ""
}

func modelPriceHelperTiered(c *gin.Context, info *relaycommon.RelayInfo, promptTokens int, meta *types.TokenCountMeta, groupRatioInfo types.GroupRatioInfo) (types.PriceData, error) {
	exprStr, ok := billing_setting.GetBillingExpr(info.OriginModelName)
	if !ok {
		return types.PriceData{}, fmt.Errorf("model %s is configured as tiered_expr but has no billing expression", info.OriginModelName)
	}

	estimatedCompletionTokens := meta.MaxTokens
	if estimatedCompletionTokens == 0 && groupRatioInfo.GroupRatio != 0 {
		estimatedCompletionTokens = defaultTieredPreConsumeMaxTokens
	}

	requestInput, err := ResolveIncomingBillingExprRequestInput(c, info)
	if err != nil {
		return types.PriceData{}, err
	}

	rawCost, trace, err := billingexpr.RunExprWithRequest(exprStr, billingexpr.TokenParams{
		P:   float64(promptTokens),
		C:   float64(estimatedCompletionTokens),
		Len: float64(promptTokens),
	}, requestInput)
	if err != nil {
		return types.PriceData{}, fmt.Errorf("model %s tiered expr run failed: %w", info.OriginModelName, err)
	}

	// Expression coefficients are $/1M tokens prices; convert to quota the same way per-call billing does.
	quotaBeforeGroup := rawCost / 1_000_000 * common.QuotaPerUnit
	preConsumedQuota := billingexpr.QuotaRound(quotaBeforeGroup * groupRatioInfo.GroupRatio)
	preConsumedQuota = common.ApplyModelDiscount(preConsumedQuota, info.ModelDiscountRatio())

	freeModel := false
	if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
		if groupRatioInfo.GroupRatio == 0 {
			preConsumedQuota = 0
			freeModel = true
		}
	}

	exprHash := billingexpr.ExprHashString(exprStr)
	snapshot := &billingexpr.BillingSnapshot{
		BillingMode:               billing_setting.BillingModeTieredExpr,
		ModelName:                 info.OriginModelName,
		ExprString:                exprStr,
		ExprHash:                  exprHash,
		GroupRatio:                groupRatioInfo.GroupRatio,
		EstimatedPromptTokens:     promptTokens,
		EstimatedCompletionTokens: estimatedCompletionTokens,
		EstimatedQuotaBeforeGroup: quotaBeforeGroup,
		EstimatedQuotaAfterGroup:  preConsumedQuota,
		EstimatedTier:             trace.MatchedTier,
		QuotaPerUnit:              common.QuotaPerUnit,
		ExprVersion:               billingexpr.ExprVersion(exprStr),
	}
	info.TieredBillingSnapshot = snapshot
	info.BillingRequestInput = &requestInput

	priceData := types.PriceData{
		FreeModel:         freeModel,
		GroupRatioInfo:    groupRatioInfo,
		QuotaToPreConsume: preConsumedQuota,
	}

	logger.LogDebug(c, "model_price_helper_tiered result: model=%s preConsume=%d quotaBeforeGroup=%.2f groupRatio=%.2f tier=%s", info.OriginModelName, preConsumedQuota, quotaBeforeGroup, groupRatioInfo.GroupRatio, trace.MatchedTier)

	info.PriceData = priceData
	return priceData, nil
}

// modelPriceHelperSeedream 为 seedream 同步图片按张计费做预扣：用请求侧估算的
// 输入/输出图张数×配置单价×QuotaPerUnit×groupRatio 预扣，响应后由结算侧按上游
// usage 的真实张数重算并差额结算。模型标为 seedream 但缺少单价配置时直接报错（400）。
func modelPriceHelperSeedream(c *gin.Context, info *relaycommon.RelayInfo, groupRatioInfo types.GroupRatioInfo) (types.PriceData, error) {
	inputImages, generatedImages := seedreamRequestImageCounts(info)
	preConsumedQuota, _, ok := billing_setting.ComputeSeedreamQuota(info.OriginModelName, inputImages, generatedImages, groupRatioInfo.GroupRatio)
	if !ok {
		return types.PriceData{}, fmt.Errorf("model %s is configured as seedream but has no seedream price config", info.OriginModelName)
	}
	preConsumedQuota = common.ApplyModelDiscount(preConsumedQuota, info.ModelDiscountRatio())

	freeModel := false
	if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume && groupRatioInfo.GroupRatio == 0 {
		preConsumedQuota = 0
		freeModel = true
	}

	priceData := types.PriceData{
		FreeModel:         freeModel,
		UsePrice:          true,
		GroupRatioInfo:    groupRatioInfo,
		QuotaToPreConsume: preConsumedQuota,
	}
	info.PriceData = priceData
	logger.LogDebug(c, "model_price_helper_seedream result: model=%s input=%d generated=%d preConsume=%d groupRatio=%.2f", info.OriginModelName, inputImages, generatedImages, preConsumedQuota, groupRatioInfo.GroupRatio)
	return priceData, nil
}

// seedreamRequestImageCounts 从请求估算图张数用于预扣：输出图张数≈n（缺省 1），
// 输入图张数≈请求携带的参考图数量（image 单张 + images 数组）。张数钳制与饱和由
// billing_setting.ComputeSeedreamQuota 统一处理；上游响应的真实张数在结算侧覆盖，
// 这里只需一个足够覆盖成本的估算。
func seedreamRequestImageCounts(info *relaycommon.RelayInfo) (input, generated int) {
	generated = 1
	req, ok := info.Request.(*dto.ImageRequest)
	if !ok {
		return 0, generated
	}
	if req.N != nil && *req.N > 0 {
		generated = int(*req.N)
	}
	if len(req.Image) > 0 && string(req.Image) != "null" {
		input++
	}
	if len(req.Images) > 0 && string(req.Images) != "null" {
		var arr []any
		if err := common.Unmarshal(req.Images, &arr); err == nil {
			input += len(arr)
		} else {
			input++
		}
	}
	return input, generated
}
