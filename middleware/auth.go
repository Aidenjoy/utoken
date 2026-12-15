package middleware

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

// authHelper 只接受创作平台自身的会话Cookie。
// 中转站 API Key（Token）与管理后台访问令牌鉴权已整体移除。
func authHelper(c *gin.Context, minRole int) {
	session := sessions.Default(c)
	id, ok := session.Get("id").(int)
	token, _ := session.Get("account_token").(string)
	if !ok || id <= 0 || !model.SessionActive(id, token) {
		result := gin.H{"success": false, "message": common.TranslateMessage(c, i18n.MsgAuthNotLoggedIn)}
		// 缺少设备令牌的历史签名 Cookie 才展示升级提示，普通访客和自然到期不受影响。
		if ok && id > 0 && token == "" {
			result["code"] = "ACCOUNT_SESSION_UPGRADE"
		}
		c.AbortWithStatusJSON(http.StatusUnauthorized, result)
		return
	}
	user, err := model.GetUserById(id, false)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": common.TranslateMessage(c, i18n.MsgAuthNotLoggedIn),
		})
		c.Abort()
		return
	}
	if user.Status != common.UserStatusEnabled {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": common.TranslateMessage(c, i18n.MsgAuthUserBanned),
		})
		c.Abort()
		return
	}
	if user.Role < minRole {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": common.TranslateMessage(c, i18n.MsgAuthInsufficientPrivilege),
		})
		c.Abort()
		return
	}
	if strings.TrimSpace(user.Username) == "" {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": common.TranslateMessage(c, i18n.MsgAuthUserInfoInvalid),
		})
		c.Abort()
		return
	}
	c.Set("username", user.Username)
	c.Set("role", user.Role)
	c.Set("id", user.Id)
	c.Set("group", "")
	c.Set("user_group", "")
	c.Set("use_access_token", false)
	c.Next()
}

// TryUserAuth 仅为会话有效且当前仍启用的用户设置本地 ID，不拦截未登录请求。
// 用于 <img>/<video> 等无法携带自定义头的媒体请求，handler 内自行校验归属。
func TryUserAuth() func(c *gin.Context) {
	return func(c *gin.Context) {
		session := sessions.Default(c)
		if id, ok := session.Get("id").(int); ok && id > 0 && model.SessionActive(id, session.Get("account_token")) {
			if user, err := model.GetUserById(id, false); err == nil && user.Status == common.UserStatusEnabled {
				c.Set("id", id)
			}
		}
		c.Next()
	}
}

func UserAuth() func(c *gin.Context) {
	return func(c *gin.Context) {
		authHelper(c, common.RoleCommonUser)
	}
}

// OperationAuth 复用会话和本地用户实时校验。写操作仅对管理员和超管开放。
func OperationAuth(write bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		role := c.GetInt("role")
		if role == common.RoleRootUser || role == common.RoleAdminUser || (!write && role == common.RoleOperator) {
			c.Next()
			return
		}
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "message": common.TranslateMessage(c, i18n.MsgAuthInsufficientPrivilege)})
	}
}

// OperationWrite 对 Cookie 写请求要求同源、自定义头和 JSON，阻断跨站表单请求。
func OperationWrite(c *gin.Context) {
	if c.ContentType() != "application/json" || c.GetHeader("X-Operation") != "1" || http.NewCrossOriginProtection().Check(c.Request) != nil {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "message": "请求来源无效"})
		return
	}
	c.Next()
}

// RootOperation 只允许本地超管管理全局策略和角色。
func RootOperation(c *gin.Context) {
	if c.GetInt("role") != common.RoleRootUser {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "message": "需要超级管理员权限"})
		return
	}
	c.Next()
}
