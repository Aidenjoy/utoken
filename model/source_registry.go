package model

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AssetOrigin 由完成业务动作的服务端构建；Key 对应一次操作中的单个产物，非文件 URL。
type AssetOrigin struct {
	Module, Type, Action, Client string
	ObjectID, TaskID, Model, Key string
	ParentAssetID                *int64
}

// CanonicalAssetType 兼容旧导演小写类型和渠道首字母大写类型。未知的历史类型不丢弃。
func CanonicalAssetType(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "image":
		return "Image"
	case "video":
		return "Video"
	case "audio":
		return "Audio"
	case "subtitle":
		return "Subtitle"
	case "file":
		return "File"
	}
	return v
}

// ValidateAssetOwnerURL 对站内上传地址按路径内的所有者核权。远端地址的下载策略由原调用点控制。
func ValidateAssetOwnerURL(userID int, raw string) error {
	if userID <= 0 || strings.TrimSpace(raw) == "" {
		return errors.New("素材归属或地址为空")
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || (u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "asset") {
		return errors.New("素材地址无效")
	}
	if strings.HasPrefix(u.Path, "/api/local-file/") {
		_, owner, ok := common.LocalUploadPath(strings.TrimPrefix(u.Path, "/api/local-file/"))
		if !ok || owner != userID {
			return errors.New("无权引用该本地素材")
		}
	}
	return nil
}

// smartSources 只允许智能源素材进入原 PG 接口及 asset:// 的源解析范围。
func smartSources(tx *gorm.DB) *gorm.DB {
	if SharedCreativeDB() {
		return tx
	}
	return tx.Where("deleted = 0 AND (library IS NULL OR library = '' OR library = ?)", "smart")
}

// DirectorSources 兼容导演素材页的原业务范围，隐藏其他来源和已移除的项目素材。
func DirectorSources(tx *gorm.DB) *gorm.DB {
	if SharedCreativeDB() {
		return tx.Model(&DirectorAsset{})
	}
	return tx.Model(&SourceAsset{}).Where("library = ? AND director_asset_id IS NOT NULL AND deleted = 0", "director")
}

// RegistrationKey 隔离用户、业务库和动作。外部请求号只参与摘要，不能指定来源。
func (o AssetOrigin) RegistrationKey(userID int, library string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d/%s/%s/%s/%s", userID, library, o.Module, o.Action, o.Key))))
}

// RegisteredSource 查找确切操作的产物，已删除的结果不能因重放而重新入库。
func RegisteredSource(userID int, library string, o AssetOrigin) (*SourceAsset, error) {
	if SharedCreativeDB() || o.Key == "" {
		return nil, nil
	}
	var s SourceAsset
	q := DB.Where("registration_key=? AND user_id=? AND library=?", o.RegistrationKey(userID, library), userID, library).Limit(1).Find(&s)
	if q.Error != nil || q.RowsAffected == 0 {
		return nil, q.Error
	}
	if s.Deleted != 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &s, nil
}

// registerSharedAsset 共享库仅处理原协议的新增登记，绝不在两表间复制、补列或改写旧引用。
func registerSharedAsset(tx *gorm.DB, s *SourceAsset) error {
	s.SourceModule, s.SourceType, s.SourceAction, s.SourceClient = "", "", "", ""
	switch s.Library {
	case "director":
		// 由原导演表分配编号。该编号只用于接口，绝不填入智能素材的 ID 或 ref_id。
		a := s.DirectorView()
		a.ID = 0
		a.Scene = NormalizeAssetScene(a.Scene)
		if err := tx.Create(&a).Error; err != nil {
			return err
		}
		s.DirectorAssetID, s.Scene = &a.ID, a.Scene
		return nil
	case "smart":
		// 共享库没有统一素材扩展列。仅在原表支持 ref_id 时给本次新增的原件分配新引用。
		fields := []string{"user_id", "name", "asset_type", "source_url", "file_size", "status", "created_at", "updated_at"}
		if tx.Migrator().HasColumn(&SourceAsset{}, "ref_id") {
			fields = append(fields, "ref_id")
			if s.RefID == "" {
				ref, err := newSharedSourceRef(tx)
				if err != nil {
					return err
				}
				s.RefID = ref
			}
		} else {
			s.RefID = ""
		}
		// 仅 INSERT。并发引用冲突由原表唯一索引拒绝，禁止更新已有行。
		return tx.Select(fields).Create(s).Error
	default:
		return errors.New("共享库不支持追加其他类型的原件")
	}
}

// newSharedSourceRef 只为本次上传查找未占用的引用，不补写历史空值。
func newSharedSourceRef(tx *gorm.DB) (string, error) {
	for attempt := 0; attempt < 32; attempt++ {
		candidate := formatSourceAssetRef(time.Now().Add(time.Duration(attempt) * time.Second))
		var count int64
		if err := tx.Model(&SourceAsset{}).Where("ref_id=?", candidate).Count(&count).Error; err != nil {
			return "", err
		}
		if count == 0 {
			return candidate, nil
		}
	}
	return "", errors.New("素材引用分配失败")
}

// RegisterSourceAsset 由调用方开启事务，确保主表、导演映射、渠道或业务结果一起提交。
func RegisterSourceAsset(tx *gorm.DB, s *SourceAsset, o AssetOrigin) error {
	// 旧智能素材允许先分配稳定引用，后续再同步内容。
	if err := ValidateAssetOwnerURL(s.UserID, s.SourceURL); err != nil && !(s.UserID > 0 && s.SourceURL == "" && s.Library == "" && o.Module == "smart-assets") {
		return err
	}
	if s.Library == "" {
		s.Library = "smart"
	}
	if o.Module == "" {
		o.Module = "unknown"
	}
	if o.Type == "" {
		o.Type = "unknown"
	}
	if o.Action == "" {
		o.Action = "unknown"
	}
	if o.Client == "" {
		o.Client = "unknown"
	}
	s.SourceModule, s.SourceType, s.SourceAction, s.SourceClient = o.Module, o.Type, o.Action, o.Client
	s.ObjectID, s.TaskID, s.Model, s.ParentAssetID = o.ObjectID, o.TaskID, o.Model, o.ParentAssetID
	s.AssetType = CanonicalAssetType(s.AssetType)
	if s.Status == "" {
		s.Status = AssetStatusActive
	}
	if s.CreatedAt == 0 {
		s.CreatedAt = time.Now().Unix()
	}
	if s.UpdatedAt == 0 {
		s.UpdatedAt = s.CreatedAt
	}
	if err := admitCanvasSource(tx, s, o); err != nil {
		return err
	}
	if SharedCreativeDB() {
		return registerSharedAsset(tx, s)
	}
	if o.ParentAssetID != nil {
		var parent SourceAsset
		if err := lockForUpdate(tx).Select("id").Where("user_id=? AND id=? AND deleted=0", s.UserID, *o.ParentAssetID).Take(&parent).Error; err != nil {
			return err
		}
	}
	// 步骤1。用户、业务动作与产物键共同限定重试范围，数据库唯一索引跨进程仲裁。
	if o.Key != "" {
		key := o.RegistrationKey(s.UserID, s.Library)
		s.RegistrationKey = &key
	}
	autoRef := s.RefID == ""
	for attempt := 0; attempt < 32; attempt++ {
		if autoRef {
			if s.Library == "smart" {
				s.RefID = formatSourceAssetRef(time.Now().Add(time.Duration(attempt) * time.Second))
			} else {
				s.RefID = "local-" + uuid.NewString()
			}
		}
		// 冲突时不更新已有行，尤其不能把旧的已删除产物复活。
		q := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(s)
		if q.Error != nil {
			return q.Error
		}
		if s.RegistrationKey != nil {
			var saved SourceAsset
			err := lockForUpdate(tx).Where("registration_key=? AND user_id=?", *s.RegistrationKey, s.UserID).Take(&saved).Error
			if err == nil {
				if saved.Library != s.Library || saved.AssetType != s.AssetType {
					return errors.New("素材登记键冲突")
				}
				*s = saved
				if s.DirectorAssetID != nil || s.Library != "director" {
					return nil
				}
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			} else if autoRef {
				s.ID = 0
				continue
			} else {
				return errors.New("素材引用冲突")
			}
		} else if q.RowsAffected == 0 || s.ID == 0 {
			if !autoRef {
				return errors.New("素材引用冲突")
			}
			s.ID = 0
			continue
		}
		// 步骤2。ID 不依赖历史两表序列是否重合，且保持浏览器整数精度。
		if s.Library == "director" && s.DirectorAssetID == nil {
			const base = 1 << 42
			if s.ID <= 0 || s.ID > (1<<53)-1-base {
				return errors.New("导演素材编号超出安全范围")
			}
			public := int(s.ID) + base
			s.DirectorAssetID = &public
			return tx.Model(&SourceAsset{}).Where("id=? AND user_id=?", s.ID, s.UserID).UpdateColumn("director_asset_id", public).Error
		}
		return nil
	}
	return errors.New("素材引用分配失败")
}

// DirectorView 仅向原导演接口投影公开编号、旧字段及可筛选的来源。
func (s SourceAsset) DirectorView() DirectorAsset {
	var id int
	if s.DirectorAssetID != nil {
		id = *s.DirectorAssetID
	}
	return DirectorAsset{ID: id, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt, UserID: s.UserID, ProjectID: s.ProjectID, EpisodeID: s.EpisodeID, StoryboardID: s.StoryboardID, Name: s.Name, Type: strings.ToLower(s.AssetType), Category: s.Category, Scene: s.Scene, URL: s.SourceURL, FileSize: s.FileSize, Width: s.Width, Height: s.Height, Duration: s.Duration, IsFavorite: s.IsFavorite, SourceModule: s.SourceModule, SourceType: s.SourceType, SourceAction: s.SourceAction, SourceClient: s.SourceClient}
}

// RegisterDirectorAsset 在业务事务中登记正式产物，旧 API 继续使用独立的公开 ID。
func RegisterDirectorAsset(tx *gorm.DB, a *DirectorAsset, o AssetOrigin) error {
	s := SourceAsset{Library: "director", UserID: a.UserID, ProjectID: a.ProjectID, EpisodeID: a.EpisodeID, StoryboardID: a.StoryboardID, Name: a.Name, AssetType: a.Type, Category: a.Category, Scene: NormalizeAssetScene(a.Scene), SourceURL: a.URL, FileSize: a.FileSize, Width: a.Width, Height: a.Height, Duration: a.Duration, IsFavorite: a.IsFavorite, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt}
	if err := RegisterSourceAsset(tx, &s, o); err != nil {
		return err
	}
	*a = s.DirectorView()
	return nil
}

// ReferencedSource 仅在同一用户、类型、精确地址唯一时建立父子关系。
// 历史上多个任务可能使用同一文件。存在歧义时只判定“已引用”，不猜测父级。
func ReferencedSource(tx *gorm.DB, userID int, kind, raw string) (*SourceAsset, bool, error) {
	if SharedCreativeDB() {
		return nil, false, nil
	}
	var matches []SourceAsset
	if err := tx.Where("user_id=? AND asset_type=? AND source_url=? AND deleted=0", userID, CanonicalAssetType(kind), raw).Limit(2).Find(&matches).Error; err != nil {
		return nil, false, err
	}
	for i := range matches {
		// MySQL 默认排序规则可能忽略路径大小写。
		if matches[i].SourceURL == raw {
			if len(matches) == 1 {
				return &matches[i], true, nil
			}
			return nil, true, nil
		}
	}
	return nil, false, nil
}

// RegisterDirectorReference 仅用于挂载引用。相同所有者、类型和精确文件引用已存在时沿用原记录，不以此合并生成或迁移产物。
func RegisterDirectorReference(tx *gorm.DB, a *DirectorAsset, o AssetOrigin) error {
	if SharedCreativeDB() {
		// 共享库只延用原有剪辑成片登记，不将实体挂载或工程中的引用自动写入素材库。
		if o.Action != "video_export" || a.EpisodeID == nil {
			return nil
		}
		var count int64
		if err := DirectorSources(tx).Where("user_id=? AND episode_id=? AND category=? AND url=?", a.UserID, *a.EpisodeID, "edited", a.URL).Count(&count).Error; err != nil || count > 0 {
			return err
		}
		return RegisterDirectorAsset(tx, a, o)
	}
	if err := ValidateAssetOwnerURL(a.UserID, a.URL); err != nil {
		return err
	}
	if strings.HasPrefix(a.URL, "asset://") {
		return nil
	}
	old, found, err := ReferencedSource(tx, a.UserID, a.Type, a.URL)
	if err != nil {
		return err
	}
	if found {
		if old != nil && old.DirectorAssetID != nil {
			*a = old.DirectorView()
		}
		return nil
	}
	return RegisterDirectorAsset(tx, a, o)
}

// DetachProjectAssets 按本人明确的项目删除请求移除项目素材登记，不回收文件。
func DetachProjectAssets(tx *gorm.DB, userID, projectID int) error {
	if userID <= 0 || projectID <= 0 {
		return gorm.ErrRecordNotFound
	}
	if SharedCreativeDB() {
		return tx.Where("user_id=? AND project_id=?", userID, projectID).Delete(&DirectorAsset{}).Error
	}
	return DirectorSources(tx).Where("user_id=? AND project_id=?", userID, projectID).Updates(map[string]any{"deleted": 1, "updated_at": time.Now().Unix()}).Error
}

// WorkbenchModule 只允许实际存在的工作台命令。界面传来的 source_* 和分类不参与业务身份判定。
func WorkbenchModule(module string) bool {
	return module == AssetSceneTryOn || module == AssetSceneViralHero || module == AssetSceneViralDesign
}

// WorkbenchOrigin 根据受理的命令选择功能，无法区分旧的通用入口时保留工作台级来源。
func WorkbenchOrigin(module, op string) AssetOrigin {
	client := "web"
	if !WorkbenchModule(module) {
		client = "api"
		module = "workbench"
	}
	kind := "ai_generated"
	if op == "upload" {
		kind = "upload"
	}
	return AssetOrigin{Module: module, Type: kind, Action: strings.ReplaceAll(module, "-", "_") + "_" + op, Client: client}
}
