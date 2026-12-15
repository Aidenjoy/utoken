package model

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"slices"
	"strconv"
	"strings"
	"time"
)

// BenefitTask 批量福利每个目标单独保存，禁止同活动重复入队。
type BenefitTask struct {
	PointAudit
	ActivityID       int64 `json:",string" gorm:"uniqueIndex:uk_benefit_task_activity_id_user_id"`
	UserID           int   `gorm:"uniqueIndex:uk_benefit_task_activity_id_user_id"`
	Revision, Amount int64
	RewardID         int64  `json:",string"`
	Status           string `gorm:"size:16;index:idx_benefit_task_status"`
	Failure          string `gorm:"size:80"`
}

func (BenefitTask) TableName() string { return "benefit_task" }

// BenefitPreview 摘要绑定完整目标、有序 ID 和已审批规则版本。
type BenefitPreview struct {
	Users                 []int
	Amount, Total, Budget int64
	Snapshot              string
}

// ManageBenefits 预览和提交使用相同查询，名单或版本变化必须重新确认。
func ManageBenefits(ctx context.Context, actor *User, action string, in GrowthCommand) (BenefitPreview, error) {
	var out BenefitPreview
	err := operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
		if err := operationActor(tx, actor, 10); err != nil {
			return err
		}
		var a Activity
		if in.ID < 1 || tx.First(&a, in.ID).Error != nil || a.Revision != in.Revision || a.Rule.Data.Kind != "bulk" || a.Runtime(c.Settings.Data, time.Now().Unix()) != "running" || !a.Rule.Data.Visible {
			return ErrOperation
		}
		if action != "preview" && (!in.Confirm || strings.TrimSpace(in.Reason) == "" || len(in.Reason) > 500 || !codePattern.MatchString(in.RequestID)) {
			return ErrOperation
		}
		if action == "retry" {
			q := tx.Model(&BenefitTask{}).Where("activity_id=? AND status='failed'", a.ID).Updates(map[string]any{"status": "pending", "failure": "", "update_by": strconv.Itoa(actor.Id)})
			if q.Error != nil || q.RowsAffected == 0 {
				return ErrOperation
			}
			return auditOperation(tx, actor, action, fmt.Sprint("bulk/", a.ID), in.Reason, in.RequestID, nil, q.RowsAffected)
		}
		r := a.Rule.Data
		q := tx.Model(&User{}).Where("status=1")
		switch r.Audience {
		case "users":
			q = q.Where("id IN ?", r.Users)
		case "roles":
			q = q.Where("role IN ?", r.Roles)
		case "new":
			q = q.Where("id>?", c.HistoricalID)
		case "old":
			q = q.Where("id<=?", c.HistoricalID)
		}
		if len(c.Settings.Data.Blacklist) > 0 {
			q = q.Where("id NOT IN ?", c.Settings.Data.Blacklist)
		}
		for _, f := range []struct {
			sql string
			n   int64
		}{{"created_at>=?", r.RegisteredFrom}, {"created_at<?", r.RegisteredUntil}, {"last_login_at>=?", r.ActiveFrom}, {"last_login_at<?", r.ActiveUntil}} {
			if f.n > 0 {
				q = q.Where(f.sql, f.n)
			}
		}
		if r.CreatedKind != "" {
			var source any = &DirectorImageGeneration{}
			col := "image_url"
			if r.CreatedKind == "video" {
				source = &DirectorVideoGeneration{}
				col = "video_url"
			}
			q = q.Where("id IN (?)", tx.Model(source).Select("user_id").Where("status=? AND completed_at IS NOT NULL AND TRIM("+col+")<>''", DirectorGenStatusSuccess))
		}
		if err := q.Order("id").Limit(5001).Pluck("id", &out.Users).Error; err != nil {
			return err
		}
		n := int64(len(out.Users))
		if n == 0 || n > 5000 || r.Amount > 9007199254740991/n {
			return ErrOperation
		}
		out.Amount = r.Amount
		out.Total = n * r.Amount
		out.Budget = r.Budget
		out.Snapshot = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprint(a.ID, "/", a.Revision, "/", out.Users))))
		if action == "preview" {
			return nil
		}
		if action != "queue" || in.Snapshot != out.Snapshot || out.Total > out.Budget || r.Participants > 0 && n > r.Participants {
			return ErrBudget
		}
		rows := make([]BenefitTask, 0, n)
		for _, uid := range out.Users {
			rows = append(rows, BenefitTask{PointAudit: pointAudit(strconv.Itoa(actor.Id)), ActivityID: a.ID, Revision: a.Revision, UserID: uid, Amount: r.Amount, Status: "pending"})
		}
		if err := tx.CreateInBatches(rows, 50).Error; err != nil {
			return err
		}
		return auditOperation(tx, actor, "queue", fmt.Sprint("bulk/", a.ID), in.Reason, in.RequestID, nil, out)
	})
	return out, err
}

// runBenefits 每人一笔短事务，暂停后停止未执行项。失败保留原版本和名单。
func runBenefits(ctx context.Context) error {
	var groups []int64
	if err := DB.WithContext(ctx).Model(&BenefitTask{}).Where("status='pending'").Distinct("activity_id").Pluck("activity_id", &groups).Error; err != nil {
		return err
	}
	for _, group := range groups {
		var ids []int64
		if err := DB.WithContext(ctx).Model(&BenefitTask{}).Where("activity_id=? AND status='pending'", group).Order("id").Limit(30).Pluck("id", &ids).Error; err != nil {
			return err
		}
		for _, id := range ids {
			paused := false
			err := operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
				var row BenefitTask
				if err := tx.First(&row, id).Error; err != nil || row.Status != "pending" {
					return err
				}
				var a Activity
				if err := tx.First(&a, group).Error; err != nil {
					return err
				}
				if a.Runtime(c.Settings.Data, time.Now().Unix()) != "running" || !a.Rule.Data.Visible {
					paused = true
					return nil
				}
				var v ActivityVersion
				if err := tx.Where("activity_id=? AND revision=?", a.ID, row.Revision).First(&v).Error; err != nil {
					return err
				}
				err := tx.Transaction(func(db *gorm.DB) error {
					var user User
					if slices.Contains(c.Settings.Data.Blacklist, row.UserID) || db.Select("id").Where("status=1").First(&user, row.UserID).Error != nil {
						return ErrOperation
					}
					w, e := growthReward(db, c, a, v.Rule.Data, row.Revision, row.UserID, fmt.Sprint("bulk_", row.ID), true)
					if e == nil {
						row.Status = "paid"
						row.RewardID = w.ID
					}
					return e
				})
				if err != nil {
					row.Status = "failed"
					row.Failure = "ledger"
					if err == ErrBudget {
						row.Failure = "limit"
					} else if err == ErrOperation {
						row.Failure = "ineligible"
					}
					common.SysError(fmt.Sprintf("bulk task %d failed %s", id, row.Failure))
				}
				row.UpdateBy = "system"
				return tx.Save(&row).Error
			})
			if err != nil {
				return err
			}
			if paused {
				break
			}
		}
	}
	return nil
}
