package model

import (
	"errors"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// RefundCreativeTask atomically consumes the task's refundable amount and returns it
// to the original wallet/subscription and limited token. A failed commit leaves the
// amount available to the recovery scan. Audit logs may live in a separate database.
func (task *Task) RefundCreativeTask() (int, error) {
	amount := task.Quota
	if amount <= 0 {
		return 0, nil
	}
	refunded := 0
	tokenKey := ""
	err := DB.Transaction(func(tx *gorm.DB) error {
		claim := tx.Model(&Task{}).Where("id = ? AND quota = ? AND status IN ?", task.ID, amount,
			[]TaskStatus{TaskStatusFailure, TaskStatusCancelled}).Update("quota", 0)
		if claim.Error != nil || claim.RowsAffected == 0 {
			return claim.Error
		}
		switch task.PrivateData.BillingSource {
		case "subscription":
			if err := adjustSubscriptionUsed(tx, task.PrivateData.SubscriptionId, -int64(amount)); err != nil {
				return err
			}
		case "", "wallet":
			credit := tx.Model(&User{}).Where("id = ?", task.UserId).Updates(map[string]any{
				"quota": gorm.Expr("quota + ?", amount), "used_quota": gorm.Expr("used_quota - ?", amount),
			})
			if credit.Error != nil {
				return credit.Error
			}
			if credit.RowsAffected != 1 {
				return gorm.ErrRecordNotFound
			}
			if id := task.PrivateData.TokenId; id > 0 {
				var token Token
				err := lockForUpdate(tx).Where("id = ? AND user_id = ?", id, task.UserId).First(&token).Error
				// A deleted token no longer has a spendable balance.
				if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
				if err == nil && !token.UnlimitedQuota {
					if err := increaseTokenQuotaTx(tx, id, amount); err != nil {
						return err
					}
					tokenKey = token.Key
				}
			}
		default:
			return fmt.Errorf("unsupported creative refund source %q", task.PrivateData.BillingSource)
		}
		refunded = amount
		return nil
	})
	if err != nil {
		return 0, err
	}
	task.Quota = 0
	if refunded > 0 && common.RedisEnabled {
		if err := invalidateUserCache(task.UserId); err != nil {
			common.SysError(fmt.Sprintf("creative refund user cache task=%s: %v", task.TaskID, err))
		}
		if tokenKey != "" {
			if err := cacheDeleteToken(tokenKey); err != nil {
				common.SysError(fmt.Sprintf("creative refund token cache task=%s: %v", task.TaskID, err))
			}
		}
	}
	return refunded, nil
}

// PendingCreativeRefunds returns terminal tasks whose funding transaction did not commit.
func PendingCreativeRefunds(after int64, limit int) ([]Task, error) {
	var tasks []Task
	err := scopedPollQuery(DB).Where("id > ? AND status IN ? AND quota > 0", after, []TaskStatus{TaskStatusFailure, TaskStatusCancelled}).
		Order("id").Limit(limit).Find(&tasks).Error
	return tasks, err
}
