package relay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relay/requestplugin"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

type TaskSubmitResult struct {
	UpstreamTaskID string
	TaskData       []byte
	ClientResponse any
	Platform       constant.TaskPlatform
	Quota          int64
	Immediate      *relaycommon.TaskInfo
	PluginState    []byte
	//PerCallPrice   types.PriceData
}

// ResolveOriginTask 处理基于已有任务的提交（remix / continuation）：
// 查找原始任务、从中提取模型名称、将渠道锁定到原始任务的渠道
// （通过 info.LockedChannel，重试时复用同一渠道并轮换 key），
// 以及提取 OtherRatios（时长、分辨率）。
// 该函数在控制器的重试循环之前调用一次，其结果通过 info 字段和上下文持久化。
func ResolveOriginTask(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	// 检测 remix action
	path := c.Request.URL.Path
	if strings.Contains(path, "/v1/videos/") && strings.HasSuffix(path, "/remix") {
		info.Action = constant.TaskActionRemix
	}

	// 提取 remix 任务的 video_id
	if info.Action == constant.TaskActionRemix {
		videoID := c.Param("video_id")
		if strings.TrimSpace(videoID) == "" {
			return service.TaskErrorWrapperLocal(fmt.Errorf("video_id is required"), "invalid_request", http.StatusBadRequest)
		}
		info.OriginTaskID = videoID
	}

	if info.OriginTaskID == "" {
		return nil
	}

	// 查找原始任务
	originTask, exist, err := model.GetByTaskId(info.UserId, info.OriginTaskID)
	if err != nil {
		return service.TaskErrorWrapper(err, "get_origin_task_failed", http.StatusInternalServerError, common.UpstreamAddresses(c)...)
	}
	if !exist {
		return service.TaskErrorWrapperLocal(errors.New("task_origin_not_exist"), "task_not_exist", http.StatusBadRequest)
	}

	// 从原始任务推导模型名称
	if info.OriginModelName == "" {
		if originTask.Properties.OriginModelName != "" {
			info.OriginModelName = originTask.Properties.OriginModelName
		} else if originTask.Properties.UpstreamModelName != "" {
			info.OriginModelName = originTask.Properties.UpstreamModelName
		} else {
			var taskData map[string]any
			_ = common.Unmarshal(originTask.Data, &taskData)
			if m, ok := taskData["model"].(string); ok && m != "" {
				info.OriginModelName = m
			}
		}
	}

	// 锁定到原始任务的渠道（重试时复用同一渠道，轮换 key）
	ch, err := model.GetChannelById(originTask.ChannelId, true)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "channel_not_found", http.StatusBadRequest)
	}
	if ch.Status != common.ChannelStatusEnabled {
		return service.TaskErrorWrapperLocal(errors.New("the channel of the origin task is disabled"), "task_channel_disable", http.StatusBadRequest)
	}
	info.LockedChannel = ch

	if originTask.ChannelId != info.ChannelId {
		key, _, newAPIError := ch.GetNextEnabledKey()
		if newAPIError != nil {
			return service.TaskErrorWrapper(newAPIError, "channel_no_available_key", newAPIError.StatusCode, common.UpstreamAddresses(c)...)
		}
		common.SetContextKey(c, constant.ContextKeyChannelKey, key)
		common.SetContextKey(c, constant.ContextKeyChannelType, ch.Type)
		common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, ch.GetBaseURL())
		common.SetContextKey(c, constant.ContextKeyChannelId, originTask.ChannelId)

		info.ChannelBaseUrl = ch.GetBaseURL()
		info.ChannelId = originTask.ChannelId
		info.ChannelType = ch.Type
		info.ApiKey = key
	}

	// 提取 remix 参数（时长、分辨率 → OtherRatios）
	if info.Action == constant.TaskActionRemix {
		if originTask.PrivateData.BillingContext != nil {
			// 新的 remix 逻辑：直接从原始任务的 BillingContext 中提取 OtherRatios（如果存在）
			for s, f := range originTask.PrivateData.BillingContext.OtherRatios {
				info.PriceData.AddOtherRatio(s, f)
			}
		} else {
			// 旧的 remix 逻辑：直接从 task data 解析 seconds 和 size（如果存在）
			var taskData map[string]any
			_ = common.Unmarshal(originTask.Data, &taskData)
			secondsStr, _ := taskData["seconds"].(string)
			seconds, _ := strconv.Atoi(secondsStr)
			if seconds <= 0 {
				seconds = 4
			}
			// 历史任务数据可能包含未经校验的时长，作为计费乘数前必须钳制
			if seconds > common.MaxTaskDurationSeconds {
				seconds = common.MaxTaskDurationSeconds
			}
			sizeStr, _ := taskData["size"].(string)
			info.PriceData.AddOtherRatio("seconds", float64(seconds))
			info.PriceData.AddOtherRatio("size", 1)
			if sizeStr == "1792x1024" || sizeStr == "1024x1792" {
				info.PriceData.AddOtherRatio("size", 1.666667)
			}
		}
	}

	return nil
}

