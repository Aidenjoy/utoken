package model

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var ErrDesktopCredentialInvalid = errors.New("invalid desktop credential")

const (
	desktopLanguageKeyName = "客户端语言模型专用（不建议用于其他用途）"
	canvasImageKeyName     = "yuncanvas-auto-image"
)

// DesktopAuthCode stores only a digest of the short-lived browser authorization code.
type DesktopAuthCode struct {
	Digest      string `gorm:"type:char(64);primaryKey"`
	UserID      int    `gorm:"not null"`
	ClientID    string `gorm:"type:varchar(64);not null"`
	RedirectURI string `gorm:"type:varchar(128);not null"`
	Challenge   string `gorm:"type:varchar(43);not null"`
	ExpiresAt   int64  `gorm:"not null;index"`
}

// DesktopAuthSession is separate from dashboard management tokens and relay API keys.
type DesktopAuthSession struct {
	Digest    string `gorm:"type:char(64);primaryKey"`
	UserID    int    `gorm:"not null"`
	ExpiresAt int64  `gorm:"not null;index"`
}

func CreateDesktopAuthCode(code *DesktopAuthCode, now int64) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("expires_at <= ?", now).Delete(&DesktopAuthCode{}).Error; err != nil {
			return err
		}
		if err := tx.Where("expires_at <= ?", now).Delete(&DesktopAuthSession{}).Error; err != nil {
			return err
		}
		return tx.Create(code).Error
	})
}

// DesktopModelKeys 仅用于桌面授权码换取凭证，图片密钥不可用时保留登录结果。
type DesktopModelKeys struct {
	Language string
	Image    string
}

// ExchangeDesktopAuthCode 校验并消费一次性授权码，提交语言密钥和会话后独立获取画布图片密钥。
func ExchangeDesktopAuthCode(digest, clientID, redirectURI, challenge string, now int64, session *DesktopAuthSession) (*DesktopModelKeys, *User, error) {
	match := DB.Where("digest = ? AND client_id = ? AND redirect_uri = ? AND challenge = ? AND expires_at > ?",
		digest, clientID, redirectURI, challenge, now)
	var code DesktopAuthCode
	if err := match.First(&code).Error; err != nil {
		return nil, nil, desktopCredentialError(err)
	}

	var keys DesktopModelKeys
	var account *User
	err := DB.Transaction(func(tx *gorm.DB) error {
		deleted := tx.Where("digest = ? AND expires_at > ?", digest, now).Delete(&DesktopAuthCode{})
		if deleted.Error != nil {
			return deleted.Error
		}
		if deleted.RowsAffected != 1 {
			return ErrDesktopCredentialInvalid
		}
		user, err := activeDesktopUser(lockForUpdate(tx), code.UserID)
		if err != nil {
			return err
		}
		languageKey, err := getOrCreateDesktopLanguageKey(tx, user.Id, now)
		if err != nil {
			return err
		}
		keys.Language = languageKey.Key

		session.UserID = user.Id
		account = user
		return tx.Create(session).Error
	})
	if err != nil {
		return nil, nil, err
	}
	keys.Image = getOrCreateDesktopImageKey(account, now)
	return &keys, account, nil
}

// GetOrCreateDesktopLanguageKey 复用桌面客户端的专用语言模型 Key。
// 账号状态检查与 Key 创建处于同一事务，服务端调用方无需接触用户密码。
func GetOrCreateDesktopLanguageKey(userID int, now int64) (*Token, error) {
	var languageKey Token
	err := DB.Transaction(func(tx *gorm.DB) error {
		user, err := activeDesktopUser(lockForUpdate(tx), userID)
		if err != nil {
			return err
		}
		languageKey, err = getOrCreateDesktopLanguageKey(tx, user.Id, now)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &languageKey, nil
}

func getOrCreateDesktopLanguageKey(tx *gorm.DB, userID int, now int64) (Token, error) {
	var languageKey Token
	// 当前项目没有会员绑定字段；按账号、密钥类型、专用名称及未绑定渠道复用桌面密钥。
	err := tx.Where("user_id = ? AND key_type = ? AND name = ? AND channel_id = ?",
		userID, TokenKeyTypeLanguage, desktopLanguageKeyName, 0).Order("id asc").First(&languageKey).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		key, keyErr := common.GenerateKey()
		if keyErr != nil {
			return Token{}, keyErr
		}
		languageKey = Token{UserId: userID, Key: key, Name: desktopLanguageKeyName, KeyType: TokenKeyTypeLanguage,
			Status: common.TokenStatusEnabled, CreatedTime: now, AccessedTime: now, ExpiredTime: -1, UnlimitedQuota: true}
		err = tx.Create(&languageKey).Error
	}
	return languageKey, err
}

func GetDesktopAuthUser(digest string, now int64, consume bool) (*User, error) {
	var session DesktopAuthSession
	if err := DB.Where("digest = ? AND expires_at > ?", digest, now).First(&session).Error; err != nil {
		return nil, desktopCredentialError(err)
	}
	if !consume {
		return activeDesktopUser(DB, session.UserID)
	}
	var user *User
	err := DB.Transaction(func(tx *gorm.DB) error {
		deleted := tx.Where("digest = ? AND expires_at > ?", digest, now).Delete(&DesktopAuthSession{})
		if deleted.Error != nil {
			return deleted.Error
		}
		if deleted.RowsAffected != 1 {
			return ErrDesktopCredentialInvalid
		}
		var err error
		user, err = activeDesktopUser(tx, session.UserID)
		return err
	})
	return user, err
}

func RevokeDesktopAuthSession(digest string) error {
	return DB.Where("digest = ?", digest).Delete(&DesktopAuthSession{}).Error
}

func activeDesktopUser(tx *gorm.DB, userID int) (*User, error) {
	var user User
	err := tx.Omit("password", "access_token").
		Where("id = ? AND status = ?", userID, common.UserStatusEnabled).First(&user).Error
	if err != nil {
		return nil, desktopCredentialError(err)
	}
	return &user, nil
}

func desktopCredentialError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrDesktopCredentialInvalid
	}
	return err
}

