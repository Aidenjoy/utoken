package doubao

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	kitdto "github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"

	"github.com/gin-gonic/gin"
	"github.com/pkg/errors"
	"github.com/samber/lo"
)

// ============================
// Request / Response structures
// ============================

type ContentItem struct {
	Type     string    `json:"type,omitempty"`
	Text     string    `json:"text,omitempty"`
	ImageURL *MediaURL `json:"image_url,omitempty"`
	VideoURL *MediaURL `json:"video_url,omitempty"`
	AudioURL *MediaURL `json:"audio_url,omitempty"`
	Role     string    `json:"role,omitempty"`
}

type MediaURL struct {
	URL string `json:"url,omitempty"`
}

type requestPayload struct {
	Model                 string            `json:"model"`
	Content               []ContentItem     `json:"content,omitempty"`
	CallbackURL           string            `json:"callback_url,omitempty"`
	ReturnLastFrame       *kitdto.BoolValue `json:"return_last_frame,omitempty"`
	ServiceTier           string            `json:"service_tier,omitempty"`
	ExecutionExpiresAfter *kitdto.IntValue  `json:"execution_expires_after,omitempty"`
	GenerateAudio         *kitdto.BoolValue `json:"generate_audio,omitempty"`
	Draft                 *kitdto.BoolValue `json:"draft,omitempty"`
	Tools                 []struct {
		Type string `json:"type,omitempty"`
	} `json:"tools,omitempty"`
	SafetyIdentifier string            `json:"safety_identifier,omitempty"`
	Priority         *kitdto.IntValue  `json:"priority,omitempty"`
	Resolution       string            `json:"resolution,omitempty"`
	Ratio            string            `json:"ratio,omitempty"`
	Duration         *kitdto.IntValue  `json:"duration,omitempty"`
	Frames           *kitdto.IntValue  `json:"frames,omitempty"`
	Seed             *kitdto.IntValue  `json:"seed,omitempty"`
	CameraFixed      *kitdto.BoolValue `json:"camera_fixed,omitempty"`
	Watermark        *kitdto.BoolValue `json:"watermark,omitempty"`
}

type responsePayload struct {
	ID    string `json:"id"` // task_id
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// ============================
// Adaptor implementation
// ============================

type TaskAdaptor struct {
	taskcommon.BaseBilling
	ChannelType int
	apiKey      string
	baseURL     string
}

func (a *TaskAdaptor) Init(info *relaycommon.RelayInfo) {
	a.ChannelType = info.ChannelType
	a.baseURL = info.ChannelBaseUrl
	a.apiKey = info.ApiKey
}

// ValidateRequestAndSetAction parses body, validates fields and sets default action.
func (a *TaskAdaptor) ValidateRequestAndSetAction(c *gin.Context, info *relaycommon.RelayInfo) (taskErr *dto.TaskError) {
	// Accept only POST /v1/video/generations as "generate" action.
	if taskErr = relaycommon.ValidateBasicTaskRequest(c, info, constant.TaskActionImageToVideo); taskErr != nil {
		return taskErr
	}
	// seedance：用户显式指定了模型未配置单价的分辨率时提前拦截
	// （400 此模型暂不支持该参数），避免提交上游后才失败，也避免按错误分辨率预扣费。
	// 同时把分辨率/视频输入落入 info，供预扣费按档绝对单价合成模型倍率。
	if req, err := relaycommon.GetTaskRequest(c); err == nil {
		modelName := info.OriginModelName
		if modelName == "" {
			modelName = req.Model
		}
		resolution, _ := req.Metadata["resolution"].(string)
		hasVideo := hasVideoInMetadata(req.Metadata)
		info.SeedanceResolution = resolution
		info.HasVideoInput = hasVideo
		if verr := ValidateResolutionSupported(modelName, resolution, hasVideo); verr != nil {
			return service.TaskErrorWrapperLocal(verr, "invalid_request", http.StatusBadRequest)
		}
	}
	return nil
}

// BuildRequestURL constructs the upstream URL.
func (a *TaskAdaptor) BuildRequestURL(_ *relaycommon.RelayInfo) (string, error) {
	return taskcommon.BuildVolcTaskURL(a.baseURL, "/contents/generations/tasks"), nil
}

// BuildRequestHeader sets required headers.
func (a *TaskAdaptor) BuildRequestHeader(_ *gin.Context, req *http.Request, _ *relaycommon.RelayInfo) error {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	return nil
}

// EstimateBilling 根据请求 metadata 中的输出分辨率与是否包含视频输入，返回相对基准价的计费 OtherRatio。
func (a *TaskAdaptor) EstimateBilling(c *gin.Context, info *relaycommon.RelayInfo) map[string]float64 {
	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return nil
	}
	hasVideo := hasVideoInMetadata(req.Metadata)
	// 记录是否含视频输入，提交后存入 BillingContext.HasVideo，供结算阶段按响应分辨率重算
	info.HasVideoInput = hasVideo
	// 绝对单价模式（管理员已配置 seedance_config）：档价已在 ModelPriceHelperPerCall 中
	// 按档价/2 合成进 PriceData.ModelRatio，不再追加 video_input 相对倍率。
	if _, hasCfg := billing_setting.GetSeedanceConfig(info.OriginModelName); hasCfg {
		return nil
	}
	resolution, _ := req.Metadata["resolution"].(string)
	ratio, status := GetVideoInputRatio(info.OriginModelName, resolution, hasVideo)
	if status != VideoRatioOK || ratio == 1.0 {
		return nil
	}
	return map[string]float64{"video_input": ratio}
}

