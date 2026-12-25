package modelclient

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// ChannelError 对外只提供本站分类和提示。受理状态未知时用不带重试建议的原因。
type ChannelError struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	Reason     string `json:"-"`
	SourceCode string `json:"-"`
}

// channelTransportError 隐藏包含渠道地址的网络错误，保留错误链供超时和重试判断。
type channelTransportError struct{ cause error }

// Error 返回固定提示，避免把请求地址写入生成任务或日志。
func (e *channelTransportError) Error() string { return "模型服务连接异常" }

// Unwrap 允许内部调用方继续使用 errors.Is 和 errors.As 检查原错误。
func (e *channelTransportError) Unwrap() error { return e.cause }

// DescribeChannelError 从 error 字段或错误响应中识别原因，不能用上游文案拼接提示或决定扣退。
func DescribeChannelError(raw []byte, status int) ChannelError {
	var detail struct{ Code, Type, Message string }
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && len(raw) <= 64<<10 {
		// 非 2xx 的响应通常比任务查询多一层 error 包装。
		if status != http.StatusOK {
			var envelope struct{ Error *json.RawMessage }
			if common.Unmarshal(raw, &envelope) == nil && envelope.Error != nil {
				raw = *envelope.Error
			}
		}
		if raw[0] == '"' {
			_ = common.Unmarshal(raw, &detail.Message)
		} else {
			_ = common.Unmarshal(raw, &detail)
		}
	}
	code := strings.TrimSpace(detail.Code)
	if code == "" {
		code = strings.TrimSpace(detail.Type)
	}
	// 仅记录确切匹配的枚举。未知错误码也可能携带任务号、地址或凭据。
	source := "other"
	switch code {
	case "OutputVideoSensitiveContentDetected.PolicyViolation", "OutputImageSensitiveContentDetected",
		"InputImageSensitiveContentDetected.PrivacyInformation", "InputTextSensitiveContentDetected",
		"InputImageSensitiveContentDetected", "OutputVideoSensitiveContentDetected",
		"content_policy_violation", "content_filter", "invalid_request_error", "context_length_exceeded",
		"rate_limit_exceeded", "model_not_found", "InvalidParameter":
		source = code
	}
	out := ChannelError{SourceCode: source}
	var advice string
	reason := strings.ToLower(code + " " + detail.Message)
	switch {
	case strings.Contains(reason, "privacyinformation"), strings.Contains(reason, "real person"):
		out.Code, out.Reason, advice = "content_policy", "参考素材未通过隐私审核", "请更换素材后重试"
	case strings.HasPrefix(reason, "input") && strings.Contains(reason, "sensitivecontent"):
		out.Code, out.Reason, advice = "content_policy", "输入内容未通过内容安全审核", "请调整提示词或参考素材后重试"
	case strings.Contains(reason, "sensitivecontent"), strings.Contains(reason, "content_policy"),
		strings.Contains(reason, "content_filter"), strings.Contains(reason, "policyviolation"),
		strings.Contains(reason, "copyright restrictions"), strings.Contains(reason, "content policy"):
		out.Code, out.Reason, advice = "content_policy", "生成结果未通过内容安全审核", "请调整提示词或参考图后重试"
	case strings.Contains(reason, "context_length_exceeded"), strings.Contains(reason, "maximum context length"):
		out.Code, out.Reason, advice = "context_length_exceeded", "输入内容超出模型长度限制", "请缩短后重试"
	case status == http.StatusTooManyRequests, strings.Contains(reason, "ratelimit"), strings.Contains(reason, "rate_limit"):
		out.Code, out.Reason, advice = "rate_limit", "模型请求过于频繁", "请稍后再试"
	case strings.Contains(reason, "model_not_found"), strings.Contains(reason, "modelnotfound"):
		out.Code, out.Reason, advice = "model_unavailable", "当前模型不可用", "请更换模型或联系管理员"
	case status == http.StatusBadRequest, status == http.StatusUnprocessableEntity,
		strings.Contains(reason, "invalidparameter"), strings.Contains(reason, "invalid_request_error"):
		out.Code, out.Reason, advice = "invalid_parameter", "模型不支持当前请求参数", "请检查输入和生成设置"
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		out.Code, out.Reason, advice = "model_unavailable", "模型服务访问受限", "请联系管理员"
	case status == http.StatusRequestTimeout, status == http.StatusGatewayTimeout:
		out.Code, out.Reason = "timeout", "等待模型服务响应超时"
	case status == http.StatusConflict:
		out.Code, out.Reason = "request_conflict", "模型请求发生冲突"
	case status >= 500:
		out.Code, out.Reason = "service_unavailable", "模型服务暂时不可用"
	default:
		out.Code, out.Reason = "request_failed", "模型未返回可展示的具体原因"
	}
	out.Message = out.Reason
	if advice != "" {
		out.Message += "，" + advice
	}
	return out
}