// getOrCreateDesktopImageKey 按账号复用画布图片密钥，只有专名不存在时才签发新密钥。
// now 与授权码交换使用相同的数据库时间。图片密钥不可用时返回空串，不影响已提交的会话。
func getOrCreateDesktopImageKey(account *User, now int64) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var image Token
	stage := "account"
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 步骤1：串行处理相同账号的登录，避免重登时重复创建。
		var owner User
		if err := lockForUpdate(tx).Select("id", "group").
			Where("id = ? AND status = ?", account.Id, common.UserStatusEnabled).Take(&owner).Error; err != nil {
			return err
		}
		// 步骤2：保留原有最新可用记录优先的规则，精确比较名称以兼容忽略大小写的数据库。
		stage = "lookup"
		var matches []Token
		if err := tx.Select("name", "key_type", "key", "status", "expired_time", "unlimited_quota", "remain_quota").
			Where("user_id = ? AND name = ?", owner.Id, canvasImageKeyName).
			Order("id DESC").Find(&matches).Error; err != nil {
			return err
		}
		nameTaken := false
		for _, existing := range matches {
			if existing.Name != canvasImageKeyName {
				continue
			}
			nameTaken = true
			if existing.KeyType == TokenKeyTypeImage && existing.usableDesktopKey(now) {
				image = existing
				return nil
			}
		}
		if nameTaken {
			stage = "existing_key"
			return errors.New("existing canvas image key unavailable")
		}
		// 步骤3：图片密钥无需绑定视频渠道，也不依赖网关的视频字段。
		stage = "create"
		slots, err := desktopMediaTokenSlots(tx, owner.Id)
		if err != nil {
			return err
		}
		if slots <= 0 {
			return errors.New("token limit reached")
		}
		image, err = newDesktopMediaToken(owner.Id, owner.Group, TokenKeyTypeImage, canvasImageKeyName, now)
		if err != nil {
			return err
		}
		return tx.Session(&gorm.Session{Logger: logger.Discard}).Create(&image).Error
	})
	if err != nil {
		common.SysLog(fmt.Sprintf("desktop image key skipped user_id=%d stage=%s error_type=%T", account.Id, stage, err))
		return ""
	}
	return image.Key
}

// usableDesktopKey 按网关的状态、过期时间和额度条件检查已有密钥，不更新原记录。
func (token *Token) usableDesktopKey(now int64) bool {
	return token.Key != "" && token.Status == common.TokenStatusEnabled &&
		(token.ExpiredTime == -1 || token.ExpiredTime >= now) && (token.UnlimitedQuota || token.RemainQuota > 0)
}

// desktopMediaTokenSlots 在账号已锁定的事务内计算剩余名额，批量签发时只查一次。
func desktopMediaTokenSlots(tx *gorm.DB, userID int) (int64, error) {
	var count int64
	if err := tx.Model(&Token{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
		return 0, err
	}
	return int64(operation_setting.GetMaxUserTokens()) - count, nil
}

// newDesktopMediaToken 为已确认有名额的账号构造画布密钥，由调用方补齐模型和渠道限制后写入。
func newDesktopMediaToken(userID int, group, keyType, name string, now int64) (Token, error) {
	key, err := common.GenerateKey()
	if err != nil {
		return Token{}, err
	}
	return Token{
		UserId: userID, Group: group, Name: name, Key: key, KeyType: keyType,
		Status: common.TokenStatusEnabled, CreatedTime: now, AccessedTime: now, ExpiredTime: -1, UnlimitedQuota: true,
	}, nil
}
