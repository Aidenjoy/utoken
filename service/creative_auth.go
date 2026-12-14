package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

var (
	ErrAccountDisabled = errors.New("account disabled")
	ErrCredentialSave  = errors.New("model credential save failed")
)

// LoginWithUtoken 校验原站账号并返回可建立会话的本地用户。密钥仅在本次同步内使用。
func LoginWithUtoken(ctx context.Context, username, password string) (*model.User, error) {
	// 步骤1：由原站适配器完成认证与按配置获取凭证，不接受原站角色。
	identity, err := common.UtokenLogin(ctx, username, password)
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
