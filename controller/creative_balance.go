package controller

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// creativeBalanceView 仅向创作站返回核对归属所需的用户编号及钱包展示值，不含订阅或其他账户资料。
type creativeBalanceView struct {
	UserID           int     `json:"user_id"`
	WalletBalance    float64 `json:"wallet_balance"`
	QuotaDisplayType string  `json:"quota_display_type"`
}

// CreativeBalance 校验创作站签名和本人通用密钥，返回与桌面钱包相同单位的实时余额。
func CreativeBalance(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	// 步骤1。只接受短时、绑定本接口和完整凭证的服务端签名，不接受用户编号或网页会话替代。
	secret := strings.TrimSpace(os.Getenv("UTOKEN_BALANCE_SECRET"))
	if len(secret) < 32 {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	headers := c.Request.Header
	if c.Request.URL.RawQuery != "" || len(headers.Values("Authorization")) != 1 ||
		len(headers.Values("X-Balance-Time")) != 1 || len(headers.Values("X-Balance-Signature")) != 1 {
		c.Status(http.StatusUnauthorized)
		return
	}
	auth, stamp := c.GetHeader("Authorization"), c.GetHeader("X-Balance-Time")
	key, ok := strings.CutPrefix(auth, "Bearer sk-")
	at, err := strconv.ParseInt(stamp, 10, 64)
	now := common.GetTimestamp()
	if !ok || len(key) < 12 || len(key) > 128 || err != nil || at < now-30 || at > now+30 {
		c.Status(http.StatusUnauthorized)
		return
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("GET\n/api/creative/balance\n" + stamp + "\n" + auth))
	encoded := c.GetHeader("X-Balance-Signature")
	if len(encoded) != sha256.Size*2 {
		c.Status(http.StatusUnauthorized)
		return
	}
	signature, err := hex.DecodeString(encoded)
	if err != nil || !hmac.Equal(signature, mac.Sum(nil)) {
		c.Status(http.StatusUnauthorized)
		return
	}

	// 步骤2。身份完全由通用 Key 确定，不将令牌的剩余额度当成用户钱包。
	uid, quota, err := model.CreativeWalletQuota(c.Request.Context(), key)
	if errors.Is(err, model.ErrTokenInvalid) {
		c.Status(http.StatusUnauthorized)
		return
	}
	if err != nil {
		common.SysError("creative wallet query failed")
		c.Status(http.StatusInternalServerError)
		return
	}
	factor, displayType, ok := desktopBalanceRate()
	amount := float64(quota) * factor
	if !ok || factor <= 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
		c.Status(http.StatusInternalServerError)
		return
	}
	common.ApiSuccess(c, creativeBalanceView{UserID: uid, WalletBalance: amount, QuotaDisplayType: displayType})
}
