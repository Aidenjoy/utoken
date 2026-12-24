package common

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const utokenModelKeyName = "PLAVO Creative"

var ErrUtokenModelKey = errors.New("utoken model credential is unavailable")

// ValidUtokenModelKey 校验去掉 sk- 前缀的原站 Key，拒绝掩码、空白和用于指定渠道的后缀。
func ValidUtokenModelKey(raw string) bool {
	return len(raw) >= 12 && len(raw) <= 128 && strings.Trim(raw, keyChars) == ""
}

// 原站列表的 key 为掩码。只有明确返回空字符串的 key_type 才代表通用密钥。
type utokenToken struct {
	ID                 int64   `json:"id"`
	UserID             int64   `json:"user_id"`
	Name               string  `json:"name"`
	KeyType            *string `json:"key_type"`
	Status             int     `json:"status"`
	ExpiresAt          int64   `json:"expired_time"`
	UnlimitedQuota     bool    `json:"unlimited_quota"`
	RemainQuota        int64   `json:"remain_quota"`
	ModelLimitsEnabled bool    `json:"model_limits_enabled"`
	AllowIPs           string  `json:"allow_ips"`
	DeletedAt          *string `json:"deleted_at"`
}

// usable 只接收本人可直接调用的通用 Key，不用新令牌绕过已设置的访问限制。
func (t utokenToken) usable(now int64) bool {
	return t.KeyType != nil && *t.KeyType == "" && t.Status == 1 && t.DeletedAt == nil &&
		(t.ExpiresAt == -1 || t.ExpiresAt > now) && (t.UnlimitedQuota || t.RemainQuota > 0) &&
		!t.ModelLimitsEnabled && strings.TrimSpace(t.AllowIPs) == ""
}

// utokenModelToken 仅查本人指定名称的通用 Key，查无此 Key 才创建。其他通用或分项 Key 不取明文。
func utokenModelToken(ctx context.Context, client *http.Client, base string, userID int64) (utokenToken, error) {
	// 步骤1。按原站精确名称搜索，显式限定本人，防止管理员登录时选取其他账号的令牌。
	var list struct {
		Page  int           `json:"page"`
		Total *int          `json:"total"`
		Items []utokenToken `json:"items"`
	}
	endpoint := fmt.Sprintf("%s/search?userId=%d&keyword=%s&p=1&page_size=100", base, userID, url.QueryEscape(utokenModelKeyName))
	if err := utokenTokenRequest(ctx, client, http.MethodGet, endpoint, userID, nil, &list); err != nil {
		return utokenToken{}, err
	}
	// 名称检索可能不区分大小写。返回不完整、同名通用 Key 冲突或失效时拒绝猜测和重复创建。
	if list.Page != 1 || list.Items == nil || list.Total == nil || *list.Total != len(list.Items) {
		return utokenToken{}, ErrUtokenModelKey
	}
	var named utokenToken
	for _, token := range list.Items {
		if token.UserID != userID || token.ID <= 0 || token.KeyType == nil {
			return utokenToken{}, ErrUtokenModelKey
		}
		if token.Name != utokenModelKeyName || *token.KeyType != "" {
			continue
		}
		if named.ID != 0 || !token.usable(time.Now().Unix()) {
			return utokenToken{}, ErrUtokenModelKey
		}
		named = token
	}
	if named.ID != 0 {
		return named, nil
	}

	// 步骤2。与原站“创建 API 密钥”一致，空类型表示通用 Key，消费使用本人的原站余额。
	body, err := Marshal(struct {
		Name           string `json:"name"`
		KeyType        string `json:"key_type"`
		ExpiresAt      int    `json:"expired_time"`
		UnlimitedQuota bool   `json:"unlimited_quota"`
	}{Name: utokenModelKeyName, KeyType: "", ExpiresAt: -1, UnlimitedQuota: true})
	if err != nil {
		return utokenToken{}, ErrUtokenModelKey
	}
	var created utokenToken
	if err := utokenTokenRequest(ctx, client, http.MethodPost, base+"/", userID, body, &created); err != nil {
		return utokenToken{}, err
	}
	if created.ID <= 0 || created.UserID != userID || created.Name != utokenModelKeyName || !created.usable(time.Now().Unix()) {
		return utokenToken{}, ErrUtokenModelKey
	}
	return created, nil
}

// utokenKeyPending 串行化本实例内同一账号的查找和创建。等待者仍用自己的原站会话取密钥。
var utokenKeyPending sync.Map

// utokenModelKey 在登录超时内串行选取本人的通用 Key，返回完整凭据及原站失效时间。
func utokenModelKey(ctx context.Context, client *http.Client, loginEndpoint string, userID int64) (string, int64, error) {
	done := make(chan struct{})
	for {
		wait, loaded := utokenKeyPending.LoadOrStore(userID, done)
		if !loaded {
			break
		}
		select {
		case <-wait.(chan struct{}):
		case <-ctx.Done():
			return "", 0, ErrUtokenUnreachable
		}
	}
	defer func() {
		utokenKeyPending.Delete(userID)
		close(done)
	}()

	base := strings.TrimSuffix(loginEndpoint, "/api/user/login") + "/api/token"
	token, err := utokenModelToken(ctx, client, base, userID)
	if err != nil {
		return "", 0, err
	}
	var result struct {
		Key string `json:"key"`
	}
	if err := utokenTokenRequest(ctx, client, http.MethodPost, fmt.Sprintf("%s/%d/key", base, token.ID), userID, nil, &result); err != nil {
		return "", 0, err
	}
	// 原站返回的完整 Key 可能不带前缀，取回时再次检查有效期。
	raw := strings.TrimPrefix(result.Key, "sk-")
	if !ValidUtokenModelKey(raw) || !token.usable(time.Now().Unix()) {
		return "", 0, ErrUtokenModelKey
	}
	return "sk-" + raw, token.ExpiresAt, nil
}

// utokenTokenRequest 仅使用当前登录的原站 Cookie 和原站用户 ID，错误不携带响应正文。
func utokenTokenRequest[T any](ctx context.Context, client *http.Client, method, endpoint string, userID int64, body []byte, result *T) error {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return ErrUtokenModelKey
	}
	req.Header.Set("New-Api-User", strconv.FormatInt(userID, 10))
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(req)
	if err != nil {
		return ErrUtokenUnreachable
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= http.StatusInternalServerError {
		return fmt.Errorf("%w: token API status %d", ErrUtokenUnreachable, response.StatusCode)
	}

	payload, err := io.ReadAll(io.LimitReader(response.Body, maxUtokenLoginResponseBytes+1))
	if err != nil {
		return ErrUtokenUnreachable
	}
	if len(payload) > maxUtokenLoginResponseBytes || response.StatusCode != http.StatusOK {
		return ErrUtokenModelKey
	}
	var envelope struct {
		Success bool `json:"success"`
		Data    *T   `json:"data"`
	}
	if err := Unmarshal(payload, &envelope); err != nil || !envelope.Success || envelope.Data == nil {
		return ErrUtokenModelKey
	}
	*result = *envelope.Data
	return nil
}
