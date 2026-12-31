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
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/gin-gonic/gin"
)

type TaskSubmitResult struct {
	UpstreamTaskID string
	TaskData       []byte
	Platform       constant.TaskPlatform
	Quota          int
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
		return service.TaskErrorWrapper(err, "get_origin_task_failed", http.StatusInternalServerError)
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
			var taskData map[string]interface{}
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
			return service.TaskErrorWrapper(newAPIError, "channel_no_available_key", newAPIError.StatusCode)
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
			var taskData map[string]interface{}
			_ = common.Unmarshal(originTask.Data, &taskData)
			secondsStr, _ := taskData["seconds"].(string)
			seconds, _ := strconv.Atoi(secondsStr)
			if seconds <= 0 {
				seconds = 4
			}
			// 历史任务数据可能包含未经校验的时长，作为计费乘数前必须钳制
			if seconds > relaycommon.MaxTaskDurationSeconds {
				seconds = relaycommon.MaxTaskDurationSeconds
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
		strings.HasPrefix(c.Request.URL.Path, constant.WanVideoSubmitPath) {
		return constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeWanNative))
	}
	return platform
}

// RelayTaskSubmit 完成 task 提交的全部流程（每次尝试调用一次）：
// 刷新渠道元数据 → 确定 platform/adaptor → 验证请求 →
// 估算计费(EstimateBilling) → 计算价格 → 预扣费（仅首次）→
// 构建/发送/解析上游请求 → 提交后计费调整(AdjustBillingOnSubmit)。
// 控制器负责 defer Refund 和成功后 Settle。
func RelayTaskSubmit(c *gin.Context, info *relaycommon.RelayInfo) (*TaskSubmitResult, *dto.TaskError) {
	info.InitChannelMeta(c)

	// 1. 确定 platform → 创建适配器 → 验证请求
	platform := resolveTaskPlatform(c)
	adaptor := GetTaskAdaptor(platform)
	if adaptor == nil {
		return nil, service.TaskErrorWrapperLocal(fmt.Errorf("invalid api platform: %s", platform), "invalid_api_platform", http.StatusBadRequest)
	}
	adaptor.Init(info)
	if taskErr := adaptor.ValidateRequestAndSetAction(c, info); taskErr != nil {
		return nil, taskErr
	}

	// 2. 确定模型名称
	modelName := info.OriginModelName
	if modelName == "" {
		modelName = service.CoverTaskActionToModelName(platform, info.Action)
	}

	// 2.5 应用渠道的模型映射（与同步任务对齐）
	info.OriginModelName = modelName
	info.UpstreamModelName = modelName
	if err := helper.ModelMappedHelper(c, info, nil); err != nil {
		return nil, service.TaskErrorWrapperLocal(err, "model_mapping_failed", http.StatusBadRequest)
	}

	// 3. 预生成公开 task ID（仅首次）
	if info.PublicTaskID == "" {
		info.PublicTaskID = model.GenerateTaskID()
	}

	// 4. 价格计算：基础模型价格
	info.OriginModelName = modelName
	priceData, err := helper.ModelPriceHelperPerCall(c, info)
	if err != nil {
		return nil, service.TaskErrorWrapper(err, "model_price_error", http.StatusBadRequest)
	}
	info.PriceData = priceData

	// 任务的模型名可能到提交阶段才确定（由 action 推导），因此重新解析用户折扣，
	// 避免沿用 NewRelayInfo 时（模型名可能为空）的结果。
	info.UserModelDiscount = common.ResolveEffectiveModelDiscount(info.ModelDiscounts, modelName, billing_setting.GetPublicModelDiscountFor(modelName))

	// 5. 计费估算：让适配器根据用户请求提供 OtherRatios（时长、分辨率等）
	//    必须在 ModelPriceHelperPerCall 之后调用（它会重建 PriceData）。
	//    ResolveOriginTask 可能已在 remix 路径中预设了 OtherRatios，此处合并。
	if estimatedRatios := adaptor.EstimateBilling(c, info); len(estimatedRatios) > 0 {
		for k, v := range estimatedRatios {
			info.PriceData.AddOtherRatio(k, v)
		}
	}

	// 5.5 用户按模型折扣：作为 OtherRatio 参与预扣，并随 BillingContext 快照落库，
	//     结算侧经 OtherRatioMultiplier 生效，保证预扣与结算同比例。
	//     remix 沿用原任务 OtherRatios 时不会泄露折扣：PriceData 已在上方重建。
	if discount := info.ModelDiscountRatio(); discount != common.NoModelDiscount {
		info.PriceData.AddOtherRatio(relaycommon.OtherRatioUserDiscount, discount)
	}

	// 6. 将 OtherRatios 应用到基础额度（饱和转换，防止溢出成负数）
	if !common.StringsContains(constant.TaskPricePatches, modelName) {
		baseQuota := info.PriceData.Quota
		quotaWithRatios := info.PriceData.ApplyOtherRatiosToFloat(float64(baseQuota))
		quota, clamp := common.QuotaFromFloatChecked(quotaWithRatios)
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
			info.QuotaBeforeUserDiscount = common.QuotaRound(float64(baseQuota) * multiplier)
		}
	} else if discount := info.ModelDiscountRatio(); discount != common.NoModelDiscount {
		// 按次计费模型不套用时长/分辨率乘数，但折扣仍需生效，
		// 且必须与结算侧（OtherRatios 快照）保持一致。
		info.QuotaBeforeUserDiscount = info.PriceData.Quota
		info.PriceData.Quota = common.ApplyModelDiscount(info.PriceData.Quota, discount)
	}

	// 7. 预扣费（仅首次 — 重试时 info.Billing 已存在，跳过）
	if info.Billing == nil && !info.PriceData.FreeModel {
		info.ForcePreConsume = true
		if apiErr := service.PreConsumeBilling(c, info.PriceData.Quota, info); apiErr != nil {
			return nil, service.TaskErrorFromAPIError(apiErr)
		}
	}

	// 8. 构建请求体
	requestBody, err := adaptor.BuildRequestBody(c, info)
	if err != nil {
		return nil, service.TaskErrorWrapper(err, "build_request_failed", http.StatusInternalServerError)
	}

	// 9. 出口统一剥离平台选路字段：透传型适配器会把客户端请求体原样发给上游，
	//    group / channel_id 只对网关选渠道有意义，绝不能出现在上游请求里。
	if requestBody != nil {
		upstreamBody, err := io.ReadAll(requestBody)
		if err != nil {
			return nil, service.TaskErrorWrapper(err, "read_request_body_failed", http.StatusInternalServerError)
		}
		upstreamBody, err = common.StripPlatformRoutingFields(upstreamBody)
		if err != nil {
			return nil, service.TaskErrorWrapper(err, "strip_platform_fields_failed", http.StatusInternalServerError)
		}
		requestBody = bytes.NewReader(upstreamBody)
	}

	// 10. 发送请求
	resp, err := adaptor.DoRequest(c, info, requestBody)
	if err != nil {
		return nil, service.TaskErrorWrapper(err, "do_request_failed", http.StatusInternalServerError)
	}
	if resp != nil && resp.StatusCode != http.StatusOK {
		responseBody, _ := io.ReadAll(resp.Body)
		return nil, service.TaskErrorWrapper(fmt.Errorf("%s", string(responseBody)), "fail_to_fetch_task", resp.StatusCode)
	}

	// 11. 解析响应
	upstreamTaskID, taskData, taskErr := adaptor.DoResponse(c, resp, info)
	if taskErr != nil {
		return nil, taskErr
	}

	// 12. 提交后计费调整：让适配器根据上游实际返回调整 OtherRatios
	finalQuota := info.PriceData.Quota
	if adjustedRatios := adaptor.AdjustBillingOnSubmit(info, taskData); len(adjustedRatios) > 0 {
		if adjustedQuota, ok := recalcQuotaFromRatios(info, adjustedRatios); ok {
			// 基于调整后的 ratios 重新计算 quota
			finalQuota = adjustedQuota
			info.PriceData.ReplaceOtherRatios(adjustedRatios)
			info.PriceData.Quota = finalQuota
		}
	}

	return &TaskSubmitResult{
		UpstreamTaskID: upstreamTaskID,
		TaskData:       taskData,
		Platform:       platform,
		Quota:          finalQuota,
	}, nil
}

