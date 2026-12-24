package model

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

// SourceAsset 在共享库仅代表智能原件，在独立库承载统一原件。保留原有 ID、ref_id、时间和智能素材协议。
// 源素材不绑定渠道，由用户上传后按需同步到各渠道（见 assets 表的 SourceAssetId）。
type SourceAsset struct {
	ID        int64  `json:"id" gorm:"primaryKey"`
	RefID     string `json:"ref_id" gorm:"type:varchar(64);uniqueIndex"` // 对外稳定引用 asset-<年月日时分秒>-sm<三位数字>，与官方渠道素材同构、以 sm+纯数字后缀区分
	UserID    int    `json:"user_id" gorm:"index;index:idx_source_assets_library_user_id,priority:2"`
	Name      string `json:"name" gorm:"type:varchar(191)"`
	AssetType string `json:"asset_type" gorm:"type:varchar(32)"` // Image/Video/Audio/Subtitle/File
	SourceURL string `json:"source_url" gorm:"type:text"`        // 自有 TOS 的永久 URL
	FileSize  int64  `json:"file_size"`
	Status    string `json:"status" gorm:"type:varchar(20);index"` // pending/active/failed
	CreatedAt int64  `json:"created_at" gorm:"index"`
	UpdatedAt int64  `json:"updated_at"`
	// DirectorAssetID 与旧 HTTP 地址兼容，不能将源素材主键当成导演素材 ID。
	DirectorAssetID *int    `json:"-" gorm:"uniqueIndex:uk_source_assets_director_asset_id"`
	Library         string  `json:"-" gorm:"size:16;index:idx_source_assets_library_user_id,priority:1"`
	ProjectID       *int    `json:"-" gorm:"index:idx_source_assets_project_id"`
	EpisodeID       *int    `json:"-" gorm:"index:idx_source_assets_episode_id"`
	StoryboardID    *int    `json:"-" gorm:"index:idx_source_assets_storyboard_id"`
	Category        string  `json:"-" gorm:"size:64"`
	Scene           string  `json:"-" gorm:"size:32;index:idx_source_assets_library_user_id,priority:3"`
	Width           int     `json:"-"`
	Height          int     `json:"-"`
	Duration        int     `json:"-"`
	IsFavorite      bool    `json:"-"`
	SourceModule    string  `json:"source_module,omitempty" gorm:"size:48"`
	SourceType      string  `json:"source_type,omitempty" gorm:"size:32"`
	SourceAction    string  `json:"source_action,omitempty" gorm:"size:96"`
	SourceClient    string  `json:"source_client,omitempty" gorm:"size:16"`
	ObjectID        string  `json:"-" gorm:"size:128"`
	TaskID          string  `json:"-" gorm:"size:191"`
	Model           string  `json:"-" gorm:"size:255"`
	ParentAssetID   *int64  `json:"-" gorm:"index:idx_source_assets_parent_asset_id"`
	RegistrationKey *string `json:"-" gorm:"size:64;uniqueIndex:uk_source_assets_registration_key"`
	Deleted         int     `json:"-" gorm:"not null;default:0"`
}

func (SourceAsset) TableName() string {
	return "source_assets"
}

// Insert 保留早期智能素材登记调用，来源无法证明时不推测。
func (s *SourceAsset) Insert() error {
	return DB.Transaction(func(tx *gorm.DB) error { return RegisterSourceAsset(tx, s, AssetOrigin{Module: "smart-assets"}) })
}

// formatSourceAssetRef 生成智能素材对外引用：asset-<年月日时分秒>-sm<三位数字>。
// 与官方渠道素材 asset-<时间戳>-<随机串> 同构，仅以 sm+纯数字后缀区分，便于客户系统识别。
func formatSourceAssetRef(t time.Time) string {
	return fmt.Sprintf("asset-%s-sm%03d", t.Format("20060102150405"), rand.Intn(1000))
}

// GetSourceAssetByRefId 按对外引用（ref_id）查询源素材；未命中返回 gorm.ErrRecordNotFound。
func GetSourceAssetByRefId(refId string) (*SourceAsset, error) {
	if refId == "" || SharedCreativeDB() && !DB.Migrator().HasColumn(&SourceAsset{}, "ref_id") {
		return nil, gorm.ErrRecordNotFound
	}
	var asset SourceAsset
	err := smartSources(DB).Where("ref_id = ?", refId).First(&asset).Error
	return &asset, err
}

