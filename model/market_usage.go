package model

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// RunMarket 仅处理已经全部结束的画布，未知状态不会占满批次。检查标记、有效使用与活动事实原子提交。
func RunMarket(ctx context.Context) error {
	db := DB.WithContext(ctx)
	p, err := communityPolicy(db)
	if err != nil || !p.Enabled || !p.Templates {
		return err
	}
	var ids []int64
	pending := db.Table("canvas_node_record n").Select("1").Joins("JOIN consume_order_info o ON o.id=n.consume_order_id").Where("n.canvas_run_id=market_execution_record.canvas_run_id AND o.status NOT IN ?", []string{"settled", "refunded"})
	if err := db.Model(&marketExecution{}).Where("checked_at=0 AND NOT EXISTS (?)", pending).Order("id").Limit(24).Pluck("id", &ids).Error; err != nil {
		return err
	}
	var batchErr error
	for _, id := range ids {
		err := operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
			var r marketExecution
			if err := tx.Where("checked_at=0").Limit(1).Find(&r, id).Error; err != nil || r.ID == 0 {
				return err
			}
			policy, err := communityPolicy(tx)
			if err != nil || !policy.Enabled || !policy.Templates {
				return err
			}
			if err := tx.Model(&r).UpdateColumn("checked_at", time.Now().Unix()).Error; err != nil {
				return err
			}
			return r.verify(tx, c, policy)
		})
		if err != nil {
			batchErr = err
		}
	}
	return batchErr
}

// verify 有效使用只认独立用户的成功付费执行。复制、试算、失败、退款、重复或关联账号都不记。
func (r marketExecution) verify(tx *gorm.DB, c *OperationConfig, policy CommunityPolicy) error {
	var m marketTemplate
	if err := tx.First(&m, r.MarketTemplateID).Error; err != nil {
		return err
	}
	if !m.Approved || m.Version != r.Version || m.UserID == r.UserID || !communityAllowed(tx, r.UserID) || !marketReadable(tx, r.UserID, m) {
		return nil
	}
	var run CanvasRun
	if err := tx.Where("user_id=? AND deleted=0", r.UserID).First(&run, r.CanvasRunID).Error; err != nil {
		return err
	}
	type result struct {
		Settled int64
		Model   string
	}
	var orders []result
	err := tx.Table("canvas_node_record AS n").Select("o.settled,o.model").Joins("JOIN consume_order_info AS o ON o.id=n.consume_order_id").
		Where("n.canvas_run_id=? AND n.user_id=? AND o.user_id=? AND n.deleted=0 AND o.deleted=0", run.ID, r.UserID, r.UserID).
		Where("o.business='canvas' AND o.status='settled' AND o.issue NOT LIKE ? AND o.results NOT IN ?", "reconciled%", []string{"", "null", "[]"}).Order("n.node_position").Find(&orders).Error
	if err != nil {
		return err
	}
	if len(orders) != run.Count || len(orders) == 0 {
		return nil
	}
	paid := false
	for _, o := range orders {
		if o.Settled > 0 {
			paid = true
		}
	}
	if !paid {
		return nil
	}
	var n int64
	if err := tx.Model(&Invitation{}).Where("(inviter_id=? AND user_id=?) OR (inviter_id=? AND user_id=?)", m.UserID, r.UserID, r.UserID, m.UserID).Count(&n).Error; err != nil || n > 0 {
		return err
	}
	if err := tx.Model(&marketUsage{}).Where("(market_template_id=? AND user_id=?) OR (author_id=? AND user_id=?)", m.ID, r.UserID, r.UserID, m.UserID).Count(&n).Error; err != nil || n > 0 {
		return err
	}
	u := marketUsage{PointAudit: pointAudit("system"), MarketTemplateID: m.ID, UserID: r.UserID, AuthorID: m.UserID, CanvasRunID: run.ID}
	if err := tx.Create(&u).Error; err != nil {
		return err
	}
	if !policy.Rewards {
		return nil
	}
	return creatorFact(tx, c, m.UserID, "template_use", u.ID, orders[0].Model)
}