// resolveTaskPlatform 确定任务平台：默认取绑定渠道类型；万相官方提交路径
// （/api/v1/services/aigc/video-generation/video-synthesis）说的是 DashScope 官方协议，
// Ali(17) 与 WanNative(62) 上游同为 DashScope，Ali 渠道接到该路径的提交时
// 改走 WanNative 官方透传适配器，platform 随之记录为 WanNative，使提交校验、
// 响应透传与查询/轮询结算全部复用既有万相官方链路（wannative 的解析与计费
// 均委托 ali 实现，两渠道结算口径一致）。统一协议路径不受影响。
func resolveTaskPlatform(c *gin.Context) constant.TaskPlatform {
	platform := constant.TaskPlatform(c.GetString("platform"))
	if platform == "" {
		platform = GetTaskPlatform(c)
	}
	if platform == constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeAli)) &&
		strings.HasPrefix(c.Request.URL.Path, "/api/v1/services/aigc/video-generation/video-synthesis") {
		return constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeWanNative))
	}
	return platform
}

// ApplyChannelPin copies plugin-declared origin-task facts from the prepare
// context onto RelayInfo and, when the resolved pin retries on the same
// channel, writes LockedChannel. ResolveOriginTask is unchanged.
func ApplyChannelPin(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	if info == nil {
		return nil
	}
	if info.TaskRelayInfo == nil {
		info.TaskRelayInfo = &relaycommon.TaskRelayInfo{}
	}
	if tasks, ok := common.GetContextKeyType[[]*model.Task](c, constant.ContextKeyOriginTasks); ok {
		refs := make([]relaycommon.OriginTaskRef, 0, len(tasks))
		for _, task := range tasks {
			if task == nil {
				continue
			}
			refs = append(refs, relaycommon.OriginTaskRef{
				TaskID:         task.TaskID,
				UpstreamTaskID: task.GetUpstreamTaskID(),
				Action:         task.Action,
				Status:         string(task.Status),
				Data:           append([]byte(nil), task.Data...),
			})
		}
		info.OriginTasks = refs
	}
	pin, found, _ := service.GetChannelConstraints(c).ResolvedPin()
	if !found || pin.RetryMode != dto.PinRetrySameChannel {
		return nil
	}
	ch, err := model.CacheGetChannel(pin.ChannelId)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "origin_task_channel_disabled", http.StatusBadRequest)
	}
	if ch.Status != common.ChannelStatusEnabled {
		return service.TaskErrorWrapperLocal(errors.New("the channel of the origin task is disabled"), "origin_task_channel_disabled", http.StatusBadRequest)
	}
	info.LockedChannel = ch
	return nil
}

// ApplyOriginTaskAffinity is the compatibility name for ApplyChannelPin.
func ApplyOriginTaskAffinity(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	return ApplyChannelPin(c, info)
}

