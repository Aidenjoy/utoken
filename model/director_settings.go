package model

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

// DirectorModelSettings 保存每位用户的模型选择，不持有个人或站点密钥。
type DirectorModelSettings struct {
	ID             int    `json:"id" gorm:"primaryKey"`
	CreatedAt      int64  `json:"createdAt"`
	UpdatedAt      int64  `json:"updatedAt"`
	UserID         int    `json:"userId" gorm:"uniqueIndex"`
	TextServiceID  int    `json:"textServiceId"`
	ImageServiceID int    `json:"imageServiceId"`
	VideoServiceID int    `json:"videoServiceId"`
	AudioServiceID int    `json:"audioServiceId"`
	TextModel      string `json:"textModel" gorm:"size:191"`
	ImageModel     string `json:"imageModel" gorm:"size:191"`
	VideoModel     string `json:"videoModel" gorm:"size:191"`
	AudioModel     string `json:"audioModel" gorm:"size:191"`
}

func (DirectorModelSettings) TableName() string { return "director_model_settings" }

func GetDirectorModelSettings(userID int) (*DirectorModelSettings, error) {
	var settings DirectorModelSettings
	err := DB.Where("user_id = ?", userID).First(&settings).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &DirectorModelSettings{UserID: userID}, nil
	}
	return &settings, err
}

// UpsertDirectorModelSettings 保存前校验渠道型号及对应能力，旧部署保留个人服务归属校验。
func UpsertDirectorModelSettings(userID int, settings *DirectorModelSettings) error {
	channel, err := ReadChannel(context.Background())
	if err != nil {
		return ErrChannelConfig
	}
	for _, slot := range []struct {
		kind string
		id   int
		name string
	}{
		{"text", settings.TextServiceID, settings.TextModel},
		{"image", settings.ImageServiceID, settings.ImageModel},
		{"video", settings.VideoServiceID, settings.VideoModel},
		{"audio", settings.AudioServiceID, settings.AudioModel},
	} {
		if channel.Managed() {
			if slot.id == 0 && slot.name == "" {
				continue
			}
			if slot.id != ChannelServiceID || channel.target(slot.kind, slot.name) == "" {
				return ErrChannelModel
			}
		} else if slot.id > 0 {
			if _, err := GetCreativeModelService(userID, slot.id); err != nil {
				return err
			}
		}
	}
	now := time.Now().Unix()
	var current DirectorModelSettings
	err = DB.Where("user_id = ?", userID).First(&current).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		settings.ID = 0
		settings.UserID = userID
		settings.CreatedAt, settings.UpdatedAt = now, now
		return DB.Create(settings).Error
	}
	if err != nil {
		return err
	}
	settings.ID = current.ID
	settings.UserID = userID
	settings.CreatedAt = current.CreatedAt
	settings.UpdatedAt = now
	return DB.Model(&current).Updates(map[string]any{
		"text_service_id": settings.TextServiceID, "image_service_id": settings.ImageServiceID,
		"video_service_id": settings.VideoServiceID, "audio_service_id": settings.AudioServiceID,
		"text_model": strings.TrimSpace(settings.TextModel), "image_model": strings.TrimSpace(settings.ImageModel),
		"video_model": strings.TrimSpace(settings.VideoModel), "audio_model": strings.TrimSpace(settings.AudioModel),
		"updated_at": now,
	}).Error
}

func DirectorServiceLabel(serviceType string) string {
	switch serviceType {
	case "image":
		return "图片模型"
	case "video":
		return "视频模型"
	case "audio":
		return "音频模型"
	default:
		return "语言模型"
	}
}
