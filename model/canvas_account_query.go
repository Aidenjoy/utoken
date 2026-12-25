package model

import (
	"context"
	"math/big"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// CanvasAccountView 按本人面板相同的四类口径展示可用批次与扣费顺序。
type CanvasAccountView struct {
	ID       int           `json:"id"`
	Username string        `json:"username"`
	Balance  CanvasBalance `json:"balance"`
	Order    []string      `json:"order"`
}

// CanvasAccounts 先筛选再按用户分页，批量汇总当页余额，后台查询不创建账户。
func CanvasAccounts(ctx context.Context, q CanvasAdminFilter) (CanvasAdminPage[CanvasAccountView], error) {
	out := CanvasAdminPage[CanvasAccountView]{Items: []CanvasAccountView{}}
	db := DB.WithContext(ctx)
	users := db.Table("users AS u").Where("u.deleted_at IS NULL")
	if q.Username != "" {
		users = users.Where("u.username LIKE ?", "%"+q.Username+"%")
	}
	if err := users.Count(&out.Total).Error; err != nil {
		return out, err
	}
	var rows []struct {
		ID                    int
		Username, CanvasOrder string
	}
	if err := users.Joins("LEFT JOIN point_account_info AS a ON a.user_id=u.id AND a.deleted=0").Select("u.id,u.username,a.canvas_order").Order("u.id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Scan(&rows).Error; err != nil {
		return out, err
	}
	var ids []int
	positions := map[int]int{}
	for i, r := range rows {
		ids = append(ids, r.ID)
		positions[r.ID] = i
		out.Items = append(out.Items, CanvasAccountView{ID: r.ID, Username: r.Username})
	}
	var totals []struct {
		UserID int
		Source string
		Points int64
	}
	if err := canvasPointScope(db.Table("point_batch_info AS b")).
		Select("b.user_id,b.source,SUM(b.remaining) AS points").
		Where("b.user_id IN ? AND b.remaining>0 AND "+canvasBatchValid, ids, db.NowFunc().Unix()).
		Group("b.user_id,b.source").Scan(&totals).Error; err != nil {
		return out, err
	}
	for _, r := range totals {
		balance := &out.Items[positions[r.UserID]].Balance
		switch canvasPointSource(r.Source) {
		case "member":
			balance.Member += r.Points
		case "recharge":
			balance.Recharge += r.Points
		case "admin":
			balance.Admin += r.Points
		default:
			balance.Free += r.Points
		}
		balance.Total += r.Points
	}
	for i, r := range rows {
		account := PointAccount{CanvasOrder: r.CanvasOrder}
		out.Items[i].Order = account.canvasOrder(out.Items[i].Balance.Admin > 0)
	}
	return out, nil
}

// CanvasAccountEntry 批次金额由锁定单价和积分精确派生。旧流水没有留存的金额保持为空。
type CanvasAccountEntry struct {
	ID              int64  `json:"id,string"`
	BatchID         int64  `json:"batch_id,string"`
	Username        string `json:"username"`
	Category        string `json:"category"`
	Source          string `json:"source"`
	Action          string `json:"action"`
	Status          string `json:"status"`
	Model           string `json:"model"`
	RequestID       string `json:"request_id"`
	TaskID          string `json:"task_id"`
	Time            int64  `json:"time"`
	ExpiresAt       int64  `json:"expires_at"`
	Points          int64  `json:"points,string"`
	Remaining       *int64 `json:"remaining,string"`
	CategoryBalance *int64 `json:"category_balance,string"`
	UnitPrice       string `json:"unit_price"`
	Amount          string `json:"amount"`
	RemainingAmount string `json:"remaining_amount"`
	Due             string `json:"due"`
	Paid            string `json:"paid"`
}

// CanvasAccountEntries 两种视图共用真实发放和用户归属，按批次或分录分页。客户端不能提交 SQL 列名。
func CanvasAccountEntries(ctx context.Context, uid int, flows bool, q CanvasAdminFilter) (CanvasAdminPage[CanvasAccountEntry], error) {
	out := CanvasAdminPage[CanvasAccountEntry]{Items: []CanvasAccountEntry{}}
	db := DB.WithContext(ctx)
	now := db.NowFunc().Unix()
	// 步骤1：只连接该用户有效的发放凭证，区分到期清零和耗尽。
	rows := canvasPointScope(db.Table("point_batch_info AS b")).Where("b.user_id=?", uid).
		Joins("JOIN users AS u ON u.id=b.user_id").
		Joins("JOIN point_record AS g ON g.id=b.point_record_id AND g.user_id=b.user_id AND g.deleted=0")
	source := "CASE WHEN " + manualBatchSource + " THEN 'admin' WHEN g.action='refund' THEN 'refund' WHEN b.source='member' AND g.detail LIKE '%，升档第%' THEN 'upgrade_grant' ELSE b.source END"
	status := "CASE WHEN b.remaining>0 AND " + canvasBatchValid + " THEN 'available' WHEN b.remaining>0 OR b.status='expired' THEN 'expired' WHEN b.status='cleared' THEN 'cleared' WHEN COALESCE(b.status,'')='' AND EXISTS (SELECT 1 FROM point_flow z JOIN point_record x ON x.id=z.point_record_id WHERE z.point_batch_id=b.id AND x.action='expire') THEN 'expired' ELSE 'used' END"
	columns := "b.id AS batch_id,b.unit_price,b.price_ratio,b.price_points,b.price_cents,b.source AS origin,b.expires_at,u.username,CASE WHEN " + manualBatchSource + " THEN 'admin' WHEN b.source IN ('login','register') THEN 'free' ELSE b.source END AS category,"
	if flows {
		rows = rows.Joins("JOIN point_flow AS f ON f.point_batch_id=b.id AND f.deleted=0").Joins("JOIN point_record AS r ON r.id=f.point_record_id AND r.user_id=b.user_id AND r.deleted=0")
		columns += "f.id,f.delta AS points,f.category_balance,f.batch_balance AS remaining,f.due,f.paid,r.create_time,r.task_id AS request_id,CASE WHEN r.task_type='video' OR r.async THEN r.task_id ELSE '' END AS task_id,r.model,CASE WHEN r.action='expire' THEN 'expired' WHEN r.action IN ('grant','refund','release') OR (r.action='settle' AND f.delta>=0) THEN 'earned' ELSE 'spent' END AS action,CASE WHEN r.action='grant' THEN " + source + " WHEN r.action='expire' THEN 'expire' WHEN r.action='upgrade' THEN 'upgrade' WHEN r.action IN ('refund','release') OR (r.action='settle' AND f.delta>=0) THEN 'refund' ELSE 'debit' END AS source"
		rows = rows.Select(columns)
	} else {
		rows = rows.Select(columns+"b.id,g.amount AS points,g.create_time,CASE WHEN "+canvasBatchValid+" THEN b.remaining ELSE 0 END AS remaining,"+source+" AS source,"+status+" AS status", now, now)
	}
	// 步骤2：包一层派生表，避免不同方言在 WHERE 中引用列别名产生差异。
	query := db.Table("(?) AS entries", rows)
	if q.Username != "" {
		query = query.Where("username LIKE ?", "%"+q.Username+"%")
	}
	// SQLite 按文本保存带偏移的账本时间。过期清零与原发放的时区可能不同，按同一 UTC 时刻筛选、排序。
	createdAt, bound := "create_time", "?"
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		createdAt, bound = "datetime(create_time)", "datetime(?)"
	}
	if q.From > 0 {
		query = query.Where(createdAt+">="+bound, time.Unix(q.From, 0).UTC())
	}
	if q.Until > 0 {
		query = query.Where(createdAt+"<"+bound, time.Unix(q.Until, 0).UTC())
	}
	if q.Status != "" && !flows {
		query = query.Where("status=?", q.Status)
	}
	if q.Action != "" && flows {
		query = query.Where("action=?", q.Action)
	}
	if q.Source != "" {
		query = query.Where("source=?", q.Source)
	}
	if q.Category != "" {
		query = query.Where("category=?", q.Category)
	}
	if err := query.Session(&gorm.Session{}).Count(&out.Total).Error; err != nil {
		return out, err
	}
	var result []struct {
		CanvasAccountEntry      `gorm:"embedded"`
		CreateTime              time.Time
		Origin, PriceRatio      string
		PriceCents, PricePoints int64
	}
	if err := query.Order(createdAt + " DESC,id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Scan(&result).Error; err != nil {
		return out, err
	}
	for _, r := range result {
		v := r.CanvasAccountEntry
		v.Time = r.CreateTime.Unix()
		if v.UnitPrice == "" && (r.PricePoints > 0 || r.PriceRatio != "") {
			unit, e := canvasUnitPrice(PointBatch{Source: r.Origin, PriceRatio: r.PriceRatio, PricePoints: r.PricePoints, PriceCents: r.PriceCents}, "")
			if e != nil {
				return out, e
			}
			v.UnitPrice = unit.FloatString(8)
		}
		if !flows && v.UnitPrice != "" && v.Remaining != nil {
			unit := canvasDecimalValue(v.UnitPrice)
			v.Amount = new(big.Rat).Mul(unit, big.NewRat(v.Points, 1)).FloatString(8)
			v.RemainingAmount = new(big.Rat).Mul(unit, big.NewRat(*v.Remaining, 1)).FloatString(8)
		}
		out.Items = append(out.Items, v)
	}
	return out, nil
}
