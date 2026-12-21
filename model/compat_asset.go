package model

import (
	"context"
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// FindRegisteredVideoAsset only reuses direct URL registrations from the same
// owner and credential. A smart source has a separate copy lifecycle.
func FindRegisteredVideoAsset(ctx context.Context, user, channel, version int, source *SourceAsset) (*Asset, error) {
	var a Asset
	err := DB.WithContext(ctx).Where("user_id = ? AND channel_id = ? AND credential_version = ? AND source_asset_id IS NULL", user, channel, version).
		Where("source_url = ? AND asset_type = ? AND name = ? AND status <> ?", source.SourceURL, source.AssetType, source.Name, AssetStatusFailed).Order("id desc").First(&a).Error
	if err == nil && (a.SourceURL != source.SourceURL || a.Name != source.Name) {
		return nil, gorm.ErrRecordNotFound
	}
	return &a, err
}

// SaveRegisteredVideoAsset 在上游返回后锁定实际服务配置，拒绝把旧凭据注册的素材写到新版本。
func SaveRegisteredVideoAsset(ctx context.Context, a *Asset, client string) (*Asset, error) {
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if a.ChannelID == ChannelServiceID {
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
		var old Asset
		// 同一请求虽可能得到不同的上游号，提交前在已锁定的服务行内再核一次直登身份。
		match := tx.Where("user_id=? AND channel_id=? AND credential_version=? AND source_asset_id IS NULL AND source_url=? AND asset_type=? AND name=? AND status<>?", a.UserID, a.ChannelID, a.CredentialVersion, a.SourceURL, a.AssetType, a.Name, AssetStatusFailed).Limit(1).Find(&old)
		if match.Error != nil {
			return match.Error
		}
		if old.ID != 0 && old.SourceURL == a.SourceURL && old.Name == a.Name {
			*a = old
			return nil
		}
		old = Asset{}
		err := tx.Where("channel_id = ? AND asset_id = ?", a.ChannelID, a.AssetID).First(&old).Error
		if err == nil {
			if old.UserID != a.UserID || old.CredentialVersion != a.CredentialVersion || old.AssetID != a.AssetID {
				return gorm.ErrRecordNotFound
			}
			// 上游重新受理同一链接时可能复用失败编号。只重置同一用户的同一条直传记录。
			if old.Status == AssetStatusFailed && old.SourceAssetId == nil && old.SourceURL == a.SourceURL &&
				old.Name == a.Name && old.AssetType == a.AssetType && client == "web" && a.ChannelID == ChannelServiceID {
				a.ID, a.CreatedAt, a.UpdatedAt = old.ID, old.CreatedAt, time.Now().Unix()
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

// checkChannelCredential 校验直登和原件副本仍属启用中的视频渠道，素材归属由写入事务单独校验。
func (a *Asset) checkChannelCredential(tx *gorm.DB) error {
	channel, err := readChannel(lockForUpdate(tx))
	if err != nil {
		return err
	}
	if channel.target("video", channelVideoModel) == "" || a.CredentialVersion < 1 ||
		a.CredentialVersion != channel.Catalogs["video"].CredentialVersion {
		return ErrChannelModel
	}
	return nil
}

// RetrySourceReview 在新登记成功后替换本人同一原件的失败或失效副本，失败时保留原记录。
func RetrySourceReview(ctx context.Context, previous, next *Asset) error {
	if previous.ID <= 0 || previous.UserID != next.UserID || previous.ChannelID != ChannelServiceID || next.ChannelID != ChannelServiceID ||
		previous.SourceAssetId == nil || next.SourceAssetId == nil || *previous.SourceAssetId != *next.SourceAssetId ||
		(previous.CredentialVersion == next.CredentialVersion && previous.Status != AssetStatusFailed) {
		return gorm.ErrRecordNotFound
	}
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 步骤1。上游网络请求不占数据库锁。写入时再次验证渠道快照及原件仍可用。
		if err := next.checkChannelCredential(tx); err != nil {
			return err
		}
		var source SourceAsset
		if err := smartSources(lockForUpdate(tx)).Select("id").Where("id=? AND user_id=?", *next.SourceAssetId, next.UserID).Take(&source).Error; err != nil {
			return err
		}
		// 步骤2。事务内仅替换本次重审的旧副本，原件和文件不动。新管理编号隔离晚到的审核和删除请求。
		result := tx.Where("id=? AND user_id=? AND channel_id=? AND source_asset_id=?", previous.ID, previous.UserID, previous.ChannelID, source.ID).
			Where("COALESCE(credential_version, 0)=? AND asset_id=? AND status=?", previous.CredentialVersion, previous.AssetID, previous.Status).
			Delete(&Asset{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return lockForUpdate(tx).Where("user_id=? AND channel_id=? AND source_asset_id=? AND credential_version=?",
				next.UserID, next.ChannelID, source.ID, next.CredentialVersion).Take(next).Error
		}
		if next.ProjectName == "" {
			next.ProjectName = AssetProjectNameDefault
		}
		return tx.Create(next).Error
	})
}

// CompleteAssetReview 只更新当前编号和凭证版本的待审记录，避免重审前的旧响应覆盖新状态。
func CompleteAssetReview(a *Asset, status, preview, code, msg string) error {
	if status == AssetStatusPending && preview == "" {
		return nil
	}
	now := time.Now().Unix()
	updates := map[string]any{"status": status, "error_code": code, "error_msg": msg, "updated_at": now}
	if preview != "" {
		updates["preview_url"] = preview
	}
	current := DB.Model(&Asset{}).Where("id = ? AND user_id = ? AND channel_id = ? AND asset_id = ? AND COALESCE(credential_version, 0) = ?",
		a.ID, a.UserID, a.ChannelID, a.AssetID, a.CredentialVersion).Session(&gorm.Session{})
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