// recalcQuotaFromRatios 根据 adjustedRatios 重新计算 quota。
// 公式: baseQuota × ∏(ratio) — 其中 baseQuota 是不含 OtherRatios 的基础额度。
func recalcQuotaFromRatios(info *relaycommon.RelayInfo, ratios map[string]float64) (int, bool) {
	// 从 PriceData 获取不含 OtherRatios 的基础价格
	baseQuota := info.PriceData.RemoveOtherRatiosFromFloat(float64(info.PriceData.Quota))
	priceData := info.PriceData
	if !priceData.ReplaceOtherRatios(ratios) {
		return 0, false
	}
	// 应用新的 ratios
	result := priceData.ApplyOtherRatiosToFloat(baseQuota)
	quota, clamp := common.QuotaFromFloatChecked(result)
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
	relayconstant.RelayModeSunoFetchByID:  sunoFetchByIDRespBodyBuilder,
	relayconstant.RelayModeSunoFetch:      sunoFetchRespBodyBuilder,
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

func sunoFetchRespBodyBuilder(c *gin.Context) (respBody []byte, taskResp *dto.TaskError) {
	userId := c.GetInt("id")
	var condition = struct {
		IDs    []any  `json:"ids"`
		Action string `json:"action"`
	}{}
	err := c.BindJSON(&condition)
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "invalid_request", http.StatusBadRequest)
		return
	}
	var tasks []any
	if len(condition.IDs) > 0 {
		taskModels, err := model.GetByTaskIds(userId, condition.IDs)
		if err != nil {
			taskResp = service.TaskErrorWrapper(err, "get_tasks_failed", http.StatusInternalServerError)
			return
		}
		for _, task := range taskModels {
			tasks = append(tasks, TaskModel2PublicDto(task))
		}
	} else {
		tasks = make([]any, 0)
	}
	respBody, err = common.Marshal(dto.TaskResponse[[]any]{
		Code: "success",
		Data: tasks,
	})
	return
}