// AdjustBillingOnComplete 任务完成时按上游响应的实际分辨率重算 seedance 计费。
func (a *TaskAdaptor) AdjustBillingOnComplete(task *model.Task, taskResult *relaycommon.TaskInfo) int64 {
	return AdjustSeedanceBillingOnComplete(task, taskResult)
}

// AdjustSeedanceBillingOnComplete 是 doubao / arknative 共用的 seedance 完成结算逻辑：
// 提交时预估用的是请求分辨率，可能与上游实际输出分辨率不同（如未指定分辨率时
// 上游自选默认档），此处以响应 resolution + 提交时记录的 hasVideo 重算 video_input 倍率，
// 更新 BillingContext 后复用 service.ComputeTaskQuotaByTokens（含分组倍率与饱和）计算最终额度。
// 返回 > 0 时触发差额结算；返回 0 表示保持既有估算（响应缺分辨率 / 不支持 / 未配置倍率）。
func AdjustSeedanceBillingOnComplete(task *model.Task, taskResult *relaycommon.TaskInfo) int64 {
	if task == nil || taskResult == nil || taskResult.TotalTokens <= 0 {
		return 0
	}
	// 响应未返回分辨率时不覆盖提交估算，避免误降到基准档
	resolution := strings.TrimSpace(taskResult.Resolution)
	if resolution == "" {
		return 0
	}
	bc := task.PrivateData.BillingContext
	if bc == nil {
		return 0
	}
	modelName := bc.OriginModelName
	if modelName == "" {
		modelName = task.Properties.OriginModelName
	}
	// 绝对单价模式（管理员已配置 seedance_config）：按响应分辨率档价/2 合成模型倍率
	// 覆盖提交估算快照后重算；档价即每百万 token 实际单价，不使用 video_input 相对倍率。
	if _, hasCfg := billing_setting.GetSeedanceConfig(modelName); hasCfg {
		tierPrice, ok := billing_setting.GetSeedanceTierPrice(modelName, resolution, bc.HasVideo)
		if !ok {
			// 响应分辨率档无有效单价：保持提交估算，交由默认 token 重算
			return 0
		}
		bc.ModelRatio = tierPrice / 2
		if bc.OtherRatios != nil {
			delete(bc.OtherRatios, "video_input")
		}
		quota, ok := service.ComputeTaskQuotaByTokens(task, taskResult.TotalTokens)
		if !ok || quota <= 0 {
			return 0
		}
		return quota
	}
	ratio, status := GetVideoInputRatio(modelName, resolution, bc.HasVideo)
	if status != VideoRatioOK {
		// 响应分辨率不在配置内（或模型无单价配置）：保持提交估算，交由默认 token 重算
		return 0
	}
	// 用响应分辨率对应的倍率更新快照，保留其它附加倍率
	if bc.OtherRatios == nil {
		bc.OtherRatios = make(map[string]float64)
	}
	if ratio == 1.0 {
		delete(bc.OtherRatios, "video_input")
	} else {
		bc.OtherRatios["video_input"] = ratio
	}
	quota, ok := service.ComputeTaskQuotaByTokens(task, taskResult.TotalTokens)
	if !ok || quota <= 0 {
		return 0
	}
	return quota
}

