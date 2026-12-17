package middleware

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

// DesktopBalanceAuth 对 Cookie 复用现有用户鉴权；无登录会话时由余额处理器校验桌面 Token。
// sessions.Default 在没挂载 sessions.Sessions 的请求上会直接 panic，所以先确认
// store 存在；上游把面板登录改成 Bearer 会话后，未挂 cookie store 的入口（例如
// 独立 router.Group 或测试构造的 engine）也能回落到桌面 Token 校验分支。
func DesktopBalanceAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, mounted := c.Get(sessions.DefaultKey); mounted && sessions.Default(c).Get("id") != nil {
			authHelper(c, common.RoleCommonUser)
			return
		}
		c.Next()
	}
}
