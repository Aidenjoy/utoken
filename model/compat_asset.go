package model

import (
	"context"
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// FindRegisteredVideoAsset 只复用本人同服务、渠道和凭据版本下的直传记录，智能原件另行查重。
func FindRegisteredVideoAsset(ctx context.Context, user, serviceID, channel, version int, source *SourceAsset) (*Asset, error) {
	if user <= 0 || source == nil || source.UserID != user || source.ID != 0 || channel <= 0 || channel == ChannelServiceID ||
		serviceID == ChannelServiceID && version <= 0 ||
		serviceID != ChannelServiceID && channel != serviceID {
		return nil, gorm.ErrRecordNotFound
	}
	a := Asset{UserID: user, ChannelID: channel, CredentialVersion: version, SourceURL: source.SourceURL, AssetType: source.AssetType, Name: source.Name}
	if serviceID == ChannelServiceID {
		a.ModelServiceID = serviceID
	}
	return a.registeredVideoAsset(DB.WithContext(ctx))
}

// registeredVideoAsset 在上传前和提交事务内共用直传查重条件。托管素材改名不改变审核身份。
func (a *Asset) registeredVideoAsset(db *gorm.DB) (*Asset, error) {
	query := db.Where("user_id = ? AND channel_id = ? AND COALESCE(model_service_id, 0) = ? AND credential_version = ?",
		a.UserID, a.ChannelID, a.ModelServiceID, a.CredentialVersion).
		Where("source_asset_id IS NULL AND source_url = ? AND asset_type = ? AND status <> ?", a.SourceURL, a.AssetType, AssetStatusFailed)
	if a.VideoChannelID() == 0 {
		query = query.Where("name = ?", a.Name)
	}
	var matches []*Asset
	if err := query.Order("id DESC").Find(&matches).Error; err != nil {
		return nil, err
	}
	// 部分数据库排序规则忽略大小写或尾空格，链接和类型必须精确一致。
	for _, old := range matches {
		if old.SourceURL == a.SourceURL && old.AssetType == a.AssetType && (a.VideoChannelID() > 0 || old.Name == a.Name) {
			return old, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

// SaveRegisteredVideoAsset 在上游返回后锁定实际服务配置，拒绝把旧凭据注册的素材写到新版本。
func SaveRegisteredVideoAsset(ctx context.Context, a *Asset, client string) (*Asset, error) {
	if a == nil || a.UserID <= 0 || a.SourceAssetId != nil || a.ModelServiceID != 0 && a.ModelServiceID != ChannelServiceID {
		return nil, gorm.ErrRecordNotFound
	}
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 步骤1。按本地模型服务锁定凭据，托管渠道编号可能与某个个人服务同号。
		if a.ServiceID() == ChannelServiceID {
			if err := a.checkChannelCredential(tx); err != nil {
				return err
			}
		} else {
			if !SharedCreativeDB() && common.UsingMainDatabase(common.DatabaseTypeSQLite) {
				if err := tx.Model(&CreativeModelService{}).Where("id=? AND user_id=? AND version=?", a.ChannelID, a.UserID, a.CredentialVersion).UpdateColumn("version", gorm.Expr("version")).Error; err != nil {
					return err
				}
			}
			var provider CreativeModelService
			if err := lockForUpdate(tx).Select("id").Where("id = ? AND user_id = ? AND version = ?", a.ChannelID, a.UserID, a.CredentialVersion).Take(&provider).Error; err != nil {
				return err
			}
		}
		// 步骤2。同一请求可能得到不同的上游编号，在锁内按直传身份再查一次。
		match, err := a.registeredVideoAsset(tx)
		if err == nil {
			*a = *match
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		// 步骤3。上游编号仅在相同服务与渠道内有效，同号记录不能跨用户或跨素材复用。
		var old Asset
		err = lockForUpdate(tx).Where("channel_id = ? AND asset_id = ? AND COALESCE(model_service_id, 0) = ?", a.ChannelID, a.AssetID, a.ModelServiceID).First(&old).Error
		if err == nil {
			if old.UserID != a.UserID || old.CredentialVersion != a.CredentialVersion || old.AssetID != a.AssetID {
				return gorm.ErrRecordNotFound
			}
			if a.VideoChannelID() > 0 && (old.SourceAssetId != nil || old.SourceURL != a.SourceURL || old.AssetType != a.AssetType) {
				return gorm.ErrRecordNotFound
			}
			// 上游重新受理同一链接时可能复用失败编号。只重置本人同渠道的同一条直传记录。
			if old.Status == AssetStatusFailed && client == "web" && a.VideoChannelID() > 0 {
				a.ID, a.Name, a.CreatedAt, a.UpdatedAt = old.ID, old.Name, old.CreatedAt, time.Now().Unix()
				return tx.Model(&old).Where("status = ?", AssetStatusFailed).
					Select("status", "group_id", "project_name", "preview_url", "error_code", "error_msg", "updated_at").Updates(a).Error
			}
			*a = old
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if a.ProjectName == "" {
			a.ProjectName = AssetProjectNameDefault
		}
		return insertChannelOriginal(tx, a, "video_asset_register", client)
	})
	return a, err
}

// checkChannelCredential 校验新登记包含有效渠道并锁定启用中的视频凭据，不依赖某个固定视频型号。
func (a *Asset) checkChannelCredential(tx *gorm.DB) error {
	if a.VideoChannelID() == 0 {
		return ErrChannelModel
	}
	if a.CredentialVersion > maxSiteChannelVersion {
		// 只复核本地绑定和原站凭证版本，避免持有事务锁时再次访问上游目录。
		if _, _, err := desktopOwner(tx, a.UserID); err != nil {
			return ErrUtokenCredential
		}
		cfg, _, err := utokenModelConfigOn(tx, a.UserID)
		if err != nil || cfg.CredentialVersion != a.CredentialVersion {
			return ErrUtokenCredential
		}
		return nil
	}
	channel, err := readChannel(lockForUpdate(tx))
	if err != nil {
		return err
	}
	if channel.defaultVideoModel() == "" || a.CredentialVersion < 1 ||
		a.CredentialVersion != channel.Catalogs["video"].CredentialVersion {
		return ErrChannelModel
	}
	return nil
}

// RetrySourceReview 只替换本人同一原件在同一托管渠道的失败或失效副本，失败时保留原记录。
func RetrySourceReview(ctx context.Context, previous, next *Asset) error {
	if previous == nil || next == nil || previous.ID <= 0 || previous.UserID != next.UserID ||
		previous.VideoChannelID() == 0 || previous.VideoChannelID() != next.VideoChannelID() ||
		previous.SourceAssetId == nil || next.SourceAssetId == nil || *previous.SourceAssetId != *next.SourceAssetId ||
		(previous.CredentialVersion == next.CredentialVersion && previous.Status != AssetStatusFailed) {
		return gorm.ErrRecordNotFound
	}
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 步骤1。上游网络请求不占数据库锁。写入时再次验证渠道快照及原件仍可用。
		if err := next.checkChannelCredential(tx); err != nil {
			return err
		}
		if err := next.lockSmartSource(tx); err != nil {
			return err
		}
		// 步骤2。事务内仅替换本次重审的旧副本，原件和文件不动。新管理编号隔离晚到的审核和删除请求。
		result := tx.Where("id=? AND user_id=? AND channel_id=? AND model_service_id=? AND source_asset_id=?", previous.ID, previous.UserID, previous.ChannelID, previous.ModelServiceID, *next.SourceAssetId).
			Where("COALESCE(credential_version, 0)=? AND asset_id=? AND status=?", previous.CredentialVersion, previous.AssetID, previous.Status).
			Delete(&Asset{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return lockForUpdate(tx).Where("user_id=? AND channel_id=? AND model_service_id=? AND source_asset_id=? AND credential_version=?",
				next.UserID, next.ChannelID, next.ModelServiceID, *next.SourceAssetId, next.CredentialVersion).Take(next).Error
		}
		if next.ProjectName == "" {
			next.ProjectName = AssetProjectNameDefault
		}
		return tx.Create(next).Error
	})
}

// CompleteAssetReview 仅更新本人同服务、渠道、审批编号和凭据版本的待审记录，避免旧响应覆盖新状态。
func CompleteAssetReview(a *Asset, status, preview, code, msg string) error {
	if status == AssetStatusPending && preview == "" {
		return nil
	}
	now := time.Now().Unix()
	updates := map[string]any{"status": status, "error_code": code, "error_msg": msg, "updated_at": now}
	if preview != "" {
		updates["preview_url"] = preview
	}
	current := DB.Model(&Asset{}).Where("id = ? AND user_id = ? AND channel_id = ? AND asset_id = ?", a.ID, a.UserID, a.ChannelID, a.AssetID).
		Where("COALESCE(model_service_id, 0) = ? AND COALESCE(credential_version, 0) = ?", a.ModelServiceID, a.CredentialVersion).Session(&gorm.Session{})
	res := current.Where("status = ?", AssetStatusPending).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return current.Take(a).Error
	}
	a.Status, a.ErrorCode, a.ErrorMsg = status, code, msg
	a.UpdatedAt = now
	if preview != "" {
		a.PreviewURL = preview
	}
	return nil
}

// DeleteOwnedArkGroup commits the local cascade atomically. A similarly named
// group on another channel or belonging to another owner is never touched.
func DeleteOwnedArkGroup(group *AssetGroup) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Select("id").Where("id = ? AND user_id = ? AND channel_id = ?", group.ID, group.UserID, group.ChannelID).Take(&AssetGroup{}).Error; err != nil {
			return err
		}
		var ids []int64
		if err := tx.Model(&Asset{}).Where("user_id=? AND channel_id=? AND group_id=?", group.UserID, group.ChannelID, group.GroupID).Pluck("id", &ids).Error; err != nil {
			return err
		}
		for _, id := range ids {
			if err := retireChannelOriginal(tx, group.UserID, id); err != nil {
				return err
			}
		}
		if err := tx.Where("user_id = ? AND channel_id = ? AND group_id = ?", group.UserID, group.ChannelID, group.GroupID).Delete(&Asset{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ? AND user_id = ? AND channel_id = ?", group.ID, group.UserID, group.ChannelID).Delete(&AssetGroup{}).Error
	})
}

// OwnedArkGroup 校验当前方舟账号与本地用户的素材组归属。
func OwnedArkGroup(userID, channel int, id string) (*AssetGroup, error) {
	var group AssetGroup
	err := DB.Where("user_id = ? AND channel_id = ? AND group_id = ?", userID, channel, id).First(&group).Error
	if err == nil && group.GroupID != id {
		return nil, gorm.ErrRecordNotFound
	}
	return &group, err
}

// DefaultArkGroupID 按用户、项目和渠道选择现存默认组。
func DefaultArkGroupID(owner, channel int, name, project string) (string, error) {
	var g AssetGroup
	err := DB.Where("user_id = ? AND channel_id = ? AND name = ? AND project_name = ? AND group_type = ?", owner, channel, name, project, AssetGroupTypeDefault).First(&g).Error
	return g.GroupID, err
}

// UpdateOwnedArkGroup 仅更新目标组明确提供的名称和描述。
func UpdateOwnedArkGroup(group *AssetGroup, name, description string) error {
	updates := map[string]any{"updated_at": time.Now().Unix()}
	if name != "" {
		updates["name"] = name
	}
	if description != "" {
		updates["description"] = description
	}
	return DB.Model(&AssetGroup{}).Where("id = ? AND user_id = ? AND channel_id = ?", group.ID, group.UserID, group.ChannelID).Updates(updates).Error
}

// InsertOwnedArkAsset 在锁定组归属后登记资产，避免与同组删除交错。
func InsertOwnedArkAsset(a *Asset, client string) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var group AssetGroup
		if err := lockForUpdate(tx).Where("user_id = ? AND channel_id = ? AND group_id = ?", a.UserID, a.ChannelID, a.GroupID).First(&group).Error; err != nil {
			return err
		}
		var existing Asset
		err := tx.Where("channel_id = ? AND asset_id = ?", a.ChannelID, a.AssetID).First(&existing).Error
		if err == nil {
			if existing.UserID != a.UserID || existing.GroupID != a.GroupID || existing.AssetID != a.AssetID {
				return gorm.ErrRecordNotFound
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		return insertChannelOriginal(tx, a, "ark_asset_create", client)
	})
}

