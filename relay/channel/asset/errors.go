package asset

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/model"
)

// UpstreamError 是素材协议从上游拿到的结构化错误。
//
// 它存在的意义是让轮询侧能区分两类错误，而不必为每个错误码维护本地文案：
//   - 终端错误（Terminal）：上游明确判定这条素材本身不合规（如帧率/分辨率/编码/
//     参数非法），重试永远不会成功，应把素材标记为 failed 并把上游原因透出给前端；
//   - 可重试错误：限流、鉴权、服务端异常、网络抖动等，属于渠道/基础设施层面的临时
//     问题，素材保持 pending 继续轮询即可。
//
// 分类只依赖 HTTP 状态语义与火山 C 系列错误码结构，因此任何新的内容校验类错误
// （HTTP 400/422 或 C400xxx/C422xxx）都会自动被识别为终端错误并展示上游原文，
// 无需为每个错误码单独增加提示文案。
type UpstreamError struct {
	Protocol string // 协议名，仅用于日志定位（如 ark_official）
	Action   string // 触发动作（如 GetAsset）
	Status   int    // HTTP 状态码；0 表示 HTTP 200 但响应体携带业务错误，或网络层错误
	Code     string // 上游业务错误码（如 C400999 / InvalidAsset / INVALID_PARAMETER）
	Message  string // 上游人类可读错误原因
}

func (e *UpstreamError) Error() string {
	var b strings.Builder
	b.WriteString(e.Protocol)
	if e.Action != "" {
		b.WriteString(" ")
		b.WriteString(e.Action)
	}
	b.WriteString(" failed")
	if e.Code != "" {
		b.WriteString(" (code=")
		b.WriteString(e.Code)
		b.WriteString(")")
	}
	if e.Status != 0 {
		b.WriteString(" [http ")
		b.WriteString(strconv.Itoa(e.Status))
		b.WriteString("]")
	}
	if e.Message != "" {
		b.WriteString(": ")
		b.WriteString(e.Message)
	}
	return b.String()
}

// UserMessage 返回可直接展示给用户的失败原因（写入 asset.error_msg）。
// 直接采用上游原文——它已是具体的人类可读原因（如 “Frame rate must be between
// 23.8 FPS and 60 FPS.”），因此无需在本地维护错误码到文案的映射表。
func (e *UpstreamError) UserMessage() string {
	if msg := strings.TrimSpace(e.Message); msg != "" {
		return msg
	}
	if code := strings.TrimSpace(e.Code); code != "" {
		return code
	}
	return "upstream rejected the asset"
}

// Terminal 报告该错误是否为不可恢复的终端错误（重试无意义）。
//
// 规则：仅当上游以 400/422 语义明确拒绝素材内容或参数时才算终端错误——这正是
// 帧率/分辨率/编码/URL 非法等内容校验失败所处的类别。鉴权(401/403)、未找到(404)、
// 限流(408/429)、服务端(5xx)、网络抖动一律视为可重试，避免把渠道级/基础设施级的
// 临时问题误判成素材永久失败。
func (e *UpstreamError) Terminal() bool {
	switch e.effectiveStatus() {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return true
	default:
		return false
	}
}

// effectiveStatus 返回用于分类的 HTTP 状态：优先真实响应状态码；HTTP 200 但携带
// 业务错误时，尝试从火山 C 系列错误码（C+3 位 HTTP 状态+子码，如 C400999→400）解析。
func (e *UpstreamError) effectiveStatus() int {
	if e.Status != 0 {
		return e.Status
	}
	return httpStatusFromArkCode(e.Code)
}

// ClientRejectionStatus 返回应原样回给下游的 4xx 状态码；0 表示这次失败不是「请求本身
// 不合法」的上游拒绝（鉴权/未找到/限流/服务端/网络问题），网关应继续按 502/503 处理。
//
// 只覆盖参数与内容不合规这一类（400/422/413）：把它们前移成 4xx 并透传上游原文，
// 下游 SDK 才能识别为「不可重试的请求错误」；包成 502 UpstreamError 会被当成网关故障，
// 客户端按可重试处理后反复打上游。
func (e *UpstreamError) ClientRejectionStatus() int {
	switch status := e.effectiveStatus(); status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity, http.StatusRequestEntityTooLarge:
		return status
	default:
		return 0
	}
}

// httpStatusFromArkCode 解析火山 C 系列错误码内嵌的 HTTP 状态；非该格式返回 0。
func httpStatusFromArkCode(code string) int {
	c := strings.TrimSpace(code)
	if len(c) < 4 || (c[0] != 'C' && c[0] != 'c') {
		return 0
	}
	n, err := strconv.Atoi(c[1:4])
	if err != nil || n < 100 || n > 599 {
		return 0
	}
	return n
}

// terminalFailureResult 把终端性上游错误转成 failed 查询结果，供各协议 Query 复用；
// 可重试错误返回 nil，调用方应原样返回 error，让素材保持 pending 继续轮询。
func terminalFailureResult(err error) *QueryResult {
	var upErr *UpstreamError
	if errors.As(err, &upErr) && upErr.Terminal() {
		return &QueryResult{Status: model.AssetStatusFailed, ErrorCode: upErr.Code, ErrorMsg: upErr.UserMessage()}
	}
	return nil
}

