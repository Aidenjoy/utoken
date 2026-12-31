package sandai

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/task/arknative"
	"github.com/QuantumNous/new-api/relay/channel/task/doubao"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// Sand AI 限制单次生成和全部参考视频各自最多 30 秒。
const magiMaxSeconds = 30

// TaskAdaptor 复用方舟请求、鉴权和任务 ID 透传，独立处理 Sand AI 的计费回执。
// 官方只提供创建和查询，不嵌入方舟适配器以免意外实现 TaskDeleteAdaptor。
type TaskAdaptor struct {
	taskcommon.BaseBilling
	ark     arknative.TaskAdaptor
	baseURL string
	rawBody []byte
	seconds int
}

func (*TaskAdaptor) GetModelList() []string { return []string{constant.Magi25Model} }
func (*TaskAdaptor) GetChannelName() string { return "sandai" }

// SandAIArkBaseURL 只接受 Sand AI 官方方舟兼容入口，兼容省略版本的旧地址。
func SandAIArkBaseURL(baseURL string) (string, bool) {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		baseURL = constant.ChannelBaseURLs[constant.ChannelTypeSandAI]
	}
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		(!strings.EqualFold(u.Host, "api.sandai.cn") && !strings.EqualFold(u.Host, "api.sandai.cn:443")) {
		return "", false
	}
	switch strings.TrimSuffix(u.EscapedPath(), "/") {
	case "/compatible/ark", "/compatible/ark/api/v3":
		return constant.SandAIBaseURL, true
	}
	return "", false
}

func (a *TaskAdaptor) Init(info *relaycommon.RelayInfo) {
	a.baseURL, _ = SandAIArkBaseURL(info.ChannelBaseUrl)
	a.ark.Init(info)
}

func (a *TaskAdaptor) BuildRequestURL(_ *relaycommon.RelayInfo) (string, error) {
	if a.baseURL == "" {
		return "", fmt.Errorf("Sand AI requires its official Ark API URL")
	}
	return a.baseURL + "/contents/generations/tasks", nil
}

func (a *TaskAdaptor) BuildRequestHeader(c *gin.Context, req *http.Request, info *relaycommon.RelayInfo) error {
	return a.ark.BuildRequestHeader(c, req, info)
}

func (a *TaskAdaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, body io.Reader) (*http.Response, error) {
	return channel.DoTaskApiRequest(a, c, info, body)
}