// RelayTaskSubmit 完成 task 提交的全部流程（每次尝试调用一次）：
// 刷新渠道元数据 → 确定 platform/adaptor → 验证请求 →
// 估算计费(EstimateBilling) → 计算价格 → 预扣费（重试时补足差额）→
// 构建/发送/解析上游请求 → 提交后计费调整(AdjustBillingOnSubmit)。
// 共享控制器编排负责未落库退款、最终额度预留、落库和结算。
func RelayTaskSubmit(c *gin.Context, info *relaycommon.RelayInfo) (*TaskSubmitResult, *dto.TaskError) {
	info.InitChannelMeta(c)

	// The attempt's late request plugins see the client body before it is
	// validated and priced; a changed body is decoded again.
	if changed, apiErr := requestplugin.TaskAttempt(c, info); apiErr != nil {
		return nil, requestplugin.TaskError(apiErr)
	} else if changed {
		if taskErr := middleware.RefreshTaskPluginRequest(c); taskErr != nil {
			return nil, taskErr
		}
	}

	// 1. 确定 platform → 创建适配器 → 验证请求
	platform := resolveTaskPlatform(c)
	platform, adaptor := getTaskAdaptorForRequest(c, platform)
	if adaptor == nil {
		code, message := TaskPlatformUnavailableError(platform)
		return nil, service.TaskErrorWrapperLocal(errors.New(message), code, http.StatusBadRequest)
	}
	// buildSubmitRequest runs during validation and the unreleased plugin
	// contract exposes this host-generated id to that hook.
	if info.PublicTaskID == "" {
		info.PublicTaskID = model.GenerateTaskID()
	}
	adaptor.Init(info)
	// Plugin submit hooks run during ValidateRequestAndSetAction and cache the
	// upstream body. OriginModelName is already seeded on that line (protocol
	// resolved_task_model, legacy submit, or GenRelayInfo original_model), so
	// map before validation. The empty-name CoverTaskActionToModelName
	// synthesis happens after validate and cannot move; skip the late block
	// when early mapping ran so a chain is never applied twice.
	mappedBeforeValidate := info.OriginModelName != ""
	if mappedBeforeValidate {
		info.UpstreamModelName = info.OriginModelName
		if err := helper.ModelMappedHelper(c, info, nil); err != nil {
			return nil, service.TaskErrorWrapperLocal(err, "model_mapping_failed", http.StatusBadRequest)
		}
	}
	if taskErr := adaptor.ValidateRequestAndSetAction(c, info); taskErr != nil {
		return nil, taskErr
	}

	// 2. 确定模型名称
	modelName := info.OriginModelName
	if modelName == "" {
		modelName = service.CoverTaskActionToModelName(platform, info.Action)
	}

	if !mappedBeforeValidate {
		info.OriginModelName = modelName
		info.UpstreamModelName = modelName
		if err := helper.ModelMappedHelper(c, info, nil); err != nil {
			return nil, service.TaskErrorWrapperLocal(err, "model_mapping_failed", http.StatusBadRequest)
		}
	}

	// 4. 价格计算：基础模型价格。重试可能换了插件或渠道，每次尝试都重新定价，
	//    不沿用上一次尝试的表达式快照。
	info.OriginModelName = modelName
	info.TieredBillingSnapshot = nil
	var priceData types.PriceData
	var err error
	pluginKey := c.GetString("task_plugin_key")
	pinnedValue, _ := c.Get(jsplugin.ContextKeyPinnedPlugin)
	pinnedPlugin, _ := pinnedValue.(jsplugin.PinnedPlugin)
	if pinnedPlugin.Plugin != nil {
		pluginKey = pinnedPlugin.Plugin.Meta.Key
	}
	exprStr, overridden, exists := billing_setting.ResolveTaskBillingExpr(pluginKey, modelName, info.UpstreamModelName)
	useTiered := exists || billing_setting.GetBillingMode(modelName) == billing_setting.BillingModeTieredExpr
	// A plugin that also relays the model charges its chat requests with the
	// model-level price. Its tasks share only a per-call price or a usage
	// expression; any other price would charge them a chat price.
	relaysModel := pinnedPlugin.Plugin != nil && pinnedPlugin.Plugin.Meta.RelaysModel(modelName)
	if exists && !billing_setting.TaskPriceExpr(exprStr, overridden, relaysModel) {
		err = errors.New(i18n.T(c, i18n.MsgRelayTaskPriceNotConfigured, map[string]any{"Model": modelName, "Plugin": pluginKey}))
		return nil, service.TaskErrorWrapper(err, "model_price_error", http.StatusBadRequest, common.UpstreamAddresses(c)...)
	}
	if useTiered {
		provider, supported := adaptor.(channel.TaskUsageFactsProvider)
		if billingexpr.UsesFixedPricing(exprStr) {
			return nil, service.TaskErrorWrapper(fmt.Errorf("fixed pricing is not supported for task usage expressions"), "model_price_error", http.StatusBadRequest, common.UpstreamAddresses(c)...)
		}
		if !exists || !supported {
			return nil, service.TaskErrorWrapper(fmt.Errorf("task model %s has no usage expression or meter", modelName), "model_price_error", http.StatusBadRequest, common.UpstreamAddresses(c)...)
		}
		sharedModel := pinnedPlugin.Generation.SharedModel(modelName) || pinnedPlugin.Generation.SharedModel(info.UpstreamModelName)
		if sharedModel && pinnedPlugin.Plugin != nil {
			schema, _ := pinnedPlugin.Plugin.Meta.UsageForModels(info.UpstreamModelName, modelName)
			if !billing_setting.TaskExprCompatible(exprStr, schema) {
				return nil, service.TaskErrorWrapper(fmt.Errorf("task model %s pricing is not configured for plugin %s", modelName, pluginKey), "model_price_error", http.StatusBadRequest, common.UpstreamAddresses(c)...)
			}
		}
		var facts map[string]any
		if validatedProvider, ok := adaptor.(channel.TaskValidatedUsageFactsProvider); ok {
			facts, err = validatedProvider.ExtractUsageFactsValidated(c, info)
			if err != nil {
				return nil, service.TaskErrorWrapperLocal(err, "plugin_usage_invalid", http.StatusBadRequest)
			}
		} else {
			facts = provider.ExtractUsageFacts(c, info)
		}
		cost, trace, runErr := billingexpr.RunExprWithRequest(exprStr, billingexpr.TokenParams{}, billingexpr.RequestInput{Usage: facts})
		if runErr != nil || cost < 0 {
			if runErr == nil {
				runErr = fmt.Errorf("negative task expression result")
			}
			return nil, service.TaskErrorWrapper(runErr, "model_price_error", http.StatusBadRequest, common.UpstreamAddresses(c)...)
		}
		groupRatioInfo := helper.HandleGroupRatio(c, info)
		quota, clamp := common.QuotaRoundChecked(cost * common.QuotaPerUnit * groupRatioInfo.GroupRatio)
		noteTaskQuotaClamp(info, clamp)
		priceData = types.PriceData{Quota: quota, QuotaToPreConsume: quota, GroupRatioInfo: groupRatioInfo}
		info.TieredBillingSnapshot = &billingexpr.BillingSnapshot{BillingMode: billing_setting.BillingModeTieredExpr, ModelName: modelName, ExprString: exprStr, ExprHash: billingexpr.ExprHashString(exprStr), GroupRatio: groupRatioInfo.GroupRatio, EstimatedQuotaBeforeGroup: cost * common.QuotaPerUnit, EstimatedQuotaAfterGroup: quota, EstimatedTier: trace.MatchedTier, QuotaPerUnit: common.QuotaPerUnit, ExprVersion: billingexpr.ExprVersion(exprStr), TaskUsageBilling: true, UsageFacts: facts}
	} else {
		priceData, err = helper.ModelPriceHelperPerCall(c, info)
		if err == nil && relaysModel && !priceData.UsePrice {
			err = errors.New(i18n.T(c, i18n.MsgRelayTaskPriceNotConfigured, map[string]any{"Model": modelName, "Plugin": pluginKey}))
		}
		if err != nil {
			return nil, service.TaskErrorWrapper(err, "model_price_error", http.StatusBadRequest, common.UpstreamAddresses(c)...)
		}
	}
	info.PriceData = priceData

	// 任务的模型名可能到提交阶段才确定（由 action 推导），因此重新解析用户折扣，
	// 避免沿用 NewRelayInfo 时（模型名可能为空）的结果。
	info.UserModelDiscount = common.ResolveEffectiveModelDiscount(info.ModelDiscounts, modelName, billing_setting.GetPublicModelDiscountFor(modelName))

	// 5. 计费估算：让适配器根据用户请求提供 OtherRatios（时长、分辨率等）
	//    必须在 ModelPriceHelperPerCall 之后调用（它会重建 PriceData）。
	//    ResolveOriginTask 可能已在 remix 路径中预设了 OtherRatios，此处合并。
	if info.TieredBillingSnapshot == nil {
		var estimatedRatios map[string]float64
		if validatedProvider, ok := adaptor.(channel.TaskValidatedBillingProvider); ok {
			estimatedRatios, err = validatedProvider.EstimateBillingValidated(c, info)
			if err != nil {
				return nil, service.TaskErrorWrapperLocal(err, "plugin_usage_invalid", http.StatusBadRequest)
			}
		} else {
			estimatedRatios = adaptor.EstimateBilling(c, info)
		}
		if len(estimatedRatios) > 0 {
			for k, v := range estimatedRatios {
				info.PriceData.AddOtherRatio(k, v)
			}
		}
	}

	// 5.5 用户按模型折扣：作为 OtherRatio 参与预扣，并随 BillingContext 快照落库，
	//     结算侧经 OtherRatioMultiplier 生效，保证预扣与结算同比例。
	//     remix 沿用原任务 OtherRatios 时不会泄露折扣：PriceData 已在上方重建。
	if discount := info.ModelDiscountRatio(); discount != common.NoModelDiscount {
		info.PriceData.AddOtherRatio(relaycommon.OtherRatioUserDiscount, discount)
	}

	// 6. 将 OtherRatios 应用到基础额度（饱和转换，防止溢出成负数）
	if info.TieredBillingSnapshot == nil && !common.StringsContains(constant.TaskPricePatches, modelName) {
		// baseQuota 已是 micro，应用倍率后不再做 quota→micro 换算
		baseQuota := info.PriceData.Quota
		quotaWithRatios := info.PriceData.ApplyOtherRatiosToFloat(float64(baseQuota))
		quota, clamp := common.MicroFromFloatChecked(quotaWithRatios)
		info.PriceData.Quota = quota
		noteTaskQuotaClamp(info, clamp)
		// 折前额度：剔除用户折扣这一乘数（时长/分辨率仍计入原价），供日志「原价」列展示。
		if discount := info.ModelDiscountRatio(); discount != common.NoModelDiscount {
			multiplier := 1.0
			for key, ratio := range info.PriceData.OtherRatios() {
				if key == relaycommon.OtherRatioUserDiscount {
					continue
				}
				multiplier *= ratio
			}
			info.QuotaBeforeUserDiscount = common.MicroFromFloat(float64(baseQuota) * multiplier)
		}
	} else if discount := info.ModelDiscountRatio(); discount != common.NoModelDiscount {
		// 按次计费模型不套用时长/分辨率乘数，但折扣仍需生效，
		// 且必须与结算侧（OtherRatios 快照）保持一致。
		info.QuotaBeforeUserDiscount = info.PriceData.Quota
		info.PriceData.Quota = common.ApplyModelDiscount(info.PriceData.Quota, discount)
	}

	// 7. 预扣费：首次尝试创建计费会话；重试时会话已存在，换到更贵的渠道要在
	//    发起上游请求前补足预扣，余额不足就不发请求。
	if info.Billing != nil || !info.PriceData.FreeModel {
		info.ForcePreConsume = true
		if apiErr := service.PreConsumeBilling(c, info.PriceData.Quota, info); apiErr != nil {
			return nil, service.TaskErrorFromAPIError(apiErr)
		}
	}

	// 8. 构建请求体
	requestBody, err := adaptor.BuildRequestBody(c, info)
	if err != nil {
		return nil, service.TaskErrorWrapper(err, "build_request_failed", http.StatusInternalServerError, common.UpstreamAddresses(c)...)
	}
	// The egress request plugins check the body the attempt sends; the
	// reservation of a stopped attempt is refunded.
	requestBody, apiErr := requestplugin.TaskEgress(c, info, requestBody)
	if apiErr != nil {
		return nil, requestplugin.TaskError(apiErr)
	}

	// 9. 发送请求
	resp, err := adaptor.DoRequest(c, info, requestBody)
	if err != nil {
		return nil, service.TaskErrorWrapper(err, "do_request_failed", http.StatusInternalServerError, common.UpstreamAddresses(c)...)
	}
	if resp == nil {
		return nil, service.TaskErrorWrapperLocal(errors.New("upstream returned an empty response"), "fail_to_fetch_task", http.StatusBadGateway)
	}
	defer resp.Body.Close()
	// Any 2xx is a successful submission: task APIs commonly answer 201 Created
	// or 202 Accepted, and parseSubmitResponse receives the exact status code.
	if resp.StatusCode/100 != 2 {
		responseBody, _ := io.ReadAll(resp.Body)
		return nil, service.TaskErrorWrapper(fmt.Errorf("%s", string(responseBody)), "fail_to_fetch_task", resp.StatusCode, common.UpstreamAddresses(c)...)
	}

	// 10. Parse only. The controller presents the response after the durable
	// task barrier and billing settlement.
	parsed, taskErr := adaptor.ParseResponse(c, resp, info)
	if taskErr != nil {
		return nil, taskErr
	}
	if parsed == nil {
		return nil, service.TaskErrorWrapperLocal(errors.New("task adaptor returned an empty response"), "plugin_submit_response_invalid", http.StatusBadGateway)
	}

	// 11. 提交后计费调整：让适配器根据上游实际返回调整 OtherRatios
	finalQuota := info.PriceData.Quota
	if parsed.Immediate != nil && parsed.Immediate.Status == model.TaskStatusFailure {
		finalQuota = 0
	} else if snap := info.TieredBillingSnapshot; snap != nil {
		if parsed.Immediate != nil && parsed.Immediate.Status == model.TaskStatusSuccess && len(parsed.Immediate.UsageFacts) > 0 {
			settlement, facts, err := service.EvaluateTaskCompletionUsage(snap, parsed.Immediate.UsageFacts)
			if err != nil {
				logger.LogWarn(c, common.LogText("task immediate usage settlement failed; retaining reserved quota: %v", err))
			} else {
				finalQuota = settlement.ActualQuotaAfterGroup
				snap.UsageFacts = facts
				snap.EstimatedTier = settlement.MatchedTier
				noteTaskQuotaClamp(info, settlement.Clamp)
			}
		}
	} else {
		if adjustedRatios := adaptor.AdjustBillingOnSubmit(info, parsed.TaskData); len(adjustedRatios) > 0 {
			if adjustedQuota, ok := recalcQuotaFromRatios(info, adjustedRatios); ok {
				// 基于调整后的 ratios 重新计算 quota
				finalQuota = adjustedQuota
				info.PriceData.ReplaceOtherRatios(adjustedRatios)
				info.PriceData.Quota = finalQuota
			}
		}
	}

	info.PriceData.Quota = finalQuota

	return &TaskSubmitResult{
		UpstreamTaskID: parsed.UpstreamTaskID,
		TaskData:       parsed.TaskData,
		ClientResponse: parsed.ClientResponse,
		Platform:       platform,
		Quota:          finalQuota,
		Immediate:      parsed.Immediate,
		PluginState:    parsed.PluginState,
	}, nil
}

