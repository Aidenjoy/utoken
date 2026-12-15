package model

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

const notificationBatch = 40

// notificationFact 只从已提交的业务事实读取必要字段，不复制提示词、模型结果、渠道流水或错误栈。
type notificationFact struct {
	ID     int64
	UserID int
	Amount int64
	Status string
}

// deliver 同一接收者一条事实只能落一封信，使用唯一索引兜底，可与任务断点一起回滚。
func (j NotificationTask) deliver(tx *gorm.DB, key string, f notificationFact) error {
	body := j.Body
	if j.automatic() {
		body = strings.NewReplacer("{amount}", strconv.FormatInt(f.Amount, 10), "{status}", f.Status, "{reference}", strconv.FormatInt(f.ID, 10)).Replace(body)
	}
	return tx.Create(&NotificationRecord{PointAudit: pointAudit("system"), UserID: f.UserID, TaskID: j.ID, EventKey: key, SourceID: f.ID, Category: notificationCategory(j.Kind), Kind: j.Kind, Title: j.Title, Body: body, Target: j.Target}).Error
}

// deliverManual 批次开始时固定用户上界，分群和营销偏好按投递时的真实状态判断。
// 暂停的分群不推进断点，防止把暂停误作空分群或全量发送。
func (j *NotificationTask) deliverManual(tx *gorm.DB, now int64) error {
	if j.SegmentID != 0 && !segmentExists(tx, j.SegmentID) {
		return ErrOperation
	}
	if j.MaxUserID == 0 {
		if err := tx.Model(&User{}).Select("COALESCE(MAX(id),0)").Scan(&j.MaxUserID).Error; err != nil {
			return err
		}
	}
	q := tx.Model(&User{}).Where("id>? AND id<=? AND status=?", j.LastUserID, j.MaxUserID, common.UserStatusEnabled)
	if len(j.Users.Data) > 0 {
		q = q.Where("id IN ?", j.Users.Data)
	} else if !j.All && j.SegmentID == 0 {
		return ErrOperation
	}
	if notificationCategory(j.Kind) == "marketing" {
		q = q.Where("NOT EXISTS (SELECT 1 FROM notification_preference_config p WHERE p.user_id=users.id AND p.is_marketing=?)", false)
	}
	var ids []int
	if err := q.Order("id").Limit(notificationBatch).Pluck("id", &ids).Error; err != nil {
		return err
	}
	for _, uid := range ids {
		j.LastUserID = uid
		if j.SegmentID != 0 {
			hit, err := segmentMatches(tx, j.SegmentID, uid, now)
			if err != nil {
				return err
			}
			if !hit {
				continue
			}
		}
		if err := j.deliver(tx, "task", notificationFact{ID: j.ID, UserID: uid}); err != nil {
			return err
		}
	}
	j.NextRun = now
	if len(ids) < notificationBatch {
		j.Status = "done"
		j.Revision++
	}
	return nil
}

