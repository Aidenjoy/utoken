package model

import (
	"fmt"
	"github.com/QuantumNous/new-api/internal/operation"
	"slices"
	"time"

	"gorm.io/gorm"
)

// enqueuePaidEvents 调用方已获取商业化和运营锁。事实与履约同事务持久化，异步处理奖励。
func enqueuePaidEvents(tx *gorm.DB, o PaymentOrder) error {
	var c OperationConfig
	if err := lockForUpdate(tx).Where("scope=?", "global").First(&c).Error; err != nil {
		return err
	}
	user, err := operationSubject(tx, o.UserID)
	if err != nil {
		return err
	}
	kinds := []string{"ORDER_PAID"}
	if o.First {
		kinds = append(kinds, "FIRST_ORDER_PAID")
	}
	at := time.Now()
	if o.PaidAt != at.Unix() {
		at = time.Unix(o.PaidAt, 0)
	}
	fact := ActivityFact{UserID: user.ID, At: at, Source: "commerce", Object: fmt.Sprint(o.ID), PaidAmount: o.Amount, HasBonus: o.Terms.Data.Bonus > 0, FirstRecharge: o.FirstRecharge}
	if o.Terms.Data.Kind == "recharge" {
		kinds = append(kinds, "RECHARGE_COMPLETED")
	} else {
		var m UserMembership
		if err := tx.Where("payment_order_id=?", o.ID).First(&m).Error; err != nil {
			return err
		}
		fact.FirstMember = m.Origin == "activation"
		if m.Origin == "renewal" {
			kinds = append(kinds, "MEMBERSHIP_RENEWED")
		} else {
			kinds = append(kinds, "MEMBERSHIP_ACTIVATED")
		}
	}
	for _, kind := range kinds {
		key := operation.EventV1{UserID: user.ID, Kind: kind, Source: fact.Source, Object: fact.Object, At: at}.Key()
		var existing ActivityEvent
		result := tx.Where("event_key=?", key).Limit(1).Find(&existing)
		if result.Error != nil {
			return result.Error
		}
		if existing.ID != 0 {
			continue
		}
		fact.Kind = kind
		event := ActivityEvent{PointAudit: pointAudit("system"), EventKey: key, UserID: user.ID, Source: fact.Source, Object: fact.Object, Kind: kind, OccurredAt: at.UnixMilli(), Status: "done"}
		if c.Settings.Data.Enabled && user.Status == 1 && !slices.Contains(c.Settings.Data.Blacklist, user.ID) {
			if err := matchVersions(tx, &c, fact, user, &event); err != nil {
				return err
			}
			if len(event.Snapshots.Data) > 0 {
				event.Status = "pending"
			}
		}
		if err := tx.Create(&event).Error; err != nil {
			return err
		}
	}
	return nil
}

// allowEventRefund 已发或已预留的活动奖励进入人工审核。未处理的事实随退款封存，禁止事后补发。
func allowEventRefund(tx *gorm.DB, orderID int64) error {
	var ids []int64
	if err := lockForUpdate(tx).Model(&ActivityEvent{}).Where("source=? AND object=?", "commerce", fmt.Sprint(orderID)).Pluck("id", &ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	var linked Reward
	result := lockForUpdate(tx).Table("activity_reward_record AS w").Select("w.id").Joins("JOIN activity_progress_record AS p ON p.id=w.participation_id").Where("p.event_id IN ? AND w.status NOT IN ?", ids, []string{"cancelled", "expired"}).Limit(1).Find(&linked)
	if result.Error != nil {
		return result.Error
	}
	if linked.ID != 0 {
		return ErrReview
	}
	return tx.Model(&ActivityEvent{}).Where("id IN ? AND status<>?", ids, "done").Updates(map[string]any{"status": "done", "failure": "refund"}).Error
}

// recalledMember 以最近一次未撤销会员到期日计算召回间隔，已经续费的用户不再召回。
func recalledMember(tx *gorm.DB, uid int, at int64, days int) (bool, error) {
	var latest UserMembership
	if err := tx.Where("user_id=? AND status='active' AND starts_at<=?", uid, at).Order("ends_at DESC").Limit(1).Find(&latest).Error; err != nil {
		return false, err
	}
	return latest.ID != 0 && at-latest.End >= int64(days)*86400, nil
}