// recalcQuotaFromRatios 根据 adjustedRatios 重新计算 quota。
// 公式: baseQuota × ∏(ratio) — 其中 baseQuota 是不含 OtherRatios 的基础额度。
func recalcQuotaFromRatios(info *relaycommon.RelayInfo, ratios map[string]float64) (int64, bool) {
	// 从 PriceData 获取不含 OtherRatios 的基础价格
	baseQuota := info.PriceData.RemoveOtherRatiosFromFloat(float64(info.PriceData.Quota))
	priceData := info.PriceData
	if !priceData.ReplaceOtherRatios(ratios) {
		return 0, false
	}
	// 应用新的 ratios
	result := priceData.ApplyOtherRatiosToFloat(baseQuota)
	// baseQuota 已是 micro 浮点（来自 info.PriceData.Quota），不再做 quota→micro 换算
	quota, clamp := common.MicroFromFloatChecked(result)
	noteTaskQuotaClamp(info, clamp)
	return quota, true
}

// noteTaskQuotaClamp records the first quota saturation event onto the task's
// RelayInfo so LogTaskConsumption can surface it on the submit log's
// admin_info. First non-nil clamp wins.
func noteTaskQuotaClamp(info *relaycommon.RelayInfo, clamp *common.QuotaClamp) {
	if clamp == nil || info == nil {
		return
	}
	if info.QuotaClamp == nil {
		info.QuotaClamp = clamp
	}
}

