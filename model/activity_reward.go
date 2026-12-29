package model

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// ErrRewardSettlement 表示账本写入失败，但重试状态及管理端审计已提交。
var ErrRewardSettlement = errors.New("奖励发放失败，已记录重试")

// RewardDecision 领取仅使用会话用户；审核与重试必须携带请求号，兼容旧版原因。
type RewardDecision struct {
	ID                        int64 `json:",string"`
	Action, Reason, RequestID string
}

// SettleReward 领取、审核和后台自动发放共用同一事务。暂停期间冻结主动领取，保留既有资格及原截止时间。
func SettleReward(ctx context.Context, actor *User, d RewardDecision) (Reward, error) {
	var w Reward
	var failed bool
	err := operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
		if d.ID <= 0 {
			return ErrOperation
		}
		if err := tx.First(&w, d.ID).Error; err != nil {
			return err
		}
		before := w
		prior := w.Status
		now := time.Now().Unix()
		admin := actor != nil && d.Action != "claim"
		if admin {
			if err := operationActor(tx, actor, 10); err != nil {
				return err
			}
			if !validOperationRequest(d.RequestID, d.Reason) {
				return ErrOperation
			}
		}
		switch d.Action {
		case "claim":
			if actor == nil || w.UserID != actor.Id || prior != "claim" || slices.Contains(c.Settings.Data.Blacklist, actor.Id) {
				return ErrOperation
			}
			// 与暂停、恢复共用 operationTx 锁，避免从其他入口绕开暂停。
			var activity Activity
			if err := tx.Select("id", "status").First(&activity, w.ActivityID).Error; err != nil {
				return err
			}
			if activity.Status == "paused" {
				return ErrOperation
			}
		case "approve", "cancel":
			if !admin || prior != "review" {
				return ErrOperation
			}
		case "retry":
			if !admin || prior != "failed" {
				return ErrOperation
			}
		case "worker":
			if actor != nil {
				return ErrOperation
			}
		default:
			return ErrOperation
		}
		if !slices.Contains([]string{"review", "claim", "ready", "failed"}, prior) {
			return ErrOperation
		}
		// 步骤1：截止时间只使用已保存资格；到期或拒绝释放预算。
		switch {
		case w.Deadline > 0 && w.Deadline <= now || w.ExpiresAt > 0 && w.ExpiresAt <= now:
			w.Status = "expired"
		case d.Action == "cancel":
			w.Status = "cancelled"
		case actor == nil && (prior == "claim" || prior == "review" || prior == "failed" && (w.NextRetry > now || w.Attempts >= c.Settings.Data.Attempts)):
			return nil
		default:
			// 步骤2：奖励保留专用命名空间，保存点失败仅提交可重试状态。
			result, err := ledgerOn(tx).Apply(w.UserID, w.UserID, PointCommand{Action: "grant", Source: "activity", RequestKey: fmt.Sprintf("reward_%d", w.ID), Amount: w.Amount, ExpiresAt: w.ExpiresAt})
			w.Attempts++
			if err != nil {
				common.SysError(fmt.Sprintf("reward settlement failed id=%d: %v", w.ID, err))
				w.Status = "failed"
				w.Failure = "ledger unavailable"
				w.NextRetry = now + int64(c.Settings.Data.RetrySeconds)
				failed = true
			} else {
				w.Status = "paid"
				w.PointRecordID = result.Entry.ID
				w.Failure = ""
				w.NextRetry = 0
			}
		}
		// 步骤3：领取凭据、进度、审批记录和账本统一提交。
		if actor != nil {
			w.UpdateBy = strconv.Itoa(actor.Id)
		}
		if err := tx.Save(&w).Error; err != nil {
			return err
		}
		row := tx.Model(&Participation{}).Where("id=?", w.ParticipationID).Updates(map[string]any{"status": w.Status, "update_by": w.UpdateBy})
		if row.Error != nil || row.RowsAffected != 1 && prior != w.Status {
			return ErrDatabase
		}
		if admin {
			entry := OperationAudit{Action: d.Action, Object: fmt.Sprint("reward/", w.ID), Reason: d.Reason, RequestID: d.RequestID, Result: "success"}
			if failed {
				entry.Result = "failed"
			}
			return entry.record(tx, actor, before, w)
		}
		return nil
	})
	if err == nil && failed {
		return w, ErrRewardSettlement
	}
	return w, err
}

