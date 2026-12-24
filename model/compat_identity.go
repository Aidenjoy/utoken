package model

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// CompatCredential 保存桌面授权、模型令牌及旧站导入凭证。可复用的模型 Key 另存密文。
type CompatCredential struct {
	PointAudit
	Digest            string  `gorm:"size:64;uniqueIndex:uk_compat_credential_record_digest;not null" json:"-"`
	Kind              string  `gorm:"size:16;not null"`
	UserID            int     `gorm:"index:idx_compat_credential_record_user_id;not null"`
	UtokenUserID      int64   `gorm:"not null"`
	ExpiresAt         int64   `gorm:"not null"`
	TokenID           *int    `gorm:"uniqueIndex:uk_compat_credential_record_token_id"`
	KeyType           string  `gorm:"size:16"`
	ModelLimits       string  `gorm:"type:text"`
	VideoModel        string  `gorm:"size:255"`
	IsVideo4K         int8    `gorm:"column:is_video_4k;not null"`
	AllowIPs          string  `gorm:"column:allow_ips;type:text"`
	AllowPoints       bool    `gorm:"column:is_allow_points;not null"`
	ServiceCode       string  `gorm:"size:20"`
	AccessKey         *string `gorm:"size:24;uniqueIndex:uk_compat_credential_record_access_key" json:"-"`
	EncryptedSecret   string  `gorm:"type:text" json:"-"`
	EncryptedModelKey string  `gorm:"type:text" json:"-"`
}

// TableName 隔离迁移凭证与原站 tokens、桌面会话和本地创作模型服务。
func (CompatCredential) TableName() string { return "compat_credential_record" }

// CompatIdentity 只在登录和请求鉴权中使用，不包含密码、账户角色或密钥。
type CompatIdentity struct {
	CompatCredential
	Username        string
	DisplayName     string
	CreativeSession bool `gorm:"-" json:"-"`
}

// CompatDigest 对无 Bearer、无 sk- 包装的令牌原值生成与原站桌面会话相同的摘要。
func CompatDigest(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

// compatDB 禁止调试 SQL 日志收集摘要及加密材料，数据库错误在调用处脱敏记录。
func compatDB() *gorm.DB {
	return DB.Session(&gorm.Session{Logger: logger.Discard})
}

// ImportCompatCredential 供受信任离线初始化程序导入单条有效凭证。只允许关联已绑定的本地用户。
func ImportCompatCredential(row CompatCredential) error {
	// 步骤1。拒绝无期限、明文、未知作用域以及无法安全继承的渠道映射。
	now := time.Now().Unix()
	raw, err := hex.DecodeString(row.Digest)
	if err != nil || len(raw) != sha256.Size || row.Digest != strings.ToLower(row.Digest) || row.UtokenUserID <= 0 || row.ExpiresAt <= now {
		return ErrInvalidCredentials
	}
	switch row.Kind {
	case "desktop", "management":
		if row.TokenID != nil || row.KeyType != "" || row.VideoModel != "" || row.IsVideo4K != 0 ||
			row.AllowIPs != "" || row.ModelLimits != "" || row.ServiceCode != "" || row.AllowPoints || (row.Kind == "desktop" && row.ExpiresAt > now+90*86400) {
			return ErrInvalidCredentials
		}
	case "api":
		if row.TokenID == nil || *row.TokenID <= 0 || (row.AllowPoints && row.ServiceCode != "") || row.IsVideo4K < 0 || row.IsVideo4K > 1 ||
			(row.IsVideo4K == 1 && row.VideoModel == "") || len(row.VideoModel) > 255 || len(row.ModelLimits) > 65535 || len(row.AllowIPs) > 65535 {
			return ErrInvalidCredentials
		}
		switch row.KeyType {
		case "video":
			if row.VideoModel == "" && row.ServiceCode == "" {
				return ErrInvalidCredentials
			}
		case "", "language", "image":
			if row.VideoModel != "" {
				return ErrInvalidCredentials
			}
		default:
			return ErrInvalidCredentials
		}
		if row.AllowIPs != "" && !row.allowsIP("", true) {
			return ErrInvalidCredentials
		}
	default:
		return ErrInvalidCredentials
	}
	// 步骤2。忽略来源的角色、本地 ID 与 AK/SK，只接受现有的唯一绑定。
	user, err := GetUserByUtokenUserID(row.UtokenUserID)
	if err != nil {
		return err
	}
	if user.Status != common.UserStatusEnabled || user.Role < common.RoleCommonUser {
		return ErrInvalidCredentials
	}
	row.UserID = user.Id
	if row.ServiceCode != "" {
		id, err := strconv.Atoi(row.ServiceCode)
		if err != nil || id <= 0 || strconv.Itoa(id) != row.ServiceCode {
			return ErrInvalidCredentials
		}
		if id == ChannelServiceID {
			channel, err := readChannel(compatDB())
			if err != nil || !channel.Managed() {
				return ErrInvalidCredentials
			}
		} else {
			var service CreativeModelService
			if err := compatDB().Select("id").Where("user_id = ? AND id = ?", user.Id, id).Take(&service).Error; err != nil {
				return err
			}
		}
	}
	// 步骤3。只新增授权，摘要唯一约束也覆盖已撤销的记录，防止旧批次重新激活凭证。
	row.PointAudit = pointAudit("compat-import")
	row.AccessKey, row.EncryptedSecret, row.EncryptedModelKey = nil, "", ""
	if err := compatDB().Create(&row).Error; err != nil {
		return err
	}
	common.SysLog(fmt.Sprintf("compat credential import staged id=%d user=%d kind=%s", row.ID, row.UserID, row.Kind))
	return nil
}

// RevokeCompatCredential 通过摘要撤销本地凭证。逻辑删除后保留摘要防重放，并释放原站令牌编号供轮换。
func RevokeCompatCredential(digest string) error {
	raw, err := hex.DecodeString(digest)
	if err != nil || len(raw) != sha256.Size || digest != strings.ToLower(digest) {
		return ErrInvalidCredentials
	}
	var row CompatCredential
	if err := compatDB().Select("id", "user_id", "kind", "deleted").Where("digest = ?", digest).Take(&row).Error; err != nil {
		return err
	}
	if row.Deleted != 0 {
		return nil
	}
	res := compatDB().Model(&CompatCredential{}).Where("id = ? AND deleted = 0", row.ID).
		Updates(map[string]any{"deleted": 1, "token_id": nil, "access_key": nil, "encrypted_secret": "", "encrypted_model_key": nil, "update_by": "compat-revoke"})
	if res.Error == nil && res.RowsAffected > 0 {
		common.SysLog(fmt.Sprintf("compat credential revocation staged id=%d user=%d kind=%s", row.ID, row.UserID, row.Kind))
	}
	return res.Error
}

// AllowsIP 用连接对端 IP 校验授权，不采信外部传入的转发 IP。
func (row CompatCredential) AllowsIP(remote string) bool {
	return row.AllowIPs == "" || row.allowsIP(remote, false)
}

// allowsIP 将旧站单 IP 或 CIDR 名单转为精确匹配，导入时对每一项做格式校验。
func (row CompatCredential) allowsIP(remote string, validateOnly bool) bool {
	addr, err := netip.ParseAddr(remote)
	if !validateOnly && err != nil {
		return false
	}
	values := strings.FieldsFunc(row.AllowIPs, func(r rune) bool { return r == ',' || r == '\n' })
	match := false
	for _, value := range values {
		value = strings.TrimSpace(value)
		if ip, err := netip.ParseAddr(value); err == nil {
			match = match || ip.Unmap() == addr.Unmap()
			continue
		}
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			return false
		}
		match = match || prefix.Contains(addr.Unmap())
	}
	return len(values) > 0 && (match || validateOnly)
}

