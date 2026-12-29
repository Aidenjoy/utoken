package middleware

import (
	"errors"
	"net"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// UsageCostAuth 仅接受已授权的 Bearer 密钥，向对账接口传递认证后的用户和令牌 ID。
func UsageCostAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 步骤1。只读取唯一的 Authorization 头，不接受会话、查询参数或渠道后缀替代密钥。
		key, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		key = strings.TrimPrefix(key, "sk-")
		if !ok || len(c.Request.Header.Values("Authorization")) != 1 || len(key) < 12 || len(key) > 128 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"success": false, "message": common.TranslateMessage(c, i18n.MsgTokenInvalid)})
			return
		}
		token, err := model.UsageCostToken(c.Request.Context(), key)
		if errors.Is(err, model.ErrTokenInvalid) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"success": false, "message": common.TranslateMessage(c, i18n.MsgTokenInvalid)})
			return
		}
		if err != nil {
			common.SysError("usage cost token lookup failed")
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"success": false, "message": common.TranslateMessage(c, i18n.MsgDatabaseError)})
			return
		}

		// 步骤2。对账须单独授权，且仍受该令牌的 IP 限制。
		ips := token.GetIpLimits()
		if !common.UsageCostTokenAllowed(token.Id) || (len(ips) > 0 && !common.IsIpInCIDRList(net.ParseIP(c.ClientIP()), ips)) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "message": common.TranslateMessage(c, i18n.MsgForbidden)})
			return
		}
		c.Set("id", token.UserId)
		c.Set("token_id", token.Id)
		c.Next()
	}
}
