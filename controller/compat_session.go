package controller

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

// compatSessionView 只返回原接口的展示字段，ID 为本地用户 ID，运营角色和原站分组不随桌面凭证下发。
type compatSessionView struct {
	ID          int    `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Role        int    `json:"role"`
	Status      int    `json:"status"`
	Group       string `json:"group"`
}

// CompatDesktopSession 以有效桌面凭证重建 Cookie，不消费或续期授权，也不触发网页登录奖励。
func CompatDesktopSession(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("X-Desktop-Theme", "default")
	userID, credentialID := c.GetInt("id"), c.GetInt64("compat_credential_id")
	if userID <= 0 || credentialID <= 0 || http.NewCrossOriginProtection().Check(c.Request) != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "invalid_request"})
		return
	}
	// 权限由每次请求复核的授权记录决定。不能写入网页会话 id，否则会绕过撤销检查并允许再次授权。
	session := sessions.Default(c)
	session.Clear()
	session.Set("compat_credential_id", credentialID)
	session.Set("compat_user_id", userID)
	if err := session.Save(); err != nil {
		common.SysError("compat desktop session save failed")
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}
	common.ApiSuccess(c, compatSessionView{ID: userID, Username: c.GetString("username"), DisplayName: c.GetString("display_name"),
		Role: common.RoleCommonUser, Status: common.UserStatusEnabled})
}

// compatAccessKeyView 仅用于本人读取本地令牌的专属 AK/SK，不复用模型或云存储凭证。
type compatAccessKeyView struct {
	AccessKey string `json:"access_key"`
	SecretKey string `json:"secret_key"`
}

// CompatTokenAccessKey 校验原站令牌编号和当前会话身份，对不存在、过期和他人令牌统一拒绝。
func CompatTokenAccessKey(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	value := c.Param("tokenID")
	if value == "" {
		value = c.Param("id")
	}
	tokenID, err := strconv.Atoi(value)
	if err != nil || tokenID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "令牌编号无效"})
		return
	}
	if http.NewCrossOriginProtection().Check(c.Request) != nil {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "请求来源无效"})
		return
	}
	access, secret, err := model.CompatAccessKey(c.GetInt("id"), tokenID, c.RemoteIP())
	if errors.Is(err, model.ErrInvalidCredentials) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "令牌不存在或无权访问"})
		return
	}
	if err != nil {
		common.SysError("compat local access key unavailable")
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取本地密钥失败"})
		return
	}
	common.ApiSuccess(c, compatAccessKeyView{AccessKey: access, SecretKey: secret})
}