func sunoFetchByIDRespBodyBuilder(c *gin.Context) (respBody []byte, taskResp *dto.TaskError) {
	taskId := c.Param("id")
	userId := c.GetInt("id")

	originTask, exist, err := model.GetByTaskId(userId, taskId)
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "get_task_failed", http.StatusInternalServerError)
		return
	}
	if !exist {
		taskResp = service.TaskErrorWrapperLocal(errors.New("task_not_exist"), "task_not_exist", http.StatusBadRequest)
		return
	}

	respBody, err = common.Marshal(dto.TaskResponse[any]{
		Code: "success",
		Data: TaskModel2PublicDto(originTask),
	})
	return
}

// videoFetchByIDRespBodyBuilder 按请求路径和任务来源返回对应协议的查询响应或错误。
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
	if !exist {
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
		originTask.Platform == constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeTurboKZ)) ||
		originTask.Platform == constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeSandAI)) ||
		originTask.Platform == constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeBaiduDataBuilder))
	isKlingOfficialAPI := strings.HasPrefix(c.Request.URL.Path, "/kling/v1/videos/") &&
		originTask.Platform == constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeKling))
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
	// 体验页是登录用户本人的会话界面：失败原因与「使用日志 → 退款详情」同源，
	// 卡片上必须能直接看到真实原因，否则只剩一句无信息的 "task failed"。对外 API
	// 仍隐藏上游原因（可能含渠道信息），保持既有公开契约。
	if strings.HasPrefix(c.Request.URL.Path, "/pg/") && originTask.Status == model.TaskStatusFailure {
		publicTask.FailReason = originTask.FailReason
	}
	respBody, err = common.Marshal(dto.TaskResponse[any]{
		Code: "success",
		Data: publicTask,
	})
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "marshal_response_failed", http.StatusInternalServerError)
	}
	return
}

