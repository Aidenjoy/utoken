package model

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"gorm.io/gorm"
)

// 本站模型 Key 与登录会话、导入凭证分开鉴权。历史归属行不能参与登录或发起新任务。
const (
	desktopAPIKind     = "desktop_api"
	desktopHistoryKind = "desktop_history"
	desktopUniversal   = "universal"
)

// retireDesktopModelKeys 清除旧分项密文，保留原令牌编号、授权和不可逆摘要供在途任务与防重放核对。
func retireDesktopModelKeys() error {
	result := compatDB().Model(&CompatCredential{}).
		Where("kind = ? AND key_type IN ?", desktopAPIKind, []string{"language", "image", "video"}).
		Updates(map[string]any{"kind": desktopHistoryKind, "encrypted_model_key": nil, "update_by": "desktop-unify"})
	if result.Error != nil {
		return ErrDatabase
	}
	if result.RowsAffected > 0 {
		common.SysLog(fmt.Sprintf("desktop scoped credentials retired count=%d", result.RowsAffected))
	}
	return nil
}

// IsDesktopModelKey 仅接受本站签发的通用 Key，旧分项令牌与空类型不得升级权限。
func (row CompatCredential) IsDesktopModelKey() bool {
	return row.Kind == desktopAPIKind && row.KeyType == desktopUniversal && row.ID > 0 &&
		row.TokenID != nil && int64(*row.TokenID) == row.ID && row.ServiceCode == strconv.Itoa(ChannelServiceID) &&
		row.VideoModel == "" && row.IsVideo4K == 0
}

// CanvasAccess 供实时准入和后台复核共用，返回是否获准扣分、是否需要按桌面授权规则处理。
func (row CompatCredential) CanvasAccess() (authorized, desktop bool) {
	if row.Kind == desktopAPIKind {
		return row.AllowPoints && row.IsDesktopModelKey(), true
	}
	return row.Kind == "api" && row.AllowPoints && row.ServiceCode == "", false
}

// desktopModelKey 在账号行锁内按账号、绑定、扣分授权签发一把本站通用 Key，渠道不可用时仍允许登录。
func (session *CompatCredential) desktopModelKey(tx *gorm.DB, now int64) (string, error) {
	// 步骤1。只读本地目录，至少有一种可调用能力才签发，不在登录事务中访问上游。
	channel, err := readChannel(tx)
	if err != nil {
		if !errors.Is(err, ErrChannelConfig) && !errors.Is(err, ErrOperation) {
			return "", err
		}
		common.SysError(fmt.Sprintf("desktop model key unavailable user=%d stage=channel", session.UserID))
		return "", nil
	}
	if !channel.Enabled || !channel.HasKey || !modelclient.CompatEndpoint(channel.BaseURL) {
		return "", nil
	}
	available := slices.ContainsFunc(channelKinds, func(kind string) bool {
		catalog := channel.Catalogs[kind]
		return catalog.CredentialVersion > 0 && len(catalog.Models) > 0 && channel.target(kind, catalog.Models[0]) != ""
	})
	if !available {
		return "", nil
	}

	// 步骤2。重登和上游换钥复用相同授权范围的用户 Key，不把旧授权升级成可扣费授权。
	var row CompatCredential
	result := lockForUpdate(tx).Where("user_id = ? AND utoken_user_id = ? AND kind = ? AND key_type = ?",
		session.UserID, session.UtokenUserID, desktopAPIKind, desktopUniversal).
		Where("deleted = 0 AND expires_at > ? AND is_allow_points = ?", now, session.AllowPoints).Order("id").Limit(1).Find(&row)
	if result.Error != nil {
		return "", result.Error
	}
	if result.RowsAffected == 1 {
		raw, err := decryptModelKey(row.EncryptedModelKey)
		if err != nil || !row.IsDesktopModelKey() || raw == "" || CompatDigest(raw) != row.Digest {
			common.SysError(fmt.Sprintf("desktop model key unavailable user=%d stage=reuse", session.UserID))
			return "", nil
		}
		return "sk-" + raw, nil
	}

	// 步骤3。凭证独立于 90 天登录会话，密文只供重登复用，日常鉴权只查摘要。
	raw, err := common.GenerateKey()
	if err != nil {
		return "", err
	}
	sealed, err := encryptModelKey(raw)
	if err != nil {
		return "", err
	}
	audit := pointAudit(session.CreateBy)
	tokenID := int(audit.ID)
	if int64(tokenID) != audit.ID {
		return "", ErrDatabase
	}
	row = CompatCredential{
		PointAudit: audit, UserID: session.UserID, UtokenUserID: session.UtokenUserID,
		Kind: desktopAPIKind, TokenID: &tokenID, KeyType: desktopUniversal,
		Digest: CompatDigest(raw), EncryptedModelKey: sealed, ExpiresAt: math.MaxInt64,
		ServiceCode: strconv.Itoa(ChannelServiceID), AllowPoints: session.AllowPoints,
	}
	if err := tx.Create(&row).Error; err != nil {
		return "", err
	}
	return "sk-" + raw, nil
}

