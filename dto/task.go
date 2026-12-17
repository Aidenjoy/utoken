package dto

import (
	"encoding/json"

	"github.com/QuantumNous/new-api/relaykit/types"
)

type TaskError struct {
	// NoRetry prevents duplicate upstream work after a response has been accepted.
	NoRetry    bool   `json:"-"`
	Code       string `json:"code"`
	Message    string `json:"message"`
	Data       any    `json:"data"`
	StatusCode int    `json:"-"`
	LocalError bool   `json:"-"`
	Error      error  `json:"-"`
	// APIError 保留本地生成的类型化错误（预扣费失败等），让控制器仍能读到真实的
	// error_code 与 SkipRetry / NoRecordErrorLog 选项。为空表示错误来自上游响应，
	// 控制器按 bad_response_status_code 归一化后再判重试与落错误日志。
	APIError *types.NewAPIError `json:"-"`
}

type TaskData interface {
	SunoDataResponse | []SunoDataResponse | string | any
}

const TaskSuccessCode = "success"

type TaskResponse[T TaskData] struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Data    T      `json:"data"`
}

func (t *TaskResponse[T]) IsSuccess() bool {
	return t.Code == TaskSuccessCode
}

type TaskDto struct {
	ID          int64  `json:"id"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
	TaskID      string `json:"task_id"`
	Platform    string `json:"platform"`
	UserId      int    `json:"user_id"`
	Group       string `json:"group"`
	ChannelId   int    `json:"channel_id"`
	ChannelName string `json:"channel_name,omitempty"`
	ChannelInfo string `json:"channel_info,omitempty"`
	Quota       int64  `json:"quota"`
	Action      string `json:"action"`
	Status      string `json:"status"`
	FailReason  string `json:"fail_reason"`
	ResultURL   string `json:"result_url,omitempty"` // 任务结果 URL（视频地址等）
	// LegacyVideoAvailable 标记历史任务仍可直接取回视频产物。
	LegacyVideoAvailable bool `json:"legacy_video_available,omitempty"`
	// ResultDiscarded marks a synchronous result that was returned inline and
	// never persisted; the UI must not offer artifact retrieval for it.
	ResultDiscarded bool            `json:"result_discarded,omitempty"`
	SubmitTime      int64           `json:"submit_time"`
	StartTime       int64           `json:"start_time"`
	FinishTime      int64           `json:"finish_time"`
	Progress        string          `json:"progress"`
	Properties      any             `json:"properties"`
	Username        string          `json:"username,omitempty"`
	Data            json.RawMessage `json:"data"`
	// RequestData 用户提交任务时的请求体快照（base64 已截断），见 model.Task.RequestData。
	RequestData json.RawMessage `json:"request_data,omitempty"`
	// 上游支付快照（进货成本），仅管理端 DTO；未配置折扣时省略，前端显示「—」。
	UpstreamPaidQuota *int64   `json:"upstream_paid_quota,omitempty"`
	UpstreamDiscount  *float64 `json:"upstream_discount,omitempty"`
	// 渠道应收 = tokens×官方价×（未优惠窗口内 100%，否则进货折扣）；
	// 渠道实收 = 应收 − 优惠余额抵扣（upstream_paid_quota）。历史行无应收
	// 快照时省略，前端回退展示实收。
	UpstreamReceivableQuota *int64         `json:"upstream_receivable_quota,omitempty"`
	UpstreamCreditDeducted  *int64         `json:"upstream_credit_deducted,omitempty"`
	BillingSource           string         `json:"billing_source,omitempty"`
	AdminInfo               *TaskAdminInfo `json:"admin_info,omitempty"`
	RootInfo                *TaskRootInfo  `json:"root_info,omitempty"`
}

// PublicTaskDto 是公开任务查询与外部任务日志的字段白名单。TaskDto 供管理后台
// 使用，含用户/渠道/计费和内部上游地址，绝不能直接返回给 API 调用方。
// UserId/Username 仅由代理商成员列表填充，普通用户与 API 查询始终省略。
type PublicTaskDto struct {
	CreatedAt  int64                `json:"created_at"`
	UpdatedAt  int64                `json:"updated_at"`
	TaskID     string               `json:"task_id"`
	UserId     int                  `json:"user_id,omitempty"`
	Username   string               `json:"username,omitempty"`
	Action     string               `json:"action"`
	Status     string               `json:"status"`
	FailReason string               `json:"fail_reason"`
	ResultURL  string               `json:"result_url,omitempty"`
	SubmitTime int64                `json:"submit_time"`
	StartTime  int64                `json:"start_time"`
	FinishTime int64                `json:"finish_time"`
	Progress   string               `json:"progress"`
	Properties PublicTaskProperties `json:"properties"`
	Data       json.RawMessage      `json:"data,omitempty"`
}

// PublicTaskProperties 只保留公开模型名；内部 Properties 还可能含 request_url、
// 上游任务参数等，不应整个透传。
type PublicTaskProperties struct {
	OriginModelName string `json:"origin_model_name,omitempty"`
}

type TaskPluginInfo struct {
	Key     string                `json:"key"`
	Name    string                `json:"name"`
	Version string                `json:"version,omitempty"`
	Author  *TaskPluginAuthorInfo `json:"author,omitempty"`
}

type TaskPluginAuthorInfo struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

type TaskPluginRuntimeInfo struct {
	Key        string `json:"key"`
	Version    string `json:"version"`
	APIVersion int    `json:"api_version"`
	Generation uint64 `json:"generation"`
}

type TaskAdminInfo struct {
	RequestID   string          `json:"request_id,omitempty"`
	RequestPath string          `json:"request_path,omitempty"`
	TaskPlugin  *TaskPluginInfo `json:"task_plugin,omitempty"`
}

type TaskRootInfo struct {
	TaskPlugin     *TaskPluginRuntimeInfo `json:"task_plugin,omitempty"`
	UpstreamTaskID string                 `json:"upstream_task_id,omitempty"`
	NodeName       string                 `json:"node_name,omitempty"`
}

type FetchReq struct {
	IDs []string `json:"ids"`
}
