package model

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	canvasSuccess   = "CANVAS_GENERATION_SUCCESS"
	workflowSuccess = "WORKFLOW_SUCCESS"
)

// canvasMilestone 校验连续创作的中间档，返回当日应发及下一档积分，零表示只推进进度。
func (r ActivityRule) canvasMilestone(day int) (int64, int64, error) {
	next := r.Amount
	hasNext := false
	var amount int64
	if day == r.Target {
		amount = r.Amount
	}
	if r.Tiers == "" {
		return amount, next, nil
	}
	// 每一档都独立占用次数和预算，不能与仅允许一次发放的规则组合。
	if !r.Repeat || len(r.Tiers) > 1000 {
		return 0, 0, ErrOperation
	}
	previous := 0
	for _, tier := range strings.Split(r.Tiers, ",") {
		first, second, _ := strings.Cut(tier, ":")
		days, err := strconv.Atoi(first)
		points, pointErr := strconv.ParseInt(second, 10, 64)
		if err != nil || pointErr != nil || days <= previous || days >= r.Target || points < 1 || points > r.Budget || points > r.UserTotal {
			return 0, 0, ErrOperation
		}
		if day == days {
			amount = points
		}
		if !hasNext && day < days {
			next = points
			hasNext = true
		}
		previous = days
	}
	return amount, next, nil
}

// CaptureCanvasResults 从已结算的画布节点恢复活动事件。业务失败、人工结算或无产物的订单不推进任务。
func CaptureCanvasResults(ctx context.Context) error {
	// 计费初始化包含画布表迁移，旧库未就绪时跳过扫描。
	if !billingReady.Load() {
		return nil
	}
	db := DB.WithContext(ctx)
	var cfg OperationConfig
	if err := db.First(&cfg).Error; err != nil {
		return err
	}
	if !cfg.Settings.Data.Enabled || !slices.Contains(cfg.Settings.Data.Categories, "canvas") {
		return nil
	}

	// 步骤1、按结算日志的不可变时间和订单号分页，不能用重新登记成本后的更新时间。
	var rows []struct {
		CanvasRunID, ConsumeOrderID int64
		NodeCount, UserID           int
		Model                       string
		Terms                       ConfigJSON[ModelPrice] `gorm:"type:text"`
		Results                     ConfigJSON[[]string]   `gorm:"type:text"`
		CreateTime                  time.Time
	}
	err := db.Table("canvas_node_record AS n").
		Select("n.canvas_run_id,n.consume_order_id,n.user_id,r.node_count,o.model,o.terms,o.results,l.create_time").
		Joins("JOIN canvas_run_record AS r ON r.id=n.canvas_run_id AND r.user_id=n.user_id").
		Joins("JOIN users AS u ON u.id=n.user_id AND u.deleted_at IS NULL AND u.status=1").
		Joins("JOIN consume_order_info AS o ON o.id=n.consume_order_id AND o.user_id=n.user_id").
		Joins("JOIN consume_order_log AS l ON l.consume_order_id=o.id AND l.status=?", "settled").
		Where("r.deleted=0 AND n.deleted=0 AND o.deleted=0 AND l.deleted=0 AND r.node_count>0 AND o.status=?", "settled").
		Where("o.issue NOT LIKE ? AND l.issue NOT LIKE ? AND TRIM(o.results) NOT IN ?", "reconciled%", "reconciled%", []string{"", "[]", "null"}).
		Where("NOT EXISTS (SELECT 1 FROM activity_event_record AS e WHERE e.kind=? AND e.business_id=o.id)", canvasSuccess).
		Order("l.create_time,o.id").Limit(cfg.Settings.Data.BatchSize).Find(&rows).Error
	if err != nil {
		return err
	}

	for _, row := range rows {
		if row.Terms.Data.Business != "canvas" || len(row.Results.Data) == 0 || strings.TrimSpace(row.Results.Data[0]) == "" || row.CreateTime.IsZero() {
			continue
		}

		// 步骤2、节点事件和工作流事件同事务写入，避免最后一个节点落库后崩溃丢失整单奖励。
		err = operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
			node := ActivityFact{UserID: row.UserID, Source: "canvas", Kind: canvasSuccess, Model: row.Model, Object: strconv.FormatInt(row.ConsumeOrderID, 10), BusinessID: int(row.ConsumeOrderID), At: row.CreateTime}
			if err := captureActivity(tx, c, node, &ActivityEvent{}); err != nil {
				return err
			}
			var run struct {
				Nodes, Completed int
				Latest           int64
			}
			// 步骤3、核对预期节点数和成功订单数。存在部分成功或重复订单时，不能算作整个工作流成功。
			if err := tx.Table("canvas_node_record AS n").
				Joins("LEFT JOIN activity_event_record AS e ON e.business_id=n.consume_order_id AND e.user_id=n.user_id AND e.kind=? AND e.source=?", canvasSuccess, "canvas").
				Where("n.canvas_run_id=? AND n.user_id=? AND n.deleted=0", row.CanvasRunID, row.UserID).
				Select("COUNT(*) AS nodes,COUNT(DISTINCT e.business_id) AS completed,COALESCE(MAX(e.occurred_at),0) AS latest").
				Scan(&run).Error; err != nil {
				return err
			}
			if run.Nodes != row.NodeCount || run.Completed != row.NodeCount {
				return nil
			}
			workflow := ActivityFact{UserID: row.UserID, Source: "canvas", Kind: workflowSuccess, Object: strconv.FormatInt(row.CanvasRunID, 10), BusinessID: int(row.CanvasRunID), At: time.UnixMilli(run.Latest)}
			return captureActivity(tx, c, workflow, &ActivityEvent{})
		})
		if err != nil {
			return err
		}
	}
	return nil
}
