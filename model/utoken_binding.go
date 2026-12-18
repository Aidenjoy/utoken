package model

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// ---------- 原站身份 ↔ 本地业务用户绑定 ----------
//
// 登录由原中转站校验，平台必须把「原站用户 ID」稳定映射到唯一的本地业务用户，
// 否则重复登录会不断新建账号，历史创作数据将失去归属。
//
// 绑定只按原站用户 ID 建立与查询，绝不按用户名匹配：
// 同名账号不得接管本地历史账号，也不得凭用户名认领他人数据。

// UtokenBinding 记录原站用户 ID 与本地业务用户的一一对应关系。
// 两侧均为唯一索引，任何一侧都只能绑定一次。
type UtokenBinding struct {
	Id             int    `json:"id" gorm:"primaryKey"`
	CreatedAt      int64  `json:"createdAt" gorm:"autoCreateTime"`
	UpdatedAt      int64  `json:"updatedAt" gorm:"autoUpdateTime"`
	LocalUserID    int    `json:"localUserId" gorm:"uniqueIndex;not null"`
	UtokenUserID   int64  `json:"utokenUserId" gorm:"uniqueIndex;not null"`
	UtokenUsername string `json:"utokenUsername" gorm:"size:64"`
}

// ErrUtokenAlreadyBound 表示原站用户或本地用户已被绑定到另一方。
var ErrUtokenAlreadyBound = errors.New("utoken identity is already bound")

// utokenBindMu 串行化本进程内的「解析或创建」，数据库唯一索引负责跨实例兜底。
var utokenBindMu sync.Mutex

// GetUtokenBindingByUtokenUserID 按原站用户 ID 读取绑定。
func GetUtokenBindingByUtokenUserID(utokenUserID int64) (*UtokenBinding, error) {
	if utokenUserID <= 0 {
		return nil, ErrInvalidCredentials
	}
	var binding UtokenBinding
	if err := DB.First(&binding, "utoken_user_id = ?", utokenUserID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, ErrDatabase
	}
	return &binding, nil
}

// GetUtokenBindingByLocalUserID 按本地用户 ID 读取绑定。
func GetUtokenBindingByLocalUserID(localUserID int) (*UtokenBinding, error) {
	if localUserID <= 0 {
		return nil, ErrInvalidCredentials
	}
	var binding UtokenBinding
	if err := DB.First(&binding, "local_user_id = ?", localUserID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, ErrDatabase
	}
	return &binding, nil
}

// GetUserByUtokenUserID 返回原站用户 ID 对应的本地业务用户。
// 未绑定时返回 ErrInvalidCredentials。
func GetUserByUtokenUserID(utokenUserID int64) (*User, error) {
	binding, err := GetUtokenBindingByUtokenUserID(utokenUserID)
	if err != nil {
		return nil, err
	}
	user, err := GetUserById(binding.LocalUserID, false)
	if err == nil && user.IsLocalAccount() {
		return nil, ErrUtokenAlreadyBound
	}
	return user, err
}

// ResolveLocalUserForUtoken 返回原站身份对应的本地业务用户，不存在时创建并绑定。
//
// 重复登录必然命中同一本地用户，因此历史创作数据归属保持不变。
// 新建用户的用户名由原站用户 ID 派生并保证不与任何既有用户名冲突，
// 因此永远不会把新身份挂到某个既有历史账号上。
func ResolveLocalUserForUtoken(utokenUserID int64, utokenUsername string, displayName string) (*User, error) {
	if utokenUserID <= 0 {
		return nil, ErrInvalidCredentials
	}
	for attempt := 0; attempt < 3; attempt++ {
		user, err := GetUserByUtokenUserID(utokenUserID)
		if err == nil {
			return user, nil
		}
		if !errors.Is(err, ErrInvalidCredentials) {
			return nil, err
		}

		utokenBindMu.Lock()
		user, err = GetUserByUtokenUserID(utokenUserID)
		if err == nil {
			utokenBindMu.Unlock()
			return user, nil
		}
		if !errors.Is(err, ErrInvalidCredentials) {
			utokenBindMu.Unlock()
			return nil, err
		}
		created, createErr := createLocalUserWithBinding(utokenUserID, utokenUsername, displayName)
		utokenBindMu.Unlock()

		if createErr == nil {
			return created, nil
		}
		if errors.Is(createErr, ErrUtokenAlreadyBound) {
			// 另一实例刚刚完成绑定，重新读取即可命中同一本地用户。
			continue
		}
		return nil, createErr
	}
	return nil, ErrDatabase
}