// InsertOwnedArkGroup 对上游重复返回的组号只允许原归属复用。
func InsertOwnedArkGroup(g *AssetGroup) error {
	var existing AssetGroup
	err := DB.Where("channel_id = ? AND group_id = ?", g.ChannelID, g.GroupID).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return g.Insert()
	}
	if err != nil {
		return err
	}
	if existing.UserID != g.UserID || existing.GroupID != g.GroupID || existing.ProjectName != g.ProjectName {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// OwnedManagedAssets 按本人、凭据版本和审批编号查全部托管登记，保留未记录真实渠道的历史行。
func OwnedManagedAssets(ctx context.Context, user, version int, ref string) ([]*Asset, error) {
	if user <= 0 || version <= 0 || ref == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var assets []*Asset
	err := DB.WithContext(ctx).Where("user_id = ? AND credential_version = ? AND asset_id = ? AND channel_id > 0", user, version, ref).
		Where("((model_service_id = ? AND channel_id <> ?) OR (COALESCE(model_service_id, 0) = 0 AND channel_id = ?))",
			ChannelServiceID, ChannelServiceID, ChannelServiceID).
		Order("id DESC").Find(&assets).Error
	if err != nil {
		return nil, err
	}
	// 上游编号区分大小写，不能依赖数据库默认排序规则。
	exact := assets[:0]
	for _, a := range assets {
		if a.AssetID == ref {
			exact = append(exact, a)
		}
	}
	return exact, nil
}

// ManagedSourceCopies 查询本人当前凭据下的原件副本和同地址直传记录。channel 为零时返回所有已知渠道。
func ManagedSourceCopies(ctx context.Context, user, version, channel int, source *SourceAsset) ([]*Asset, error) {
	if user <= 0 || version <= 0 || source == nil || source.UserID != user || source.ID < 0 || channel < 0 ||
		channel == ChannelServiceID || source.SourceURL == "" || !IsValidAssetType(source.AssetType) {
		return nil, gorm.ErrRecordNotFound
	}
	query := DB.WithContext(ctx).Where("user_id = ? AND credential_version = ? AND model_service_id = ?", user, version, ChannelServiceID).
		Where("source_url = ? AND asset_type = ?", source.SourceURL, source.AssetType)
	if channel > 0 {
		query = query.Where("channel_id = ?", channel)
	} else {
		query = query.Where("channel_id > 0 AND channel_id <> ?", ChannelServiceID)
	}
	if source.ID > 0 {
		query = query.Where("source_asset_id = ? OR source_asset_id IS NULL", source.ID)
	} else {
		query = query.Where("source_asset_id IS NULL")
	}
	var assets []*Asset
	if err := query.Order("id DESC").Find(&assets).Error; err != nil {
		return nil, err
	}
	// 数据库排序规则可能忽略大小写，必须逐字确认地址和类型。
	exact := assets[:0]
	for _, a := range assets {
		if a.SourceURL == source.SourceURL && a.AssetType == source.AssetType {
			exact = append(exact, a)
		}
	}
	return exact, nil
}

// FindManagedVideoCopy 仅匹配本人本凭据在预查渠道的同一素材。旧直传记录也可按完整地址和媒体类型复用。
func FindManagedVideoCopy(ctx context.Context, user, version, channel int, source *SourceAsset) (*Asset, error) {
	if channel <= 0 {
		return nil, gorm.ErrRecordNotFound
	}
	matches, err := ManagedSourceCopies(ctx, user, version, channel, source)
	if err != nil {
		return nil, err
	}
	// 优先用已通过的编号，其次才等待已有送审。
	var best *Asset
	for _, a := range matches {
		if a.Status == AssetStatusActive {
			return a, nil
		}
		if best == nil || best.Status == AssetStatusFailed && a.Status == AssetStatusPending {
			best = a
		}
	}
	return best, nil
}
