package controller

import (
	"errors"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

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

// Login 校验登录入参，将认证结果映射为兼容的会话响应。
func Login(c *gin.Context) {
	policy, err := model.AccountSettings()
	if err != nil || !policy.Legacy || !common.PasswordLoginEnabled || http.NewCrossOriginProtection().Check(c.Request) != nil {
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

	user, err := service.LoginWithUtoken(c.Request.Context(), username, req.Password)
	if err != nil {
		// 详细原因只写服务端日志，响应只给用户可执行的提示，不回显原站内部报文。
		common.SysLog("utoken login failed: " + err.Error())
		switch {
		case errors.Is(err, service.ErrAccountDisabled):
			common.ApiErrorI18n(c, i18n.MsgAuthUserBanned)
		case errors.Is(err, model.ErrDatabase):
			common.ApiErrorI18n(c, i18n.MsgDatabaseError)
		case errors.Is(err, service.ErrCredentialSave):
			common.ApiErrorMsg(c, "模型凭据保存失败，请稍后重试")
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

	setupLogin(user, c)
}

// setupLogin 仅接收完成认证的本地用户，保存会话并返回原有身份字段。
func setupLogin(user *model.User, c *gin.Context) {

	token, err := model.OpenLegacySession(c.Request.Context(), user.Id, c.Request.UserAgent())
	if err != nil {
		common.ApiErrorI18n(c, i18n.MsgUserSessionSaveFailed)
		return
	}
	finishLogin(user, c, token, false)
}

// finishLogin 轮换设备会话并返回兼容的本地身份。注册事务已追加首登事实时不重复投递。
func finishLogin(user *model.User, c *gin.Context, token string, first bool) {
	session := sessions.Default(c)
	oldID, _ := session.Get("id").(int)
	if err := model.RevokeAccountSession(oldID, session.Get("account_token")); err != nil {
		common.ApiErrorI18n(c, i18n.MsgUserSessionSaveFailed)
		return
	}
	session.Clear()
	session.Set("account_token", token)
	session.Set("id", user.Id)
	session.Set("username", user.Username)
	session.Set("role", user.Role)
	session.Set("status", user.Status)
	if err := session.Save(); err != nil {
		common.ApiErrorI18n(c, i18n.MsgUserSessionSaveFailed)
		return
	}
	if !first {
		model.UpdateUserLastLoginAt(user.Id)
		service.RecordLogin(user)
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

// Logout 校验请求来源后吊销当前登录令牌并清空 Cookie。
func Logout(c *gin.Context) {
	session := sessions.Default(c)
	id, _ := session.Get("id").(int)
	if http.NewCrossOriginProtection().Check(c.Request) != nil || model.RevokeAccountSession(id, session.Get("account_token")) != nil {
		common.ApiErrorMsg(c, "退出失败")
		return
	}
	session.Clear()
	if err := session.Save(); err != nil {
		c.JSON(http.StatusOK, gin.H{"message": err.Error(), "success": false})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "", "success": true})
}

// Register 保持旧注册接口关闭，独立凭证必须走带邮箱验证的新入口。
func Register(c *gin.Context) {
	common.ApiErrorMsg(c, "请使用登录页提供的注册方式")
}