// hasVideoInMetadata 直接检查 metadata 的 content 数组是否包含 video_url 条目，
// 避免构建完整的上游 requestPayload。
func hasVideoInMetadata(metadata map[string]interface{}) bool {
	if metadata == nil {
		return false
	}
	// Check video_urls field (reference mode uploads)
	if videoURLs, ok := metadata["video_urls"].([]interface{}); ok && len(videoURLs) > 0 {
		return true
	}
	contentRaw, ok := metadata["content"]
	if !ok {
		return false
	}
	contentSlice, ok := contentRaw.([]interface{})
	if !ok {
		return false
	}
	for _, item := range contentSlice {
		itemMap, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		if itemMap["type"] == "video_url" {
			return true
		}
		if _, has := itemMap["video_url"]; has {
			return true
		}
	}
	return false
}

// BuildRequestBody converts request into Doubao specific format.
func (a *TaskAdaptor) BuildRequestBody(c *gin.Context, info *relaycommon.RelayInfo) (io.Reader, error) {
	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return nil, err
	}

	body, err := convertToRequestPayload(&req)
	if err != nil {
		return nil, errors.Wrap(err, "convert request payload failed")
	}
	if info.IsModelMapped {
		body.Model = info.UpstreamModelName
	} else {
		info.UpstreamModelName = body.Model
	}
	data, err := common.Marshal(body)
	if err != nil {
		return nil, err
	}

	// Log the request payload (truncate image data to avoid flooding logs)
	logBody := *body
	for i := range logBody.Content {
		if logBody.Content[i].ImageURL != nil && len(logBody.Content[i].ImageURL.URL) > 100 {
			logBody.Content[i].ImageURL.URL = logBody.Content[i].ImageURL.URL[:80] + "...(truncated)"
		}
	}
	if logData, err := common.Marshal(logBody); err == nil {
		common.SysLog(fmt.Sprintf("[DoubaoVideo] Submit request body: %s", string(logData)))
	} else {
		common.SysLog(fmt.Sprintf("[DoubaoVideo] Submit request model=%s content_count=%d", body.Model, len(body.Content)))
	}

	return bytes.NewReader(data), nil
}

