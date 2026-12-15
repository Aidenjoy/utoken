package middleware

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// CanvasAuth 供画布本人接口使用。仅无任何客户端凭据时才回退到现有 Web 会话。
func CanvasAuth() gin.HandlerFunc { return authenticateDesktop(true) }

// DesktopBearer 只接受明确提交的 Bearer，禁止用网页 Cookie 换取桌面信息或撤销其他设备。
func DesktopBearer() gin.HandlerFunc { return authenticateDesktop(false) }

// authenticateDesktop 优先校验授权头，其次是画布专用会话。桌面凭据永不带入网页管理权限。
func authenticateDesktop(allowWeb bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		headers := c.Request.Header.Values("Authorization")
		var credential string
		var cookie bool
		if len(headers) == 0 && allowWeb {
			value, err := c.Cookie("yh_canvas")
			if err == http.ErrNoCookie {
				authHelper(c, common.RoleCommonUser)
				return
			}
			credential, cookie = value, true
		} else if len(headers) == 1 {
			kind, token, ok := strings.Cut(headers[0], " ")
			if ok && strings.EqualFold(kind, "Bearer") {
				credential = token
			}
		}
		identity, err := model.AuthenticateClient(c.Request.Context(), credential, cookie)
		if err != nil || identity.ID <= 0 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"success": false, "message": "客户端授权无效或已过期"})
			return
		}
		c.Set("id", identity.ID)
		c.Set("username", identity.Username)
		c.Set("role", common.RoleCommonUser)
		c.Set("canvas_client_id", identity.GrantID)
		c.Set("canvas_identity", identity)
		c.Next()
	}
}