// deliverAutomatic 直接以业务终态及日志作持久化事件源，重启或慢提交不依赖内存游标。
// 每个查询的来源及 SQL 表达式均为代码常量，用户配置只作为参数参与过滤。
func (j *NotificationTask) deliverAutomatic(tx *gorm.DB, opened, now int64) error {
	since := time.UnixMilli(max(opened, j.ActivatedAt))
	until := now + int64(j.LeadDays)*86400
	type eventSource struct {
		key string
		q   *gorm.DB
	}
	var sources []eventSource
	var q *gorm.DB
	switch j.Kind {
	case "community":
		p, err := communityPolicy(tx)
		if err != nil {
			return err
		}
		if !p.Enabled || !p.Notifications {
			j.NextRun = now + 30
			return nil
		}
		q = tx.Table("community_log s").Select("s.id,s.recipient_id AS user_id,s.action AS status").Where("s.recipient_id>0 AND s.create_time>=?", since).Where("NOT EXISTS (SELECT 1 FROM community_rel b WHERE b.kind='block' AND b.is_active=? AND ((b.user_id=s.user_id AND b.target_id=s.recipient_id) OR (b.user_id=s.recipient_id AND b.target_id=s.user_id)))", true)
	case "grant", "expired", "debit", "refund":
		q = tx.Table("point_record s").Select("s.id,s.user_id,s.amount,s.action AS status").Where("s.create_time>=?", since)
		switch j.Kind {
		case "grant":
			q = q.Where("s.action='grant'")
		case "expired":
			q = q.Select("s.id,s.user_id,-s.delta AS amount,s.action AS status").Where("s.action='expire' AND s.delta<0")
		case "debit":
			q = q.Where("s.action IN ('debit','settle') AND s.amount>0")
		case "refund":
			q = q.Select("s.id,s.user_id,s.delta AS amount,s.action AS status").Where("s.action IN ('refund','release') AND s.delta>0")
		}
	case "expiring":
		q = tx.Table("point_batch_info s").Select("s.id,s.user_id,s.remaining AS amount,'expiring' AS status").Where("s.remaining>0 AND s.expires_at>? AND s.expires_at<=?", now, until)
	case "reward", "invitation":
		q = tx.Table("activity_reward_record s").Select("s.id,s.user_id,s.amount,s.status").Where("s.status='paid' AND s.update_time>=?", since)
		if j.Kind == "invitation" {
			q = q.Where("EXISTS (SELECT 1 FROM invitation_rel r WHERE r.inviter_reward_id=s.id OR r.friend_reward_id=s.id)")
		}
	case "recharge", "refund_status":
		q = tx.Table("payment_order_log s").Joins("JOIN payment_order_info o ON s.payment_order_id=o.id").Where("s.create_time>=?", since)
		if j.Kind == "recharge" {
			q = q.Select("s.id,o.user_id,s.status").Where("o.kind='recharge' AND s.status='done' AND s.refund_status=''")
		} else {
			q = q.Select("s.id,o.user_id,s.refund_status AS status").Where("s.refund_status<>''")
		}
	case "activation", "renewal":
		q = tx.Table("user_membership_info s").Select("s.id,s.user_id,s.origin AS status").Where("s.create_time>=?", since)
		if j.Kind == "renewal" {
			q = q.Where("s.origin='renewal'")
		} else {
			q = q.Where("s.origin IN ('activation','return')")
		}
	case "member_expiring":
		q = tx.Table("user_membership_info s").Select("s.id,s.user_id,s.status").Where("s.status='active' AND s.starts_at<=? AND s.ends_at>? AND s.ends_at<=?", now, now, until).
			Where("NOT EXISTS (SELECT 1 FROM user_membership_info m WHERE m.user_id=s.user_id AND m.status='active' AND m.starts_at<=s.ends_at AND m.ends_at>s.ends_at)")
	case "periodic":
		q = tx.Table("membership_grant_record s").Select("s.id,s.user_id,s.amount,s.status").Where("s.status='granted' AND s.create_time>=?", since)
	case "workflow":
		// 只在所有节点结束后投递一次，部分失败也可明确区分。
		q = tx.Table("canvas_run_record s").Select("s.id,s.user_id,CASE WHEN EXISTS (SELECT 1 FROM canvas_node_record n JOIN consume_order_info o ON n.consume_order_id=o.id WHERE n.canvas_run_id=s.id AND o.status='refunded') THEN 'with_failures' ELSE 'success' END AS status").
			Where("s.node_count>0 AND s.node_count=(SELECT COUNT(*) FROM canvas_node_record n JOIN consume_order_info o ON n.consume_order_id=o.id WHERE n.canvas_run_id=s.id AND o.status IN ('settled','refunded'))").
			Where("EXISTS (SELECT 1 FROM canvas_node_record n JOIN consume_order_log l ON n.consume_order_id=l.consume_order_id WHERE n.canvas_run_id=s.id AND l.status IN ('settled','refunded') AND l.create_time>=?)", since)
	case "success", "failure", "reconciliation":
		q = tx.Table("consume_order_log s").Joins("JOIN consume_order_info o ON o.id=s.consume_order_id").Select("s.id,o.user_id,s.status,o.settled AS amount").Where("s.create_time>=?", since)
		if j.Kind == "reconciliation" {
			q = q.Where("s.status IN ('settled','refunded') AND EXISTS (SELECT 1 FROM consume_order_log prior_log WHERE prior_log.consume_order_id=o.id AND prior_log.status IN ('review','unknown'))")
			break
		}
		terminal := DirectorGenStatusSuccess
		if j.Kind == "failure" {
			terminal = DirectorGenStatusFailed
			q = q.Where("s.status='refunded' AND s.issue<>?", "cancelled before dispatch")
		} else {
			// 导演积分轨成功时已有导演生成记录，避免按订单重复通知。
			q = q.Where("s.status='settled' AND o.business<>'director'")
		}
		for _, media := range []string{"image", "video"} {
			source := tx.Table("director_"+media+"_generations s").Select("s.id,s.user_id,s.status").Where("s.status=? AND s.completed_at>=?", terminal, since.Unix())
			sources = append(sources, eventSource{j.Kind + "_" + media, source})
		}
	default:
		return ErrOperation
	}
	key := j.Kind
	if j.LeadDays > 0 {
		key += strconv.Itoa(j.LeadDays)
	}
	sources = append(sources, eventSource{key, q})
	j.NextRun = now + 30
	for _, source := range sources {
		var facts []notificationFact
		// 使用派生表统一用户字段并在 LIMIT 前过滤已送达事件，避免旧记录阻挡重试。
		err := tx.Table("(?) AS e", source.q).Joins("JOIN users u ON u.id=e.user_id AND u.deleted_at IS NULL AND u.status=?", common.UserStatusEnabled).
			Select("e.*").Where("NOT EXISTS (SELECT 1 FROM notification_record r WHERE r.user_id=e.user_id AND r.event_key=? AND r.source_id=e.id)", source.key).
			Order("e.id").Limit(notificationBatch).Scan(&facts).Error
		if err != nil {
			return err
		}
		for _, f := range facts {
			if err := j.deliver(tx, source.key, f); err != nil {
				return err
			}
		}
		if len(facts) == notificationBatch {
			j.NextRun = now
		}
	}
	return nil
}

