package turbokz

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel/task/arknative"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const videoVersion = "/api/v3"

var ModelList = []string{
	"dreamina-seedance-2-0-mini-260615-kz",
	"dreamina-seedance-2-0-fast-260128-kz",
	"dreamina-seedance-2-0-260128-kz",
	"dreamina-seedance-2-5-flash-261115-kz",
	"dreamina-seedance-2-5-260628-kz",
}

// TaskAdaptor 复用方舟的请求转换、模型映射和计费，仅为 Turbo API 处理版本路径和额外终态。
type TaskAdaptor struct {
	arknative.TaskAdaptor
}

// BaseURL 返回模型目录和视频任务共用的渠道根地址，保留反向代理前缀，兼容已填的视频版本路径。
func BaseURL(raw string) string {
	base := strings.TrimRight(strings.TrimSpace(raw), "/")
	if base == "" {
		return constant.ChannelBaseURLs[constant.ChannelTypeTurboKZ]
	}
	return strings.TrimRight(strings.TrimSuffix(base, videoVersion), "/")
}

// Init 只给内嵌适配器传入带版本的地址，供其 DoRequest 构造提交 URL，不改写原渠道上下文。
func (a *TaskAdaptor) Init(info *relaycommon.RelayInfo) {
	meta := *info.ChannelMeta
	meta.ChannelBaseUrl = BaseURL(meta.ChannelBaseUrl) + videoVersion
	a.TaskAdaptor.Init(&relaycommon.RelayInfo{ChannelMeta: &meta})
}

// ValidateRequestAndSetAction 复用方舟的 duration 和 metadata.duration 校验，额外限制
// 统一协议转换时可覆盖 duration 的 seconds，避免绕过预扣前的时长上限。
func (a *TaskAdaptor) ValidateRequestAndSetAction(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	if taskErr := a.TaskAdaptor.ValidateRequestAndSetAction(c, info); taskErr != nil {
		return taskErr
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	var req struct {
		Seconds *dto.IntValue `json:"seconds"`
	}
	if err := common.DecodeJson(storage, &req); err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	if req.Seconds != nil && (*req.Seconds < 0 || *req.Seconds > relaycommon.MaxTaskDurationSeconds) {
		return service.TaskErrorWrapperLocal(fmt.Errorf("seconds must be between 0 and %d", relaycommon.MaxTaskDurationSeconds), "invalid_seconds", http.StatusBadRequest)
	}
	return nil
}

// FetchTask 为实时查询和后台轮询传入的渠道根地址补齐视频版本路径。
func (a *TaskAdaptor) FetchTask(baseURL, key string, body map[string]any, proxy string) (*http.Response, error) {
	return a.TaskAdaptor.FetchTask(BaseURL(baseURL)+videoVersion, key, body, proxy)
}

// DeleteTask 按与查询一致的上游地址和凭据取消或删除任务。
func (a *TaskAdaptor) DeleteTask(baseURL, key, taskID, proxy string) (*http.Response, error) {
	return a.TaskAdaptor.DeleteTask(BaseURL(baseURL)+videoVersion, key, taskID, proxy)
}

// ParseTaskResult 将 Turbo 不计费的取消、过期终态交给现有失败退款流程，保留客户端响应原文。
func (a *TaskAdaptor) ParseTaskResult(body []byte) (*relaycommon.TaskInfo, error) {
	// 成品链接带临时签名，轮询日志只保留状态和任务 ID。
	result, err := taskcommon.ParseVolcTaskResult(body, "")
	if err != nil {
		return nil, err
	}
	status := gjson.GetBytes(body, "status").String()
	common.SysLog(fmt.Sprintf("[TurboKZ] task=%s status=%s", gjson.GetBytes(body, "id").String(), status))
	switch status {
	case "cancelled", "expired":
		result.Status = model.TaskStatusFailure
		result.Progress = "100%"
		result.Reason = gjson.GetBytes(body, "error.message").String()
		if result.Reason == "" {
			result.Reason = "upstream task " + status
		}
	}
	return result, nil
}

// GetModelList 返回本渠道支持的完整上游模型名。
func (*TaskAdaptor) GetModelList() []string {
	return ModelList
}

// GetChannelName 返回独立的视频渠道标识。
func (*TaskAdaptor) GetChannelName() string {
	return "turbo-kz"
}
