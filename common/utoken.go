package common

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

// ---------- 原中转站（utoken）登录代理 ----------
//
// 创作平台不再持有任何本地口令：登录表单提交的账号密码只转发给原站
// POST /api/user/login 校验。平台既不保存原站密码，也不保存其哈希，
// 校验失败时直接返回错误，绝不回退本地密码认证。

// UtokenBaseURL 原中转站地址，由环境变量 UTOKEN_BASE_URL 提供，例如 https://utoken.example.com
var UtokenBaseURL string

// CreativeModelBaseURL is the operator-configured inference endpoint.
var CreativeModelBaseURL string

// UtokenLoginTimeout 单次登录校验超时，由环境变量 UTOKEN_LOGIN_TIMEOUT_SECONDS 覆盖。
var UtokenLoginTimeout = 10 * time.Second

// maxUtokenLoginResponseBytes 限制读取的原站响应体大小，避免异常响应耗尽内存。
const maxUtokenLoginResponseBytes = 1 << 20

var (
	// ErrUtokenNotConfigured 未配置 UTOKEN_BASE_URL，无法执行原站校验。
	ErrUtokenNotConfigured = errors.New("utoken base url is not configured")
	// ErrUtokenUnreachable 原站不可达、超时或返回 5xx。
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
	UserID      int64
	Username    string
	DisplayName string
	Status      int
	ModelAPIKey string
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

// UtokenLogin 把账号密码提交给原站校验，返回原站身份。
//
// 安全约束：
//   - 绝不跟随重定向，避免把账号密码转发到第三方地址；
//   - 原站 Cookie 仅用于当次登录流程内签发模型凭据；
//   - 不在任何日志中输出密码。
func UtokenLogin(ctx context.Context, username string, password string) (*UtokenIdentity, error) {
	return authenticateUtoken(ctx, username, password, true)
}

// RecheckUtoken 只校验当前原站身份，不触碰模型凭证。
func RecheckUtoken(ctx context.Context, username, password string) (*UtokenIdentity, error) {
	return authenticateUtoken(ctx, username, password, false)
}

// authenticateUtoken 验证原站口令并返回原站身份，只有正常原站登录允许同步模型凭证。
func authenticateUtoken(ctx context.Context, username, password string, withModel bool) (*UtokenIdentity, error) {
	endpoint, err := UtokenLoginEndpoint()
	if err != nil {
		return nil, err
	}
	client := &http.Client{
		Timeout: UtokenLoginTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	if withModel && CreativeModelBaseURL != "" {
		client.Jar, err = cookiejar.New(nil)
		if err != nil {
			return nil, ErrUtokenBadResponse
		}
	}
	identity, err := verifyUtokenCredentials(ctx, client, endpoint, username, password)
	if err != nil {
		return nil, err
	}
	if withModel && CreativeModelBaseURL != "" && identity.Status == UserStatusEnabled {
		identity.ModelAPIKey, err = utokenModelKey(ctx, client, endpoint, identity.UserID)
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
	case resp.StatusCode >= http.StatusInternalServerError:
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
