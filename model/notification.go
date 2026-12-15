package model

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// NotificationConfig 将站内消息的开关与其他运营业务隔离，初始化时均关闭。
type NotificationConfig struct {
	PointAudit
	Scope     string `gorm:"size:24;uniqueIndex:uk_notification_config_scope"`
	Revision  int64
	Enabled   bool `gorm:"column:is_enabled"`
	Marketing bool `gorm:"column:is_marketing"`
	OpenedAt  int64
}

func (NotificationConfig) TableName() string { return "notification_config" }

// NotificationPreference 退订只影响新营销消息，不影响必要的业务提醒。
type NotificationPreference struct {
	PointAudit
	UserID    int  `gorm:"uniqueIndex:uk_notification_preference_config_user_id"`
	Marketing bool `gorm:"column:is_marketing"`
}

func (NotificationPreference) TableName() string { return "notification_preference_config" }

// NotificationTask 模板和发送任务共用草稿、审批与审计，发布后内容冻结。
// 自动模板即定期运行的订阅，手动任务的接收范围和断点与内容一起保存。
type NotificationTask struct {
	PointAudit
	Template                        bool   `gorm:"column:is_template"`
	Kind                            string `gorm:"size:32"`
	Title                           string `gorm:"size:128"`
	Body                            string `gorm:"type:text"`
	Target                          string `gorm:"size:500"`
	LeadDays                        int
	All                             bool              `gorm:"column:is_all"`
	Users                           ConfigJSON[[]int] `gorm:"type:text"`
	SegmentID                       int64             `json:",string"`
	ScheduledAt, ActivatedAt        int64
	Revision                        int64
	Status                          string `gorm:"size:20;index:idx_notification_task_status_next_run"`
	NextRun                         int64  `gorm:"index:idx_notification_task_status_next_run"`
	Attempts, LastUserID, MaxUserID int
}

func (NotificationTask) TableName() string { return "notification_task" }

// NotificationRecord 只写入已实际送达的站内信，按收件人、事件类型和可信来源去重。
type NotificationRecord struct {
	PointAudit
	UserID   int    `gorm:"uniqueIndex:uk_notification_record_user_id_event_key_source_id;index:idx_notification_record_user_id_read_at"`
	EventKey string `gorm:"size:64;uniqueIndex:uk_notification_record_user_id_event_key_source_id" json:"-"`
	SourceID int64  `gorm:"uniqueIndex:uk_notification_record_user_id_event_key_source_id" json:"-"`
	TaskID   int64  `gorm:"index:idx_notification_record_task_id" json:",string"`
	Category string `gorm:"size:24"`
	Kind     string `gorm:"size:32"`
	Title    string `gorm:"size:200"`
	Body     string `gorm:"type:text"`
	Target   string `gorm:"size:500"`
	ReadAt   int64  `gorm:"index:idx_notification_record_user_id_read_at"`
}

func (NotificationRecord) TableName() string { return "notification_record" }

// InitNotifications 不在登录、支付、积分或创作事务中初始化。
func InitNotifications() error {
	if err := DB.AutoMigrate(&NotificationConfig{}, &NotificationPreference{}, &NotificationTask{}, &NotificationRecord{}); err != nil {
		return err
	}
	return DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&NotificationConfig{PointAudit: pointAudit("system"), Scope: "global", Revision: 1}).Error
}

// notificationTx 共享消息策略行锁，开关、退订和投递的生效顺序由事务确定。
func notificationTx(ctx context.Context, fn func(*gorm.DB, *NotificationConfig) error) error {
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
			if err := tx.Model(&NotificationConfig{}).Where("scope=?", "global").UpdateColumn("revision", gorm.Expr("revision")).Error; err != nil {
				return err
			}
		}
		var cfg NotificationConfig
		if err := lockForUpdate(tx).Where("scope=?", "global").First(&cfg).Error; err != nil {
			return err
		}
		return fn(tx, &cfg)
	})
}

// notificationCategory 仅营销和超管批准的系统公告允许手工发送，资产类必须来自业务记录。
func notificationCategory(kind string) string {
	switch kind {
	case "welcome", "promotion", "model", "welfare":
		return "marketing"
	case "announcement":
		return "system"
	case "grant", "expiring", "expired", "debit", "refund", "reward", "invitation":
		return "points"
	case "community", "success", "failure", "workflow", "reconciliation":
		return "creation"
	case "recharge", "activation", "renewal", "member_expiring", "periodic", "refund_status":
		return "commerce"
	}
	return ""
}

func (j NotificationTask) automatic() bool {
	return !slices.Contains([]string{"marketing", "system"}, notificationCategory(j.Kind))
}

// NotificationCommand 仅接收配置意图，不接受执行断点、状态或接收人身份声明。
type NotificationCommand struct {
	ID                        int64 `json:",string"`
	Revision                  int64
	Reason, RequestID         string
	Enabled, Marketing        *bool
	Template, All             bool
	Kind, Title, Body, Target string
	Users                     []int
	SegmentID                 int64 `json:",string"`
	ScheduledAt               int64
	LeadDays                  int
}

