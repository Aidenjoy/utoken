package model

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// BindDirectorMedia 在保存实体或剪辑时登记正式使用的文件。action 和 objectID 均由服务端确定。
// 只挂载已有素材时复用其原始归属和来源，不采用表单中的 source、模型名或客户端类型。
func BindDirectorMedia(tx *gorm.DB, asset DirectorAsset, objectID int, action string) error {
	if SharedCreativeDB() {
		return nil
	}
	raw := strings.TrimSpace(asset.URL)
	if raw == "" || strings.HasPrefix(raw, "asset://") {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil {
		return errors.New("素材地址无效")
	}
	if asset.UserID <= 0 || objectID <= 0 {
		return gorm.ErrRecordNotFound
	}
	// 步骤1、只把当前用户可验证的本机上传文件标为 upload。远程挂载只证明导入行为。
	kind, suffix := "unknown", "_attach"
	switch {
	case u.Scheme == "" && u.Host == "" && strings.HasPrefix(u.Path, "/api/local-file/"):
		path, owner, ok := common.LocalUploadPath(strings.TrimPrefix(u.Path, "/api/local-file/"))
		if ok && owner == asset.UserID {
			if info, statErr := os.Lstat(path); statErr == nil && info.Mode().IsRegular() {
				kind, suffix = "upload", "_upload"
				asset.FileSize = info.Size()
			}
		}
		asset.URL = u.Path
	case u.Scheme == "" && u.Host == "" && strings.HasPrefix(u.Path, "/api/director/edit/file/"):
		// 成片签名路由是原记录的引用，不能通过请求拼出的 URL 新建一份“成片”。
		return nil
	case (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "":
		kind, suffix = "external_import", "_import"
		if cfg, ok := common.GetTOSUploadConfig(); ok {
			endpoint := strings.TrimPrefix(strings.TrimPrefix(cfg.Endpoint, "https://"), "http://")
			if strings.EqualFold(u.Host, cfg.Bucket+"."+endpoint) {
				kind, suffix = "unknown", "_attach"
			}
		}
		asset.URL = raw
	default:
		// 内联图片、浏览器临时地址和非文件字段仍留在业务表中，不能进入素材库。
		return nil
	}
	// 步骤2、由挂载对象、操作、媒体类型和原始文件标识组成重试键，不按 URL 合并历史素材。
	asset.Scene = AssetSceneVideoFactory
	asset.Name = truncateRunes(asset.Name, 128)
	return RegisterDirectorReference(tx, &asset, AssetOrigin{
		Module: AssetSceneVideoFactory, Type: kind, Action: action + suffix, Client: "api",
		ObjectID: strconv.Itoa(objectID), Key: fmt.Sprintf("%d:%s:%x", objectID, asset.Type, sha256.Sum256([]byte(asset.URL))),
	})
}

// saveDirectorEntity 将真实实体及其图片、视频在同一事务内保存。
// 仅修改提示词或名称时不触碰素材，避免历史记录的来源被后续编辑覆盖。
func saveDirectorEntity(db *gorm.DB, row interface{ TableName() string }, fields map[string]any) error {
	if fields != nil && fields["thumbnail"] == nil && fields["image_url"] == nil && fields["first_frame_image"] == nil && fields["video_url"] == nil {
		return db.Model(row).Updates(fields).Error
	}
	return db.Transaction(func(tx *gorm.DB) error {
		// 步骤1、实体先完成写入，以数据库产生的 ID 作为归属对象。
		if fields == nil {
			if sb, ok := row.(*DirectorStoryboard); ok {
				if err := sb.prepareCharacters(tx, sb.Characters); err != nil {
					return err
				}
			}
			if err := tx.Omit("Characters.*").Create(row).Error; err != nil {
				return err
			}
		} else {
			q := tx.Model(row).Updates(fields)
			if q.Error != nil {
				return q.Error
			}
			if q.RowsAffected == 0 {
				// MySQL 相同值更新可返回零，确认不是并发删除。
				var count int64
				if err := tx.Model(row).Count(&count).Error; err != nil {
					return err
				}
				if count == 0 {
					return gorm.ErrRecordNotFound
				}
			}
		}
		// 步骤2、操作由实体字段决定。与模型生成路径分离，不能将用户挂载声明成模型产物。
		a := DirectorAsset{Type: "image"}
		switch v := row.(type) {
		case *DirectorProject:
			a.UserID, a.ProjectID, a.Category, a.Name, a.URL = v.UserID, &v.ID, "upload", v.Title+" 封面", v.Thumbnail
			return BindDirectorMedia(tx, a, v.ID, "project_cover")
		case *DirectorCharacter:
			a.UserID, a.ProjectID, a.Category, a.Name, a.URL = v.UserID, &v.ProjectID, "character", v.Name+" 角色图", v.ImageURL
			return BindDirectorMedia(tx, a, v.ID, "character_image")
		case *DirectorScene:
			a.UserID, a.ProjectID, a.EpisodeID = v.UserID, &v.ProjectID, v.EpisodeID
			a.Category, a.Name, a.URL = "scene", v.Location+" 场景图", v.ImageURL
			return BindDirectorMedia(tx, a, v.ID, "scene_image")
		case *DirectorProp:
			a.UserID, a.ProjectID, a.Category, a.Name, a.URL = v.UserID, &v.ProjectID, "prop", v.Name+" 道具图", v.ImageURL
			return BindDirectorMedia(tx, a, v.ID, "prop_image")
		case *DirectorStoryboard:
			if v.FirstFrameImage == "" && v.VideoURL == "" {
				return nil
			}
			var ep DirectorEpisode
			if err := tx.Select("project_id").Where("id=? AND user_id=?", v.EpisodeID, v.UserID).Take(&ep).Error; err != nil {
				return err
			}
			a.UserID, a.ProjectID, a.EpisodeID, a.StoryboardID = v.UserID, &ep.ProjectID, &v.EpisodeID, &v.ID
			a.Category, a.Name, a.URL = "storyboard", fmt.Sprintf("分镜%d 首帧", v.StoryboardNumber), v.FirstFrameImage
			if fields == nil || fields["first_frame_image"] != nil {
				if err := BindDirectorMedia(tx, a, v.ID, "storyboard_frame"); err != nil {
					return err
				}
			}
			if fields != nil && fields["video_url"] == nil {
				return nil
			}
			a.Name, a.URL, a.Type = fmt.Sprintf("分镜%d 视频", v.StoryboardNumber), v.VideoURL, "video"
			return BindDirectorMedia(tx, a, v.ID, "storyboard_video")
		}
		return errors.New("不支持的素材来源实体")
	})
}

// prepareDirectorLinks 只接受本项目已存在的关联对象。嵌套的新角色或场景也走相同登记事务，
// 避免 GORM 自动保存客户端对象时绕开身份核对及来源登记。
func prepareDirectorLinks(tx *gorm.DB, userID, projectID int, characters []*DirectorCharacter, scenes []*DirectorScene) error {
	// 分集创建时若要先查询已有关联，在 SQLite 提前占用写事务，避免并发读取后争抢写锁。
	if !SharedCreativeDB() && common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		if err := tx.Model(&DirectorProject{}).Where("id=? AND user_id=?", projectID, userID).
			UpdateColumn("updated_at", gorm.Expr("updated_at")).Error; err != nil {
			return err
		}
	}
	ids := map[int]bool{}
	for _, c := range characters {
		if c == nil {
			return gorm.ErrRecordNotFound
		}
		if c.ID != 0 {
			ids[c.ID] = true
			continue
		}
		c.UserID, c.ProjectID = userID, projectID
		if err := c.insertOn(tx); err != nil {
			return err
		}
	}
	if err := verifyDirectorLinks(tx, &DirectorCharacter{}, userID, projectID, ids); err != nil {
		return err
	}
	clear(ids)
	for _, s := range scenes {
		if s == nil {
			return gorm.ErrRecordNotFound
		}
		if s.ID != 0 {
			ids[s.ID] = true
			continue
		}
		s.UserID, s.ProjectID, s.EpisodeID = userID, projectID, nil
		if err := s.insertOn(tx); err != nil {
			return err
		}
	}
	return verifyDirectorLinks(tx, &DirectorScene{}, userID, projectID, ids)
}

// verifyDirectorLinks 一次核实所有目标 ID，避免关联其他用户的角色或场景。
func verifyDirectorLinks(tx *gorm.DB, row any, userID, projectID int, ids map[int]bool) error {
	if len(ids) == 0 {
		return nil
	}
	var total int64
	keys := make([]int, 0, len(ids))
	for id := range ids {
		keys = append(keys, id)
	}
	if err := tx.Model(row).Where("user_id=? AND project_id=? AND id IN ?", userID, projectID, keys).Count(&total).Error; err != nil {
		return err
	}
	if total != int64(len(keys)) {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// UpdateWithCharacters 在同一用户、分集及项目内提交分镜及可选的出镜角色列表。
func (sb *DirectorStoryboard) UpdateWithCharacters(fields map[string]any, characters []*DirectorCharacter) error {
	if characters == nil {
		return sb.Update(fields)
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := sb.prepareCharacters(tx, characters); err != nil {
			return err
		}
		if err := saveDirectorEntity(tx, sb, fields); err != nil {
			return err
		}
		return tx.Model(sb).Omit("Characters.*").Association("Characters").Replace(characters)
	})
}

// prepareCharacters 按分镜所属分集取得真实项目，忽略请求中自报的用户与项目归属。
func (sb *DirectorStoryboard) prepareCharacters(tx *gorm.DB, characters []*DirectorCharacter) error {
	if len(characters) == 0 {
		return nil
	}
	ep, err := LockDirectorEpisode(tx, sb.UserID, sb.EpisodeID)
	if err != nil {
		return err
	}
	return prepareDirectorLinks(tx, sb.UserID, ep.ProjectID, characters, nil)
}

// LockDirectorEpisode 锁定本人的分集，使剪辑首次保存、媒体登记和并发重试共用工程归属。
func LockDirectorEpisode(tx *gorm.DB, userID, episodeID int) (*DirectorEpisode, error) {
	// SQLite 不支持 FOR UPDATE。首次读取前取得写锁，避免多个草稿从读事务并发升级时返回 SQLITE_BUSY。
	if !SharedCreativeDB() && common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		if err := tx.Model(&DirectorEpisode{}).Where("id=? AND user_id=?", episodeID, userID).
			UpdateColumn("updated_at", gorm.Expr("updated_at")).Error; err != nil {
			return nil, err
		}
	}
	var episode DirectorEpisode
	if err := lockForUpdate(tx).Select("id", "project_id").Where("id=? AND user_id=?", episodeID, userID).Take(&episode).Error; err != nil {
		return nil, err
	}
	return &episode, nil
}
