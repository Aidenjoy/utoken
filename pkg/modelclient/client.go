package modelclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

const maxJSONResponseSize = 64 << 20

// ChannelServiceID 是统一渠道的保留服务编号，历史个人服务沿用原主键。
const ChannelServiceID = 2147483647

// Config 是本次调用绑定的模型和凭证，APIKey 不写日志、不回传。
type Config struct {
	ServiceID         int
	CredentialVersion int
	BaseURL           string
	APIKey            string `json:"-"`
	Model             string
}

// UpstreamError preserves the external service status without adding local billing semantics.
type UpstreamError struct {
	StatusCode int
	Message    string
	Channel    *ChannelError `json:"-"`
}

func (e *UpstreamError) Error() string {
	return fmt.Sprintf("模型服务返回 %d: %s", e.StatusCode, e.Message)
}

// Model describes an external model returned by GET /v1/models.
type Model struct {
	Created                int64          `json:"created,omitempty"`
	SupportedEndpointTypes []string       `json:"supported_endpoint_types,omitempty"`
	ID                     string         `json:"id"`
	Object                 string         `json:"object,omitempty"`
	OwnedBy                string         `json:"owned_by,omitempty"`
	Capabilities           map[string]any `json:"capabilities,omitempty"`
}

// NormalizeBaseURL validates a user-controlled endpoint and canonicalizes its trailing slash.
func NormalizeBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("Base URL 必须是有效的 HTTP(S) 地址，且不能包含用户信息、查询参数或片段")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", errors.New("Base URL 仅支持 HTTP(S)")
	}
	if u.Scheme == "http" && !privateHostAllowed(u) {
		return "", errors.New("HTTP Base URL 仅允许用于显式授权的本地测试或私有地址白名单")
	}
	if err := validateHost(u); err != nil {
		return "", err
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String(), nil
}

func privateHostAllowed(u *url.URL) bool {
	host := strings.ToLower(u.Hostname())
	if host == "" || isMetadataHost(host) {
		return false
	}
	for _, item := range strings.Split(os.Getenv("CREATIVE_MODEL_ALLOWED_HOSTS"), ",") {
		item = strings.ToLower(strings.TrimSpace(item))
		if item != "" && (item == host || item == strings.ToLower(u.Host)) {
			return true
		}
	}
	ip := net.ParseIP(host)
	if ip != nil && ip.IsLoopback() {
		return os.Getenv("CREATIVE_MODEL_ALLOW_LOOPBACK") == "true"
	}
	return false
}

func isMetadataHost(host string) bool {
	if host == "metadata.google.internal" || host == "metadata.internal" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.String() == "169.254.169.254"
}

func validateHost(u *url.URL) error {
	host := strings.ToLower(u.Hostname())
	if host == "" || isMetadataHost(host) {
		return errors.New("Base URL 主机无效或指向云元数据服务")
	}
	if privateHostAllowed(u) {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil {
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
			return errors.New("Base URL 指向未授权的回环、私有或特殊网络地址")
		}
	}
	return nil
}

func endpoint(baseURL, path string) (string, error) {
	base, err := NormalizeBaseURL(baseURL)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(path, "/") || strings.Contains(path, "//") {
		return "", errors.New("模型接口路径无效")
	}
	// 仅去掉 Base URL 与请求路径重合的完整段，保留自定义网关前缀。
	_, hostPath, _ := strings.Cut(base, "://") // 避免把名为 api 的主机当作 /api 路径。
	for _, prefix := range []string{"/api/v3", "/api/v1", "/api", "/v1"} {
		if strings.HasSuffix(hostPath, prefix) && strings.HasPrefix(path, prefix+"/") {
			path = strings.TrimPrefix(path, prefix)
			break
		}
	}
	return base + path, nil
}

func newHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   20,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
	}
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		u := &url.URL{Scheme: "https", Host: net.JoinHostPort(host, port)}
		if err := validateHost(u); err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		for _, resolved := range ips {
			candidate := &url.URL{Scheme: "https", Host: net.JoinHostPort(resolved.IP.String(), port)}
			if err := validateHost(candidate); err != nil {
				return nil, errors.New("模型服务 DNS 解析到未授权网络地址")
			}
		}
		// Connect only to an address already validated above, never resolve the hostname twice.
		var last error
		for _, resolved := range ips {
			conn, e := dialer.DialContext(ctx, network, net.JoinHostPort(resolved.IP.String(), port))
			if e == nil {
				return conn, nil
			}
			last = e
		}
		if last == nil {
			last = errors.New("模型服务无可用地址")
		}
		return nil, last
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// 仅查询复用连接。写请求继续使用独立连接，避免连接复用改变自动重试语义。
var queryClient = newHTTPClient()

// Do executes an authenticated request. Redirects are returned as errors and never receive the key.
func Do(ctx context.Context, cfg Config, method, path string, body []byte, contentType, idempotencyKey string) (*http.Response, error) {
	return DoProtocol(ctx, cfg, method, path, body, contentType, idempotencyKey, nil)
}

// DoProtocol 仅透传协议版本与内容协商字段，不转交入站 Cookie、密钥、Host 和路由头。
func DoProtocol(ctx context.Context, cfg Config, method, path string, body []byte, contentType, idempotencyKey string, headers http.Header) (*http.Response, error) {
	target, err := endpoint(cfg.BaseURL, path)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")
	for _, h := range []string{"Accept", "Anthropic-Version", "Anthropic-Beta", "OpenAI-Beta", "Range", "X-DashScope-Async"} {
		if value := headers.Get(h); value != "" {
			req.Header.Set(h, value)
		}
	}
	if path == "/v1/messages" && headers.Get("Anthropic-Version") != "" {
		req.Header.Set("X-Api-Key", cfg.APIKey)
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	client := queryClient
	if method != http.MethodGet && method != http.MethodHead {
		client = newHTTPClient()
		transport := client.Transport.(*http.Transport)
		transport.DisableKeepAlives = true
		// 生成图片可能在一分钟后才返回响应头，仍受调用上下文和模型总超时限制。
		if strings.HasPrefix(path, "/v1/images/") || headers != nil {
			transport.ResponseHeaderTimeout = Timeout()
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		if cfg.ServiceID == ChannelServiceID {
			return nil, &channelTransportError{cause: err}
		}
		return nil, fmt.Errorf("请求外部模型服务失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		if cfg.ServiceID == ChannelServiceID {
			// 共享凭证的错误正文不能透传。读取失败时仍保留 HTTP 状态，避免改变受理和扣退判断。
			body, _ := readModelResponse(resp.Body, 64<<10)
			detail := DescribeChannelError(body, resp.StatusCode)
			common.SysLog(fmt.Sprintf("渠道请求失败 version=%d status=%d source_code=%s code=%s", cfg.CredentialVersion, resp.StatusCode, detail.SourceCode, detail.Code))
			return nil, &UpstreamError{StatusCode: resp.StatusCode, Message: detail.Message, Channel: &detail}
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		message := strings.TrimSpace(string(data))
		if message == "" {
			message = http.StatusText(resp.StatusCode)
		}
		if cfg.APIKey != "" {
			message = strings.ReplaceAll(message, cfg.APIKey, "***")
		}
		if len(message) > 1000 {
			message = message[:1000]
		}
		return nil, &UpstreamError{StatusCode: resp.StatusCode, Message: message}
	}
	return resp, nil
}

// readModelResponse 超出上限时拒绝整个响应，避免截断内容进入结算或媒体存储。
func readModelResponse(body io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("模型响应超出大小限制")
	}
	return data, nil
}

// ContainsAPIKey 检查原文及 JSON 中以 Unicode 转义的 ASCII 凭据，防止回显进入任务记录。
func ContainsAPIKey(data []byte, key string) bool {
	if key == "" {
		return false
	}
	if bytes.Contains(data, []byte(key)) {
		return true
	}
	if !bytes.Contains(data, []byte(`\u00`)) && !bytes.Contains(data, []byte(`\/`)) {
		return false
	}
	decoded := make([]byte, 0, len(data))
	for len(data) > 0 {
		if len(data) >= 6 && bytes.HasPrefix(data, []byte(`\u00`)) {
			if n, err := strconv.ParseUint(string(data[4:6]), 16, 8); err == nil {
				decoded = append(decoded, byte(n))
				data = data[6:]
				continue
			}
		}
		if bytes.HasPrefix(data, []byte(`\/`)) {
			data = data[1:]
		}
		decoded = append(decoded, data[0])
		data = data[1:]
	}
	return bytes.Contains(decoded, []byte(key))
}

// readResponse 统一限制模型返回大小并拦截渠道密钥回显。
func (cfg Config) readResponse(body io.Reader) ([]byte, error) {
	data, err := readModelResponse(body, maxJSONResponseSize)
	if err == nil && cfg.ServiceID == ChannelServiceID && ContainsAPIKey(data, cfg.APIKey) {
		return nil, errors.New("渠道响应包含敏感信息")
	}
	return data, err
}

// PostJSON 发送 JSON 并对经过凭据检查的响应解码。
func PostJSON(ctx context.Context, cfg Config, path string, body, out any, idempotencyKey string) error {
	payload, err := common.Marshal(body)
	if err != nil {
		return err
	}
	resp, err := Do(ctx, cfg, http.MethodPost, path, payload, "application/json", idempotencyKey)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := cfg.readResponse(resp.Body)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	return common.Unmarshal(data, out)
}

// PostBytes 提交 JSON，返回经过长度和敏感信息检查的原始结果。
func PostBytes(ctx context.Context, cfg Config, path string, body any, idempotencyKey string) ([]byte, error) {
	payload, err := common.Marshal(body)
	if err != nil {
		return nil, err
	}
	resp, err := Do(ctx, cfg, http.MethodPost, path, payload, "application/json", idempotencyKey)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return cfg.readResponse(resp.Body)
}

// GetJSON 使用当前凭据获取目录或任务，并检查返回内容。
func GetJSON(ctx context.Context, cfg Config, path string, out any) error {
	resp, err := Do(ctx, cfg, http.MethodGet, path, nil, "", "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := cfg.readResponse(resp.Body)
	if err != nil {
		return err
	}
	return common.Unmarshal(data, out)
}

// ListModels gets models exclusively from the configured external service.
func ListModels(ctx context.Context, cfg Config) ([]Model, error) {
	var result struct {
		Data []Model `json:"data"`
	}
	if err := GetJSON(ctx, cfg, "/v1/models", &result); err != nil {
		return nil, err
	}
	models := make([]Model, 0, len(result.Data))
	for _, item := range result.Data {
		if strings.TrimSpace(item.ID) != "" {
			models = append(models, item)
		}
	}
	return models, nil
}

// CancelVideo requests cancellation from the configured video provider.
// A 404/405 can be inspected by the caller to distinguish local-only cancellation.
func CancelVideo(ctx context.Context, cfg Config, taskID string) error {
	if taskID == "" || strings.Contains(taskID, "/") {
		return errors.New("外部任务 ID 无效")
	}
	resp, err := Do(ctx, cfg, http.MethodDelete, "/v1/video/generations/"+url.PathEscape(taskID), nil, "", "")
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// Timeout returns the configurable external model request timeout.
func Timeout() time.Duration {
	seconds := 600
	if raw := strings.TrimSpace(os.Getenv("CREATIVE_MODEL_TIMEOUT_SECONDS")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 3600 {
			seconds = parsed
		}
	}
	return time.Duration(seconds) * time.Second
}