// DoRequest delegates to common helper.
func (a *TaskAdaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (*http.Response, error) {
	return channel.DoTaskApiRequest(a, c, info, requestBody)
}

// ParseResponse handles upstream response. 只解析不写客户端：OpenAI 格式响应
// 作为 ClientResponse 交由控制器在任务落库与计费结算之后呈现。
func (a *TaskAdaptor) ParseResponse(_ *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (submitted *channel.TaskSubmitResponse, taskErr *dto.TaskError) {
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		taskErr = service.TaskErrorWrapper(err, "read_response_body_failed", http.StatusInternalServerError)
		return
	}
	_ = resp.Body.Close()

	// Log the raw response
	common.SysLog(fmt.Sprintf("[DoubaoVideo] Submit response status=%d body=%s", resp.StatusCode, string(responseBody)))

	// Check for HTTP error status
	if resp.StatusCode != http.StatusOK {
		var errResp responsePayload
		if err := common.Unmarshal(responseBody, &errResp); err == nil && errResp.Error.Message != "" {
			common.SysError(fmt.Sprintf("[DoubaoVideo] Upstream error: code=%s message=%s", errResp.Error.Code, errResp.Error.Message))
			taskErr = service.TaskErrorWrapper(fmt.Errorf("upstream error: %s - %s", errResp.Error.Code, errResp.Error.Message), "upstream_error", resp.StatusCode)
		} else {
			common.SysError(fmt.Sprintf("[DoubaoVideo] Upstream returned status %d: %s", resp.StatusCode, string(responseBody)))
			taskErr = service.TaskErrorWrapper(fmt.Errorf("upstream returned status %d: %s", resp.StatusCode, string(responseBody)), "upstream_error", resp.StatusCode)
		}
		return
	}

	// Parse Doubao response
	var dResp responsePayload
	if err := common.Unmarshal(responseBody, &dResp); err != nil {
		taskErr = service.TaskErrorWrapper(errors.Wrapf(err, "body: %s", responseBody), "unmarshal_response_body_failed", http.StatusInternalServerError)
		return
	}

	if dResp.ID == "" {
		common.SysError(fmt.Sprintf("[DoubaoVideo] task_id is empty in response: %s", string(responseBody)))
		taskErr = service.TaskErrorWrapper(fmt.Errorf("task_id is empty"), "invalid_response", http.StatusInternalServerError)
		return
	}

	common.SysLog(fmt.Sprintf("[DoubaoVideo] Task submitted successfully: id=%s", dResp.ID))

	ov := kitdto.NewOpenAIVideo()
	ov.ID = info.PublicTaskID
	ov.TaskID = info.PublicTaskID
	ov.CreatedAt = time.Now().Unix()
	ov.Model = info.OriginModelName

	return &channel.TaskSubmitResponse{
		UpstreamTaskID: dResp.ID,
		TaskData:       responseBody,
		ClientResponse: ov,
	}, nil
}

// FetchTask fetch task status
func (a *TaskAdaptor) FetchTask(baseUrl, key string, task *model.Task, proxy string) (*http.Response, error) {
	if task == nil {
		return nil, fmt.Errorf("invalid task_id")
	}
	taskID := task.GetUpstreamTaskID()
	if taskID == "" {
		return nil, fmt.Errorf("invalid task_id")
	}

	uri := taskcommon.BuildVolcTaskURL(baseUrl, fmt.Sprintf("/contents/generations/tasks/%s", taskID))

	req, err := http.NewRequest(http.MethodGet, uri, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)

	client, err := service.GetHttpClientWithProxy(proxy)
	if err != nil {
		return nil, fmt.Errorf("new proxy http client failed: %w", err)
	}
	return client.Do(req)
}

func (a *TaskAdaptor) GetModelList() []string {
	return ModelList
}

func (a *TaskAdaptor) GetChannelName() string {
	return ChannelName
}

func convertToRequestPayload(req *relaycommon.TaskSubmitReq) (*requestPayload, error) {
	r := requestPayload{
		Model:   req.Model,
		Content: []ContentItem{},
	}

	// Add images if present — Volcengine API requires `role` for image contents
	mode := ""
	if m, ok := req.Metadata["mode"]; ok {
		if ms, ok := m.(string); ok {
			mode = ms
		}
	}
	if req.HasImage() {
		for i, imgURL := range req.Images {
			role := "reference_image"
			if mode == "first_last_frame" {
				if i == 0 {
					role = "first_frame"
				} else {
					role = "last_frame"
				}
			} else if mode == "first_frame" {
				role = "first_frame"
			}
			r.Content = append(r.Content, ContentItem{
				Type: "image_url",
				ImageURL: &MediaURL{
					URL: imgURL,
				},
				Role: role,
			})
		}
	}

	metadata := req.Metadata
	if err := taskcommon.UnmarshalMetadata(metadata, &r); err != nil {
		return nil, errors.Wrap(err, "unmarshal metadata failed")
	}

	// 火山方舟 resolution 枚举为小写（480p/720p/1080p/4k），而前端 Playground 传大写（480P/4K），
	// 归一化后再发给上游，避免官方 Ark 或严格透传的中转站拒绝请求。
	r.Resolution = strings.ToLower(strings.TrimSpace(r.Resolution))

	// Ark 约束：首帧/首尾帧生成不接受固定画幅（InvalidParameter.TaskTypeConstraint），
	// 输出比例跟随首帧图片，ratio 只能为 adaptive
	if mode == "first_frame" || mode == "first_last_frame" {
		r.Ratio = "adaptive"
	}

	// 火山方舟默认给视频盖水印：未显式传 watermark 时默认关闭去水印，
	// 显式传值（含 true）原样透传。
	if r.Watermark == nil {
		r.Watermark = lo.ToPtr(kitdto.BoolValue(false))
	}

	// Add video/audio reference URLs from metadata (reference mode)
	if videoURLs, ok := metadata["video_urls"].([]interface{}); ok {
		for _, vu := range videoURLs {
			if url, ok := vu.(string); ok && url != "" {
				r.Content = append(r.Content, ContentItem{
					Type:     "video_url",
					VideoURL: &MediaURL{URL: url},
					Role:     "reference_video",
				})
			}
		}
	}
	if audioURLs, ok := metadata["audio_urls"].([]interface{}); ok {
		for _, au := range audioURLs {
			if url, ok := au.(string); ok && url != "" {
				r.Content = append(r.Content, ContentItem{
					Type:     "audio_url",
					AudioURL: &MediaURL{URL: url},
					Role:     "reference_audio",
				})
			}
		}
	}

	if sec, _ := strconv.Atoi(req.Seconds); sec > 0 {
		r.Duration = lo.ToPtr(kitdto.IntValue(sec))
	}

	r.Content = lo.Reject(r.Content, func(c ContentItem, _ int) bool { return c.Type == "text" })
	r.Content = append(r.Content, ContentItem{
		Type: "text",
		Text: req.Prompt,
	})

	return &r, nil
}

// MarshalUnifiedRequestBody 将统一视频协议（prompt/images/metadata）转为火山方舟原生请求体。
// arknative 渠道的统一协议兼容分支复用，保证两渠道转换规则一致。
func MarshalUnifiedRequestBody(req *relaycommon.TaskSubmitReq) ([]byte, error) {
	body, err := convertToRequestPayload(req)
	if err != nil {
		return nil, err
	}
	return common.Marshal(body)
}

func (a *TaskAdaptor) ParseTaskResult(_ *model.Task, _ *http.Response, respBody []byte) (*relaycommon.TaskInfo, error) {
	return taskcommon.ParseVolcTaskResult(respBody, "[DoubaoVideo]")
}

func (a *TaskAdaptor) ConvertToOpenAIVideo(originTask *model.Task) ([]byte, error) {
	var dResp taskcommon.VolcTaskResponse
	if err := common.Unmarshal(originTask.Data, &dResp); err != nil {
		return nil, errors.Wrap(err, "unmarshal doubao task data failed")
	}

	openAIVideo := kitdto.NewOpenAIVideo()
	openAIVideo.ID = originTask.TaskID
	openAIVideo.TaskID = originTask.TaskID
	openAIVideo.Status = originTask.Status.ToVideoStatus()
	openAIVideo.SetProgressStr(originTask.Progress)
	openAIVideo.SetMetadata("url", dResp.VideoURL())
	openAIVideo.CreatedAt = originTask.CreatedAt
	openAIVideo.CompletedAt = originTask.UpdatedAt
	openAIVideo.Model = originTask.Properties.OriginModelName

	if dResp.Status == "failed" {
		openAIVideo.Error = &kitdto.OpenAIVideoError{
			Message: dResp.Error.Message,
			Code:    dResp.Error.Code,
		}
	}

	return common.Marshal(openAIVideo)
}