// transientAssetErrorKeywords 是上游把平台/网关级故障写进素材记录或错误信封时的特征词。
// 网关侧常把「建组时上游 503」这类故障直接挂到素材上（Code=UpstreamError），必须靠文案
// 特征识别出来，否则会被当成素材本身不合规而永久判死。
// 只收平台级故障：素材自身的处理失败（如下载源文件超时、尺寸不合规）重试也不会成功，
// 必须保持 failed 并把原因透给用户，不能让素材无限期停在 pending。
var transientAssetErrorKeywords = []string{
	"serviceunavailable",
	"service unavailable",
	"service temporarily",
	"temporarily unavailable",
	"upstreamerror",
	"upstream error",
	"internalerror",
	"internal error",
	"internalservice",
	"internal service",
	"throttl",
	"rate limit",
	"ratelimit",
	"too many requests",
	"overloaded",
	"bad gateway",
	"gateway timeout",
}

// IsTransientAssetError 判断上游给出的素材级错误码/文案是否属于基础设施类瞬时故障。
// 这类错误与素材内容无关（限流、5xx、超时、网关内部异常），既不能把素材判为永久失败，
// 也不能原样回给下游——否则客户会把一次上游抖动当成素材报废并删掉它。
func IsTransientAssetError(code, message string) bool {
	if status := httpStatusFromArkCode(code); status == http.StatusRequestTimeout ||
		status == http.StatusTooManyRequests || status >= http.StatusInternalServerError {
		return true
	}
	haystack := strings.ToLower(strings.TrimSpace(code) + " " + strings.TrimSpace(message))
	if haystack == "" {
		return false
	}
	for _, keyword := range transientAssetErrorKeywords {
		if strings.Contains(haystack, keyword) {
			return true
		}
	}
	return false
}

// Transient 报告该错误是否属于平台应自行扛下的瞬时故障（限流、5xx、超时、网络抖动）。
// 与 Terminal() 互补：Terminal 只认内容类拒绝，其余一律不当成素材永久失败；
// Transient 进一步回答「这次失败要不要对外说成可重试的 503」。
func (e *UpstreamError) Transient() bool {
	switch status := e.effectiveStatus(); {
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		return false
	case status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= http.StatusInternalServerError:
		return true
	}
	return IsTransientAssetError(e.Code, e.Message)
}

// Retryable 报告平台是否应当原样重试该请求。仅覆盖「上游明确未受理」的错误
// （429/503 与限流类错误码）；结果不确定的超时不重试，避免在上游重复创建素材。
func (e *UpstreamError) Retryable() bool {
	switch e.effectiveStatus() {
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return true
	}
	return isThrottlingError(e.Code, e.Message)
}

// isThrottlingError 识别限流语义：错误码或文案里带限流特征。
func isThrottlingError(code, message string) bool {
	haystack := strings.ToLower(strings.TrimSpace(code) + " " + strings.TrimSpace(message))
	for _, keyword := range []string{"throttl", "rate limit", "ratelimit", "too many requests"} {
		if strings.Contains(haystack, keyword) {
			return true
		}
	}
	return false
}

// IsTransientUpstreamFailure 供控制层判断：这次上游失败是否属于平台应自行扛下的瞬时故障。
// 命中时对外回 503（可重试），且不透传上游原文。
func IsTransientUpstreamFailure(err error) bool {
	if err == nil {
		return false
	}
	var upErr *UpstreamError
	if errors.As(err, &upErr) {
		return upErr.Transient()
	}
	var netErr net.Error
	return errors.As(err, &netErr)
}

// retryableRequestError 报告平台是否应原样重试：上游明确未受理（429/503/限流码），
// 或连接层失败（请求未被上游受理）。超时结果不确定，不重试，避免上游重复创建素材。
func retryableRequestError(err error) bool {
	var upErr *UpstreamError
	if errors.As(err, &upErr) {
		return upErr.Retryable()
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		// 连接层失败说明请求未被上游受理，可安全重试；超时结果不确定，
		// 重试可能在上游重复创建素材。
		return !netErr.Timeout()
	}
	return false
}

// assetQueryResult 汇总各协议 Query 的共性：素材级错误只有在明确的内容类终态下才落
// failed 并透出原因；基础设施类瞬时错误一律保持 pending 且不写错误字段，等下一轮复查自愈。
func assetQueryResult(status, previewURL, errCode, errMsg string) *QueryResult {
	normalized := NormalizeUpstreamStatus(status)
	if normalized != model.AssetStatusFailed {
		return &QueryResult{Status: normalized, PreviewURL: previewURL}
	}
	if IsTransientAssetError(errCode, errMsg) {
		return &QueryResult{Status: model.AssetStatusPending, PreviewURL: previewURL}
	}
	return &QueryResult{Status: model.AssetStatusFailed, PreviewURL: previewURL, ErrorCode: errCode, ErrorMsg: errMsg}
}
