package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 改密必须自增登录凭证版本（让旧网页会话失效）；不改密的更新路径不得改写该版本。
func TestPasswordChangeBumpsSessionVersion(t *testing.T) {
	setupUserUpdateTestState(t)

	user := User{
		Id:       1,
		Username: "session-version-user",
		Password: "old-password-123",
		Email:    "session-version@example.com",
		AffCode:  "sessver",
		Status:   common.UserStatusEnabled,
	}
	require.NoError(t, DB.Create(&user).Error)

	version, err := GetUserSessionVersion(user.Id)
	require.NoError(t, err)
	assert.Equal(t, 0, version, "新用户的凭证版本应为 0")

	adminEdit := user
	adminEdit.Password = "admin-reset-123"
	require.NoError(t, adminEdit.Edit(true))
	version, err = GetUserSessionVersion(user.Id)
	require.NoError(t, err)
	assert.Equal(t, 1, version, "管理员重置密码后版本应自增")

	adminEditWithoutPassword := user
	require.NoError(t, adminEditWithoutPassword.Edit(false))
	version, err = GetUserSessionVersion(user.Id)
	require.NoError(t, err)
	assert.Equal(t, 1, version, "不改密的编辑不得改写版本")

	selfUpdate := User{Id: user.Id, Username: user.Username, DisplayName: "self", SessionVersion: 99}
	require.NoError(t, selfUpdate.Update(false))
	version, err = GetUserSessionVersion(user.Id)
	require.NoError(t, err)
	assert.Equal(t, 1, version, "通用更新不得伪造凭证版本")

	selfUpdate.Password = "self-change-123"
	require.NoError(t, selfUpdate.Update(true))
	version, err = GetUserSessionVersion(user.Id)
	require.NoError(t, err)
	assert.Equal(t, 2, version, "用户自己改密后版本应自增")

	require.NoError(t, ResetUserPasswordByEmail(user.Email, "email-reset-123"))
	version, err = GetUserSessionVersion(user.Id)
	require.NoError(t, err)
	assert.Equal(t, 3, version, "邮箱找回密码后版本应自增")

	reloaded, err := GetUserById(user.Id, false)
	require.NoError(t, err)
	assert.Equal(t, 3, reloaded.ToBaseUser().SessionVersion, "鉴权读取的用户快照必须带上最新版本")
}
