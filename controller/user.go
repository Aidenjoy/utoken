package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

// LoginRequest 登录和注册只接受本站账号，兼容已显式传 local 的页面。
type LoginRequest struct {
	Email      string          `json:"email"`
	Code       string          `json:"code"`
	Agreement  bool            `json:"agreement"`
	InviteCode string          `json:"invite_code"`
	Provider   json.RawMessage `json:"provider"`
	Username   string          `json:"username"`
	Password   string          `json:"password"`
}

// Login 校验登录入参，将认证结果映射为兼容的会话响应。
func Login(c *gin.Context) {
	if enabled, _ := passwordAccess(); !enabled {
		common.ApiErrorI18n(c, i18n.MsgUserPasswordLoginDisabled)
		return
	}
	var req LoginRequest
	if !constant.Setup || !req.decodeLocal(c) {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	user, err := service.LoginLocal(c.Request.Context(), strings.TrimSpace(req.Username), req.Password)
	switch {
	case errors.Is(err, model.ErrDatabase):
		common.SysError("local login lookup failed")
		common.ApiErrorI18n(c, i18n.MsgDatabaseError)
	case err != nil:
		common.ApiErrorI18n(c, i18n.MsgUserUsernameOrPasswordError)
	default:
		setupLogin(user, c)
	}
}

// setupLogin 仅接收完成认证的本地用户，保存会话并返回原有身份字段。
func setupLogin(user *model.User, c *gin.Context) {
	session := sessions.Default(c)
	// 升级前的会话不携带本站认证标记。登录后清除旧身份和授权上下文。
	session.Clear()
	session.Set("local_web", true)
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
	model.BindCanvasInvitation(c.Request.Context(), user)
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
	if !req.decodeLocal(c) {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	var verification []model.CanvasRegistration
	if common.GetEnvOrDefaultBool("CANVAS_EMAIL_VERIFICATION", true) {
		if !model.CanvasMembershipReady() || !req.Agreement || len(req.InviteCode) > 128 || len(req.Code) != 6 || utf8.RuneCountInString(req.Password) > 20 || !model.ValidCanvasEmail(model.NormalizeEmail(req.Email)) {
			common.ApiErrorI18n(c, i18n.MsgInvalidParams)
			return
		}
		verification = append(verification, model.CanvasRegistration{Email: model.NormalizeEmail(req.Email), Code: req.Code, InviteCode: req.InviteCode})
	}
	user, err := service.RegisterLocal(c.Request.Context(), req.Username, req.Password, verification...)
	switch {
	case errors.Is(err, model.ErrLocalUsernameUnavailable):
		common.ApiErrorI18n(c, i18n.MsgUserNameUnavailable)
	case errors.Is(err, model.ErrInvalidCredentials):
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
	case err != nil:
		common.SysError("local registration failed")
		common.ApiErrorI18n(c, i18n.MsgDatabaseError)
	default:
		if len(verification) > 0 {
			common.ApiSuccess(c, nil)
			return
		}
		setupLogin(user, c)
	}
}

// decodeLocal 只解析同源 JSON，允许省略 provider；显式空值或其他登录方式一律拒绝。
func (req *LoginRequest) decodeLocal(c *gin.Context) bool {
	if c.ContentType() != "application/json" || http.NewCrossOriginProtection().Check(c.Request) != nil ||
		common.DecodeJson(c.Request.Body, req) != nil {
		return false
	}
	if req.Provider == nil {
		return true
	}
	var provider string
	return common.Unmarshal(req.Provider, &provider) == nil && provider == "local"
}