func GetSourceAssetById(id int64) (*SourceAsset, error) {
	var asset SourceAsset
	err := smartSources(DB).Where("id = ?", id).First(&asset).Error
	return &asset, err
}

func GetUserSourceAssets(userId int, startIdx int, num int) ([]*SourceAsset, error) {
	if num == 0 {
		num = 50
	}
	var assets []*SourceAsset
	query := smartSources(DB).Where("user_id = ?", userId)
	if startIdx == 0 {
		err := query.Order("id desc").Limit(num).Find(&assets).Error
		return assets, err
	}
	err := query.Order("id desc").Limit(num).Offset(startIdx).Find(&assets).Error
	return assets, err
}

// ErrAssetReferenced 禁止移除有渠道副本或衍生关系的原件。
var ErrAssetReferenced = errors.New("素材仍在使用，请先解除关联")

// DeleteSourceAssetById 按用户请求移除无引用的智能原件，保留物理文件。
func DeleteSourceAssetById(id int64, userID int) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var a SourceAsset
		if err := smartSources(lockForUpdate(tx)).Where("id=? AND user_id=?", id, userID).Take(&a).Error; err != nil {
			return err
		}
		if err := checkAssetReferences(tx, id); err != nil {
			return err
		}
		if SharedCreativeDB() {
			return tx.Where("id=? AND user_id=?", id, userID).Delete(&SourceAsset{}).Error
		}
		return tx.Model(&a).Updates(map[string]any{"deleted": 1, "updated_at": time.Now().Unix()}).Error
	})
}

// checkAssetReferences 在原件事务内检查所有直接外键。业务表中的 URL 引用不参与物理文件回收。
func checkAssetReferences(tx *gorm.DB, id int64) error {
	var count int64
	if err := tx.Model(&Asset{}).Where("source_asset_id=?", id).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrAssetReferenced
	}
	if SharedCreativeDB() {
		return nil
	}
	if err := tx.Model(&SourceAsset{}).Where("parent_asset_id=? AND deleted=0", id).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrAssetReferenced
	}
	return nil
}

func UpdateSourceAssetStatus(id int64, status string) error {
	return smartSources(DB.Model(&SourceAsset{})).Where("id = ?", id).Updates(map[string]any{
		"status":     status,
		"updated_at": time.Now().Unix(),
	}).Error
}

// GetSourceAssetByAssetId 通过渠道素材的 asset_id 反查源素材。
// 用于视频任务提交时检查素材是否已同步到目标渠道。
func GetSourceAssetByAssetId(assetId int64) (*SourceAsset, error) {
	var asset SourceAsset
	err := smartSources(DB).Where("id = ?", assetId).First(&asset).Error
	return &asset, err
}

// GetSourceAssetByUserAndURL 按「用户 + 源地址」查找已登记的源素材。
// 供以 URL 注册智能素材时做幂等去重，避免同一地址重复登记产生多份智能素材。
// 未命中时返回 record-not-found 错误，调用方须按 error 判定。
func GetSourceAssetByUserAndURL(userId int, sourceURL string) (*SourceAsset, error) {
	var asset SourceAsset
	err := smartSources(DB).Where("user_id = ? AND source_url = ?", userId, sourceURL).First(&asset).Error
	return &asset, err
}

// FindOwnedSourceByURL 只将本人唯一、有效且类型相同的智能原件识别为视频输入，外链及歧义链接均不关联原件。
func FindOwnedSourceByURL(ctx context.Context, user int, rawURL, assetType string) (*SourceAsset, error) {
	if !IsValidAssetType(assetType) || ValidateAssetOwnerURL(user, rawURL) != nil {
		return nil, gorm.ErrRecordNotFound
	}
	var candidates []*SourceAsset
	err := smartSources(DB.WithContext(ctx)).Where("user_id = ? AND source_url = ? AND asset_type = ? AND status = ?",
		user, rawURL, assetType, AssetStatusActive).Find(&candidates).Error
	if err != nil {
		return nil, err
	}
	// 某些数据库排序规则忽略大小写或尾空格，不能在逐字核对前取首行或截断候选。
	var match *SourceAsset
	for _, source := range candidates {
		if source.ID <= 0 || source.SourceURL != rawURL || source.AssetType != assetType || source.Status != AssetStatusActive {
			continue
		}
		if match != nil {
			return nil, gorm.ErrRecordNotFound
		}
		match = source
	}
	if match == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return match, nil
}

