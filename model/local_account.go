package model

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 新注册用户专用格式。旧口令、初始化管理员和原站占位值一律不参与本地登录。
const localPasswordPrefix = "!y1!"

var ErrLocalUsernameUnavailable = errors.New("local username unavailable")

// IsLocalAccount 仅识别由本地注册流程写入的凭据，不能按未绑定或用户名推断。
func (u *User) IsLocalAccount() bool {
	return strings.HasPrefix(u.Password, localPasswordPrefix)
}

// CreateLocalAccount 只新增普通用户。沿用用户名唯一约束，冲突时绝不认领或覆盖旧账号。
func CreateLocalAccount(ctx context.Context, username, password string) (*User, error) {
	hash, err := common.Password2Hash(password)
	if err != nil {
		return nil, err
	}
	user := &User{Username: strings.ToLower(username), DisplayName: username, Password: localPasswordPrefix + hash,
		Status: common.UserStatusEnabled, Role: common.RoleCommonUser}
	// 步骤1：沿用建号事务，即使打开 SQL 调试也不输出密码摘要。
	err = DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(user).Error; err != nil {
			return err
		}
		// 步骤2：仅本次新注册可领注册礼。赠分在保存点内失败时回滚该笔，不拒绝用户注册。
		if CanvasMembershipReady() {
			if err := grantCanvasGift(tx, user.Id, true, tx.NowFunc()); err != nil {
				common.SysError(fmt.Sprintf("canvas registration gift failed user=%d error=%T", user.Id, err))
			}
		}
		return nil
	})
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrLocalUsernameUnavailable
		}
		return nil, ErrDatabase
	}
	return user, nil
}

// VerifyLocalAccount 只校验独立注册的账号。原站绑定与本地身份互斥，查询失败时拒绝签发会话。
func VerifyLocalAccount(ctx context.Context, username, password string) (*User, error) {
	var user User
	username = strings.ToLower(username)
	db := DB.WithContext(ctx)
	err := db.Where("username = ?", username).Take(&user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, ErrDatabase
	}
	if user.Username != username || !user.IsLocalAccount() || !common.ValidatePasswordAndHash(password, strings.TrimPrefix(user.Password, localPasswordPrefix)) {
		return nil, ErrInvalidCredentials
	}
	var bound int64
	if err := db.Model(&UtokenBinding{}).Where("local_user_id = ?", user.Id).Count(&bound).Error; err != nil {
		return nil, ErrDatabase
	}
	if bound != 0 || user.Status != common.UserStatusEnabled || user.Role < common.RoleCommonUser {
		return nil, ErrInvalidCredentials
	}
	return &user, nil
}
