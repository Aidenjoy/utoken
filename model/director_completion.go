package model

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// CompleteDirectorImage 用创建时的归属和目标完成任务。只有赢得状态更新的事务可以登记素材。
func CompleteDirectorImage(g DirectorImageGeneration, asset DirectorAsset, url string) error {
	if g.UserID <= 0 || g.ID <= 0 || strings.TrimSpace(url) == "" {
		return ErrDatabase
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		now := time.Now().Unix()
		q := tx.Model(&DirectorImageGeneration{}).Where("id=? AND user_id=? AND status=?", g.ID, g.UserID, DirectorGenStatusProcessing).
			Updates(map[string]any{"status": DirectorGenStatusSuccess, "image_url": url, "completed_at": now, "updated_at": now})
		if q.Error != nil || q.RowsAffected == 0 {
			return q.Error
		}
		var target any
		var id *int
		fields := map[string]any{"image_url": url}
		switch g.ImageType {
		case "character":
			target, id = &DirectorCharacter{}, g.CharacterID
		case "scene":
			target, id = &DirectorScene{}, g.SceneID
			fields["status"] = "completed"
		case "prop":
			target, id = &DirectorProp{}, g.PropID
			fields["status"] = "imaged"
		case "storyboard":
			target, id = &DirectorStoryboard{}, g.StoryboardID
			fields = map[string]any{"first_frame_image": url, "status": "imaged"}
		default:
			return errors.New("未知图片目标")
		}
		if id == nil || *id <= 0 {
			return ErrDatabase
		}
		// 同一地址再次生成时 MySQL 可返回零变更。先锁定并确认目标归属，区分无变化和记录丢失。
		if err := lockForUpdate(tx).Select("id").Where("id=? AND user_id=?", *id, g.UserID).Take(target).Error; err != nil {
			return err
		}
		if err := tx.Model(target).Where("user_id=?", g.UserID).Updates(fields).Error; err != nil {
			return err
		}
		asset.UserID, asset.ProjectID, asset.StoryboardID = g.UserID, g.ProjectID, g.StoryboardID
		asset.CreatedAt, asset.UpdatedAt, asset.URL = now, now, url
		asset.Type, asset.Category = "image", g.ImageType
		action := g.ImageType + "_image_generate"
		if g.ImageType == "storyboard" {
			action = "storyboard_frame_generate"
		}
		return RegisterDirectorAsset(tx, &asset, AssetOrigin{Module: AssetSceneVideoFactory, Type: "ai_generated", Action: action, Client: "system", ObjectID: fmt.Sprint(*id), TaskID: fmt.Sprint(g.ID), Model: g.Model, Key: fmt.Sprint(g.ID)})
	})
}

// CompleteDirectorVideo 同时匹配本地任务、用户、分镜和上游任务。取消或重复回调后不再覆盖分镜。
func CompleteDirectorVideo(genID, uid, storyboardID, projectID int, taskID, url string) error {
	if uid <= 0 || genID <= 0 || storyboardID <= 0 || taskID == "" || strings.TrimSpace(url) == "" {
		return ErrDatabase
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		now := time.Now().Unix()
		q := tx.Model(&DirectorVideoGeneration{}).
			Where("id=? AND user_id=? AND storyboard_id=? AND task_id=? AND status IN ?", genID, uid, storyboardID, taskID, []string{DirectorGenStatusPending, DirectorGenStatusProcessing}).
			Updates(map[string]any{"status": DirectorGenStatusSuccess, "video_url": url, "completed_at": now, "updated_at": now})
		if q.Error != nil || q.RowsAffected == 0 {
			return q.Error
		}
		var sb DirectorStoryboard
		if err := lockForUpdate(tx).Where("id=? AND user_id=?", storyboardID, uid).Take(&sb).Error; err != nil {
			return err
		}
		if err := tx.Model(&sb).Where("user_id=?", uid).Updates(map[string]any{"video_url": url, "status": "video_done", "updated_at": now}).Error; err != nil {
			return err
		}
		var job DirectorVideoGeneration
		if err := tx.Select("model").Where("id=? AND user_id=?", genID, uid).Take(&job).Error; err != nil {
			return err
		}
		return RegisterDirectorAsset(tx, &DirectorAsset{CreatedAt: now, UpdatedAt: now, UserID: uid, ProjectID: &projectID, EpisodeID: &sb.EpisodeID, StoryboardID: &storyboardID, Name: fmt.Sprintf("分镜%d 生成视频", sb.StoryboardNumber), Type: "video", Category: "storyboard", URL: url, Duration: sb.Duration}, AssetOrigin{Module: AssetSceneVideoFactory, Type: "ai_generated", Action: "storyboard_video_generate", Client: "system", ObjectID: fmt.Sprint(storyboardID), TaskID: fmt.Sprint(genID), Model: job.Model, Key: fmt.Sprint(genID)})
	})
}
