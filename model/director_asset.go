package model

import (
	"strings"
	"time"

	"gorm.io/gorm"
)

// ===== 云导演：项目素材库 =====

// 素材业务场景：素材库由视频工厂/模特穿搭/爆款主图/爆款设计四大工作台共享
const (
	AssetSceneVideoFactory = "video-factory"
	AssetSceneTryOn        = "try-on"
	AssetSceneViralHero    = "viral-hero"
	AssetSceneViralDesign  = "viral-design"
)

// NormalizeAssetScene 校验场景值，空或非法值回退视频工厂
func NormalizeAssetScene(scene string) string {
	switch strings.TrimSpace(scene) {
	case AssetSceneTryOn, AssetSceneViralHero, AssetSceneViralDesign:
		return strings.TrimSpace(scene)
	default:
		return AssetSceneVideoFactory
	}
}

// DirectorAsset 云导演素材（区别于渠道虚拟人像素材库 model.Asset）
type DirectorAsset struct {
	ID           int    `json:"id" gorm:"primaryKey"`
	CreatedAt    int64  `json:"createdAt" gorm:"index"`
	UpdatedAt    int64  `json:"updatedAt"`
	UserID       int    `json:"userId" gorm:"index"`
	ProjectID    *int   `json:"projectId" gorm:"index"`
	EpisodeID    *int   `json:"episodeId" gorm:"index"`
	StoryboardID *int   `json:"storyboardId" gorm:"index"`
	Name         string `json:"name" gorm:"size:128"`       // 素材名称
	Type         string `json:"type" gorm:"size:32;index"`  // image/video/subtitle
	Category     string `json:"category" gorm:"size:64"`    // 分类
	Scene        string `json:"scene" gorm:"size:32;index"` // 业务场景：video-factory/try-on/viral-hero/viral-design
	URL          string `json:"url" gorm:"size:512"`        // 访问地址
	FileSize     int64  `json:"fileSize"`                   // 文件大小(字节)
	Width        int    `json:"width"`                      // 宽度
	Height       int    `json:"height"`                     // 高度
	Duration     int    `json:"duration"`                   // 时长(秒)
	IsFavorite   bool   `json:"isFavorite"`                 // 是否收藏
	SourceModule string `json:"sourceModule,omitempty" gorm:"-"`
	SourceType   string `json:"sourceType,omitempty" gorm:"-"`
	SourceAction string `json:"sourceAction,omitempty" gorm:"-"`
	SourceClient string `json:"sourceClient,omitempty" gorm:"-"`
}

// TableName 仅用于共享库的原导演业务。独立库通过 DirectorView 做内存投影。
func (DirectorAsset) TableName() string { return "director_assets" }

// Insert 兼容历史服务调用，不读取调用方的来源字段。
func (a *DirectorAsset) Insert() error {
	return DB.Transaction(func(tx *gorm.DB) error { return RegisterDirectorAsset(tx, a, AssetOrigin{}) })
}

// Update 只允许旧接口白名单字段，旧编号和用户共同限定更新范围。
func (a *DirectorAsset) Update(fields map[string]any) error {
	shared := SharedCreativeDB()
	out := map[string]any{"updated_at": time.Now().Unix()}
	for k, v := range fields {
		switch k {
		case "url":
			raw, _ := v.(string)
			if raw != "" && raw != a.URL {
				if err := ValidateAssetOwnerURL(a.UserID, raw); err != nil {
					return err
				}
				if shared {
					out["url"] = raw
					continue
				}
				// 更换文件是导入动作，不允许把新文件冒充成原任务的模型产物。
				out["source_url"] = raw
				out["source_module"], out["source_type"] = "asset-library", "external_import"
				out["source_action"], out["source_client"] = "library_replace", "web"
				out["object_id"], out["task_id"], out["model"], out["parent_asset_id"] = "", "", "", nil
				out["width"], out["height"], out["duration"], out["file_size"] = 0, 0, 0, 0
			}
		case "type":
			if name, _ := v.(string); name != "" {
				if shared {
					out["type"] = name
				} else {
					out["asset_type"] = CanonicalAssetType(name)
				}
			}
		case "name", "category", "is_favorite", "project_id", "episode_id", "storyboard_id":
			out[k] = v
		}
	}
	raw, replaced := out["source_url"].(string)
	if shared {
		raw, replaced = out["url"].(string)
		if !replaced || !CanvasBillingEnabled() || !CanvasMembershipReady() {
			return DirectorSources(DB).Where("id=? AND user_id=?", a.ID, a.UserID).Updates(out).Error
		}
	} else if !replaced {
		return DirectorSources(DB).Where("director_asset_id=? AND user_id=?", a.ID, a.UserID).Updates(out).Error
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		// 更换文件时仅继承同一用户相同地址已登记的大小，不将原文件大小留给外链。
		s := SourceAsset{Library: "director", UserID: a.UserID, SourceURL: raw}
		if err := admitCanvasSource(tx, &s, AssetOrigin{Module: "asset-library"}); err != nil {
			return err
		}
		out["file_size"] = s.FileSize
		if shared {
			return DirectorSources(tx).Where("id=? AND user_id=?", a.ID, a.UserID).Updates(out).Error
		}
		var original SourceAsset
		if err := DirectorSources(lockForUpdate(tx)).Where("director_asset_id=? AND user_id=?", a.ID, a.UserID).Take(&original).Error; err != nil {
			return err
		}
		if original.SourceURL != a.URL {
			return ErrAssetReferenced
		}
		if err := checkAssetReferences(tx, original.ID); err != nil {
			return err
		}
		return tx.Model(&original).Updates(out).Error
	})
}