var fetchRespBuilders = map[int]func(c *gin.Context) (respBody []byte, taskResp *dto.TaskError){
	relayconstant.RelayModeVideoFetchByID: videoFetchByIDRespBodyBuilder,
}

func RelayTaskFetch(c *gin.Context, relayMode int) (taskResp *dto.TaskError) {
	respBuilder, ok := fetchRespBuilders[relayMode]
	if !ok {
		taskResp = service.TaskErrorWrapperLocal(errors.New("invalid_relay_mode"), "invalid_relay_mode", http.StatusBadRequest)
	}

	respBody, taskErr := respBuilder(c)
	if taskErr != nil {
		return taskErr
	}
	if len(respBody) == 0 {
		respBody = []byte("{\"code\":\"success\",\"data\":null}")
	}

	c.Writer.Header().Set("Content-Type", "application/json")
	_, err := io.Copy(c.Writer, bytes.NewBuffer(respBody))
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "copy_response_body_failed", http.StatusInternalServerError)
		return
	}
	return
}

func videoFetchByIDRespBodyBuilder(c *gin.Context) (respBody []byte, taskResp *dto.TaskError) {
	taskId := c.Param("task_id")
	if taskId == "" {
		taskId = c.GetString("task_id")
	}
	userId := c.GetInt("id")

	originTask, exist, err := model.GetByTaskId(userId, taskId)
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "get_task_failed", http.StatusInternalServerError)
		return
	}
	if !exist || !originTask.ResultRetrievable() {
		if strings.HasPrefix(c.Request.URL.Path, "/api/v3/contents/generations/tasks") ||
			strings.HasPrefix(c.Request.URL.Path, "/api/v1/tasks/") {
			message := fmt.Sprintf("The specified resource `%s` is not found.", taskId)
			taskResp = service.TaskErrorWrapperLocal(errors.New(message), "ResourceNotFound", http.StatusNotFound)
		} else {
			taskResp = service.TaskErrorWrapperLocal(errors.New("task_not_exist"), "task_not_exist", http.StatusBadRequest)
		}
		return
	}

	isOpenAIVideoAPI := strings.HasPrefix(c.Request.URL.Path, "/v1/videos/")
	isUnifiedVideoAPI := strings.HasPrefix(c.Request.URL.Path, "/v1/video/generations/")
	isArkNativeTask := originTask.Platform == constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeArkNative)) ||
		originTask.Platform == constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeBaiduDataBuilder))
	// 插件化路由（middleware/task_plugin.go / middleware/distributor.go）会把
	// 新建任务的 platform 写成插件 Meta.Key（"kling"）；历史行仍为 channel type
	// 的字符串形式（strconv.Itoa(ChannelTypeKling) == "50"）。两种取值都必须
	// 命中官方快照透传，否则新建任务会退回内部 TaskDto。
	isKlingOfficialAPI := strings.HasPrefix(c.Request.URL.Path, "/kling/v1/videos/") &&
		(originTask.Platform == constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeKling)) ||
			originTask.Platform == constant.TaskPlatform("kling"))
	isArkProtocolRequest := strings.HasPrefix(c.Request.URL.Path, "/api/v3/contents/generations/tasks") ||
		(isUnifiedVideoAPI && isArkNativeTask)
	isWanNativeTask := originTask.Platform == constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeWanNative))
	isWanProtocolRequest := strings.HasPrefix(c.Request.URL.Path, "/api/v1/tasks/") ||
		(isUnifiedVideoAPI && isWanNativeTask)
	if (isArkProtocolRequest || isWanProtocolRequest) && originTask.IsDeleted() {
		message := fmt.Sprintf("The specified resource `%s` is not found.", taskId)
		taskResp = service.TaskErrorWrapperLocal(errors.New(message), "ResourceNotFound", http.StatusNotFound)
		return
	}

	// Kling 官方查询协议直接返回上游响应快照，不能回退成内部任务模型。
	if isKlingOfficialAPI && len(originTask.Data) > 0 {
		respBody = originTask.Data
		return
	}

	// 火山方舟/阿里万相官方协议路径：查询响应透传上游（格式与实时性与官方一致）。
	// 统一视频查询路径上的对应系任务也走同一分支，绝不能回退成包含内部字段的 TaskDto。
	if isArkProtocolRequest || isWanProtocolRequest {
		if realtime := arkNativePassthroughFetch(originTask); len(realtime) > 0 {
			respBody = realtime
			return
		}
		// 上游不可用时回退本地轮询快照；本地取消后快照可能仍是 queued，
		// 仅在这种状态不一致时重建公开结构，避免把已取消任务误报为排队中。
		// ToArkTask 仅适用于方舟格式快照，万相快照是 DashScope 格式，原样返回。
		if len(originTask.Data) > 0 {
			if originTask.Status == model.TaskStatusCancelled && !isWanNativeTask {
				respBody, err = common.Marshal(originTask.ToArkTask())
				if err != nil {
					taskResp = service.TaskErrorWrapper(err, "marshal_response_failed", http.StatusInternalServerError)
				}
			} else {
				respBody = originTask.Data
			}
			return
		}
	}

	// Gemini/Vertex 支持实时查询：用户 fetch 时直接从上游拉取最新状态
	if realtimeResp := tryRealtimeFetch(originTask, isOpenAIVideoAPI); len(realtimeResp) > 0 {
		respBody = realtimeResp
		return
	}

	// OpenAI Video API 格式: 走各 adaptor 的 ConvertToOpenAIVideo
	if isOpenAIVideoAPI {
		adaptor := GetTaskAdaptor(originTask.Platform)
		if adaptor == nil {
			taskResp = service.TaskErrorWrapperLocal(errors.New("invalid channel id"), "invalid_channel_id", http.StatusBadRequest)
			return
		}
		if converter, ok := adaptor.(channel.OpenAIVideoConverter); ok {
			openAIVideoData, err := converter.ConvertToOpenAIVideo(originTask)
			if err != nil {
				taskResp = service.TaskErrorWrapper(err, "convert_to_openai_video_failed", http.StatusInternalServerError)
				return
			}
			respBody = openAIVideoData
			return
		}
		taskResp = service.TaskErrorWrapperLocal(errors.New("not_implemented"), "not_implemented", http.StatusNotImplemented)
		return
	}

	// 通用公开格式：只输出字段白名单。TaskModel2Dto 面向管理后台，含用户、渠道、
	// 计费、内部 request_url 与请求快照，不能用于公开 API；通用视频格式也不透传上游快照。
	publicTask := TaskModel2PublicDto(originTask)
	publicTask.Data = nil
	respBody, err = common.Marshal(dto.TaskResponse[any]{
		Code: "success",
		Data: publicTask,
	})
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "marshal_response_failed", http.StatusInternalServerError)
	}
	return
}