// saveDeliveryProgress 进度与送达记录同批提交，终态还需保留系统操作者、变更前后的版本和断点。
func (j *NotificationTask) saveDeliveryProgress(tx *gorm.DB, before NotificationTask) error {
	j.UpdateBy = "system"
	if err := tx.Save(j).Error; err != nil {
		return err
	}
	if j.Status == before.Status {
		return nil
	}
	return auditOperation(tx, &User{}, "notification_"+j.Status, fmt.Sprint("messages/", j.ID), "system",
		fmt.Sprintf("notify:%d:%d", j.ID, j.Revision), before, j)
}

// RunNotifications 每个任务单独提交，某一来源故障不影响其他任务，最多自动重试四次。
func RunNotifications(ctx context.Context) error {
	db := DB.WithContext(ctx)
	var cfg NotificationConfig
	if err := db.Where("scope=?", "global").First(&cfg).Error; err != nil {
		return err
	}
	if !cfg.Enabled {
		return nil
	}
	q := db.Model(&NotificationTask{}).Where("status=? AND next_run<=?", "published", time.Now().Unix())
	manual := []string{"announcement", "welcome", "promotion", "model", "welfare"}
	q = q.Where("(is_template=? OR kind NOT IN ?)", false, manual)
	if !cfg.Marketing {
		q = q.Where("kind NOT IN ?", manual[1:])
	}
	var pending []NotificationTask
	if err := q.Select("id,revision,next_run").Order("next_run,id").Limit(12).Find(&pending).Error; err != nil {
		return err
	}
	for _, task := range pending {
		// 单批设置独立超时，避免慢查询持续占用连接，尤其是 SQLite 单写事务。
		batch, cancel := context.WithTimeout(ctx, 2*time.Second)
		err := notificationTx(batch, func(tx *gorm.DB, c *NotificationConfig) error {
			var j NotificationTask
			if err := tx.First(&j, task.ID).Error; err != nil {
				return err
			}
			now := time.Now().Unix()
			if !c.Enabled || j.Status != "published" || j.Revision != task.Revision || j.NextRun > now || (!c.Marketing && notificationCategory(j.Kind) == "marketing") {
				return nil
			}
			before := j
			if j.Template {
				if err := j.deliverAutomatic(tx, c.OpenedAt, now); err != nil {
					return err
				}
			} else if err := j.deliverManual(tx, now); err != nil {
				return err
			}
			j.Attempts = 0
			return j.saveDeliveryProgress(tx, before)
		})
		cancel()
		if err == nil {
			continue
		}
		common.SysError(fmt.Sprintf("notification batch failed task=%d", task.ID))
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// 失败批次已整体回滚。只记录本次调度的错误，管理端已暂停或其他实例已推进时不覆盖。
		if err := notificationTx(ctx, func(tx *gorm.DB, _ *NotificationConfig) error {
			var j NotificationTask
			if err := tx.First(&j, task.ID).Error; err != nil {
				return err
			}
			if j.Status != "published" || j.Revision != task.Revision || j.NextRun != task.NextRun {
				return nil
			}
			before := j
			j.Attempts++
			j.NextRun = time.Now().Unix() + (1 << j.Attempts)
			if j.Attempts >= 5 {
				j.Status = "failed"
				j.Revision++
			}
			return j.saveDeliveryProgress(tx, before)
		}); err != nil {
			return err
		}
	}
	return nil
}
