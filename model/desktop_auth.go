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

// 独立账号的桌面凭证只允许本服务签发，不能经旧站令牌导入或用于模型接口。
const localDesktopKind = "desktop_local"

// DesktopAuthCode 仅保存一次性授权码的摘要，绑定发起授权时的账号、客户端、回调与 PKCE 挑战。
type DesktopAuthCode struct {
	PointAudit
	Digest       string `gorm:"size:64;not null;uniqueIndex:uk_creative_desktop_auth_code_record_digest" json:"-"`
	UserID       int    `gorm:"not null"`
	UtokenUserID int64  `gorm:"not null"`
	ClientID     string `gorm:"size:64;not null"`
	RedirectURI  string `gorm:"size:256;not null"`
	Challenge    string `gorm:"size:43;not null" json:"-"`
	ExpiresAt    int64  `gorm:"not null"`
}

// TableName 避开共享库中旧站的授权码表，防止不同服务间相互核销。
func (DesktopAuthCode) TableName() string { return "creative_desktop_auth_code_record" }

// desktopDigestValid 限定摘要为标准小写 SHA-256，拒绝明文和非规范编码。
func desktopDigestValid(digest string) bool {
	if len(digest) != sha256.Size*2 || strings.ToLower(digest) != digest {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

// desktopOwner 在事务中核对账号状态和身份来源，仅返回普通用户资料及绑定的原站 ID。
// 未绑定的历史账号不等于本地独立账号。已绑定的用户也不能冒充本地独立账号。
func desktopOwner(tx *gorm.DB, uid int) (*User, int64, error) {
	var user User
	err := lockForUpdate(tx).Select("id", "username", "display_name", "status", "password").
		Where("id = ? AND status = ? AND role >= ?", uid, common.UserStatusEnabled, common.RoleCommonUser).Take(&user).Error
	if err != nil {
		return nil, 0, err
	}
	local := user.IsLocalAccount()
	user.Password = ""
	user.Role = common.RoleCommonUser
	var binding UtokenBinding
	err = lockForUpdate(tx).Select("utoken_user_id").Where("local_user_id = ?", uid).Take(&binding).Error
	if local && errors.Is(err, gorm.ErrRecordNotFound) {
		return &user, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	if local || binding.UtokenUserID <= 0 {
		return nil, 0, ErrInvalidCredentials
	}
	return &user, binding.UtokenUserID, nil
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
	if code == nil || code.UserID <= 0 || !desktopDigestValid(code.Digest) ||
		code.ClientID == "" || len(code.ClientID) > 64 || code.RedirectURI == "" || len(code.RedirectURI) > 256 ||
		code.ExpiresAt <= now || code.ExpiresAt > now+60 || len(code.Challenge) != 43 {
		return ErrInvalidCredentials
	}
	if raw, err := base64.RawURLEncoding.Strict().DecodeString(code.Challenge); err != nil || len(raw) != sha256.Size {
		return ErrInvalidCredentials
	}
	return desktopAuthError(compatDB().Transaction(func(tx *gorm.DB) error {
		_, upstream, err := desktopOwner(tx, code.UserID)
		if err != nil {
			return err
		}
		code.PointAudit = pointAudit(strconv.Itoa(code.UserID))
		code.UtokenUserID = upstream
		return tx.Create(code).Error
	}))
}

// ExchangeDesktopAuthCode 校验客户端和 PKCE 后原子核销，同一授权码只可换取一份桌面凭证。
func ExchangeDesktopAuthCode(digest, clientID, redirectURI, challenge string, now int64, tokenDigest string, expiresAt int64) (*User, error) {
	if !desktopDigestValid(digest) || !desktopDigestValid(tokenDigest) || digest == tokenDigest || expiresAt <= now || expiresAt > now+90*86400 {
		return nil, ErrInvalidCredentials
	}
	// 步骤1。仅按摘要定位，逐字节核对绑定值，避免依赖数据库不区分大小写的排序规则。
	var code DesktopAuthCode
	if err := compatDB().Where("digest = ? AND deleted = 0 AND expires_at > ?", digest, now).Take(&code).Error; err != nil {
		return nil, desktopAuthError(err)
	}
	if code.Digest != digest || code.ClientID != clientID || code.RedirectURI != redirectURI ||
		subtle.ConstantTimeCompare([]byte(code.Challenge), []byte(challenge)) != 1 {
		return nil, ErrInvalidCredentials
	}

	var account *User
	err := compatDB().Transaction(func(tx *gorm.DB) error {
		// 步骤2。条件更新是事务第一条语句。并发兑换只允许命中一次，发证失败则回滚核销。
		actor := strconv.Itoa(code.UserID)
		result := tx.Model(&DesktopAuthCode{}).Where("id = ? AND digest = ? AND deleted = 0 AND expires_at > ?", code.ID, digest, now).
			Updates(map[string]any{"deleted": 1, "update_by": actor})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrInvalidCredentials
		}
		// 步骤3。授权期间禁用、解绑或改绑都必须重新认证。客户端不获得模型、管理或支付密钥。
		user, upstream, err := desktopOwner(tx, code.UserID)
		if err != nil {
			return err
		}
		if upstream != code.UtokenUserID {
			return ErrInvalidCredentials
		}
		kind := "desktop"
		if upstream == 0 {
			kind = localDesktopKind
		}
		account = user
		return tx.Create(&CompatCredential{
			PointAudit: pointAudit(actor), Kind: kind, UserID: user.Id,
			UtokenUserID: upstream, Digest: tokenDigest, ExpiresAt: expiresAt,
		}).Error
	})
	if err != nil {
		return nil, desktopAuthError(err)
	}
	return account, nil
}

// RevokeDesktopCredential 仅撤销本人桌面授权，Bearer 与派生 Cookie 均依赖该行的有效性。
func RevokeDesktopCredential(id int64, uid int) error {
	if id <= 0 || uid <= 0 {
		return ErrInvalidCredentials
	}
	result := compatDB().Model(&CompatCredential{}).
		Where("id = ? AND user_id = ? AND kind IN ? AND deleted = 0", id, uid, []string{"desktop", localDesktopKind}).
		Updates(map[string]any{"deleted": 1, "update_by": strconv.Itoa(uid)})
	if result.Error != nil {
		return ErrDatabase
	}
	if result.RowsAffected != 1 {
		return ErrInvalidCredentials
	}
	return nil
}