// arkNativePassthroughFetch 对 ArkNative（火山方舟官方协议透传）、Baidu DataBuilder
// （同为方舟官方协议形态，仅鉴权改 BCE AK/SK 签名）、WanNative（阿里 DashScope
// 官方协议透传）与 Ali（统一协议万相，上游同为 DashScope，官方路径提交的任务
// platform 记为 WanNative）渠道实时查询上游，返回上游原始响应体；顺便把最新
// 状态同步到本地任务。失败返回 nil（调用方回退本地快照）。
func arkNativePassthroughFetch(task *model.Task) []byte {
	channelModel, err := model.GetChannelById(task.ChannelId, true)
	if err != nil || (channelModel.Type != constant.ChannelTypeArkNative && channelModel.Type != constant.ChannelTypeBaiduDataBuilder && channelModel.Type != constant.ChannelTypeWanNative && channelModel.Type != constant.ChannelTypeAli) {
		return nil
	}
	logPrefix := "[ArkNative]"
	if channelModel.Type == constant.ChannelTypeBaiduDataBuilder {
		logPrefix = "[DataBuilder]"
	}
	if channelModel.Type == constant.ChannelTypeWanNative {
		logPrefix = "[WanNative]"
	}
	if channelModel.Type == constant.ChannelTypeAli {
		logPrefix = "[AliWan]"
	}

	baseURL := channelModel.GetBaseURL()
	if baseURL == "" {
		baseURL = constant.ChannelBaseURLs[channelModel.Type]
	}
	adaptor := GetTaskAdaptor(constant.TaskPlatform(strconv.Itoa(channelModel.Type)))
	if adaptor == nil {
		return nil
	}

	resp, err := adaptor.FetchTask(baseURL, channelModel.Key, task, channelModel.GetSetting().Proxy)
	if err != nil || resp == nil {
		return nil
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		return nil
	}

	// 按用户 token 费率缩放 usage（仅「按 seedance 计费」的任务会被改写，其余原样
	// 返回）；在 ParseTaskResult / ApplyUpstreamTaskResult 之前执行，使实时透传给客户端的
	// body、本地快照与结算全部使用缩放后的值。
	body = service.ScaleSeedanceTaskUsageByUserRate(body, task, logPrefix)

	// 顺便同步本地任务状态；进入终态时必须在此结算/退款（与后台轮询共用逻辑）：
	// 任务一旦被标记为 Success/Failure，后台轮询不再捕获它，不在这里结算
	// 就会导致计费永不执行，使用日志缺失带 token 的退费/结算记录。
	if ti, parseErr := adaptor.ParseTaskResult(task, resp, body); parseErr == nil && ti != nil {
		if applyErr := service.ApplyUpstreamTaskResult(context.Background(), adaptor, task, ti, body); applyErr != nil {
			common.SysLog(fmt.Sprintf("%s apply realtime task result failed, task=%s err=%v", logPrefix, task.TaskID, applyErr))
		}
	}
	return body
}

