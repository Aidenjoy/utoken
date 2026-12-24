package model

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	utokenAPIKind     = "utoken_api"
	utokenHistoryKind = "utoken_history"
)

// utokenModelSecret 将原站地址和两端账号与明文一并加密，防止换站或错配记录时沿用旧密钥。
type utokenModelSecret struct {
	Origin       string
	UserID       int
	UtokenUserID int64
	Key          string
}

// IsUtokenModelKey 仅接受绑定用户的原站通用凭证，不能继承本站积分授权或导入令牌的作用域。
func (row CompatCredential) IsUtokenModelKey() bool {
	return row.Kind == utokenAPIKind && row.ID > maxSiteChannelVersion && row.UserID > 0 && row.UtokenUserID > 0 && row.Deleted == 0 &&
		row.isUniversalModelKey() && !row.AllowPoints && row.AllowIPs == "" && row.ModelLimits == ""
}

// SyncUtokenModelKey 按登录校验的原站身份更新本人凭据。同一密钥复用任务归属，轮换时只保留旧摘要与编号。
func SyncUtokenModelKey(ctx context.Context, userID int, identity *common.UtokenIdentity) error {
	// 步骤1。只接收原站已核验的通用 Key，在事务前加密，永久有效期转为本地统一表示。
	origin, err := common.UtokenModelOrigin()
	if err != nil || common.CryptoSecret == "" || userID <= 0 || identity == nil ||
		identity.UserID <= 0 || identity.Status != common.UserStatusEnabled {
		return common.ErrUtokenModelKey
	}
	raw, ok := strings.CutPrefix(identity.ModelAPIKey, "sk-")
	if !ok || !common.ValidUtokenModelKey(raw) {
		return common.ErrUtokenModelKey
	}
	expiresAt := identity.ModelKeyExpiresAt
	if expiresAt == -1 {
		expiresAt = math.MaxInt64
	}
	payload, err := common.Marshal(utokenModelSecret{Origin: origin, UserID: userID, UtokenUserID: identity.UserID, Key: raw})
	if err != nil {
		return ErrDatabase
	}
	sealed, err := encryptModelKey(string(payload))
	if err != nil {
		return ErrDatabase
	}

	// 步骤2。用户行锁串行化同一账号的登录和换码，重新校验禁用、改绑及等待期间的过期。
	actor, digest := strconv.Itoa(userID), CompatDigest(raw)
	var rotated bool
	err = compatDB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		_, upstream, err := desktopOwner(tx, userID)
		if err != nil {
			return err
		}
		if upstream != identity.UserID || expiresAt <= time.Now().Unix() {
			return common.ErrUtokenModelKey
		}
		var current CompatCredential
		err = lockForUpdate(tx).Where("user_id = ? AND kind = ? AND deleted = 0", userID, utokenAPIKind).Take(&current).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if current.Digest == digest {
			if !current.IsUtokenModelKey() || current.UtokenUserID != upstream {
				return common.ErrUtokenModelKey
			}
			return tx.Model(&current).Updates(map[string]any{
				"encrypted_model_key": sealed, "expires_at": expiresAt, "update_by": actor,
			}).Error
		}

		// 步骤3。旧编号只用于已受理任务。全表摘要唯一约束阻止复活历史、撤销和其他来源的密钥。
		if current.ID != 0 {
			if err := tx.Model(&current).Updates(map[string]any{
				"kind": utokenHistoryKind, "encrypted_model_key": nil, "update_by": actor,
			}).Error; err != nil {
				return err
			}
			rotated = true
		}
		audit := pointAudit(actor)
		tokenID := int(audit.ID)
		if int64(tokenID) != audit.ID {
			return ErrDatabase
		}
		return tx.Create(&CompatCredential{
			PointAudit: audit, UserID: userID, UtokenUserID: upstream,
			Kind: utokenAPIKind, TokenID: &tokenID, KeyType: desktopUniversal,
			ServiceCode: strconv.Itoa(ChannelServiceID), Digest: digest,
			EncryptedModelKey: sealed, ExpiresAt: expiresAt, AllowPoints: false,
		}).Error
	})
	if err != nil {
		if errors.Is(err, common.ErrUtokenModelKey) || errors.Is(err, ErrInvalidCredentials) ||
			errors.Is(err, gorm.ErrRecordNotFound) || isUniqueViolation(err) {
			return common.ErrUtokenModelKey
		}
		return ErrDatabase
	}
	common.SysLog(fmt.Sprintf("utoken model credential synced user=%d rotated=%t", userID, rotated))
	return nil
}

// utokenModelConfigOn 复核本人绑定和唯一有效凭证，密钥与签发地址一起返回，调用方只需填入型号。
func utokenModelConfigOn(tx *gorm.DB, userID int) (modelclient.Config, CompatCredential, error) {
	var cfg modelclient.Config
	var empty CompatCredential
	origin, err := common.UtokenModelOrigin()
	if err != nil || userID <= 0 || common.CryptoSecret == "" {
		return cfg, empty, common.ErrUtokenModelKey
	}
	// 步骤1。在线鉴权和换码共用状态、绑定、撤销和有效期条件，禁止从多个有效凭据中任取一把。
	var rows []struct {
		CompatCredential
		PasswordTag string
	}
	tx = tx.Session(&gorm.Session{Logger: logger.Discard})
	err = activeCompatCredentialsOn(tx, "api", false).
		Select("compat_credential_record.*, SUBSTR(u.password, 1, ?) AS password_tag", len(localPasswordPrefix)).
		Where("compat_credential_record.user_id = ? AND compat_credential_record.kind = ?", userID, utokenAPIKind).
		Limit(2).Find(&rows).Error
	if err != nil {
		return cfg, empty, ErrDatabase
	}
	if len(rows) != 1 || rows[0].PasswordTag == localPasswordPrefix || !rows[0].IsUtokenModelKey() {
		return cfg, empty, common.ErrUtokenModelKey
	}
	// 步骤2。密文必须属于当前原站与本人，且与在线鉴权摘要一致。
	row := rows[0].CompatCredential
	var secret utokenModelSecret
	plain, err := decryptModelKey(row.EncryptedModelKey)
	if err != nil || common.UnmarshalJsonStr(plain, &secret) != nil || secret.Origin != origin ||
		secret.UserID != userID || secret.UtokenUserID != row.UtokenUserID ||
		!common.ValidUtokenModelKey(secret.Key) || CompatDigest(secret.Key) != row.Digest {
		return cfg, empty, common.ErrUtokenModelKey
	}
	row.EncryptedModelKey = ""
	cfg = modelclient.Config{ServiceID: ChannelServiceID, CredentialVersion: int(row.ID), BaseURL: origin, APIKey: "sk-" + secret.Key}
	return cfg, row, nil
}

// DesktopWalletKey 按已授权的两端用户编号读取本人当前通用 Key，拒绝改绑后沿用旧授权。
func DesktopWalletKey(ctx context.Context, userID int, upstreamID int64) (string, error) {
	cfg, row, err := utokenModelConfigOn(compatDB().WithContext(ctx), userID)
	if err != nil {
		return "", err
	}
	if upstreamID <= 0 || row.UtokenUserID != upstreamID {
		return "", common.ErrUtokenModelKey
	}
	return cfg.APIKey, nil
}
