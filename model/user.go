package model

import (
	"errors"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"gorm.io/gorm"
)

// User 仅保留创作平台所需的身份字段。
// 余额、额度、折扣、组织、代理、令牌等资金与中转站字段已整体移除。
type User struct {
	Id          int            `json:"id" gorm:"primaryKey"`
	CreatedAt   int64          `json:"createdAt" gorm:"autoCreateTime"`
	UpdatedAt   int64          `json:"updatedAt" gorm:"autoUpdateTime"`
	LastLoginAt int64          `json:"lastLoginAt"`
	Username    string         `json:"username" gorm:"uniqueIndex;size:64"`
	Password    string         `json:"-" gorm:"not null"`
	DisplayName string         `json:"displayName" gorm:"size:64"`
	Role        int            `json:"role" gorm:"type:int;default:1"`
	Status      int            `json:"status" gorm:"type:int;default:1"`
	Email       string         `json:"email" gorm:"index;size:128"`
	Setting     string         `json:"setting" gorm:"type:text"`
	DeletedAt   gorm.DeletedAt `json:"-" gorm:"index"`
}

func (user *User) GetSetting() dto.UserSetting {
	setting := dto.UserSetting{}
	if user.Setting != "" {
		if err := common.UnmarshalJsonStr(user.Setting, &setting); err != nil {
			common.SysLog("failed to unmarshal setting: " + err.Error())
		}
	}
	return setting
}

func (user *User) SetSetting(setting dto.UserSetting) {
	data, err := common.Marshal(setting)
	if err != nil {
		common.SysLog("failed to marshal setting: " + err.Error())
		return
	}
	user.Setting = string(data)
}

func GetUserById(id int, _ bool) (*User, error) {
	if id <= 0 {
		return nil, ErrInvalidCredentials
	}
	var user User
	if err := DB.First(&user, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, ErrDatabase
	}
	return &user, nil
}

func GetUserByUsername(username string) (*User, error) {
	var user User
	if err := DB.First(&user, "username = ?", username).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, ErrDatabase
	}
	return &user, nil
}

// Insert 创建用户。用户名与邮箱唯一性由数据库索引兜底。
func (user *User) Insert() error {
	user.Username = strings.TrimSpace(user.Username)
	if user.Username == "" || len([]rune(user.Username)) > 64 {
		return errors.New("用户名无效")
	}
	if user.Role == 0 {
		user.Role = common.RoleCommonUser
	}
	if user.Status == 0 {
		user.Status = common.UserStatusEnabled
	}
	if user.DisplayName == "" {
		user.DisplayName = user.Username
	}
	return DB.Create(user).Error
}

func RootUserExists() bool {
	var count int64
	DB.Model(&User{}).Where("role = ?", common.RoleRootUser).Count(&count)
	return count > 0
}

func UpdateUserLastLoginAt(id int) {
	DB.Model(&User{}).Where("id = ?", id).Update("last_login_at", time.Now().Unix())
}

func GetUserLanguage(id int) string {
	user, err := GetUserById(id, false)
	if err != nil {
		return ""
	}
	return user.GetSetting().Language
}

func IsEmailAvailable(email string, excludeUserID int) (bool, error) {
	email = NormalizeEmail(email)
	if email == "" {
		return true, nil
	}
	var count int64
	query := DB.Model(&User{}).Where("email = ?", email)
	if excludeUserID > 0 {
		query = query.Where("id != ?", excludeUserID)
	}
	if err := query.Count(&count).Error; err != nil {
		return false, ErrDatabase
	}
	return count == 0, nil
}

func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// GetUsernamesByIDs 按 ID 批量读取用户名，用于业务列表展示。
func GetUsernamesByIDs(ids []int) (map[int]string, error) {
	result := make(map[int]string, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	var users []User
	if err := DB.Select("id", "username").Where("id IN ?", ids).Find(&users).Error; err != nil {
		return nil, ErrDatabase
	}
	for _, user := range users {
		result[user.Id] = user.Username
	}
	return result, nil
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

// truncateRunes 按字符限制名称长度，避免截断多字节字符。
func truncateRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}

// BeforeDelete 拒绝通过 GORM 软删或硬删用户，保留会员权益、积分和订单的账号归属。
func (*User) BeforeDelete(_ *gorm.DB) error {
	return errors.New("不允许删除用户账号")
}
