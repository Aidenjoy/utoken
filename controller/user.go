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
// 与用户配置的模型 API Key 完全无关：模型 Key 失效不影响登录与已有素材访问。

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
	user := model.User{Username: strings.TrimSpace(req.Username), Password: req.Password}
	switch err := user.ValidateAndFill(); {
	case err == nil:
	case errors.Is(err, model.ErrDatabase):
		common.ApiErrorI18n(c, i18n.MsgDatabaseError)
		return
	case errors.Is(err, model.ErrUserEmptyCredentials):
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	default:
		common.ApiErrorI18n(c, i18n.MsgUserUsernameOrPasswordError)
		return
	}
	if user.Status != common.UserStatusEnabled {
		common.ApiErrorI18n(c, i18n.MsgAuthUserBanned)
		return
	}
	setupLogin(&user, c)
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

func Register(c *gin.Context) {
	if !common.RegisterEnabled || !common.PasswordRegisterEnabled {
		common.ApiErrorI18n(c, i18n.MsgUserRegisterDisabled)
		return
	}
	var req struct {
		Username    string `json:"username"`
		Password    string `json:"password"`
		DisplayName string `json:"display_name"`
		Email       string `json:"email"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	username := strings.TrimSpace(req.Username)
	if len([]rune(username)) < 3 || len([]rune(username)) > 64 {
		common.ApiErrorMsg(c, "用户名长度需在 3 到 64 个字符之间")
		return
	}
	if len(req.Password) < 8 {
		common.ApiErrorMsg(c, "密码长度不能少于 8 位")
		return
	}
	if _, err := model.GetUserByUsername(username); err == nil {
		common.ApiErrorMsg(c, "用户名已存在")
		return
	}
	email := model.NormalizeEmail(req.Email)
	if available, err := model.IsEmailAvailable(email, 0); err != nil || !available {
		common.ApiErrorMsg(c, "邮箱已被使用")
		return
	}
	hashed, err := common.Password2Hash(req.Password)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	user := &model.User{
		Username:    username,
		Password:    hashed,
		DisplayName: strings.TrimSpace(req.DisplayName),
		Email:       email,
	}
	if err = user.Insert(); err != nil {
		common.ApiError(c, err)
		return
	}
	setupLogin(user, c)
}
