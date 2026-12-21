package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

var (
	ErrAccountDisabled = errors.New("account disabled")
	ErrCredentialSave  = errors.New("model credential save failed")
)

// LoginWithUtoken 校验原站账号并返回可建立会话的本地用户。密钥仅在本次同步内使用。
func LoginWithUtoken(ctx context.Context, username, password string) (*model.User, error) {
	// 步骤1：渠道托管或配置不可读时仅验证身份，不在原站申请个人模型密钥。
	requestModelKey := common.CreativeModelBaseURL != "" && model.RequirePersonalModels(ctx) == nil
	identity, err := common.UtokenLogin(ctx, username, password, requestModelKey)
	if err != nil {
		return nil, err
	}
	if identity.Status != common.UserStatusEnabled {
		return nil, ErrAccountDisabled
	}

	// 步骤2：仅按原站 ID 解析绑定，保留本地角色、状态和历史归属。
	user, err := model.ResolveLocalUserForUtoken(identity.UserID, identity.Username, identity.DisplayName)
	if err != nil {
		return nil, model.ErrDatabase
	}
	if user.Status != common.UserStatusEnabled {
		return nil, ErrAccountDisabled
	}

	// 步骤3：保持凭证保存先于会话签发，运营服务不参与登录。
	if identity.ModelAPIKey != "" {
		if err := model.SaveUtokenModelService(user.Id, identity.ModelAPIKey); err != nil {
			return nil, fmt.Errorf("%w: local user %d", ErrCredentialSave, user.Id)
		}
	}
	return user, nil
}

// validLocalCredentials 限制独立用户名和密码长度，确保 bcrypt 不会截断多字节口令。
func validLocalCredentials(username, password string) bool {
	if len(username) > 128 || len(password) > 72 || !utf8.ValidString(password) {
		return false
	}
	size := utf8.RuneCountInString(username)
	length := utf8.RuneCountInString(password)
	if size < 3 || size > 32 || length < 8 || length > 64 || strings.TrimSpace(password) == "" {
		return false
	}
	hasName := false
	for _, r := range username {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			hasName = true
		} else if r != '-' && r != '_' && r != '.' {
			return false
		}
	}
	return hasName
}

// RegisterLocal 仅签发普通本地身份，原站派生名与管理保留名不对外注册。
func RegisterLocal(ctx context.Context, username, password string) (*model.User, error) {
	username = strings.TrimSpace(username)
	if !validLocalCredentials(username, password) {
		return nil, model.ErrInvalidCredentials
	}
	name := strings.ToLower(username)
	if name == "root" || name == "admin" || name == "system" || strings.HasPrefix(name, "utoken_") {
		return nil, model.ErrLocalUsernameUnavailable
	}
	return model.CreateLocalAccount(ctx, username, password)
}

// LoginLocal 只在用户明确选择本地登录时调用，不向原站发送密码或申请模型凭据。
func LoginLocal(ctx context.Context, username, password string) (*model.User, error) {
	if !validLocalCredentials(username, password) {
		return nil, model.ErrInvalidCredentials
	}
	return model.VerifyLocalAccount(ctx, username, password)
}
