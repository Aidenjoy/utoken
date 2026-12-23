package model

import (
	"fmt"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// insertChannelOriginal 共享库只保存原渠道登记，独立库才额外登记外部原件。
func insertChannelOriginal(tx *gorm.DB, a *Asset, action, client string) error {
	if err := tx.Create(a).Error; err != nil {
		return err
	}
	if SharedCreativeDB() || a.SourceAssetId != nil {
		return nil
	}
	s := SourceAsset{Library: "channel", UserID: a.UserID, AssetType: a.AssetType, Name: a.Name, SourceURL: a.SourceURL, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt}
	return RegisterSourceAsset(tx, &s, AssetOrigin{Module: "virtual-portrait", Type: "external_import", Action: action, Client: client, ObjectID: strconv.FormatInt(a.ID, 10), Key: fmt.Sprintf("%d:%d:%d", a.ChannelID, a.CredentialVersion, a.ID)})
}

// lockSmartSource 在首次登记和重审落库前锁定本人原件，避免把上传期间已失效或变更的素材关联到托管副本。
func (a *Asset) lockSmartSource(tx *gorm.DB) error {
	// 仅独立 SQLite 用无变化写占位。共享库不得触发原件的更新触发器。
	if !SharedCreativeDB() && common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		if err := smartSources(tx.Model(&SourceAsset{})).Where("id=? AND user_id=?", *a.SourceAssetId, a.UserID).UpdateColumn("updated_at", gorm.Expr("updated_at")).Error; err != nil {
			return err
		}
	}
	var s SourceAsset
	if err := smartSources(lockForUpdate(tx)).Where("id=? AND user_id=?", *a.SourceAssetId, a.UserID).Take(&s).Error; err != nil {
		return err
	}
	if a.VideoChannelID() > 0 && (s.Status != AssetStatusActive || s.SourceURL != a.SourceURL || s.AssetType != a.AssetType) {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// saveSmartCopy 锁定原件后只复用同用户、服务、渠道和凭据的副本，避免同号个人服务与托管渠道互相覆盖。
func saveSmartCopy(tx *gorm.DB, a *Asset) error {
	if a.ServiceID() == ChannelServiceID {
		if err := a.checkChannelCredential(tx); err != nil {
			return err
		}
	}
	if err := a.lockSmartSource(tx); err != nil {
		return err
	}
	// 现有唯一索引只含原件与渠道。同号个人服务占用该位置时拒绝写入，不得覆盖。
	var old Asset
	q := lockForUpdate(tx).Where("source_asset_id=? AND channel_id=?", *a.SourceAssetId, a.ChannelID).Limit(1).Find(&old)
	if q.Error != nil {
		return q.Error
	}
	if old.ID != 0 {
		if old.UserID != a.UserID || old.ModelServiceID != a.ModelServiceID || old.CredentialVersion != a.CredentialVersion {
			return gorm.ErrRecordNotFound
		}
		*a = old
		return nil
	}
	return tx.Create(a).Error
}

// CheckChannelRemoval 在上游删除前核查在途任务。通用协议只保存摘要，无法证明某个进行中任务没有引用，按渠道保守拒绝。
func CheckChannelRemoval(userID, channel int) error {
	var n int64
	videos := DB.Model(&DirectorVideoGeneration{}).Where("user_id=? AND status IN ?", userID, []string{DirectorGenStatusPending, DirectorGenStatusProcessing})
	requests := DB.Model(&CompatRequest{}).Where("user_id=? AND kind=? AND state IN ?", userID, "video", []string{"running", "accepted", "unknown"})
	if channel > 0 {
		videos = videos.Where("model_service_id=? OR model_service_id=0", channel)
		requests = requests.Where("service_id=?", channel)
	}
	if err := videos.Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return ErrAssetReferenced
	}
	if SharedCreativeDB() && !DB.Migrator().HasTable(&CompatRequest{}) {
		return nil
	}
	if err := requests.Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return ErrAssetReferenced
	}
	return nil
}

// retireChannelOriginal 只隐藏该渠道登记产生的独立原件，不删除智能原件或对象文件。
func retireChannelOriginal(tx *gorm.DB, userID int, id int64) error {
	if SharedCreativeDB() {
		return nil
	}
	return tx.Model(&SourceAsset{}).Where("library=? AND user_id=? AND object_id=? AND deleted=0", "channel", userID, strconv.FormatInt(id, 10)).Updates(map[string]any{"deleted": 1, "updated_at": time.Now().Unix()}).Error
}
