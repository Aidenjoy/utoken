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

// RewardDecision 领取仅使用会话用户；审核与重试附带操作原因和请求号。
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
		prior := w.Status
		now := time.Now().Unix()
		admin := actor != nil && d.Action != "claim"
		if admin {
			if err := operationActor(tx, actor, 10); err != nil {
				return err
			}
			if strings.TrimSpace(d.Reason) == "" || !codePattern.MatchString(d.RequestID) {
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
			if !admin {
				return ErrOperation
			}
			if prior != "review" {
				var e ActivityEvent
				if d.Action != "cancel" || tx.Where("id IN (?) AND source='creator'", tx.Model(&Participation{}).Select("event_id").Where("id=?", w.ParticipationID)).First(&e).Error != nil {
					return ErrOperation
				}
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
			var version ActivityVersion
			if err := tx.Where("activity_id=? AND revision=?", w.ActivityID, w.Revision).First(&version).Error; err != nil {
				return err
			}
			eligible, err := segmentMatches(tx, version.Rule.Data.SegmentID, w.UserID, now)
			if err != nil {
				return err
			}
			if !eligible {
				if actor != nil {
					return ErrOperation
				}
				w.Status = "review"
				w.Failure = "segment eligibility requires review"
				break
			}
			if version.Rule.Data.Category == "client" {
				return ErrOperation
			}
			if version.Rule.Data.Category == "creator" {
				var e ActivityEvent
				if err := tx.Where("id IN (?)", tx.Model(&Participation{}).Select("event_id").Where("id=?", w.ParticipationID)).First(&e).Error; err != nil {
					return err
				}
				if e.Source == "creator" && admin && actor.Id == w.UserID {
					return ErrOperation
				}
				if e.Source == "creator" && (!creatorEligible(tx, e) || slices.Contains(c.Settings.Data.Blacklist, w.UserID)) {
					if actor != nil {
						return ErrOperation
					}
					w.Status = "review"
					w.Failure = "creator eligibility requires review"
					break
				}
			}
			result, err := ledgerOn(tx).Apply(w.UserID, w.UserID, PointCommand{Action: "grant", Source: "activity", Scope: version.Rule.Data.PointScope, RequestKey: fmt.Sprintf("reward_%d", w.ID), Amount: w.Amount, ExpiresAt: w.ExpiresAt})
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
			return auditOperation(tx, actor, d.Action, fmt.Sprint("reward/", w.ID), d.Reason, d.RequestID, prior, w.Status)
		}
		return nil
	})
	if err == nil && failed {
		return w, errors.New("奖励发放失败，已记录重试")
	}
	return w, err
}

// AdjustPoints 人工调账必须经管理员确认，审计失败则撤销本次记账。
func AdjustPoints(ctx context.Context, actor *User, userID int, cmd PointCommand, reason string, confirm bool) (PointResult, error) {
	var result PointResult
	if !confirm || !slices.Contains([]string{"grant", "debit", "refund"}, cmd.Action) || cmd.Source != "" || cmd.Scope != "" && cmd.Action != "grant" || cmd.OrderID != 0 || strings.HasPrefix(cmd.RequestKey, "shop_") || strings.TrimSpace(reason) == "" || len(reason) > 500 || strings.HasPrefix(cmd.RequestKey, "reward_") || strings.HasPrefix(cmd.RequestKey, "bill_") {
		return result, ErrOperation
	}
	err := operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
		if err := operationActor(tx, actor, 10); err != nil {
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
		return auditOperation(tx, actor, cmd.Action, fmt.Sprint("user/", userID), reason, request, result.Entry.Balance-result.Entry.Delta, result.Entry)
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
		if err := tx.Model(&PointBatch{}).Where("remaining>0 AND expires_at>0 AND expires_at<=?", now).Distinct("user_id").Order("user_id").Limit(s.BatchSize).Pluck("user_id", &users).Error; err != nil {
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
	if err := db.First(&c).Error; err != nil {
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
