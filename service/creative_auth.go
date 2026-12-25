package service

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/model"
)

// ValidLocalCredentials 限制独立用户名和密码长度，确保 bcrypt 不会截断多字节口令。
func ValidLocalCredentials(username, password string) bool {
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

// RegisterLocal 只创建普通账号，保留管理员和历史账号命名空间。
func RegisterLocal(ctx context.Context, username, password string, verify ...model.CanvasRegistration) (*model.User, error) {
	username = strings.TrimSpace(username)
	if !ValidLocalCredentials(username, password) {
		return nil, model.ErrInvalidCredentials
	}
	name := strings.ToLower(username)
	if name == "root" || name == "admin" || name == "system" || strings.HasPrefix(name, "utoken_") {
		return nil, model.ErrLocalUsernameUnavailable
	}
	return model.CreateLocalAccount(ctx, username, password, verify...)
}

// LoginLocal 使用本站凭据登录，不创建账号或申请模型密钥。
func LoginLocal(ctx context.Context, username, password string) (*model.User, error) {
	if !ValidLocalCredentials(username, password) && !(model.ValidCanvasEmail(username) && ValidLocalCredentials("email", password)) {
		return nil, model.ErrInvalidCredentials
	}
	return model.VerifyLocalAccount(ctx, username, password)
}