// GetAssetsBySourceAssetId 查询指定源素材在所有渠道的副本。
func GetAssetsBySourceAssetId(sourceAssetId int64) ([]*Asset, error) {
	var assets []*Asset
	err := DB.Where("source_asset_id = ?", sourceAssetId).Find(&assets).Error
	return assets, err
}

// GetAssetBySourceAndChannel 查询原服务的智能原件副本，排除与服务编号相同的托管渠道。
func GetAssetBySourceAndChannel(sourceAssetId int64, channelId int) (*Asset, error) {
	var asset Asset
	err := DB.Where("source_asset_id = ? AND channel_id = ? AND COALESCE(model_service_id, 0) = 0", sourceAssetId, channelId).First(&asset).Error
	return &asset, err
}

// GetManagedSourceCopy 只查本人智能原件在指定真实渠道的托管副本，保留旧凭据版本供主动重审判断。
func GetManagedSourceCopy(ctx context.Context, user int, sourceID int64, channel int) (*Asset, error) {
	if user <= 0 || sourceID <= 0 || channel <= 0 || channel == ChannelServiceID {
		return nil, gorm.ErrRecordNotFound
	}
	var asset Asset
	err := DB.WithContext(ctx).Where("user_id = ? AND source_asset_id = ? AND channel_id = ?",
		user, sourceID, channel).Take(&asset).Error
	if err != nil {
		return nil, err
	}
	// 原唯一索引不区分服务。旧个人服务已占用该位置时，在上传前终止，避免在上游留下孤立登记。
	if asset.ModelServiceID != ChannelServiceID {
		return nil, ErrChannelModel
	}
	return &asset, nil
}

// PendingAssetsAfter 按编号遍历待审记录，旧凭证或长期未决的前一批不能一直挡住新提交。
func PendingAssetsAfter(afterID int64, limit int) ([]*Asset, error) {
	var assets []*Asset
	err := DB.Where("status = ? AND id > ?", AssetStatusPending, afterID).Order("id ASC").Limit(limit).Find(&assets).Error
	return assets, err
}

// HasPendingAssets 判断是否存在待审核的渠道素材。
// 供调度器决定是否需要创建 asset_status_poll 任务行（空闲时不建行）。
func HasPendingAssets() bool {
	var id int64
	err := DB.Model(&Asset{}).
		Where("status = ?", AssetStatusPending).
		Limit(1).
		Pluck("id", &id).Error
	return err == nil && id != 0
}