// tryRealtimeFetch 尝试从上游实时拉取 Gemini/Vertex 任务状态。
// 仅当渠道类型为 Gemini 或 Vertex 时触发；其他渠道或出错时返回 nil。
// 当非 OpenAI Video API 时，还会构建自定义格式的响应体。
func tryRealtimeFetch(task *model.Task, isOpenAIVideoAPI bool) []byte {
	channelModel, err := model.GetChannelById(task.ChannelId, true)
	if err != nil {
		return nil
	}
	if channelModel.Type != constant.ChannelTypeVertexAi && channelModel.Type != constant.ChannelTypeGemini {
		return nil
	}

	baseURL := constant.GetChannelBaseURL(channelModel.Type)
	if channelModel.GetBaseURL() != "" {
		baseURL = channelModel.GetBaseURL()
	}
	proxy := channelModel.GetSetting().Proxy
	adaptor := GetTaskAdaptor(constant.TaskPlatform(strconv.Itoa(channelModel.Type)))
	if adaptor == nil {
		return nil
	}
	adaptor.Init(&relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{
		ChannelType:     channelModel.Type,
		ChannelId:       channelModel.Id,
		ChannelBaseUrl:  baseURL,
		ApiKey:          channelModel.Key,
		ChannelSetting:  channelModel.GetSetting(),
		HeadersOverride: channelModel.GetHeaderOverride(),
	}})

	resp, err := adaptor.FetchTask(baseURL, channelModel.Key, task, proxy)
	if err != nil || resp == nil {
		return nil
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}

	ti, err := adaptor.ParseTaskResult(task, resp, body)
	if err != nil || ti == nil {
		return nil
	}

	// 将上游最新状态更新到 task；进入终态时同步结算/退款（与后台轮询共用逻辑，
	// 否则客户端先查询把任务标成终态后，后台轮询会跳过计费）
	if applyErr := service.ApplyUpstreamTaskResult(context.Background(), adaptor, task, ti, body); applyErr != nil {
		common.SysLog(fmt.Sprintf("apply realtime task result failed, task=%s err=%v", task.TaskID, applyErr))
	}

	// OpenAI Video API 由调用者的 ConvertToOpenAIVideo 分支处理
	if isOpenAIVideoAPI {
		return nil
	}

	// 非 OpenAI Video API: 构建自定义格式响应
	format := detectVideoFormat(body)
	out := map[string]any{
		"error":    nil,
		"format":   format,
		"metadata": nil,
		"status":   mapTaskStatusToSimple(task.Status),
		"task_id":  task.TaskID,
		"url":      task.GetResultURL(),
	}
	respBody, _ := common.Marshal(dto.TaskResponse[any]{
		Code: "success",
		Data: out,
	})
	return respBody
}

