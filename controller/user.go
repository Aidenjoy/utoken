package controller

import (
	"errors"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

// ---------- 创作平台身份认证 ----------
// 旧请求继续走原站，只有明确选择 local 才验证本地凭据。两条链路都不做失败回退。
type LoginRequest struct {
	Provider string `json:"provider"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// Login 校验登录入参，将认证结果映射为兼容的会话响应。
func Login(c *gin.Context) {
	if enabled, _ := passwordAccess(); !enabled {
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

	switch req.Provider {
	case "local":
		if !constant.Setup || c.ContentType() != "application/json" || http.NewCrossOriginProtection().Check(c.Request) != nil {
			common.ApiErrorI18n(c, i18n.MsgInvalidParams)
			return
		}
		user, err := service.LoginLocal(c.Request.Context(), username, req.Password)
		if errors.Is(err, model.ErrDatabase) {
			common.SysError("local login lookup failed")
			common.ApiErrorI18n(c, i18n.MsgDatabaseError)
		} else if err != nil {
			common.ApiErrorI18n(c, i18n.MsgUserUsernameOrPasswordError)
		} else {
			setupLogin(user, c)
		}
		return
	case "", "utoken":
	default:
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
			common.ApiErrorMsg(c, "无法获取原站通用 Key，请检查 PLAVO Creative 是否可用、是否重名或已达到密钥数量上限")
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

	session := sessions.Default(c)
	// 显式网页登录后移除先前的桌面授权标记，避免混用两种身份。
	session.Delete("compat_credential_id")
	session.Delete("compat_user_id")
	session.Set("id", user.Id)
	session.Set("username", user.Username)
	session.Set("role", user.Role)
	session.Set("status", user.Status)
	if err := session.Save(); err != nil {
		common.ApiErrorI18n(c, i18n.MsgUserSessionSaveFailed)
		return
	}
	model.GrantCanvasLoginGift(user.Id)
	model.UpdateUserLastLoginAt(user.Id)
	service.RecordLogin(user)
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

// passwordAccess 统一登录页与接口的开关。未初始化时保留创建首位管理员的原有流程。
func passwordAccess() (login, registration bool) {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	login = common.PasswordLoginEnabled
	return login, constant.Setup && login && common.RegisterEnabled && common.PasswordRegisterEnabled
}

// Register 忽略外部身份、角色和模型字段。普通账号创建成功后复用网页登录和首次登录事件。
func Register(c *gin.Context) {
	if _, enabled := passwordAccess(); !enabled {
		common.ApiErrorI18n(c, i18n.MsgUserRegisterDisabled)
		return
	}
	var req LoginRequest
	if c.ContentType() != "application/json" || http.NewCrossOriginProtection().Check(c.Request) != nil ||
		common.DecodeJson(c.Request.Body, &req) != nil || (req.Provider != "" && req.Provider != "local") {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	user, err := service.RegisterLocal(c.Request.Context(), req.Username, req.Password)
	switch {
	case errors.Is(err, model.ErrLocalUsernameUnavailable):
		common.ApiErrorI18n(c, i18n.MsgUserNameUnavailable)
	case errors.Is(err, model.ErrInvalidCredentials):
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
	case err != nil:
		common.SysError("local registration failed")
		common.ApiErrorI18n(c, i18n.MsgDatabaseError)
	default:
		setupLogin(user, c)
	}
}
