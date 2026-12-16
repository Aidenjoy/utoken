package model

import (
	"context"
	"fmt"
	"gorm.io/gorm"
	"time"
)

// CaptureDirectorResults 从持久化的完成记录补采，不修改原有生成请求与结果提交事务。
func CaptureDirectorResults(ctx context.Context) error {
	db := DB.WithContext(ctx)
	var c OperationConfig
	if err := db.First(&c).Error; err != nil {
		return err
	}
	if !c.Settings.Data.Enabled {
		return nil
	}
	for _, kind := range []string{"IMAGE_GENERATION_SUCCESS", "VIDEO_GENERATION_SUCCESS"} {
		table, url := "director_image_generations", "image_url"
		if kind == "VIDEO_GENERATION_SUCCESS" {
			table, url = "director_video_generations", "video_url"
		}
		var rows []struct {
			ID, UserID  int
			Model       string
			CompletedAt int64
		}
		// 表名与列名均为服务端固定枚举；按完成时间恢复丢失的唤醒。
		err := db.Table(table+" AS g").Joins("JOIN users u ON u.id=g.user_id AND u.deleted_at IS NULL AND u.status=1").Select("g.id,g.user_id,g.model,g.completed_at").
			Where("g.status=? AND g.completed_at>=? AND TRIM(g."+url+")<>''", DirectorGenStatusSuccess, c.CreateTime.Unix()).
			Where("NOT EXISTS (SELECT 1 FROM activity_event_record e WHERE e.kind=? AND e.business_id=g.id)", kind).
			Order("g.completed_at,g.id").Limit(c.Settings.Data.BatchSize).Find(&rows).Error
		if err != nil {
			return err
		}
		for _, row := range rows {
			_, err := CaptureActivity(ctx, ActivityFact{UserID: row.UserID, Source: "director", Kind: kind, Model: row.Model, Object: fmt.Sprint(row.ID), BusinessID: row.ID, At: time.Unix(row.CompletedAt, 0)})
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// earlierCreation 只查找一个更早的有效产物，同秒按生成编号判定先后。
func earlierCreation(tx *gorm.DB, f ActivityFact) (bool, error) {
	var previous struct{ ID int }
	var entity any = &DirectorImageGeneration{}
	column := "image_url"
	if f.Kind == "VIDEO_GENERATION_SUCCESS" {
		entity = &DirectorVideoGeneration{}
		column = "video_url"
	}
	q := tx.Model(entity).Select("id").Where("TRIM("+column+")<>'' AND user_id=? AND status=? AND (completed_at<? OR (completed_at=? AND id<?))", f.UserID, DirectorGenStatusSuccess, f.At.Unix(), f.At.Unix(), f.BusinessID).Limit(1).Find(&previous)
	return q.RowsAffected > 0, q.Error
}