// UpsertChannelAsset 按原件和渠道写入副本。托管记录需在登记事务内校验凭据，不走旧协议覆盖。
func UpsertChannelAsset(a *Asset) error {
	if a.SourceAssetId == nil {
		return gorm.ErrRecordNotFound
	}
	if a.ServiceID() == ChannelServiceID {
		return a.Insert()
	}
	var existing Asset
	err := DB.Where("source_asset_id = ? AND channel_id = ?", *a.SourceAssetId, a.ChannelID).First(&existing).Error
	if err == nil {
		if existing.UserID != a.UserID || existing.ModelServiceID != a.ModelServiceID || existing.CredentialVersion != a.CredentialVersion {
			return gorm.ErrRecordNotFound
		}
		a.ID = existing.ID
		a.CreatedAt = existing.CreatedAt
		return DB.Model(&Asset{}).Where("id = ?", existing.ID).Updates(map[string]any{
			"asset_id":     a.AssetID,
			"status":       a.Status,
			"source_url":   a.SourceURL,
			"group_id":     a.GroupID,
			"project_name": a.ProjectName,
			"error_code":   "",
			"error_msg":    "",
			"updated_at":   time.Now().Unix(),
		}).Error
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	return a.Insert()
}

// GetUserSourceAssetCopies 用与列表相同的匹配规则查询本人原件的渠道副本。
func GetUserSourceAssetCopies(userID int, source *SourceAsset) ([]*Asset, error) {
	if source == nil || source.UserID != userID || source.ID <= 0 {
		return nil, gorm.ErrRecordNotFound
	}
	copies, err := GetUserSourceCopiesByAsset(userID, []*SourceAsset{source})
	return copies[source.ID], err
}

// GetUserSourceCopiesByAsset 批量查本人原件的渠道副本。先直传后入库的记录按完整地址和类型匹配。
func GetUserSourceCopiesByAsset(userID int, sources []*SourceAsset) (map[int64][]*Asset, error) {
	result := make(map[int64][]*Asset, len(sources))
	if len(sources) == 0 {
		return result, nil
	}
	// 步骤1。收集本页的原件编号和地址，避免逐条查询直传记录。
	type mediaKey struct{ url, kind string }
	originals := make(map[mediaKey][]int64)
	ids := make([]int64, 0, len(sources))
	urls := make([]string, 0, len(sources))
	for _, s := range sources {
		if s == nil || s.UserID != userID || s.ID <= 0 {
			return nil, gorm.ErrRecordNotFound
		}
		ids = append(ids, s.ID)
		result[s.ID] = []*Asset{}
		if s.SourceURL != "" && IsValidAssetType(s.AssetType) {
			key := mediaKey{s.SourceURL, s.AssetType}
			originals[key] = append(originals[key], s.ID)
			urls = append(urls, s.SourceURL)
		}
	}
	var assets []*Asset
	err := DB.Where("user_id = ?", userID).
		Where("source_asset_id IN ? OR (source_asset_id IS NULL AND model_service_id = ? AND source_url IN ?)", ids, ChannelServiceID, urls).
		Order("id").Find(&assets).Error
	if err != nil {
		return nil, err
	}
	// 步骤2。只匹配真实托管渠道的直传记录，按原字符串区分地址大小写和查询参数。
	for _, a := range assets {
		if a.SourceAssetId != nil {
			id := *a.SourceAssetId
			result[id] = append(result[id], a)
		} else if a.VideoChannelID() > 0 {
			for _, id := range originals[mediaKey{a.SourceURL, a.AssetType}] {
				result[id] = append(result[id], a)
			}
		}
	}
	return result, nil
}

// ListOriginalSourceAssets 按当前用户、类型和名称或引用筛选原件。仅网页视图分页，旧接口继续附带渠道副本。
func ListOriginalSourceAssets(ctx context.Context, userID, offset int, assetType, keyword string) ([]SourceAsset, int64, error) {
	// 步骤1。沿用两种素材库布局的归属范围，旧共享库可能没有 ref_id 列。
	db := DB.WithContext(ctx)
	q := smartSources(db.Model(&SourceAsset{})).Where("user_id = ?", userID)
	if assetType != "" {
		q = q.Where("asset_type = ?", assetType)
	}
	if keyword != "" {
		pattern := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(keyword) + "%"
		match := db.Where("LOWER(name) LIKE LOWER(?) ESCAPE '!'", pattern)
		if !SharedCreativeDB() || db.Migrator().HasColumn(&SourceAsset{}, "ref_id") {
			match = match.Or("LOWER(ref_id) LIKE LOWER(?) ESCAPE '!'", pattern)
		}
		if raw, ok := strings.CutPrefix(keyword, "yun-"); ok {
			if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
				match = match.Or("id = ?", id)
			}
		}
		q = q.Where(match)
	}
	// 步骤2。计数和取页共用条件，保持与网页相同的每页 24 条和稳定顺序。
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []SourceAsset
	if int64(offset) < total {
		if err := q.Order("id DESC").Offset(offset).Limit(24).Find(&rows).Error; err != nil {
			return nil, 0, err
		}
	}
	return rows, total, nil
}

// RegisterLibraryURL 在本人素材库登记直传链接。同一文件已由上传接口入库时复用原件，原件可用不代表任何渠道已审核。
func RegisterLibraryURL(ctx context.Context, source *SourceAsset, client string) (*SourceAsset, error) {
	if source == nil || source.ID != 0 || !IsValidAssetType(source.AssetType) || ValidateAssetOwnerURL(source.UserID, source.SourceURL) != nil {
		return nil, gorm.ErrRecordNotFound
	}
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 步骤1。按用户串行查重，避免并发注册同一链接时生成不同的原件引用。
		if err := lockForUpdate(tx).Select("id").Where("id = ?", source.UserID).Take(&User{}).Error; err != nil {
			return err
		}
		var matches []SourceAsset
		err := smartSources(tx).Where("user_id = ? AND source_url = ? AND asset_type = ?", source.UserID, source.SourceURL, source.AssetType).
			Order("id DESC").Find(&matches).Error
		if err != nil {
			return err
		}
		for _, old := range matches {
			if old.SourceURL == source.SourceURL && old.AssetType == source.AssetType {
				if old.Status != AssetStatusActive {
					return gorm.ErrRecordNotFound
				}
				*source = old
				return nil
			}
		}
		// 步骤2。只登记原件，不创建虚假的渠道副本。共享库继续沿用已有字段。
		source.Status = AssetStatusActive
		return RegisterSourceAsset(tx, source, AssetOrigin{Module: "smart-assets", Type: "external_import", Action: "source_upload", Client: client})
	})
	return source, err
}
