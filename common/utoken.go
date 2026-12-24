package common

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

// ---------- 原中转站（utoken）登录代理 ----------
//
// 原站登录表单提交的账号密码只转发给原站
// POST /api/user/login 校验。平台既不保存原站密码，也不保存其哈希，
// 校验失败时直接返回错误，绝不回退本地密码认证。

// UtokenBaseURL 原中转站地址，由环境变量 UTOKEN_BASE_URL 提供，例如 https://token.yundashi.com
var UtokenBaseURL string

// CreativeModelBaseURL is the operator-configured inference endpoint.
var CreativeModelBaseURL string

// CreativeChannelOnly 默认只使用站点渠道，漏配密钥时也不会回退到个人服务。
var CreativeChannelOnly bool

// UtokenLoginTimeout 单次登录校验超时，由环境变量 UTOKEN_LOGIN_TIMEOUT_SECONDS 覆盖。
var UtokenLoginTimeout = 10 * time.Second

// maxUtokenLoginResponseBytes 限制读取的原站响应体大小，避免异常响应耗尽内存。
const maxUtokenLoginResponseBytes = 1 << 20

var (
	// ErrUtokenNotConfigured 未配置 UTOKEN_BASE_URL，无法执行原站校验。
	ErrUtokenNotConfigured = errors.New("utoken base url is not configured")
	// ErrUtokenUnreachable 原站不可达、限流、超时或返回 5xx。
	ErrUtokenUnreachable = errors.New("utoken login service is unavailable")
	// ErrUtokenRejected 原站明确拒绝该账号密码。
	ErrUtokenRejected = errors.New("utoken rejected the credentials")
	// ErrUtokenRequire2FA 原站账号开启了两步验证，本平台无法代为完成。
	ErrUtokenRequire2FA = errors.New("utoken account requires two-factor verification")
	// ErrUtokenBadResponse 原站返回了无法解析或缺少用户 ID 的响应。
	ErrUtokenBadResponse = errors.New("utoken returned an unexpected response")
)

// UtokenIdentity 是原站校验通过后返回的最小身份信息。
// 包含关联本地用户的身份字段和供服务端模型调用使用的凭据。
type UtokenIdentity struct {
	UserID            int64
	Username          string
	DisplayName       string
	Status            int
	ModelAPIKey       string `json:"-"`
	ModelKeyExpiresAt int64  `json:"-"` // 原站 Unix 秒，-1 表示永久有效。
}

// utokenLoginResponse 对应原站 POST /api/user/login 的响应体。
type utokenLoginResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Data    struct {
		Id          int64  `json:"id"`
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Role        int    `json:"role"`
		Status      int    `json:"status"`
		Group       string `json:"group"`
		Require2FA  bool   `json:"require_2fa"`
	} `json:"data"`
}

// UtokenLoginEndpoint 返回原站登录接口地址。
func UtokenLoginEndpoint() (string, error) {
	base := strings.TrimSpace(UtokenBaseURL)
	if base == "" {
		return "", ErrUtokenNotConfigured
	}
	parsed, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrUtokenNotConfigured, err)
	}
	if parsed.Host == "" {
		return "", fmt.Errorf("%w: missing host", ErrUtokenNotConfigured)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("%w: only http and https are supported", ErrUtokenNotConfigured)
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/api/user/login"
	return parsed.String(), nil
}

// UtokenModelOrigin 校验原站凭证的签发地址和使用地址。仅本机回环替身可使用 HTTP。
func UtokenModelOrigin() (string, error) {
	u, err := url.Parse(strings.TrimSpace(UtokenBaseURL))
	if err != nil || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		strings.Trim(u.EscapedPath(), "/") != "" {
		return "", ErrUtokenNotConfigured
	}
	if u.Scheme == "https" && (strings.EqualFold(u.Host, "token.yundashi.com") || strings.EqualFold(u.Host, "token.yundashi.com:443")) {
		return "https://token.yundashi.com", nil
	}
	if (u.Scheme == "http" || u.Scheme == "https") && u.Port() != "" && net.ParseIP(u.Hostname()).IsLoopback() {
		return u.Scheme + "://" + u.Host, nil
	}
	return "", ErrUtokenNotConfigured
}

// UtokenLogin 把账号密码提交给原站校验，仅在 requestModelKey 为真时附带个人模型凭据。
//
// 安全约束：
//   - 绝不跟随重定向，避免把账号密码转发到第三方地址；
//   - 原站 Cookie 仅用于当次登录流程内签发模型凭据；
//   - 不在任何日志中输出密码。
func UtokenLogin(ctx context.Context, username string, password string, requestModelKey bool) (*UtokenIdentity, error) {
	var endpoint string
	var err error
	if requestModelKey {
		endpoint, err = UtokenModelOrigin()
		endpoint += "/api/user/login"
	} else {
		endpoint, err = UtokenLoginEndpoint()
	}
	if err != nil {
		return nil, err
	}
	client := &http.Client{
		Timeout: UtokenLoginTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	if requestModelKey {
		// 名称检索、首次创建和取回密钥共享一次登录的超时预算。
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, UtokenLoginTimeout)
		defer cancel()
		client.Jar, err = cookiejar.New(nil)
		if err != nil {
			return nil, ErrUtokenBadResponse
		}
	}
	identity, err := verifyUtokenCredentials(ctx, client, endpoint, username, password)
	if err != nil {
		return nil, err
	}
	if requestModelKey && identity.Status == UserStatusEnabled {
		identity.ModelAPIKey, identity.ModelKeyExpiresAt, err = utokenModelKey(ctx, client, endpoint, identity.UserID)
		if err != nil {
			return nil, err
		}
	}
	return identity, nil
}

// verifyUtokenCredentials 只校验原站身份，凭证获取由调用方使用同一次登录的客户端处理。
func verifyUtokenCredentials(ctx context.Context, client *http.Client, endpoint, username, password string) (*UtokenIdentity, error) {
	body, err := Marshal(map[string]string{"username": username, "password": password})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUtokenBadResponse, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUtokenUnreachable, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUtokenUnreachable, err)
	}
	defer resp.Body.Close()

	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxUtokenLoginResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUtokenUnreachable, err)
	}

	switch {
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return nil, ErrUtokenRejected
	case resp.StatusCode == http.StatusTooManyRequests, resp.StatusCode >= http.StatusInternalServerError:
		return nil, fmt.Errorf("%w: status %d", ErrUtokenUnreachable, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%w: status %d", ErrUtokenBadResponse, resp.StatusCode)
	}

	var parsed utokenLoginResponse
	if err = Unmarshal(payload, &parsed); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUtokenBadResponse, err)
	}
	if !parsed.Success {
		return nil, ErrUtokenRejected
	}
	// 原站在需要两步验证时同样返回 success=true，必须显式拒绝，
	// 否则会把「尚未完成验证」的请求误判为登录成功。
	if parsed.Data.Require2FA {
		return nil, ErrUtokenRequire2FA
	}
	if parsed.Data.Id <= 0 {
		return nil, fmt.Errorf("%w: missing user id", ErrUtokenBadResponse)
	}
	return &UtokenIdentity{
		UserID:      parsed.Data.Id,
		Username:    parsed.Data.Username,
		DisplayName: parsed.Data.DisplayName,
		Status:      parsed.Data.Status,
	}, nil
}
