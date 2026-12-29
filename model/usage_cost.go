package model

import (
	"context"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"gorm.io/gorm"
)

// usageCostSnapshot 仅解读原日志的实收和任务标识。用指针区分缺失快照与实际零成本。
type usageCostSnapshot struct {
	IsTask   bool   `json:"is_task"`
	TaskID   string `json:"task_id"`
	CacheHit bool   `json:"cache_hit"`
	Admin    struct {
		Paid *int64 `json:"upstream_paid_quota"`
	} `json:"admin_info"`
}

// UsageCostRecord 关联一笔原始消费、任务终态和整单冲销，仅供服务层生成对账结果。
type UsageCostRecord struct {
	ClientRequestID string
	RequestID       string
	ModelName       string
	CreatedAt       int64
	Other           string             `json:"-"`
	Snapshot        usageCostSnapshot  `gorm:"-"`
	Refund          *usageCostSnapshot `gorm:"-"`
	TaskStatus      TaskStatus         `gorm:"-"`
	Conflict        bool               `gorm:"-"`
}

// GetUsageCostRecords 以认证账号和令牌为边界，按原消费行分页，批量核对跨页重复号和跨日退款。
func GetUsageCostRecords(ctx context.Context, userID, tokenID int, q dto.UsageCostQuery) ([]UsageCostRecord, int64, error) {
	if userID <= 0 || tokenID <= 0 {
		return nil, 0, ErrTokenInvalid
	}
	// 步骤1。差额结算不是新的渠道消费。独立 ClickHouse 日志表没有 task_settle 列。
	scope := LOG_DB.WithContext(ctx).Model(&Log{}).Where("user_id = ? AND token_id = ?", userID, tokenID)
	order := "created_at DESC, id DESC"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		scope = scope.Where("position(other, ?) = 0", `"actual_quota":`)
		order = clickHouseLogOrder("")
	} else {
		scope = scope.Where("(task_settle IS NULL OR task_settle = ?)", false)
	}
	scope = scope.Session(&gorm.Session{})
	page := scope.Where("type = ?", LogTypeConsume)
	if len(q.ClientRequestIDs) > 0 {
		page = page.Where("client_request_id IN ?", q.ClientRequestIDs)
	}
	if q.StartTimestamp > 0 {
		page = page.Where("created_at >= ?", q.StartTimestamp)
	}
	if q.EndTimestamp > 0 {
		page = page.Where("created_at <= ?", q.EndTimestamp)
	}
	var total int64
	if err := page.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []UsageCostRecord
	err := page.Select("client_request_id", "request_id", "model_name", "created_at", "other").
		Order(order).Limit(q.PageSize).Offset((q.Page - 1) * q.PageSize).Find(&rows).Error
	if err != nil {
		return nil, 0, err
	}

	// 步骤2。页外同号也算冲突，不能只判断本页。退款和任务查询均只使用已授权日志中的编号。
	var clientIDs, requestIDs, taskIDs []string
	for i := range rows {
		row := &rows[i]
		if row.ClientRequestID != "" {
			clientIDs = append(clientIDs, row.ClientRequestID)
		}
		if err := common.UnmarshalJsonStr(row.Other, &row.Snapshot); err != nil {
			row.Snapshot = usageCostSnapshot{}
		}
		row.Other = ""
		if row.Snapshot.TaskID != "" {
			taskIDs = append(taskIDs, row.Snapshot.TaskID)
			if row.RequestID != "" {
				requestIDs = append(requestIDs, row.RequestID)
			}
		}
	}
	conflicts := make(map[string]bool)
	if len(clientIDs) > 0 {
		var duplicates []string
		err = scope.Where("type = ? AND client_request_id IN ?", LogTypeConsume, clientIDs).
			Group("client_request_id").Having("COUNT(*) > 1").Pluck("client_request_id", &duplicates).Error
		if err != nil {
			return nil, 0, err
		}
		for _, id := range duplicates {
			conflicts[id] = true
		}
	}

	// 步骤3。任务在主库，日志可在独立库。任务状态仅用于判断能否结算，不读任务表的金额。
	statuses := make(map[string]TaskStatus)
	if len(taskIDs) > 0 {
		var tasks []struct {
			TaskID      string
			Status      TaskStatus
			PrivateData string
		}
		err = DB.WithContext(ctx).Model(&Task{}).Select("task_id", "status", "private_data").
			Where("user_id = ? AND task_id IN ?", userID, taskIDs).Find(&tasks).Error
		if err != nil {
			return nil, 0, err
		}
		for _, task := range tasks {
			var owner struct {
				TokenID int `json:"token_id"`
			}
			if common.UnmarshalJsonStr(task.PrivateData, &owner) != nil || owner.TokenID != tokenID {
				continue
			}
			if _, duplicate := statuses[task.TaskID]; duplicate {
				statuses[task.TaskID] = ""
				continue
			}
			statuses[task.TaskID] = task.Status
		}
	}
	// 步骤4。整单冲销沿用原网关请求号，不能受消费日期过滤，也不能跨任务串账。
	refunds := make(map[string]*usageCostSnapshot)
	if len(requestIDs) > 0 {
		var logs []Log
		err = scope.Select("request_id", "other").Where("type = ? AND request_id IN ?", LogTypeRefund, requestIDs).Find(&logs).Error
		if err != nil {
			return nil, 0, err
		}
		for _, log := range logs {
			var refund usageCostSnapshot
			if _, duplicate := refunds[log.RequestId]; duplicate || common.UnmarshalJsonStr(log.Other, &refund) != nil {
				refunds[log.RequestId] = nil
				continue
			}
			refunds[log.RequestId] = &refund
		}
	}
	for i := range rows {
		row := &rows[i]
		row.Conflict = conflicts[row.ClientRequestID]
		row.TaskStatus = statuses[row.Snapshot.TaskID]
		if refund, found := refunds[row.RequestID]; found {
			if refund == nil || refund.TaskID != row.Snapshot.TaskID {
				row.Conflict = true
				continue
			}
			row.Refund = refund
		}
	}
	return rows, total, nil
}