// detectVideoFormat 从 Gemini/Vertex 原始响应中探测视频格式
func detectVideoFormat(rawBody []byte) string {
	var raw map[string]any
	if err := common.Unmarshal(rawBody, &raw); err != nil {
		return "mp4"
	}
	respObj, ok := raw["response"].(map[string]any)
	if !ok {
		return "mp4"
	}
	vids, ok := respObj["videos"].([]any)
	if !ok || len(vids) == 0 {
		return "mp4"
	}
	v0, ok := vids[0].(map[string]any)
	if !ok {
		return "mp4"
	}
	mt, ok := v0["mimeType"].(string)
	if !ok || mt == "" || strings.Contains(mt, "mp4") {
		return "mp4"
	}
	return mt
}

// mapTaskStatusToSimple 将内部 TaskStatus 映射为简化状态字符串
func mapTaskStatusToSimple(status model.TaskStatus) string {
	switch status {
	case model.TaskStatusSuccess:
		return "succeeded"
	case model.TaskStatusFailure:
		return "failed"
	case model.TaskStatusQueued, model.TaskStatusSubmitted:
		return "queued"
	default:
		return "processing"
	}
}

func TaskModel2PublicDto(task *model.Task) *dto.PublicTaskDto {
	// 公开查询接口不暴露内部失败原因（渠道号、上游报错等），统一脱敏为 "task failed"。
	failReason := ""
	if task.Status == model.TaskStatusFailure && task.FailReason != "" {
		failReason = "task failed"
	}
	return &dto.PublicTaskDto{
		CreatedAt:  task.CreatedAt,
		UpdatedAt:  task.UpdatedAt,
		TaskID:     task.TaskID,
		Action:     constant.NormalizeTaskAction(task.Action),
		Status:     string(task.Status),
		FailReason: failReason,
		ResultURL:  task.GetResultURL(),
		SubmitTime: task.SubmitTime,
		StartTime:  task.StartTime,
		FinishTime: task.FinishTime,
		Progress:   task.Progress,
		Properties: dto.PublicTaskProperties{
			OriginModelName: task.Properties.OriginModelName,
		},
		Data: task.PublicData(),
	}
}

func TaskModel2Dto(task *model.Task) *dto.TaskDto {
	result := &dto.TaskDto{
		ID:          task.ID,
		CreatedAt:   task.CreatedAt,
		UpdatedAt:   task.UpdatedAt,
		TaskID:      task.TaskID,
		Platform:    string(task.Platform),
		UserId:      task.UserId,
		Group:       task.Group,
		ChannelId:   task.ChannelId,
		ChannelName: task.ChannelName,
		ChannelInfo: task.ChannelInfo,
		Quota:       task.Quota,
		Action:      constant.NormalizeTaskAction(task.Action),
		Status:      string(task.Status),
		// 上游脱敏修复：管理端任务列表同样不得回显内网地址、端口与上游原始报错，
		// 只有旧版把结果 URL 存在 FailReason 的成功任务才原样透传。
		FailReason: task.PublicFailReason(),
		ResultURL:  task.GetResultURL(),
		SubmitTime: task.SubmitTime,
		StartTime:  task.StartTime,
		FinishTime: task.FinishTime,
		Progress:   task.Progress,
		Properties: task.Properties,
		Username:   task.Username,
		// 失败任务的 Data 里可能带着上游报错正文，按上游脱敏规则清洗错误字段。
		Data:          task.PublicData(),
		RequestData:   task.RequestData,
		BillingSource: task.PrivateData.BillingSource,
	}
	// 快照标记区分「已记录」与零值：测试渠道 paid=0/ratio=0 也是有效快照。
	// 历史行无标记列时按 paid/ratio 非零兜底；退款清零后回到未记录态。
	if task.UpstreamSnapshotted || task.UpstreamPaidQuota != 0 || task.UpstreamDiscount > 0 {
		paid := task.UpstreamPaidQuota
		ratio := task.UpstreamDiscount
		result.UpstreamPaidQuota = &paid
		result.UpstreamDiscount = &ratio
		receivable := task.UpstreamReceivableQuota
		deducted := task.UpstreamCreditDeducted
		result.UpstreamReceivableQuota = &receivable
		result.UpstreamCreditDeducted = &deducted
	}
	return result
}
