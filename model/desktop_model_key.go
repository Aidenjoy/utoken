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
		Where("utoken_user_id = 0 AND kind = ? AND key_type IN ?", desktopAPIKind, []string{"language", "image", "video"}).
		Updates(map[string]any{"kind": desktopHistoryKind, "encrypted_model_key": nil, "update_by": "desktop-unify"})
	if result.Error != nil {
		return ErrDatabase
	}
	if result.RowsAffected > 0 {
		common.SysLog(fmt.Sprintf("desktop scoped credentials retired count=%d", result.RowsAffected))
	}
	return nil
}

// IsDesktopModelKey 仅接受本站账号的通用 Key，且核对签发时的令牌编号、渠道和能力范围。
func (row CompatCredential) IsDesktopModelKey() bool {
	return row.Kind == desktopAPIKind && row.LegacyOwnerID == 0 && row.KeyType == desktopUniversal && row.ID > 0 &&
		row.TokenID != nil && int64(*row.TokenID) == row.ID && row.ServiceCode == strconv.Itoa(ChannelServiceID) &&
		row.VideoModel == "" && row.IsVideo4K == 0
}

// CanvasAccess 供实时准入和后台复核共用，返回是否获准扣分、是否需要按桌面授权规则处理。
func (row CompatCredential) CanvasAccess() (authorized, desktop bool) {
	if row.LegacyOwnerID != 0 {
		return false, false
	}
	if row.Kind == desktopAPIKind {
		return row.AllowPoints && row.IsDesktopModelKey(), true
	}
	return row.Kind == "api" && row.AllowPoints && row.ServiceCode == "", false
}

// desktopModelKey 在账号行锁内按账号和扣分授权签发一把本站通用 Key，渠道不可用时仍允许登录。
func (session *CompatCredential) desktopModelKey(tx *gorm.DB, now int64) (string, error) {
	if session.LegacyOwnerID != 0 {
		return "", ErrInvalidCredentials
	}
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
	result := lockForUpdate(tx).Where("user_id = ? AND utoken_user_id = 0 AND kind = ? AND key_type = ?",
		session.UserID, desktopAPIKind, desktopUniversal).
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
		PointAudit: audit, UserID: session.UserID,
		Kind: desktopAPIKind, TokenID: &tokenID, KeyType: desktopUniversal,
		Digest: CompatDigest(raw), EncryptedModelKey: sealed, ExpiresAt: math.MaxInt64,
		ServiceCode: strconv.Itoa(ChannelServiceID), AllowPoints: session.AllowPoints,
	}
	if err := tx.Create(&row).Error; err != nil {
		return "", err
	}
	return "sk-" + raw, nil
}

// allowsHistoricalTask 按原凭证核对任务类型。按编号查询时类型暂为空，取回原任务后再核验。
func (row CompatCredential) allowsHistoricalTask(kind string) bool {
	if row.AllowIPs != "" || row.ModelLimits != "" {
		return false
	}
	if row.Kind == desktopAPIKind {
		return !row.AllowPoints && row.IsDesktopModelKey() && (kind == "" || slices.Contains(channelKinds, kind))
	}
	if row.LegacyOwnerID != 0 || row.Kind != desktopHistoryKind || row.ID <= 0 || row.TokenID == nil || int64(*row.TokenID) != row.ID ||
		row.ServiceCode != strconv.Itoa(ChannelServiceID) || row.IsVideo4K != 0 {
		return false
	}
	switch {
	case row.KeyType == "language" && row.VideoModel == "":
		return kind == "" || kind == modelclient.CategoryText
	case row.KeyType == "image" && row.VideoModel == "":
		return kind == "" || kind == modelclient.CategoryImage
	case row.KeyType == "video" && row.VideoModel == channelVideoModel:
		return kind == "" || kind == modelclient.CategoryVideo
	}
	return false
}

// DesktopHistoryRequest 在通用 Key 未命中时按任务号或原幂等键查找本人旧任务。只读复用，保留原归属和结算方式。
func (row CompatCredential) DesktopHistoryRequest(ctx context.Context, id int64, kind, key string) (CompatRequest, bool, error) {
	var empty CompatRequest
	if !row.IsDesktopModelKey() || (id <= 0 && key == "") {
		return empty, false, nil
	}
	// 步骤1。仅查同一账号有效的本站历史记录，不能通过更换密钥扩展扣分授权。
	var history []CompatCredential
	db := compatDB().WithContext(ctx)
	query := db.Select("id, token_id, kind, service_code, model_limits, video_model, key_type, is_video_4k, allow_ips, create_time, is_allow_points").
		Where("user_id = ? AND utoken_user_id = 0 AND service_code = ? AND deleted = 0", row.UserID, row.ServiceCode).
		Where("expires_at > ?", time.Now().Unix())
	if row.AllowPoints {
		// 重新授权会换发通用密钥。用原幂等键重试时必须先查本人未授权扣分时的任务。
		query = query.Where("(kind = ? OR (kind = ? AND key_type = ? AND is_allow_points = ?))", desktopHistoryKind, desktopAPIKind, desktopUniversal, false)
	} else {
		query = query.Where("kind = ? AND is_allow_points = ?", desktopHistoryKind, false)
	}
	if err := query.Find(&history).Error; err != nil {
		return empty, false, err
	}
	// 步骤2。按原编号重算摘要并一次查找，避免每次提交都逐把回查历史密钥。
	eligible := make(map[int]*CompatCredential, len(history))
	hashes := make([]string, 0, len(history))
	for i := range history {
		old := &history[i]
		if !old.allowsHistoricalTask(kind) {
			continue
		}
		eligible[*old.TokenID] = old
		if id <= 0 {
			hashes = append(hashes, CompatRequestHash(row.UserID, *old.TokenID, key))
		}
	}
	if len(eligible) == 0 {
		return empty, false, nil
	}
	q := db.Where("compat_request_record.user_id = ? AND service_id = ? AND compat_request_record.deleted = 0", row.UserID, ChannelServiceID)
	if id > 0 {
		q = q.Where("id = ?", id)
	} else {
		// 同一幂等键在旧授权中曾重复使用时，沿用获准扣分优先、其后按签发时间倒序的规则。
		q = q.Joins("JOIN compat_credential_record h ON h.token_id = compat_request_record.token_id AND h.deleted = 0").
			Where("request_hash IN ?", hashes).Order("h.is_allow_points DESC, h.id DESC")
	}
	var request CompatRequest
	result := q.Limit(1).Find(&request)
	if result.Error != nil || result.RowsAffected == 0 {
		return empty, false, result.Error
	}
	// 步骤3。按签发时间和原能力复核，旧冻结只能按原授权结算。
	old, ok := eligible[request.TokenID]
	if !ok || request.CreateTime.Before(old.CreateTime) || !slices.Contains(channelKinds, request.Kind) ||
		id <= 0 && request.RequestHash != CompatRequestHash(row.UserID, request.TokenID, key) ||
		!old.allowsHistoricalTask(request.Kind) ||
		old.VideoModel != "" && old.VideoModel != request.Model ||
		!old.AllowPoints && request.CanvasTerms != nil {
		// 命中旧幂等键但归属不一致时禁止按新请求派发，避免重复扣费。
		return empty, false, ErrOperation
	}
	return request, true, nil
}
