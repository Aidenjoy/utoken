package model

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// 仅本站签发的授权允许登录，历史受限凭证保持原有范围。
const (
	localDesktopKind    = "desktop_local"
	creativeDesktopKind = "desktop_web"
)

// DesktopAuthCode 仅保存一次性授权码的摘要，绑定发起授权时的账号、客户端、回调与 PKCE 挑战。
type DesktopAuthCode struct {
	PointAudit
	Digest        string `gorm:"size:64;not null;uniqueIndex:uk_creative_desktop_auth_code_record_digest" json:"-"`
	UserID        int    `gorm:"not null"`
	LegacyOwnerID int64  `gorm:"column:utoken_user_id;not null" json:"-"` // 旧库非空列，仅接受零值。
	ClientID      string `gorm:"size:64;not null"`
	RedirectURI   string `gorm:"size:256;not null"`
	Challenge     string `gorm:"size:43;not null" json:"-"`
	ExpiresAt     int64  `gorm:"not null"`
}

// TableName 固定本站授权码表名。
func (DesktopAuthCode) TableName() string { return "creative_desktop_auth_code_record" }

// desktopDigestValid 限定摘要为标准小写 SHA-256，拒绝明文和非规范编码。
func desktopDigestValid(digest string) bool {
	if len(digest) != sha256.Size*2 || strings.ToLower(digest) != digest {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

// desktopOwner 在事务内复核本站账号状态，返回普通用户身份，禁止将管理权限和密码带入授权结果。
func desktopOwner(tx *gorm.DB, uid int) (*User, error) {
	var user User
	err := lockForUpdate(tx).Select("id", "username", "display_name", "status", "password").
		Where("id = ? AND status = ? AND role >= ?", uid, common.UserStatusEnabled, common.RoleCommonUser).Take(&user).Error
	if err != nil {
		return nil, err
	}
	if !user.IsLocalAccount() {
		return nil, ErrInvalidCredentials
	}
	user.Password = ""
	user.Role = common.RoleCommonUser
	return &user, nil
}

// desktopAuthError 避免向调用方传播带有凭证摘要的数据库错误。
func desktopAuthError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound), errors.Is(err, ErrInvalidCredentials), isUniqueViolation(err):
		return ErrInvalidCredentials
	default:
		return ErrDatabase
	}
}

// CreateDesktopAuthCode 仅接受控制器已校验的回环回调和 S256 挑战，授权最多有效 60 秒。
func CreateDesktopAuthCode(code *DesktopAuthCode, now int64) error {
	if code == nil || code.UserID <= 0 || code.LegacyOwnerID != 0 || !desktopDigestValid(code.Digest) ||
		code.ClientID == "" || len(code.ClientID) > 64 || code.RedirectURI == "" || len(code.RedirectURI) > 256 ||
		code.ExpiresAt <= now || code.ExpiresAt > now+60 || len(code.Challenge) != 43 {
		return ErrInvalidCredentials
	}
	if raw, err := base64.RawURLEncoding.Strict().DecodeString(code.Challenge); err != nil || len(raw) != sha256.Size {
		return ErrInvalidCredentials
	}
	return desktopAuthError(compatDB().Transaction(func(tx *gorm.DB) error {
		if _, err := desktopOwner(tx, code.UserID); err != nil {
			return err
		}
		code.PointAudit = pointAudit(strconv.Itoa(code.UserID))
		return tx.Create(code).Error
	}))
}

// DesktopGrant 保存同一次换码确认的本站身份和必需的用户模型密钥。
type DesktopGrant struct {
	User   *User  `json:"-"`
	APIKey string `json:"-"`
}

// ExchangeDesktopAuthCode 原子核销 PKCE 授权码，只签发当前本站账号的会话和模型密钥。
func ExchangeDesktopAuthCode(digest, clientID, redirectURI, challenge string, now int64, tokenDigest string, expiresAt int64) (*DesktopGrant, error) {
	if !desktopDigestValid(digest) || !desktopDigestValid(tokenDigest) || digest == tokenDigest || expiresAt <= now || expiresAt > now+90*86400 {
		return nil, ErrInvalidCredentials
	}
	// 步骤1。仅按摘要定位，逐字节核对绑定值，避免依赖数据库不区分大小写的排序规则。
	var code DesktopAuthCode
	if err := compatDB().Where("digest = ? AND utoken_user_id = 0 AND deleted = 0 AND expires_at > ?", digest, now).Take(&code).Error; err != nil {
		return nil, desktopAuthError(err)
	}
	if code.Digest != digest || code.ClientID != clientID || code.RedirectURI != redirectURI ||
		subtle.ConstantTimeCompare([]byte(code.Challenge), []byte(challenge)) != 1 {
		return nil, ErrInvalidCredentials
	}

	var account *User
	var key string
	err := compatDB().Transaction(func(tx *gorm.DB) error {
		// 步骤2。条件更新是事务第一条语句。并发兑换只允许命中一次，发证失败则回滚核销。
		actor := strconv.Itoa(code.UserID)
		result := tx.Model(&DesktopAuthCode{}).Where("id = ? AND digest = ? AND utoken_user_id = 0 AND deleted = 0 AND expires_at > ?", code.ID, digest, now).
			Updates(map[string]any{"deleted": 1, "update_by": actor})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrInvalidCredentials
		}
		// 步骤3。账号行锁串行化同一账号的多设备签发。禁用或不再持有本站密码后，历史授权码失效。
		user, err := desktopOwner(tx, code.UserID)
		if err != nil {
			return err
		}
		account = user
		// 新授权码只在用户确认扣分后签发，旧会话和密钥不自动扩权。
		session := CompatCredential{
			PointAudit: pointAudit(actor), Kind: creativeDesktopKind, UserID: user.Id,
			Digest: tokenDigest, ExpiresAt: expiresAt, AllowPoints: true,
		}
		if err := tx.Create(&session).Error; err != nil {
			return err
		}
		// 步骤4。会话和模型密钥必须一起签发，失败时一并回滚会话与授权码核销。
		key, err = session.desktopModelKey(tx, now)
		if err != nil || key == "" {
			common.SysError("desktop authorization user=" + actor + " model_key=false")
			return ErrDatabase
		}
		return nil
	})
	if err != nil {
		return nil, desktopAuthError(err)
	}
	return &DesktopGrant{User: account, APIKey: key}, nil
}

// RevokeDesktopCredential 仅撤销本人桌面授权，Bearer 与派生 Cookie 均依赖该行的有效性。
func RevokeDesktopCredential(id int64, uid int) error {
	if id <= 0 || uid <= 0 {
		return ErrInvalidCredentials
	}
	result := compatDB().Model(&CompatCredential{}).
		Where("id = ? AND user_id = ? AND utoken_user_id = 0 AND kind IN ? AND deleted = 0", id, uid, []string{localDesktopKind, creativeDesktopKind}).
		Updates(map[string]any{"deleted": 1, "update_by": strconv.Itoa(uid)})
	if result.Error != nil {
		return ErrDatabase
	}
	if result.RowsAffected != 1 {
		return ErrInvalidCredentials
	}
	return nil
}
