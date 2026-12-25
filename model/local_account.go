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

// 本站凭据专用格式。历史占位值和未迁移的密码不参与校验。
const localPasswordPrefix = "!y1!"

var ErrLocalUsernameUnavailable = errors.New("local username unavailable")

// IsLocalAccount 仅识别本站签发的口令，不能根据用户名推断身份。
func (u *User) IsLocalAccount() bool {
	return strings.HasPrefix(u.Password, localPasswordPrefix)
}

// CreateLocalAccount 只新增普通用户。沿用用户名唯一约束，冲突时绝不认领或覆盖旧账号。
func CreateLocalAccount(ctx context.Context, username, password string, verify ...CanvasRegistration) (*User, error) {
	hash, err := localPasswordHash(password)
	if err != nil {
		return nil, err
	}
	user := &User{Username: strings.ToLower(username), DisplayName: username, Password: hash,
		Status: common.UserStatusEnabled, Role: common.RoleCommonUser}
	if len(verify) > 0 {
		user.Email = verify[0].Email
	}
	// 步骤1：沿用建号事务，即使打开 SQL 调试也不输出密码摘要。
	err = DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(user).Error; err != nil {
			return err
		}
		if len(verify) > 0 {
			if e := verify[0].verifyRegistration(tx, user); e != nil {
				return e
			}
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
		if errors.Is(err, ErrInvalidCredentials) {
			return nil, err
		}
		if isUniqueViolation(err) || errors.Is(err, ErrLocalUsernameUnavailable) {
			return nil, ErrLocalUsernameUnavailable
		}
		return nil, ErrDatabase
	}
	return user, nil
}

// VerifyLocalAccount 仅校验本站账号及可用状态，查询失败时拒绝签发会话。
func VerifyLocalAccount(ctx context.Context, username, password string) (*User, error) {
	var user User
	username = strings.ToLower(username)
	db := DB.WithContext(ctx)
	var err error
	if strings.Contains(username, "@") {
		var users []User
		err = db.Where("LOWER(email)=?", username).Limit(2).Find(&users).Error
		if err == nil && len(users) != 1 {
			return nil, ErrInvalidCredentials
		}
		if err == nil {
			user = users[0]
			username = user.Username
		}
	} else {
		err = db.Where("username = ?", username).Take(&user).Error
	}
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, ErrDatabase
	}
	if user.Username != username || !user.IsLocalAccount() || !common.ValidatePasswordAndHash(password, strings.TrimPrefix(user.Password, localPasswordPrefix)) {
		return nil, ErrInvalidCredentials
	}
	if user.Status != common.UserStatusEnabled || user.Role < common.RoleCommonUser {
		return nil, ErrInvalidCredentials
	}
	return &user, nil
}

// localPasswordHash 用相同的格式标记注册、初始化和离线转换后的本站账号。
func localPasswordHash(password string) (string, error) {
	hash, err := common.Password2Hash(password)
	if err != nil {
		return "", err
	}
	return localPasswordPrefix + hash, nil
}

// GetLocalSessionUser 在每次会话鉴权时复核当前账号类型，角色与禁用状态由入口按权限检查。
func GetLocalSessionUser(id int) (*User, error) {
	user, err := GetUserById(id, false)
	if err != nil {
		return nil, err
	}
	if !user.IsLocalAccount() {
		return nil, ErrInvalidCredentials
	}
	return user, nil
}

// ConvertLegacyAccount 仅供离线核验后转换。保留原 ID 和业务归属，不能重置已注册账号或启用停用账号。
func ConvertLegacyAccount(id int, current, next, password string) error {
	if id <= 0 || current == "" || next == "" || password == "" {
		return ErrInvalidCredentials
	}
	hash, err := localPasswordHash(password)
	if err != nil {
		return err
	}
	next = strings.ToLower(next)
	return DB.Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		// 步骤1：锁定指定用户，不能凭同名注册或显示名认领历史身份。
		var user User
		if err := lockForUpdate(tx).First(&user, id).Error; err != nil {
			return err
		}
		if user.Username != current || user.IsLocalAccount() || user.Status != common.UserStatusEnabled {
			return ErrInvalidCredentials
		}
		// 步骤2：仅更新登录字段。审计失败或用户名冲突时一起回滚，不复制任何历史凭据。
		if err := tx.Model(&user).Select("username", "password").Updates(User{Username: next, Password: hash}).Error; err != nil {
			return err
		}
		object := fmt.Sprintf("user/%d", id)
		return auditOperation(tx, &User{Role: common.RoleRootUser}, "account.local", object, "", fmt.Sprintf("local-account:%d", id),
			struct{ Username string }{current}, struct{ Username string }{next})
	})
}
