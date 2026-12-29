package model

import (
	"context"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// CanvasDetailQuery 限定本人流水，左闭右开 Unix 秒区间，PageSize 为 0 时导出全量。
type CanvasDetailQuery struct {
	Tab, TaskType, Model, Source string
	From, Until                  int64
	Page, PageSize               int
}

// CanvasDetail 按分录展示积分来源和到账、消费、冲正明细，所有标识和积分均为字符串。
type CanvasDetail struct {
	ID             string `json:"id"`
	Time           int64  `json:"time"`
	BatchID        string `json:"batch_id"`
	ExpiresAt      int64  `json:"expires_at,omitempty"`
	OriginalPoints string `json:"original_points,omitempty"`
	Points         string `json:"points"`
	Detail         string `json:"detail"`
	Source         string `json:"source,omitempty"`
	PointSource    string `json:"point_source"`
	EffectiveAt    int64  `json:"effective_at,omitempty"`
	Action         string `json:"action,omitempty"`
	TaskType       string `json:"task_type,omitempty"`
	TaskID         string `json:"task_id,omitempty"`
	TaskDetail     string `json:"task_detail,omitempty"`
	Project        string `json:"project"`
	Model          string `json:"model,omitempty"`
	RecordID       string `json:"record_id,omitempty"`
	OriginalID     string `json:"original_id"`
}

// CanvasDetails 查询本人凭证及原批来源，调账扣减仅在消费明细中作为任务类型供分页和导出筛选。
func CanvasDetails(ctx context.Context, uid int, q CanvasDetailQuery) ([]CanvasDetail, int64, error) {
	adjustment := q.Tab == "spent" && q.TaskType == "adjustment"
	if uid <= 0 || q.From < 0 || q.Until < 0 || q.Until != 0 && q.Until <= q.From ||
		q.PageSize < 0 || q.PageSize > 100 || q.PageSize > 0 && (q.Page < 1 || q.Page-1 > math.MaxInt/q.PageSize) ||
		q.Tab != "earned" && q.Tab != "spent" && q.Tab != "expired" || q.Tab == "earned" && (q.TaskType != "" || q.Model != "") ||
		q.Source != "" && (q.Tab != "expired" || q.Source != "admin" && !slices.Contains(canvasSources, q.Source)) ||
		q.TaskType != "" && !adjustment && !slices.Contains(canvasTaskTypes, q.TaskType) || len(q.Model) > 256 {
		return nil, 0, ErrPointInput
	}
	// 步骤1：从凭证和批次双重限制归属。冻结在可用额中已经扣减，释放和结算差额为正向冲正。
	query := DB.WithContext(ctx).Table("point_record AS r").
		Joins("JOIN point_flow AS f ON f.point_record_id = r.id").
		Joins("JOIN point_batch_info AS b ON b.id = f.point_batch_id AND b.user_id = r.user_id").
		Where("r.user_id = ? AND r.deleted = 0 AND f.deleted = 0", uid)
	query = canvasPointScope(query)
	columns := "f.id, f.point_batch_id, f.point_record_id, f.delta, f.expired_return, b.expires_at, b.source, r.create_time, r.action, COALESCE(r.debit_record_id,CASE WHEN r.action='refund' THEN (SELECT MIN(d.id) FROM point_record d WHERE d.user_id=r.user_id AND d.task_id=r.task_id AND d.action='debit' AND d.deleted=0) END) AS debit_record_id, r.task_id, r.task_type, r.project, r.model, r.detail"
	switch q.Tab {
	case "earned":
		query = query.Where("r.action = ?", "grant")
	case "spent":
		query = query.Where("((r.action IN ? AND r.task_type IN ?) OR (r.action='debit' AND r.task_type='adjustment'))", []string{"debit", "freeze", "release", "settle", "refund"}, canvasTaskTypes)
	case "expired":
		// 直接进入过期页也要先按账本清零。用原批到期日筛选，不用后台清算或退回的处理时间。
		if _, err := ApplyPoints(ctx, uid, uid, PointCommand{Action: "balance"}); err != nil {
			return nil, 0, err
		}
		columns = "f.id, f.point_batch_id, f.delta, f.expired_return, b.expires_at, b.source, g.create_time, g.detail, g.amount, r.task_type, r.task_id, r.model, r.project"
		// 旧版过期退回直接沿用任务摘要。新版另写清零凭证，摘要只从本人同批、同任务的退回分录读取。
		columns += `, CASE WHEN r.task_id <> '' THEN COALESCE(NULLIF(r.detail, ''), (
			SELECT p.detail FROM point_flow AS x JOIN point_record AS p ON p.id = x.point_record_id
			WHERE x.point_batch_id = f.point_batch_id AND x.deleted = 0 AND p.user_id = r.user_id
			AND p.task_id = r.task_id AND p.task_type = r.task_type AND p.model = r.model
			AND p.action = 'refund' AND p.deleted = 0 ORDER BY p.id DESC LIMIT 1
		)) END AS task_detail`
		query = query.Joins("JOIN point_record AS g ON g.id = b.point_record_id AND g.user_id = b.user_id").
			Where("g.action IN ? AND g.deleted = 0 AND b.expires_at > 0 AND (r.action = ? OR f.expired_return > 0)", []string{"grant", "refund"}, "expire")
		if q.Source == "admin" {
			query = query.Where(manualBatchSource)
		} else if q.Source != "" {
			query = query.Where("b.source = ?", q.Source)
		}
		if q.From > 0 {
			query = query.Where("b.expires_at >= ?", q.From)
		}
		if q.Until > 0 {
			query = query.Where("b.expires_at < ?", q.Until)
		}
		query = query.Order("b.expires_at DESC, f.id DESC")
	}
	if q.TaskType != "" {
		query = query.Where("r.task_type = ?", q.TaskType)
	}
	if q.Model != "" {
		query = query.Where("r.model = ?", q.Model)
	}
	// SQLite 的历史人工发放按本地偏移存为文本，和 UTC 赠礼混排、筛选前需统一时区。
	createdAt, bound := "r.create_time", "?"
	if q.Tab == "earned" && common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		createdAt, bound = "datetime(r.create_time)", "datetime(?)"
	}
	if q.Tab != "expired" && q.From > 0 {
		query = query.Where(createdAt+" >= "+bound, time.Unix(q.From, 0).UTC())
	}
	if q.Tab != "expired" && q.Until > 0 {
		query = query.Where(createdAt+" < "+bound, time.Unix(q.Until, 0).UTC())
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return nil, 0, err
	}
	if q.PageSize > 0 {
		query = query.Limit(q.PageSize).Offset((q.Page - 1) * q.PageSize)
	}
	// 步骤2：按分录分页，已过期的冲正仍显示退回量和原到期时间，净可用量不增加。
	var rows []struct {
		ID, PointBatchID, PointRecordID, DebitRecordID, Delta, ExpiredReturn, ExpiresAt, Amount int64
		Source, PointSource, Action, TaskID, TaskType, Project, Model, Detail, TaskDetail       string
		CreateTime                                                                              time.Time
	}
	if q.Tab != "expired" {
		query = query.Order(createdAt + " DESC, r.id DESC, f.id")
	}
	err := query.Select(columns + ", b.point_source").Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	items := make([]CanvasDetail, 0, len(rows))
	for _, row := range rows {
		d := CanvasDetail{ID: strconv.FormatInt(row.ID, 10), Time: row.CreateTime.Unix(), BatchID: strconv.FormatInt(row.PointBatchID, 10), ExpiresAt: row.ExpiresAt, Detail: row.Detail}
		d.PointSource = PointBatch{Source: row.Source, PointSource: row.PointSource}.canvasPointOrigin()
		points := row.Delta
		switch q.Tab {
		case "earned":
			d.Source, d.EffectiveAt = canvasPointSource(row.Source), d.Time
		case "expired":
			// 本次到期清零和已过期的原批退回各占一条分录，不能重复统计整笔到账。
			d.Source, d.EffectiveAt, d.Time, d.ExpiresAt = canvasPointSource(row.Source), d.Time, row.ExpiresAt, 0
			d.OriginalPoints = strconv.FormatInt(row.Amount, 10)
			d.TaskType, d.TaskID, d.Project, d.Model = row.TaskType, row.TaskID, row.Project, row.Model
			d.TaskDetail = row.TaskDetail
			points = row.ExpiredReturn - row.Delta
		case "spent":
			d.RecordID = strconv.FormatInt(row.PointRecordID, 10)
			d.TaskType, d.TaskID, d.Project, d.Model = row.TaskType, row.TaskID, row.Project, row.Model
			if row.Action == "refund" || row.Action == "release" || row.Action == "settle" && row.Delta >= 0 {
				d.Action = "refund"
				if row.DebitRecordID != 0 {
					d.OriginalID = strconv.FormatInt(row.DebitRecordID, 10)
				}
				points += row.ExpiredReturn
			} else {
				d.Action = "debit"
				points = -points
			}
		}
		d.Points = strconv.FormatInt(points, 10)
		items = append(items, d)
	}
	return items, count, nil
}