// arkNativePassthroughFetch 对 ArkNative（火山方舟官方协议透传）、Turbo API、Baidu DataBuilder
// （同为方舟官方协议形态，仅鉴权改 BCE AK/SK 签名）、WanNative（阿里 DashScope
// 官方协议透传）与 Ali（统一协议万相，上游同为 DashScope，官方路径提交的任务
// platform 记为 WanNative）渠道实时查询上游，返回上游原始响应体；顺便把最新
// 状态同步到本地任务。失败返回 nil（调用方回退本地快照）。
func arkNativePassthroughFetch(task *model.Task) []byte {
	channelModel, err := model.GetChannelById(task.ChannelId, true)
	if err != nil || (channelModel.Type != constant.ChannelTypeArkNative && channelModel.Type != constant.ChannelTypeTurboKZ &&
		channelModel.Type != constant.ChannelTypeSandAI &&
		channelModel.Type != constant.ChannelTypeBaiduDataBuilder && channelModel.Type != constant.ChannelTypeWanNative && channelModel.Type != constant.ChannelTypeAli) {
		return nil
	}
	logPrefix := "[ArkNative]"
	if channelModel.Type == constant.ChannelTypeSandAI {
		logPrefix = "[SandAI]"
	}
	if channelModel.Type == constant.ChannelTypeTurboKZ {
		logPrefix = "[TurboKZ]"
	}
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

	resp, err := adaptor.FetchTask(baseURL, channelModel.Key, map[string]any{
		"task_id": task.GetUpstreamTaskID(),
	}, channelModel.GetSetting().Proxy)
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
	if ti, parseErr := adaptor.ParseTaskResult(body); parseErr == nil && ti != nil {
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

	baseURL := constant.ChannelBaseURLs[channelModel.Type]
	if channelModel.GetBaseURL() != "" {
		baseURL = channelModel.GetBaseURL()
	}
	proxy := channelModel.GetSetting().Proxy
	adaptor := GetTaskAdaptor(constant.TaskPlatform(strconv.Itoa(channelModel.Type)))
	if adaptor == nil {
		return nil
	}

	resp, err := adaptor.FetchTask(baseURL, channelModel.Key, map[string]any{
		"task_id": task.GetUpstreamTaskID(),
		"action":  task.Action,
	}, proxy)
	if err != nil || resp == nil {
		return nil
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}

	ti, err := adaptor.ParseTaskResult(body)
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
	failReason := ""
	if task.Status == model.TaskStatusFailure && task.FailReason != "" {
		failReason = "task failed"
	}
	return &dto.PublicTaskDto{
		CreatedAt:  task.CreatedAt,
		UpdatedAt:  task.UpdatedAt,
		TaskID:     task.TaskID,
		Action:     task.Action,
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
		Data: task.Data,
	}
}

func TaskModel2Dto(task *model.Task) *dto.TaskDto {
	result := &dto.TaskDto{
		ID:            task.ID,
		CreatedAt:     task.CreatedAt,
		UpdatedAt:     task.UpdatedAt,
		TaskID:        task.TaskID,
		Platform:      string(task.Platform),
		UserId:        task.UserId,
		Group:         task.Group,
		ChannelId:     task.ChannelId,
		ChannelName:   task.ChannelName,
		ChannelInfo:   task.ChannelInfo,
		Quota:         task.Quota,
		Action:        task.Action,
		Status:        string(task.Status),
		FailReason:    task.FailReason,
		ResultURL:     task.GetResultURL(),
		SubmitTime:    task.SubmitTime,
		StartTime:     task.StartTime,
		FinishTime:    task.FinishTime,
		Progress:      task.Progress,
		Properties:    task.Properties,
		Username:      task.Username,
		Data:          task.Data,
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
