package model

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"gorm.io/gorm"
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
			Where("NOT EXISTS (SELECT 1 FROM activity_event_record e WHERE e.kind=? AND e.business_id=g.id AND e.source='director')", kind).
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

var creationEvents = []string{"IMAGE_GENERATION_SUCCESS", "VIDEO_GENERATION_SUCCESS", "CANVAS_GENERATION_SUCCESS"}
var creationSources = []string{"director", "workbench", "canvas"}

// completedOrders 只信任非人工核销、已生成有效产物的终态。视频工厂统一按已有生成记录采集，防止重复奖励。
func completedOrders(db *gorm.DB) *gorm.DB {
	return db.Table("consume_order_info AS o").
		Joins("JOIN consume_order_log AS l ON l.consume_order_id=o.id AND l.status=?", "settled").
		Where("o.deleted=0 AND l.deleted=0 AND o.status=? AND o.business IN ?", "settled", []string{"canvas", "workbench"}).
		Where("o.issue NOT LIKE ? AND l.issue NOT LIKE ? AND TRIM(o.results) NOT IN ?", "reconciled%", "reconciled%", []string{"", "[]", "null"})
}

// CaptureCanvasResults 从结算记录恢复画布节点及图片工作台事件，无需依赖前端回调。
func CaptureCanvasResults(ctx context.Context) error {
	if !billingReady.Load() {
		return nil
	}
	db := DB.WithContext(ctx)
	var cfg OperationConfig
	if err := db.First(&cfg).Error; err != nil {
		return err
	}
	if !cfg.Settings.Data.Enabled {
		return nil
	}
	var orders []struct {
		ID                          int64
		UserID                      int
		Model, Capability, Business string
		CreateTime                  time.Time
	}
	if err := completedOrders(db).Select("o.id,o.user_id,o.model,o.capability,o.business,l.create_time").
		Joins("JOIN users u ON u.id=o.user_id AND u.deleted_at IS NULL AND u.status=1").
		Where("l.create_time>=?", cfg.CreateTime).
		Where("NOT EXISTS (SELECT 1 FROM activity_event_record AS e WHERE e.business_id=o.id AND e.source=o.business)").
		Order("l.create_time,o.id").Limit(cfg.Settings.Data.BatchSize).Find(&orders).Error; err != nil {
		return err
	}
	for _, row := range orders {
		kind := "CANVAS_GENERATION_SUCCESS"
		switch row.Capability {
		case "image":
			kind = "IMAGE_GENERATION_SUCCESS"
		case "video":
			kind = "VIDEO_GENERATION_SUCCESS"
		}
		fact := ActivityFact{UserID: row.UserID, Source: row.Business, Model: row.Model, Kind: kind, BusinessID: int(row.ID), Object: row.Business + "_" + strconv.FormatInt(row.ID, 10), At: row.CreateTime}
		if err := operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error { return captureActivity(tx, c, fact, &ActivityEvent{}) }); err != nil {
			return err
		}
	}
	return nil
}

// earlierCreation 按持久化完成时间判定首次，不依赖活动开放时间或补采顺序。
// 同秒时先排历史视频工厂结果，再按结算日志时间、订单编号排列。
func earlierCreation(tx *gorm.DB, f ActivityFact, kind string) (bool, error) {
	for _, media := range []string{"image", "video"} {
		if kind != "first_creation" && kind != "first_"+media {
			continue
		}
		var entity any = &DirectorImageGeneration{}
		column := "image_url"
		if media == "video" {
			entity = &DirectorVideoGeneration{}
			column = "video_url"
		}
		q := tx.Model(entity).Select("id").Where("TRIM("+column+")<>'' AND user_id=? AND status=?", f.UserID, DirectorGenStatusSuccess)
		switch {
		case f.Source != "director" || media == "image" && f.Kind == "VIDEO_GENERATION_SUCCESS":
			q = q.Where("completed_at<=?", f.At.Unix())
		case media == "video" && f.Kind == "IMAGE_GENERATION_SUCCESS":
			q = q.Where("completed_at<?", f.At.Unix())
		default:
			q = q.Where("completed_at<? OR (completed_at=? AND id<?)", f.At.Unix(), f.At.Unix(), f.BusinessID)
		}
		var previous struct{ ID int64 }
		found := q.Limit(1).Find(&previous)
		if found.Error != nil || found.RowsAffected > 0 {
			return found.RowsAffected > 0, found.Error
		}
	}
	if !billingReady.Load() {
		return false, nil
	}
	q := completedOrders(tx).Select("o.id").Where("o.user_id=?", f.UserID)
	if kind != "first_creation" {
		capability := "image"
		if kind == "first_video" {
			capability = "video"
		}
		q = q.Where("o.capability=?", capability)
	}
	if f.Source == "director" {
		q = q.Where("l.create_time<?", time.Unix(f.At.Unix(), 0).UTC())
	} else {
		q = q.Where("l.create_time<? OR (l.create_time=? AND o.id<?)", f.At, f.At, f.BusinessID)
	}
	var previous struct{ ID int64 }
	found := q.Limit(1).Find(&previous)
	return found.RowsAffected > 0, found.Error
}