// activeCompatCredentials 每次使用均核对用户状态、有效期与当前绑定，不缓存撤销结果。
func activeCompatCredentials(kind string, includeTaskHistory bool) *gorm.DB {
	return activeCompatCredentialsOn(compatDB(), kind, includeTaskHistory)
}

// activeCompatCredentialsOn 在指定事务内复核用户和凭证，确保换码取钥与在线鉴权使用相同的身份范围。
func activeCompatCredentialsOn(tx *gorm.DB, kind string, includeTaskHistory bool) *gorm.DB {
	q := tx.Model(&CompatCredential{}).
		Joins("JOIN users u ON u.id = compat_credential_record.user_id AND u.deleted_at IS NULL AND u.status = ? AND u.role >= ?", common.UserStatusEnabled, common.RoleCommonUser).
		Where("compat_credential_record.deleted = 0 AND compat_credential_record.expires_at > ?", time.Now().Unix())
	if kind == "desktop" || kind == "api" {
		// 旧站凭证仍须命中原有绑定。独立账号只能使用本站签发的对应类型，且不能同时存在绑定。
		boundKinds := []string{"desktop", creativeDesktopKind, utokenDesktopKind}
		localKinds := []string{localDesktopKind, creativeDesktopKind}
		if kind == "api" {
			boundKinds = []string{"api", utokenAPIKind}
			localKinds = []string{desktopAPIKind}
			// 已绑定用户旧的本站通用 Key 及历史归属仅供后台复核已受理的视频。
			if includeTaskHistory {
				boundKinds = append(boundKinds, desktopAPIKind, desktopHistoryKind, utokenHistoryKind)
				localKinds = append(localKinds, desktopHistoryKind)
			}
		}
		return q.Joins("LEFT JOIN utoken_bindings b ON b.local_user_id = compat_credential_record.user_id").
			Where("((compat_credential_record.kind IN ? AND b.utoken_user_id = compat_credential_record.utoken_user_id AND b.utoken_user_id > 0) OR "+
				"(compat_credential_record.kind IN ? AND compat_credential_record.utoken_user_id = 0 AND b.id IS NULL))", boundKinds, localKinds)
	}
	return q.Joins("JOIN utoken_bindings b ON b.utoken_user_id = compat_credential_record.utoken_user_id AND b.local_user_id = compat_credential_record.user_id").
		Where("compat_credential_record.kind = ? AND b.utoken_user_id > 0", kind)
}

