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

// authHelper 优先校验网页 Cookie，本站授权派生的会话最多获得普通用户权限。
func authHelper(c *gin.Context, minRole int) {
	session := sessions.Default(c)
	id, ok := session.Get("id").(int)
	if !ok || id <= 0 || session.Get("local_web") != true {
		if minRole == common.RoleCommonUser && compatRestrictedUser(c) {
			return
		}
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": common.TranslateMessage(c, i18n.MsgAuthNotLoggedIn),
		})
		c.Abort()
		return
	}
	user, err := model.GetLocalSessionUser(id)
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

// TryUserAuth 尝试解析网页或桌面 Cookie，不拦截未登录请求，媒体归属仍由处理器校验。
func TryUserAuth() func(c *gin.Context) {
	return func(c *gin.Context) {
		session := sessions.Default(c)
		if id, ok := session.Get("id").(int); ok && id > 0 && session.Get("local_web") == true {
			if user, err := model.GetLocalSessionUser(id); err == nil && user.Status == common.UserStatusEnabled &&
				user.Role >= common.RoleCommonUser && strings.TrimSpace(user.Username) != "" {
				c.Set("id", id)
			}
		} else if credentialID, ok := session.Get("compat_credential_id").(int64); ok && credentialID > 0 {
			// 桌面授权随时可撤销。历史会话只用于选择落地页，不给媒体接口注入用户身份。
			owner, _ := session.Get("compat_user_id").(int)
			identity, err := model.ResolveCompatIdentity("desktop", "", credentialID, owner)
			if err == nil && compatUserHeaderMatches(c, "desktop", identity) {
				c.Set("compat_credential_id", identity.ID)
				if identity.CreativeSession {
					c.Set("id", identity.UserID)
				}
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