// DeleteDirectorAsset 仅响应本人对指定记录的删除请求，不回收 TOS 或本机文件。
func DeleteDirectorAsset(id, userID int) error {
	if SharedCreativeDB() {
		// 旧两表主键独立。不得将导演 ID 作为智能原件 ID 查找渠道映射。
		q := DB.Where("id=? AND user_id=?", id, userID).Delete(&DirectorAsset{})
		if q.Error == nil && q.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return q.Error
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var s SourceAsset
		if err := DirectorSources(lockForUpdate(tx)).Where("director_asset_id=? AND user_id=?", id, userID).Take(&s).Error; err != nil {
			return err
		}
		if err := checkAssetReferences(tx, s.ID); err != nil {
			return err
		}
		return tx.Model(&s).Updates(map[string]any{"deleted": 1, "updated_at": time.Now().Unix()}).Error
	})
}

// GetDirectorAssetByID 只能通过独立导演编号访问导演范围。
func GetDirectorAssetByID(id int) (*DirectorAsset, error) {
	if SharedCreativeDB() {
		var a DirectorAsset
		err := DB.First(&a, id).Error
		return &a, err
	}
	var s SourceAsset
	if err := DirectorSources(DB).Where("director_asset_id=?", id).Take(&s).Error; err != nil {
		return nil, err
	}
	a := s.DirectorView()
	return &a, nil
}

// DirectorAssetFilter 素材列表过滤
type DirectorAssetFilter struct {
	UserID                                               int
	ProjectID                                            *int
	EpisodeID                                            *int
	StoryboardID                                         *int
	Type                                                 string
	Category                                             string
	Scene                                                string
	IsFavorite                                           *bool
	Keyword                                              string
	SourceModule, SourceType, SourceAction, SourceClient string
	Page                                                 int
	PageSize                                             int
}

// ListDirectorAssets 按当前库的原始编号、类型和业务范围分页，共享库不推测来源。
func ListDirectorAssets(f DirectorAssetFilter) ([]*DirectorAsset, int64, error) {
	shared := SharedCreativeDB()
	query := DirectorSources(DB)
	if f.UserID > 0 {
		query = query.Where("user_id = ?", f.UserID)
	}
	if f.ProjectID != nil {
		query = query.Where("project_id = ?", *f.ProjectID)
	}
	if f.EpisodeID != nil {
		query = query.Where("episode_id = ?", *f.EpisodeID)
	}
	if f.StoryboardID != nil {
		query = query.Where("storyboard_id = ?", *f.StoryboardID)
	}
	if f.Type != "" {
		if shared {
			query = query.Where("type = ?", f.Type)
		} else {
			query = query.Where("asset_type = ?", CanonicalAssetType(f.Type))
		}
	}
	if f.Category != "" {
		query = query.Where("category = ?", f.Category)
	}
	if f.Scene != "" {
		if f.Scene == AssetSceneVideoFactory {
			// 兼容历史数据：场景为 NULL/空串的素材归属视频工厂
			query = query.Where("(scene = ? OR scene IS NULL OR scene = '')", f.Scene)
		} else {
			query = query.Where("scene = ?", f.Scene)
		}
	}
	if f.IsFavorite != nil {
		query = query.Where("is_favorite = ?", *f.IsFavorite)
	}
	if shared {
		for _, value := range []string{f.SourceModule, f.SourceType, f.SourceAction, f.SourceClient} {
			if value != "" && value != "unknown" {
				return []*DirectorAsset{}, 0, nil
			}
		}
	} else {
		if f.SourceModule != "" {
			query = query.Where("source_module=?", f.SourceModule)
		}
		if f.SourceType != "" {
			query = query.Where("source_type=?", f.SourceType)
		}
		if f.SourceAction != "" {
			query = query.Where("source_action=?", f.SourceAction)
		}
		if f.SourceClient != "" {
			query = query.Where("source_client=?", f.SourceClient)
		}
	}
	if f.Keyword != "" {
		query = query.Where("name LIKE ?", "%"+f.Keyword+"%")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page, pageSize := normalizePage(f.Page, f.PageSize)
	if shared {
		var list []*DirectorAsset
		err := query.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&list).Error
		return list, total, err
	}
	var rows []SourceAsset
	err := query.Order("director_asset_id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error
	list := make([]*DirectorAsset, 0, len(rows))
	for _, s := range rows {
		a := s.DirectorView()
		list = append(list, &a)
	}
	return list, total, err
}

// DirectorAssetCategory 素材库自定义分类
type DirectorAssetCategory struct {
	ID        int    `json:"id" gorm:"primaryKey"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
	UserID    int    `json:"userId" gorm:"index"`
	Name      string `json:"name" gorm:"size:64;index"` // 分类名
}

func (DirectorAssetCategory) TableName() string { return "director_asset_categories" }

func (c *DirectorAssetCategory) Insert() error {
	now := time.Now().Unix()
	c.CreatedAt = now
	c.UpdatedAt = now
	return DB.Create(c).Error
}

func (c *DirectorAssetCategory) Update(fields map[string]any) error {
	c.UpdatedAt = time.Now().Unix()
	return DB.Model(c).Updates(fields).Error
}

func ListDirectorAssetCategories(userID int) ([]*DirectorAssetCategory, error) {
	var list []*DirectorAssetCategory
	err := DB.Where("user_id = ?", userID).Order("id ASC").Find(&list).Error
	return list, err
}