// createLocalUserWithBinding 在单个事务内创建本地用户与绑定记录。
func createLocalUserWithBinding(utokenUserID int64, utokenUsername string, displayName string) (*User, error) {
	var created *User
	err := DB.Transaction(func(tx *gorm.DB) error {
		username, err := allocateUtokenUsername(tx, utokenUserID)
		if err != nil {
			return err
		}
		user := &User{
			Username:    username,
			Password:    UnusablePasswordHash(),
			DisplayName: firstNonEmpty(displayName, utokenUsername, username),
			Role:        common.RoleCommonUser,
			Status:      common.UserStatusEnabled,
		}
		if err = tx.Create(user).Error; err != nil {
			return err
		}
		binding := &UtokenBinding{
			LocalUserID:    user.Id,
			UtokenUserID:   utokenUserID,
			UtokenUsername: truncateRunes(utokenUsername, 64),
		}
		if err = tx.Create(binding).Error; err != nil {
			return err
		}
		created = user
		return nil
	})
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrUtokenAlreadyBound
		}
		return nil, ErrDatabase
	}
	return created, nil
}

// BindLocalUserToUtoken 由运维显式把一个既有本地历史用户绑定到原站用户 ID。
// 两侧任一已绑定都会失败，绝不覆盖既有绑定。
func BindLocalUserToUtoken(localUserID int, utokenUserID int64, utokenUsername string) (*UtokenBinding, error) {
	if localUserID <= 0 || utokenUserID <= 0 {
		return nil, ErrInvalidCredentials
	}
	user, err := GetUserById(localUserID, false)
	if err != nil {
		return nil, err
	}
	if user.IsLocalAccount() {
		return nil, ErrUtokenAlreadyBound
	}
	utokenBindMu.Lock()
	defer utokenBindMu.Unlock()

	if existing, err := GetUtokenBindingByLocalUserID(localUserID); err == nil {
		return nil, fmt.Errorf("%w: local user %d is already bound to utoken user %d", ErrUtokenAlreadyBound, localUserID, existing.UtokenUserID)
	} else if !errors.Is(err, ErrInvalidCredentials) {
		return nil, err
	}
	if existing, err := GetUtokenBindingByUtokenUserID(utokenUserID); err == nil {
		return nil, fmt.Errorf("%w: utoken user %d is already bound to local user %d", ErrUtokenAlreadyBound, utokenUserID, existing.LocalUserID)
	} else if !errors.Is(err, ErrInvalidCredentials) {
		return nil, err
	}

	binding := &UtokenBinding{
		LocalUserID:    localUserID,
		UtokenUserID:   utokenUserID,
		UtokenUsername: truncateRunes(utokenUsername, 64),
	}
	if err := DB.Create(binding).Error; err != nil {
		if isUniqueViolation(err) {
			return nil, ErrUtokenAlreadyBound
		}
		return nil, ErrDatabase
	}
	return binding, nil
}

// allocateUtokenUsername 生成一个当前库内未占用的用户名。
// 形如 utoken_<原站用户ID>，冲突时追加序号；任何情况下都不会复用既有用户名。
func allocateUtokenUsername(tx *gorm.DB, utokenUserID int64) (string, error) {
	base := "utoken_" + strconv.FormatInt(utokenUserID, 10)
	for suffix := 0; suffix < 100; suffix++ {
		candidate := base
		if suffix > 0 {
			candidate = base + "_" + strconv.Itoa(suffix)
		}
		if len([]rune(candidate)) > 64 {
			return "", errors.New("派生用户名超出长度限制")
		}
		var count int64
		if err := tx.Model(&User{}).Where("username = ?", candidate).Count(&count).Error; err != nil {
			return "", err
		}
		if count == 0 {
			return candidate, nil
		}
	}
	return "", errors.New("无法为该原站账号分配唯一用户名")
}

// UnusablePasswordHash 生成一个永不可用于口令校验的占位值。
// 该值不是合法的 bcrypt 哈希，因此任何本地口令校验都必然失败；
// 平台也不会保存原站密码或其哈希。
func UnusablePasswordHash() string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "!utoken-managed-no-local-password"
	}
	return "!utoken-" + hex.EncodeToString(buf)
}

// isUniqueViolation 判断错误是否为唯一约束冲突（MySQL / SQLite / PostgreSQL）。
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate entry") ||
		strings.Contains(msg, "unique constraint failed") ||
		strings.Contains(msg, "duplicate key value")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func truncateRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}
