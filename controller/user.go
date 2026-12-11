package controller

import (
	"errors"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

// ---------- 创作平台身份认证 ----------
// 登录只用于创作平台自身的身份识别、项目归属与数据隔离，
// 登录通过后，在服务端同步该账号的模型调用凭据。
//
// 口令校验全部委托给原中转站 POST /api/user/login：
// 平台不保存原站密码，也不保存其哈希；校验失败直接返回错误，绝不回退本地密码认证。

type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func Login(c *gin.Context) {
	if !common.PasswordLoginEnabled {
		common.ApiErrorI18n(c, i18n.MsgUserPasswordLoginDisabled)
		return
	}
	var req LoginRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	username := strings.TrimSpace(req.Username)
	if username == "" || req.Password == "" {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}

	identity, err := common.UtokenLogin(c.Request.Context(), username, req.Password)
	if err != nil {
		// 详细原因只写服务端日志，响应只给用户可执行的提示，不回显原站内部报文。
		common.SysLog("utoken login failed for user " + username + ": " + err.Error())
		switch {
		case errors.Is(err, common.ErrUtokenNotConfigured):
			common.ApiErrorMsg(c, "登录服务未配置，请联系管理员设置 UTOKEN_BASE_URL")
		case errors.Is(err, common.ErrUtokenUnreachable):
			common.ApiErrorMsg(c, "原站登录服务暂时不可用，请稍后重试")
		case errors.Is(err, common.ErrUtokenRequire2FA):
			common.ApiErrorMsg(c, "该账号已开启两步验证，暂无法登录本平台")
		case errors.Is(err, common.ErrUtokenModelKey):
			common.ApiErrorMsg(c, "获取原站模型 Key 失败，请稍后重试")
		case errors.Is(err, common.ErrUtokenBadResponse):
			common.ApiErrorMsg(c, "原站登录响应异常，请稍后重试")
		default:
			common.ApiErrorI18n(c, i18n.MsgUserUsernameOrPasswordError)
		}
		return
	}

	// 原站账号状态：非启用一律拒绝，不建立本地会话。
	if identity.Status != common.UserStatusEnabled {
		common.ApiErrorI18n(c, i18n.MsgAuthUserBanned)
		return
	}

	user, err := model.ResolveLocalUserForUtoken(identity.UserID, identity.Username, identity.DisplayName)
	if err != nil {
		common.SysLog("failed to resolve local user for utoken id " + err.Error())
		common.ApiErrorI18n(c, i18n.MsgDatabaseError)
		return
	}
	if user.Status != common.UserStatusEnabled {
		common.ApiErrorI18n(c, i18n.MsgAuthUserBanned)
		return
	}
	if identity.ModelAPIKey != "" {
		if err := model.SaveUtokenModelService(user.Id, identity.ModelAPIKey); err != nil {
			common.SysLog("failed to save utoken model credential for local user " + user.Username)
			common.ApiErrorMsg(c, "模型凭据保存失败，请稍后重试")
			return
		}
	}
	setupLogin(user, c)
}

func setupLogin(user *model.User, c *gin.Context) {
	model.UpdateUserLastLoginAt(user.Id)
	session := sessions.Default(c)
	session.Set("id", user.Id)
	session.Set("username", user.Username)
	session.Set("role", user.Role)
	session.Set("status", user.Status)
	if err := session.Save(); err != nil {
		common.ApiErrorI18n(c, i18n.MsgUserSessionSaveFailed)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message": "",
		"success": true,
		"data": gin.H{
			"id":           user.Id,
			"username":     user.Username,
			"display_name": user.DisplayName,
			"role":         user.Role,
			"status":       user.Status,
		},
	})
}

func Logout(c *gin.Context) {
	session := sessions.Default(c)
	session.Clear()
	if err := session.Save(); err != nil {
		c.JSON(http.StatusOK, gin.H{"message": err.Error(), "success": false})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "", "success": true})
}

// Register 永久关闭本地注册。
// 账号只能来自原站登录，平台不得在本地新建任何口令账号。
func Register(c *gin.Context) {
	common.ApiErrorMsg(c, "本平台不提供本地注册，请使用原站账号登录")
}