func (a *TaskAdaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (string, []byte, *dto.TaskError) {
	return a.ark.DoResponse(c, resp, info)
}

// FetchTask 同时覆盖客户端实时查询及后台轮询，两处都可能传入未补齐版本路径的原始地址。
func (a *TaskAdaptor) FetchTask(baseURL, key string, body map[string]any, proxy string) (*http.Response, error) {
	base, ok := SandAIArkBaseURL(baseURL)
	if !ok {
		return nil, fmt.Errorf("Sand AI requires its official Ark API URL")
	}
	return a.ark.FetchTask(base, key, body, proxy)
}

type submitProbe struct {
	Model      string        `json:"model"`
	Resolution string        `json:"resolution"`
	Duration   *dto.IntValue `json:"duration"`
	Prompt     string        `json:"prompt"`
	Content    []struct {
		Type string `json:"type"`
	} `json:"content"`
}

// https://platform.sandai.cn/docs/ark-generations/ 目前仅支持 1080p。
// 先转换统一协议再校验，保证 metadata.duration 与 seconds 等覆盖值按实际发送值预扣。
func (a *TaskAdaptor) ValidateRequestAndSetAction(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	info.Action = constant.TaskActionGenerate
	if a.baseURL == "" {
		return service.TaskErrorWrapperLocal(fmt.Errorf("Sand AI requires its official Ark API URL"), "invalid_channel_url", http.StatusBadRequest)
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	body, err := io.ReadAll(storage)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	var req submitProbe
	if err := common.Unmarshal(body, &req); err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	if req.Model != constant.Magi25Model || (info.OriginModelName != "" && info.OriginModelName != req.Model) {
		return service.TaskErrorWrapperLocal(fmt.Errorf("Sand AI requires the model magi-2-5"), "invalid_model", http.StatusBadRequest)
	}
	info.OriginModelName = req.Model
	if len(req.Content) == 0 {
		if strings.TrimSpace(req.Prompt) == "" {
			return service.TaskErrorWrapperLocal(fmt.Errorf("prompt is required"), "invalid_request", http.StatusBadRequest)
		}
		var input relaycommon.TaskSubmitReq
		if err := common.Unmarshal(body, &input); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
		if len(input.Images) == 0 && input.Image != "" {
			input.Images = []string{input.Image}
		}
		if input.Metadata == nil {
			input.Metadata = make(map[string]any)
		}
		if _, ok := input.Metadata["duration"]; !ok && req.Duration != nil {
			input.Metadata["duration"] = *req.Duration
		}
		if _, ok := input.Metadata["resolution"]; !ok && req.Resolution != "" {
			input.Metadata["resolution"] = req.Resolution
		}
		if _, ok := input.Metadata["ratio"]; !ok {
			input.Metadata["ratio"] = gjson.GetBytes(body, "ratio").String()
		}
		// 统一协议可以带 Seedance 专属参数，即使为 false/0 也会导致 Sand AI 拒绝请求。
		for _, key := range []string{"frames", "output_format", "camera_fixed", "return_last_frame", "draft", "service_tier", "callback_url", "execution_expires_after", "priority", "tools"} {
			delete(input.Metadata, key)
		}
		converted, err := doubao.MarshalUnifiedRequestBody(&input)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
		body = converted
		req = submitProbe{}
		if err := common.Unmarshal(body, &req); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
	}
	if req.Duration == nil || (*req.Duration != -1 && (*req.Duration < 4 || *req.Duration > magiMaxSeconds)) {
		return service.TaskErrorWrapperLocal(fmt.Errorf("magi-2-5 duration must be -1 or 4–30 seconds"), "invalid_request", http.StatusBadRequest)
	}
	if res := strings.ToLower(strings.TrimSpace(req.Resolution)); res != "" && res != "1080p" {
		return service.TaskErrorWrapperLocal(fmt.Errorf("magi-2-5 only supports 1080p"), "unsupported_resolution", http.StatusBadRequest)
	}
	if _, ok := billing_setting.GetHappyWanTierPrice(constant.Magi25Model, "1080p"); !ok || billing_setting.GetBillingMode(req.Model) != billing_setting.BillingModeHappyWan {
		return service.TaskErrorWrapperLocal(fmt.Errorf("magi-2-5 requires a HappyWan 1080p output price"), "model_price_error", http.StatusBadRequest)
	}
	// 新对话的智能比例及含视频输入的请求会省略 ratio，Sand AI 要求显式传 adaptive。
	// 含 base64 素材的请求体可能很大，仅修改必须补充或规范化的字段。
	fields := make(map[string]any)
	if ratio := gjson.GetBytes(body, "ratio").String(); ratio == "" || ratio == "smart" {
		fields["ratio"] = "adaptive"
	}
	if req.Resolution != "1080p" {
		fields["resolution"] = "1080p"
	}
	if gjson.GetBytes(body, "duration").Type != gjson.Number {
		fields["duration"] = int(*req.Duration)
	}
	for key, value := range fields {
		var err error
		body, err = sjson.SetBytes(body, key, value)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
		}
	}
	a.rawBody = body
	info.HasVideoInput = false
	for _, item := range req.Content {
		if item.Type == "video_url" {
			info.HasVideoInput = true
			break
		}
	}
	a.seconds = int(*req.Duration)
	if a.seconds == -1 {
		// 沿用 HappyWan 智能时长预估值，实际结算只看上游返回的秒数。
		a.seconds = 5
	}
	info.WanResolution = "1080p"
	return nil
}

func (a *TaskAdaptor) BuildRequestBody(_ *gin.Context, info *relaycommon.RelayInfo) (io.Reader, error) {
	if info.UpstreamModelName != "" && info.UpstreamModelName != constant.Magi25Model {
		return nil, fmt.Errorf("Sand AI requires the upstream model magi-2-5")
	}
	return bytes.NewReader(a.rawBody), nil
}

func (a *TaskAdaptor) EstimateBilling(_ *gin.Context, _ *relaycommon.RelayInfo) map[string]float64 {
	return map[string]float64{"seconds": float64(a.seconds)}
}

// /v1/videos/:id 使用与方舟同结构的任务快照转换成公开响应。
func (*TaskAdaptor) ConvertToOpenAIVideo(task *model.Task) ([]byte, error) {
	return (&doubao.TaskAdaptor{}).ConvertToOpenAIVideo(task)
}

// Sand AI 的计费秒数位于 usage.details，不从用户请求或参考素材个数推算输入时长。
func (*TaskAdaptor) ParseTaskResult(body []byte) (*relaycommon.TaskInfo, error) {
	result, err := taskcommon.ParseVolcTaskResult(body, "")
	if err != nil {
		return nil, err
	}
	status := gjson.GetBytes(body, "status").String()
	switch status {
	case "expired", "cancelled":
		result.Status = model.TaskStatusFailure
		result.Progress = "100%"
		result.Reason = gjson.GetBytes(body, "error.message").String()
		if result.Reason == "" {
			result.Reason = "upstream task " + status
		}
		return result, nil
	}
	if result.Status != model.TaskStatusSuccess {
		return result, nil
	}
	// 本模型按秒计费，即便 usage 不完整也不允许按 token 回退。
	result.TotalTokens = 0
	if result.Resolution == "" {
		result.Resolution = "1080p"
	}
	details := gjson.GetBytes(body, "usage.details")
	if in := details.Get("input_video_duration"); in.Type == gjson.Number && in.Float() > 0 && in.Float() <= magiMaxSeconds {
		result.InputDuration = in.Float()
	}
	out := details.Get("output_video_duration")
	if out.Type == gjson.Number && out.Float() > 0 && out.Float() <= magiMaxSeconds && out.Float() == float64(out.Int()) {
		result.OutputDuration = out.Float()
	} else if result.Duration > 0 && result.Duration <= magiMaxSeconds {
		result.OutputDuration = result.Duration
	}
	result.Duration = result.OutputDuration
	return result, nil
}

func (*TaskAdaptor) AdjustBillingOnComplete(task *model.Task, result *relaycommon.TaskInfo) int {
	if task == nil || result == nil || result.Status != model.TaskStatusSuccess || result.OutputDuration <= 0 || !strings.EqualFold(result.Resolution, "1080p") {
		return 0
	}
	tier, ok := billing_setting.GetHappyWanTierPrice(constant.Magi25Model, "1080p")
	if !ok || billing_setting.GetBillingMode(constant.Magi25Model) != billing_setting.BillingModeHappyWan {
		return 0
	}
	quota, _ := service.ComputeTaskQuotaByInputOutputSeconds(task, result.InputDuration, result.OutputDuration, tier.Input, tier.Output)
	return quota
}
