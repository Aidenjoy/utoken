package common

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// ReadUtokenBalance 用本人的通用 Key 和服务端签名读取原站钱包，核对绑定 ID 后返回余额和展示单位。
func ReadUtokenBalance(ctx context.Context, apiKey string, upstreamID int64) (float64, string, error) {
	// 步骤1。仅向签发凭据的可信原站发起查询。缺少独立签名密钥时不发送用户凭据。
	origin, err := UtokenModelOrigin()
	if err != nil {
		return 0, "", err
	}
	raw, ok := strings.CutPrefix(apiKey, "sk-")
	if !ok || !ValidUtokenModelKey(raw) || upstreamID <= 0 {
		return 0, "", ErrUtokenModelKey
	}
	secret := strings.TrimSpace(os.Getenv("UTOKEN_BALANCE_SECRET"))
	if len(secret) < 32 {
		return 0, "", errors.New("utoken balance signing secret is not configured")
	}

	// 步骤2。签名绑定请求路径、时间与完整认证头，不传用户 ID，也不允许重定向转发凭据。
	const path = "/api/creative/balance"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+path, nil)
	if err != nil {
		return 0, "", ErrUtokenNotConfigured
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	auth := "Bearer " + apiKey
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(req.Method + "\n" + path + "\n" + timestamp + "\n" + auth))
	req.Header.Set("Authorization", auth)
	req.Header.Set("X-Balance-Time", timestamp)
	req.Header.Set("X-Balance-Signature", hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set("Accept", "application/json")
	client := &http.Client{
		Timeout: 1500 * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", errors.New("utoken balance request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, "", fmt.Errorf("utoken balance status %d", resp.StatusCode)
	}

	// 步骤3。余额缺失与真实零值分开处理，拒绝其他账号、未知单位及超限响应。
	const limit = 16 << 10
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(body) > limit {
		return 0, "", ErrUtokenBadResponse
	}
	var result struct {
		Success bool `json:"success"`
		Data    struct {
			UserID      int64    `json:"user_id"`
			Balance     *float64 `json:"wallet_balance"`
			DisplayType string   `json:"quota_display_type"`
		} `json:"data"`
	}
	if Unmarshal(body, &result) != nil || !result.Success || result.Data.UserID != upstreamID || result.Data.Balance == nil {
		return 0, "", ErrUtokenBadResponse
	}
	switch result.Data.DisplayType {
	case "USD", "CNY", "TOKENS", "CUSTOM":
		return *result.Data.Balance, result.Data.DisplayType, nil
	default:
		return 0, "", ErrUtokenBadResponse
	}
}