// historicalTaskKind 只识别旧版本站签发的原始权限，限制历史任务的查询、去重和后台结算。
func (row CompatCredential) historicalTaskKind() string {
	if row.Kind != desktopHistoryKind || row.ID <= 0 || row.TokenID == nil || int64(*row.TokenID) != row.ID ||
		row.ServiceCode != strconv.Itoa(ChannelServiceID) || row.IsVideo4K != 0 || row.AllowIPs != "" || row.ModelLimits != "" {
		return ""
	}
	switch {
	case row.KeyType == "language" && row.VideoModel == "":
		return modelclient.CategoryText
	case row.KeyType == "image" && row.VideoModel == "":
		return modelclient.CategoryImage
	case row.KeyType == "video" && row.VideoModel == channelVideoModel:
		return modelclient.CategoryVideo
	}
	return ""
}

// DesktopHistoryRequest 仅在通用 Key 未命中时查同一授权范围的旧任务。按任务号查询或按原令牌重算幂等摘要，绝不改写归属。
func (row CompatCredential) DesktopHistoryRequest(ctx context.Context, id int64, kind, key string) (CompatRequest, bool, error) {
	var empty CompatRequest
	if !row.IsDesktopModelKey() || id <= 0 && key == "" {
		return empty, false, nil
	}
	// 步骤1。新授权可只读复用计费开启前的本人任务，反向不放宽。优先匹配同一授权范围。
	var history []CompatCredential
	query := compatDB().WithContext(ctx).Select("id, token_id, kind, service_code, model_limits, video_model, key_type, is_video_4k, allow_ips, create_time").
		Where("user_id = ? AND utoken_user_id = ? AND kind = ? AND service_code = ?", row.UserID, row.UtokenUserID, desktopHistoryKind, row.ServiceCode).
		Where("deleted = 0 AND expires_at > ?", time.Now().Unix())
	if !row.AllowPoints {
		query = query.Where("is_allow_points = ?", false)
	}
	if err := query.Order("is_allow_points DESC, id DESC").Find(&history).Error; err != nil {
		return empty, false, err
	}
	// 步骤2。旧密钥已销毁，保留的编号只可定位其签发后的原能力任务，不能用于新派发。
	for _, old := range history {
		category := old.historicalTaskKind()
		if category == "" || kind != "" && category != kind {
			continue
		}
		q := compatDB().WithContext(ctx).Where("user_id = ? AND token_id = ? AND service_id = ? AND kind = ? AND deleted = 0",
			row.UserID, *old.TokenID, ChannelServiceID, category).Where("create_time >= ?", old.CreateTime)
		if id > 0 {
			q = q.Where("id = ?", id)
		} else {
			q = q.Where("request_hash = ?", CompatRequestHash(row.UserID, *old.TokenID, key))
		}
		if old.VideoModel != "" {
			q = q.Where("model = ?", old.VideoModel)
		}
		var request CompatRequest
		result := q.Limit(1).Find(&request)
		if result.Error != nil || result.RowsAffected == 1 {
			return request, result.RowsAffected == 1, result.Error
		}
	}
	return empty, false, nil
}
