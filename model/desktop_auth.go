package model

import (
	"errors"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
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

// DesktopModelKeys 仅用于桌面授权码换取凭证，图片密钥为空表示账号没有可用的画布专用密钥。
type DesktopModelKeys struct {
	Language string
	Image    string
}

// ExchangeDesktopAuthCode 校验并消费一次性授权码，在同一事务中取得账号专用密钥、创建会话并返回脱敏账号。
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

		// 画布按最新记录优先查找。只下发本人已有的可用图片密钥，登录不创建或重置图片密钥。
		var imageKeys []Token
		if err := tx.Select("name", "key_type", "key").
			Where("user_id = ? AND name = ? AND key_type = ? AND status = ?",
				user.Id, canvasImageKeyName, TokenKeyTypeImage, common.TokenStatusEnabled).
			Where("expired_time = -1 OR expired_time >= ?", now).
			Where("unlimited_quota = ? OR remain_quota > 0", true).
			Order("id DESC").Find(&imageKeys).Error; err != nil {
			return err
		}
		// 部分数据库忽略大小写，跳过近似名称，避免它遮住较早的精确匹配。
		for _, imageKey := range imageKeys {
			if imageKey.Name == canvasImageKeyName && imageKey.KeyType == TokenKeyTypeImage && imageKey.Key != "" {
				keys.Image = imageKey.Key
				break
			}
		}
		session.UserID = user.Id
		account = user
		return tx.Create(session).Error
	})
	if err != nil {
		return nil, nil, err
	}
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