// ResolveCompatIdentity 从令牌摘要或受签名保护的桌面 Cookie 读取有效身份。两种查询禁止混用。
func ResolveCompatIdentity(kind, digest string, credentialID int64, userID int) (*CompatIdentity, error) {
	if kind != "desktop" && kind != "management" && kind != "api" {
		return nil, ErrInvalidCredentials
	}
	const fields = "compat_credential_record.id, compat_credential_record.kind, compat_credential_record.user_id, compat_credential_record.utoken_user_id, expires_at, token_id, key_type, model_limits, video_model, is_video_4k, allow_ips, is_allow_points, service_code, u.username, u.display_name"
	q := activeCompatCredentials(kind, false)
	if kind == "desktop" || kind == "api" {
		// 只取格式标记做精确比较，不读取或返回完整密码哈希。
		q = q.Select(fields+", SUBSTR(u.password, 1, ?) AS password_tag", len(localPasswordPrefix))
	} else {
		q = q.Select(fields)
	}
	if kind == "desktop" && credentialID > 0 && userID > 0 && digest == "" {
		q = q.Where("compat_credential_record.id = ? AND compat_credential_record.user_id = ?", credentialID, userID)
	} else if digest != "" && credentialID == 0 && userID == 0 {
		q = q.Where("digest = ?", digest)
	} else {
		return nil, ErrInvalidCredentials
	}
	var row struct {
		CompatIdentity
		PasswordTag string
	}
	if err := q.Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, ErrDatabase
	}
	if row.UserID <= 0 || strings.TrimSpace(row.Username) == "" {
		return nil, ErrInvalidCredentials
	}
	if (kind == "desktop" || row.Kind == desktopAPIKind || row.Kind == utokenAPIKind) && (row.UtokenUserID == 0) != (row.PasswordTag == localPasswordPrefix) {
		return nil, ErrInvalidCredentials
	}
	if row.Kind == desktopAPIKind && !row.IsDesktopModelKey() {
		return nil, ErrInvalidCredentials
	}
	if row.Kind == utokenAPIKind && !row.IsUtokenModelKey() {
		return nil, ErrInvalidCredentials
	}
	if kind == "desktop" {
		// 旧原站会话仅保留历史接口，使用本人原站密钥创作须重新确认授权。
		row.CreativeSession = row.Kind == utokenDesktopKind || (row.Kind == creativeDesktopKind && row.UtokenUserID == 0)
		row.Kind = "desktop"
	}
	return &row.CompatIdentity, nil
}

// CompatAccessKey 仅向当前用户返回本人有效令牌的本地 AK/SK。首次请求并发时只保留一个结果。
func CompatAccessKey(userID, tokenID int, remoteIP string) (string, string, error) {
	// 步骤1。每次读取都限定归属，同时校验本地账户、绑定和有效期。
	for attempt := 0; attempt < 2; attempt++ {
		var row CompatCredential
		err := activeCompatCredentials("api", false).Select("compat_credential_record.id, access_key, encrypted_secret, allow_ips").
			Where("compat_credential_record.kind = ? AND compat_credential_record.user_id = ? AND token_id = ?", "api", userID, tokenID).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !row.AllowsIP(remoteIP)) {
			return "", "", ErrInvalidCredentials
		}
		if err != nil || common.CryptoSecret == "" {
			return "", "", ErrDatabase
		}
		if row.AccessKey != nil {
			secret, err := decryptModelKey(row.EncryptedSecret)
			if err != nil {
				return "", "", ErrDatabase
			}
			return *row.AccessKey, secret, nil
		}
		// 步骤2。生成专用本地凭证，复用现有 AES-GCM 存储，不查询或转交上游服务密钥。
		suffix, err := common.GenerateRandomCharsKey(20)
		if err != nil {
			return "", "", err
		}
		access := "AKUT" + suffix
		secret, err := common.GenerateRandomCharsKey(40)
		if err != nil {
			return "", "", err
		}
		encrypted, err := encryptModelKey(secret)
		if err != nil {
			return "", "", err
		}
		// 步骤3。原子地限定仅空值可写。竞争失败时重新读取获胜者的密钥，绝不覆盖。
		result := compatDB().Model(&CompatCredential{}).
			Where("id = ? AND user_id = ? AND deleted = 0 AND expires_at > ? AND access_key IS NULL", row.ID, userID, time.Now().Unix()).
			Updates(map[string]any{"access_key": access, "encrypted_secret": encrypted, "update_by": strconv.Itoa(userID)})
		if result.Error != nil {
			return "", "", ErrDatabase
		}
		if result.RowsAffected == 1 {
			common.SysLog(fmt.Sprintf("compat local access key issued user=%d token=%d", userID, tokenID))
			return access, secret, nil
		}
	}
	return "", "", ErrInvalidCredentials
}
