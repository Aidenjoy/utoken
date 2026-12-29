package model

import (
	"context"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// CanvasPointPurchase 面向本人展示同一批充值和加赠积分，不暴露代购人或内部计价数据。
type CanvasPointPurchase struct {
	OrderID       int64  `json:"order_id,string"`
	Name          string `json:"name"`
	PaidPoints    int64  `json:"paid_points,string"`
	BonusPoints   int64  `json:"bonus_points,string"`
	TotalPoints   int64  `json:"total_points,string"`
	PaidCents     int64  `json:"paid_cents"`
	OriginalCents int64  `json:"original_cents"`
	PaidAt        int64  `json:"paid_at"`
	ValidMonths   int    `json:"valid_months"`
	ExpiresAt     int64  `json:"expires_at"`
	Status        string `json:"status"`
	TestQuota     bool   `json:"test_quota,omitempty"`
}

// CanvasPointPurchases 用已履约订单快照还原商品信息，批次状态与到账、到期时刻以账本为准。
func CanvasPointPurchases(ctx context.Context, uid int, filter CanvasShopFilter) (CanvasShopPage[CanvasPointPurchase], error) {
	var out CanvasShopPage[CanvasPointPurchase]
	if uid <= 0 {
		return out, ErrPointInput
	}
	// 步骤1：先限定本人，再沿用超市的到期流水判断。已用完且未发生到期清零的批次仍为已用完。
	db := DB.WithContext(ctx)
	packs := canvasPackRows(db, db.NowFunc().Unix()).Where("o.user_id=?", uid)
	q := db.Table("(?) AS p", packs).Select("p.order_id,p.quote_snapshot,p.create_time,p.expires_at,p.state")
	createdAt := "p.create_time"
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		createdAt = "datetime(p.create_time)"
	}
	var rows []struct {
		OrderID, ExpiresAt   int64
		QuoteSnapshot, State string
		CreateTime           time.Time
	}
	if err := out.pageQuery(q.Order(createdAt+" DESC,p.order_id DESC"), filter, &rows); err != nil {
		return out, err
	}
	// 步骤2：只解析本页快照，旧订单的年数按原合同换算成月数。
	for _, row := range rows {
		var quote CanvasPurchaseQuote
		if err := common.UnmarshalJsonStr(row.QuoteSnapshot, &quote); err != nil {
			return out, err
		}
		p := quote.Offer
		out.Items = append(out.Items, CanvasPointPurchase{
			OrderID: row.OrderID, Name: p.Name, PaidPoints: p.PaidPoints, BonusPoints: p.BonusPoints,
			TotalPoints: p.TotalPoints, PaidCents: quote.PayableCents, OriginalCents: p.OriginalCents,
			PaidAt: row.CreateTime.Unix(), ValidMonths: p.months(), ExpiresAt: row.ExpiresAt,
			Status: row.State, TestQuota: p.TestQuota,
		})
	}
	return out, nil
}

// CanvasOrderSummary 只包含购买记录所需的商品与交易字段，金额为本单应付分，升档仅计差额。
type CanvasOrderSummary struct {
	OrderID     int64  `json:"order_id,string"`
	Time        int64  `json:"time"`
	Kind        string `json:"kind"`
	Cycle       string `json:"cycle"`
	Name        string `json:"name"`
	AmountCents int64  `json:"amount_cents"`
	Status      string `json:"status"`
	TestQuota   bool   `json:"test_quota,omitempty"`
}

// CanvasOrderHistory 按交易时间倒序查询本人会员和积分订单，不触发查单、关单或补发。
func CanvasOrderHistory(ctx context.Context, uid int, filter CanvasShopFilter) (CanvasShopPage[CanvasOrderSummary], error) {
	var out CanvasShopPage[CanvasOrderSummary]
	if uid <= 0 {
		return out, ErrPointInput
	}
	// 步骤1：优先渠道付款秒。易支付没有付款秒时沿用首次验签入账时刻，未付款用建单时间。
	// 在分页前统一为 Unix 秒，避免先下单后付款造成跨页乱序。
	fallback := `COALESCE((SELECT f.create_time FROM canvas_order_flow AS f
		WHERE f.canvas_order_id=o.id AND f.deleted=0 AND f.status IN ('paid','review')
		ORDER BY f.id LIMIT 1),o.create_time)`
	var args []any
	switch {
	case common.UsingMainDatabase(common.DatabaseTypeSQLite):
		fallback = "CAST(strftime('%s'," + fallback + ") AS INTEGER)"
	case common.UsingMainDatabase(common.DatabaseTypePostgreSQL):
		fallback = "FLOOR(EXTRACT(EPOCH FROM " + fallback + "))::bigint"
	default:
		// MySQL DATETIME 按驱动连接时区写入，绑定同一时区的纪元，避免套用服务器时区。
		fallback = "TIMESTAMPDIFF(SECOND, ?, " + fallback + ")"
		args = append(args, time.Unix(0, 0).UTC())
	}
	db := DB.WithContext(ctx)
	q := db.Table("canvas_order_record AS o").
		Where("o.user_id=? AND o.deleted=0 AND o.kind IN ?", uid, []string{"plan", "pack"}).
		Select("o.id,o.status,o.quote_snapshot,o.expires_at,COALESCE(NULLIF(o.paid_at,0),"+fallback+") AS transaction_time", args...).
		Order("transaction_time DESC,o.id DESC")
	var rows []struct {
		ID, TransactionTime, ExpiresAt int64
		Status, QuoteSnapshot          string
	}
	if err := out.pageQuery(q, filter, &rows); err != nil {
		return out, err
	}
	// 步骤2：每笔订单一行，升档前的原单也保留。仅展示支付窗口超时，不改变订单或渠道状态。
	now := db.NowFunc().Unix()
	for _, row := range rows {
		var quote CanvasPurchaseQuote
		if err := common.UnmarshalJsonStr(row.QuoteSnapshot, &quote); err != nil {
			return out, err
		}
		if row.Status == "pending" && row.ExpiresAt <= now {
			row.Status = "expired"
		}
		p := quote.Offer
		out.Items = append(out.Items, CanvasOrderSummary{
			OrderID: row.ID, Time: row.TransactionTime, Kind: p.Kind, Cycle: p.Cycle, Name: p.Name,
			AmountCents: quote.PayableCents, Status: row.Status, TestQuota: p.TestQuota,
		})
	}
	return out, nil
}