// AdjustPoints 按所选赠礼来源调节测试额度，保留未启用画布的旧账本及原扣减冲正，审计失败一并回滚。
func AdjustPoints(ctx context.Context, actor *User, userID int, cmd PointCommand, reason string, confirm bool) (PointResult, error) {
	var result PointResult
	// 步骤1：手工调账不得抢占活动、消费和支付履约的幂等键。
	if !confirm || !slices.Contains([]string{"grant", "debit", "refund"}, cmd.Action) || cmd.Canvas ||
		len(reason) > 500 || strings.HasPrefix(cmd.RequestKey, "reward_") ||
		strings.HasPrefix(cmd.RequestKey, "bill_") || strings.HasPrefix(cmd.RequestKey, "canvas_") || strings.HasPrefix(cmd.RequestKey, "epay_") ||
		strings.HasPrefix(cmd.RequestKey, "return_") || strings.HasPrefix(cmd.RequestKey, "expire_return_") {
		return result, ErrOperation
	}
	// 步骤2：由服务端确定积分性质，不能通过调账修改系统赠送或用户实付的批次。
	canvas := CanvasMembershipReady()
	if canvas && cmd.Action != "refund" {
		// 北京时间的四位年份须能在调账确认、明细及导出中完整表示。下限由账本持锁后检查。
		if cmd.ExpiresAt > time.Date(9999, 12, 31, 23, 59, 59, 0, billingZone).Unix() {
			return result, ErrPointInput
		}
		switch cmd.Source {
		case "register":
			cmd.Detail = "注册礼"
		case "login":
			cmd.Detail = "每日登录礼"
		default:
			return result, ErrPointInput
		}
		cmd.Canvas, cmd.testQuota = true, true
		if cmd.Action == "debit" {
			cmd.TaskType = "adjustment"
		}
	} else if cmd.Source != "" {
		return result, ErrPointInput
	}
	// 步骤3：操作人、原始发放或扣减和审计同事务核对，重试只返回原凭证。
	err := operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
		minRole := common.RoleAdminUser
		if canvas {
			minRole = common.RoleRootUser
		}
		if err := operationActor(tx, actor, minRole); err != nil {
			return err
		}
		var err error
		result, err = ledgerOn(tx).Apply(userID, actor.Id, cmd)
		if err != nil {
			return err
		}
		request := fmt.Sprint("point:", result.Entry.ID)
		var prior OperationAudit
		q := tx.Where("request_id=?", request).Limit(1).Find(&prior)
		if q.Error != nil {
			return q.Error
		}
		if prior.ID != 0 {
			if prior.ActorID != actor.Id || prior.Reason != reason {
				return ErrPointConflict
			}
			return nil
		}
		// 请求键用于关联客户端重试，退回时保留原扣减单。大整数沿用流水的字符串格式。
		after := struct {
			*PointEntry
			RequestKey    string
			Source        string `json:",omitempty"`
			DebitRecordID int64  `json:",string,omitempty"`
		}{result.Entry, cmd.RequestKey, cmd.Source, cmd.DebitRecordID}
		return auditOperation(tx, actor, cmd.Action, fmt.Sprint("user/", userID), reason, request, result.Entry.Balance-result.Entry.Delta, after)
	})
	return result, err
}

// SweepPoints 在单例锁内领取本轮清算，进度与批次清算一起提交，崩溃后重跑。
func SweepPoints(ctx context.Context) error {
	return operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
		now := time.Now().Unix()
		s := c.Settings.Data
		if s.SweepSeconds == 0 || now < c.NextSweep {
			return nil
		}
		var users []int
		if err := tx.Model(&PointBatch{}).Where("deleted=0 AND remaining>0 AND expires_at>0 AND expires_at<=?", now).Distinct("user_id").Order("user_id").Limit(s.BatchSize).Pluck("user_id", &users).Error; err != nil {
			return err
		}
		log := OperationSweep{PointAudit: pointAudit("system"), Status: "done"}
		for _, id := range users {
			if _, err := ledgerOn(tx).Apply(id, id, PointCommand{Action: "balance"}); err != nil {
				log.Failed++
				log.Status = "retry"
				common.SysError(fmt.Sprintf("points sweep user=%d: %v", id, err))
			} else {
				log.Processed++
			}
		}
		c.NextSweep = now + int64(s.SweepSeconds)
		if log.Failed > 0 {
			c.NextSweep = now + int64(s.RetrySeconds)
		}
		if err := tx.Model(c).Update("next_sweep", c.NextSweep).Error; err != nil {
			return err
		}
		return tx.Create(&log).Error
	})
}

// RunActivityBatch 仅从持久表恢复工作，不依赖内存队列。
func RunActivityBatch(ctx context.Context) error {
	db := DB.WithContext(ctx)
	now := time.Now().Unix()
	var c OperationConfig
	if err := c.Load(db); err != nil {
		return err
	}
	s := c.Settings.Data
	var ids []int64
	if err := db.Model(&ActivityEvent{}).Where("status=? AND next_retry<=?", "pending", now).Order("id").Limit(s.BatchSize).Pluck("id", &ids).Error; err != nil {
		return err
	}
	for _, id := range ids {
		if err := ProcessActivityEvent(ctx, id); err != nil {
			common.SysError(fmt.Sprintf("activity event %d: %v", id, err))
		}
	}
	ids = nil
	if err := db.Model(&Reward{}).Where("status IN ? AND ((deadline>0 AND deadline<=?) OR (expires_at>0 AND expires_at<=?) OR status=? OR (status=? AND next_retry<=? AND attempts<?))", []string{"ready", "claim", "review", "failed"}, now, now, "ready", "failed", now, s.Attempts).Order("id").Limit(s.BatchSize).Pluck("id", &ids).Error; err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := SettleReward(ctx, nil, RewardDecision{ID: id, Action: "worker"}); err != nil && !errors.Is(err, ErrOperation) {
			common.SysError(fmt.Sprintf("reward %d: %v", id, err))
		}
	}
	if s.SweepSeconds > 0 && c.NextSweep <= now {
		return SweepPoints(ctx)
	}
	return nil
}
