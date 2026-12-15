package model

import (
	"context"
	"strconv"
	"time"

	"gorm.io/gorm"
)

// NotificationFilter 每页固定 20 条，投放记录按任务检索，用户列表不接受外部用户 ID。
type NotificationFilter struct {
	Page     int    `form:"page"`
	Category string `form:"category"`
	TaskID   int64  `form:"task"`
}

// ReadNotificationAdmin 查询配置、模板、任务和实际送达记录，读数直接来自收件箱。
func ReadNotificationAdmin(ctx context.Context, resource string, f NotificationFilter) (any, error) {
	if f.Page < 0 || f.Page > 1000000 || f.TaskID < 0 {
		return nil, ErrOperation
	}
	db := DB.WithContext(ctx)
	var total int64
	switch resource {
	case "settings":
		var cfg NotificationConfig
		err := db.Where("scope=?", "global").First(&cfg).Error
		return cfg, err
	case "deliveries":
		q := db.Model(&NotificationRecord{})
		if f.TaskID != 0 {
			q = q.Where("task_id=?", f.TaskID)
		}
		var counts struct{ Total, Unread int64 }
		if err := q.Session(&gorm.Session{}).Select("COUNT(*) AS total, COUNT(CASE WHEN read_at=0 THEN 1 END) AS unread").Scan(&counts).Error; err != nil {
			return nil, err
		}
		var rows []NotificationRecord
		// 运营统计只需投递元数据，避免把个人资产变动正文暴露给运营人员。
		err := q.Select("id", "title", "user_id", "task_id", "create_time", "read_at").Order("id DESC").Offset(f.Page * 20).Limit(20).Find(&rows).Error
		return map[string]any{"Rows": rows, "Total": counts.Total, "Unread": counts.Unread}, err
	case "templates", "tasks":
		q := db.Model(&NotificationTask{}).Where("is_template=?", resource == "templates")
		if err := q.Count(&total).Error; err != nil {
			return nil, err
		}
		var rows []NotificationTask
		err := q.Order("id DESC").Offset(f.Page * 20).Limit(20).Find(&rows).Error
		return map[string]any{"Rows": rows, "Total": total}, err
	}
	return nil, ErrOperation
}

// ReadInbox 计数不受分类筛选影响，翻页与标记已读均以本人会话为准。
func ReadInbox(ctx context.Context, uid int, resource string, f NotificationFilter) (any, error) {
	if uid <= 0 || f.Page < 0 || f.Page > 1000000 || len(f.Category) > 24 {
		return nil, ErrOperation
	}
	db := DB.WithContext(ctx)
	var cfg NotificationConfig
	if err := db.Select("is_enabled").Where("scope=?", "global").First(&cfg).Error; err != nil {
		return nil, err
	}
	var unread int64
	if cfg.Enabled || resource == "list" {
		if err := db.Model(&NotificationRecord{}).Where("user_id=? AND read_at=0", uid).Count(&unread).Error; err != nil {
			return nil, err
		}
	}
	if resource == "unread" {
		return map[string]any{"Unread": unread, "Enabled": cfg.Enabled}, nil
	}
	var declined, total int64
	if err := db.Model(&NotificationPreference{}).Where("user_id=? AND is_marketing=?", uid, false).Count(&declined).Error; err != nil {
		return nil, err
	}
	q := db.Model(&NotificationRecord{}).Where("user_id=?", uid)
	if f.Category != "" {
		q = q.Where("category=?", f.Category)
	}
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}
	var rows []NotificationRecord
	err := q.Order("id DESC").Offset(f.Page * 20).Limit(20).Find(&rows).Error
	return map[string]any{"Rows": rows, "Total": total, "Unread": unread, "Marketing": declined == 0}, err
}

// UpdateInbox 完全忽略客户端用户身份。重放已读请求不覆盖首次阅读时间。
func UpdateInbox(ctx context.Context, uid int, action string, in NotificationCommand) error {
	if uid <= 0 {
		return ErrOperation
	}
	who := strconv.Itoa(uid)
	if action == "preference" {
		if in.Marketing == nil {
			return ErrOperation
		}
		return notificationTx(ctx, func(tx *gorm.DB, _ *NotificationConfig) error {
			var p NotificationPreference
			if err := tx.Where("user_id=?", uid).Limit(1).Find(&p).Error; err != nil {
				return err
			}
			if p.ID == 0 {
				return tx.Create(&NotificationPreference{PointAudit: pointAudit(who), UserID: uid, Marketing: *in.Marketing}).Error
			}
			return tx.Model(&p).Updates(map[string]any{"is_marketing": *in.Marketing, "update_by": who}).Error
		})
	}
	db := DB.WithContext(ctx)
	q := db.Model(&NotificationRecord{}).Where("user_id=? AND read_at=0", uid)
	if action == "read" {
		if in.ID <= 0 {
			return ErrOperation
		}
		q = q.Where("id=?", in.ID)
	} else if action != "read-all" {
		return ErrOperation
	}
	result := q.Updates(map[string]any{"read_at": time.Now().Unix(), "update_by": who})
	if result.Error != nil {
		return result.Error
	}
	if action == "read" && result.RowsAffected == 0 {
		var n int64
		if err := db.Model(&NotificationRecord{}).Where("id=? AND user_id=?", in.ID, uid).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return ErrOperation
		}
	}
	return nil
}