// validateAudience 拒绝空白或混合目标，绝不把无效名单隐式扩大到全体。
func (j NotificationTask) validateAudience(tx *gorm.DB) error {
	if j.Template {
		if j.All || len(j.Users.Data) > 0 || j.SegmentID != 0 || j.ScheduledAt != 0 {
			return ErrOperation
		}
		return nil
	}
	if j.automatic() || j.ScheduledAt < 0 || j.ScheduledAt > 253402300799 {
		return ErrOperation
	}
	if j.All {
		if j.SegmentID != 0 || len(j.Users.Data) > 0 {
			return ErrOperation
		}
		return nil
	}
	if j.SegmentID != 0 {
		if j.SegmentID < 0 || len(j.Users.Data) > 0 || !segmentExists(tx, j.SegmentID) {
			return ErrOperation
		}
		return nil
	}
	if len(j.Users.Data) == 0 || len(j.Users.Data) > 500 {
		return ErrOperation
	}
	var n int64
	if err := tx.Model(&User{}).Where("status=? AND id IN ?", common.UserStatusEnabled, j.Users.Data).Count(&n).Error; err != nil {
		return err
	}
	if n != int64(len(j.Users.Data)) {
		return ErrOperation
	}
	return nil
}

// draft 只接收纯文本和站内链接。自动模板变量只允许在正文展开。
func (j *NotificationTask) draft(tx *gorm.DB, in NotificationCommand) error {
	if j.Status != "draft" || j.Template != in.Template || notificationCategory(in.Kind) == "" {
		return ErrOperation
	}
	j.Kind, j.Title, j.Body, j.Target = in.Kind, strings.TrimSpace(in.Title), strings.TrimSpace(in.Body), in.Target
	j.All, j.Users.Data, j.SegmentID, j.ScheduledAt, j.LeadDays = in.All, in.Users, in.SegmentID, in.ScheduledAt, in.LeadDays
	if j.Title == "" || j.Body == "" || !reachText(j.Title, 120) || !reachText(j.Body, 3000) || (j.Target != "" && !validReachTarget(j.Target)) {
		return ErrOperation
	}
	// 没有可信积分值的事件不允许渲染金额，避免把未知值或支付货币误作 0 积分。
	if j.automatic() && strings.Contains(j.Body, "{amount}") &&
		!slices.Contains([]string{"grant", "expiring", "expired", "debit", "refund", "reward", "invitation", "periodic", "reconciliation"}, j.Kind) {
		return ErrOperation
	}
	if j.Kind == "expiring" || j.Kind == "member_expiring" {
		if j.LeadDays < 1 || j.LeadDays > 365 {
			return ErrOperation
		}
	} else if j.LeadDays != 0 {
		return ErrOperation
	}
	return j.validateAudience(tx)
}

// ChangeNotification 已发送内容不可覆盖。运营起草，管理员审批，必要公告和策略由超管授权。
func ChangeNotification(ctx context.Context, uid int, action string, in NotificationCommand) (any, error) {
	var result any
	actor := &User{Id: uid}
	err := notificationTx(ctx, func(tx *gorm.DB, cfg *NotificationConfig) error {
		if strings.TrimSpace(in.Reason) == "" || len(in.Reason) > 500 || !codePattern.MatchString(in.RequestID) {
			return ErrOperation
		}
		role := 10
		switch action {
		case "settings":
			role = 100
		case "save", "submit":
			role = 5
		}
		if err := operationActor(tx, actor, role); err != nil {
			return err
		}
		who := strconv.Itoa(uid)
		if action == "settings" {
			if cfg.Revision != in.Revision {
				return ErrRevision
			}
			if in.Enabled == nil || in.Marketing == nil {
				return ErrOperation
			}
			before := *cfg
			if *in.Enabled && !cfg.Enabled {
				cfg.OpenedAt = time.Now().UnixMilli()
			}
			cfg.Enabled, cfg.Marketing, cfg.Revision, cfg.UpdateBy = *in.Enabled, *in.Marketing, cfg.Revision+1, who
			if err := tx.Save(cfg).Error; err != nil {
				return err
			}
			result = cfg
			return auditOperation(tx, actor, "notification_settings", "messages/global", in.Reason, in.RequestID, before, cfg)
		}
		var job NotificationTask
		if in.ID != 0 {
			if err := tx.First(&job, in.ID).Error; err != nil {
				return err
			}
			if job.Revision != in.Revision {
				return ErrRevision
			}
		} else if action != "save" || in.Revision != 0 {
			return ErrOperation
		}
		before := job
		if job.ID == 0 {
			job = NotificationTask{PointAudit: pointAudit(who), Template: in.Template, Status: "draft"}
		}
		if action == "save" {
			if err := job.draft(tx, in); err != nil {
				return err
			}
		} else {
			next := map[string]map[string]string{
				"submit": {"draft": "submitted"}, "reject": {"submitted": "draft"},
				"publish": {"submitted": "published", "paused": "published"}, "pause": {"published": "paused"},
				"retry": {"failed": "published"}, "archive": {"draft": "archived", "paused": "archived", "failed": "archived", "done": "archived"},
			}[action][job.Status]
			if next == "" {
				return ErrOperation
			}
			if next == "published" {
				if job.Kind == "announcement" && actor.Role != 100 {
					return ErrOperation
				}
				if err := job.validateAudience(tx); err != nil {
					return err
				}
				if job.automatic() {
					var n int64
					if err := tx.Model(&NotificationTask{}).Where("kind=? AND lead_days=? AND status=?", job.Kind, job.LeadDays, "published").Count(&n).Error; err != nil {
						return err
					}
					if n > 0 {
						return ErrOperation
					}
				}
				if job.Status != "failed" {
					job.ActivatedAt = time.Now().UnixMilli()
				}
				job.NextRun, job.Attempts = job.ScheduledAt, 0
			}
			job.Status = next
		}
		job.UpdateBy, job.Revision = who, job.Revision+1
		var err error
		if before.ID == 0 {
			err = tx.Create(&job).Error
		} else {
			err = tx.Save(&job).Error
		}
		if err != nil {
			return err
		}
		result = job
		return auditOperation(tx, actor, "notification_"+action, fmt.Sprint("messages/", job.ID), in.Reason, in.RequestID, before, job)
	})
	return result, err
}
