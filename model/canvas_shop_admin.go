package model

import (
	"context"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// CanvasShopFilter 会员与超市后台查询，页码从 1 开始。生效、到期时间为 Unix 秒。
type CanvasShopFilter struct {
	Page      int    `form:"page"`
	PageSize  int    `form:"page_size"`
	Username  string `form:"username"`
	Name      string `form:"name"`
	Cycle     string `form:"cycle"`
	Status    string `form:"status"`
	Type      string `form:"type"`
	StartTime int64  `form:"start_time"`
	EndTime   int64  `form:"end_time"`
}

// CanvasShopPage 返回当前过滤范围的总数和当前页记录。
type CanvasShopPage[T any] struct {
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
	Items    []T   `json:"items"`
}

// pageQuery 所有条件在计数和分页之前完成，拒绝无效时间与过大的偏移。
func (out *CanvasShopPage[T]) pageQuery(q *gorm.DB, f CanvasShopFilter, dest any) error {
	if f.Page == 0 {
		f.Page = 1
	}
	if f.PageSize == 0 {
		f.PageSize = 20
	}
	if f.Page < 1 || f.Page > 1000000 || f.PageSize < 1 || f.PageSize > 100 || f.StartTime < 0 || f.EndTime < 0 || f.EndTime > 0 && f.StartTime > f.EndTime || len(f.Username) > 256 || len(f.Name) > 256 {
		return ErrPointInput
	}
	out.Page, out.PageSize, out.Items = f.Page, f.PageSize, []T{}
	if err := q.Session(&gorm.Session{}).Count(&out.Total).Error; err != nil {
		return err
	}
	return q.Offset((f.Page - 1) * f.PageSize).Limit(f.PageSize).Scan(dest).Error
}

// CanvasMemberRow 展示每个用户最新会员及未开通用户的非会员权益。
type CanvasMemberRow struct {
	Role       int              `json:"role"`
	CanUpgrade bool             `json:"can_upgrade"`
	UserID     int              `json:"user_id"`
	Username   string           `json:"username"`
	Membership CanvasMembership `json:"membership"`
}

// CanvasMembers 只连接最近一次已履约的有效主单，已下架商品同样展示原有权益。
func CanvasMembers(ctx context.Context, f CanvasShopFilter) (CanvasShopPage[CanvasMemberRow], error) {
	var out CanvasShopPage[CanvasMemberRow]
	if !slices.Contains([]string{"", "year", "quarter", "month", "none"}, f.Cycle) || !slices.Contains([]string{"", "active", "none", "expired"}, f.Status) {
		return out, ErrPointInput
	}
	db := DB.WithContext(ctx)
	now := db.NowFunc().Unix()
	latest := db.Model(&canvasOrder{}).Select("id").Where("user_id=u.id AND kind=? AND status=? AND deleted=0 AND membership_end>0 AND COALESCE(replaced_by_id,0)=0", "plan", "fulfilled").Order("membership_end DESC,id DESC").Limit(1)
	q := db.Table("users AS u").Joins("LEFT JOIN canvas_order_record AS o ON o.id=(?)", latest).Where("u.deleted_at IS NULL")
	if f.Username != "" {
		q = q.Where("u.username LIKE ?", "%"+strings.TrimSpace(f.Username)+"%")
	}
	if f.Name != "" {
		q = q.Where("o.product_name LIKE ?", "%"+strings.TrimSpace(f.Name)+"%")
	}
	if f.Cycle == "none" || f.Status == "none" {
		q = q.Where("o.id IS NULL")
	}
	if f.Cycle != "" && f.Cycle != "none" {
		q = q.Where("o.cycle=?", f.Cycle)
	}
	if f.Status == "active" {
		q = q.Where("o.membership_end>?", now)
	}
	if f.Status == "expired" {
		q = q.Where("o.membership_end<=?", now)
	}
	var rows []struct {
		UserID   int
		Role     int
		Status   int
		Username string
		OrderID  int64
	}
	// 先下单的用户可能后付款。渠道未给付款时间时取首次生效的业务事件，周期变更不能把旧会员排到最前。
	paidAt := "COALESCE(NULLIF(o.paid_at,0),(SELECT MAX(c.event_time) FROM canvas_member_change_log AS c WHERE c.canvas_order_id=o.id AND c.deleted=0 AND c.event IN ('open','renew','upgrade')),0)"
	q = q.Select("u.id AS user_id,u.username,u.role,u.status,o.id AS order_id").Order("CASE WHEN o.id IS NULL THEN 1 ELSE 0 END," + paidAt + " DESC,o.create_time DESC,o.id DESC,u.id DESC")
	if err := out.pageQuery(q, f, &rows); err != nil {
		return out, err
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		if r.OrderID > 0 {
			ids = append(ids, r.OrderID)
		}
	}
	var orders []canvasOrder
	if len(ids) > 0 {
		if err := db.Where("id IN ?", ids).Find(&orders).Error; err != nil {
			return out, err
		}
	}
	byID := make(map[int64]canvasOrder, len(orders))
	for _, o := range orders {
		byID[o.ID] = o
	}
	nonmember, err := (canvasOrder{}).membershipSnapshot(db, now)
	if err != nil {
		return out, err
	}
	products, err := canvasProducts(db)
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		m := nonmember
		if r.OrderID > 0 {
			o := byID[r.OrderID]
			if o.UserID != r.UserID {
				return out, ErrPointConflict
			}
			m, err = o.membershipSnapshot(db, now)
			if err != nil {
				return out, err
			}
		}
		row := CanvasMemberRow{UserID: r.UserID, Username: r.Username, Role: r.Role, Membership: m}
		if r.Status == common.UserStatusEnabled && m.Status == "active" {
			// 只用当前目录判断是否可升档，列表展示的原有会员权益保持快照值。
			m.alignRank(products)
			row.CanUpgrade = slices.ContainsFunc(products.Items, func(p CanvasProduct) bool {
				return p.Kind == "plan" && !p.OffSale && p.Cycle == m.Cycle && p.offer(m).Upgrade
			})
		}
		out.Items = append(out.Items, row)
	}
	return out, nil
}

// CanvasMemberChange 仅展示会员业务快照，变更未发生支付时金额为空。
type CanvasMemberChange struct {
	Time         int64            `json:"time"`
	Type         string           `json:"type"`
	Actor        string           `json:"actor"`
	Before       CanvasMembership `json:"before"`
	After        CanvasMembership `json:"after"`
	PaidCents    *int64           `json:"paid_cents"`
	UnusedAmount *string          `json:"unused_amount"`
}

// CanvasMemberChanges 按用户、变更类型和时间倒序读取历史资格。
func CanvasMemberChanges(ctx context.Context, uid int, f CanvasShopFilter) (CanvasShopPage[CanvasMemberChange], error) {
	var out CanvasShopPage[CanvasMemberChange]
	if uid <= 0 || !slices.Contains([]string{"", "open", "renew", "upgrade", "period", "expire", "cancel"}, f.Type) {
		return out, ErrPointInput
	}
	q := DB.WithContext(ctx).Model(&canvasMemberChangeLog{}).Where("user_id=? AND deleted=0", uid)
	if f.Type != "" {
		q = q.Where("event=?", f.Type)
	}
	if f.StartTime > 0 {
		q = q.Where("event_time>=?", f.StartTime)
	}
	if f.EndTime > 0 {
		q = q.Where("event_time<=?", f.EndTime)
	}
	var rows []canvasMemberChangeLog
	if err := out.pageQuery(q.Order("event_time DESC,id DESC"), f, &rows); err != nil {
		return out, err
	}
	for _, r := range rows {
		v := CanvasMemberChange{Time: r.EventTime, Type: r.Event, Actor: r.Actor, PaidCents: r.PaidCents, UnusedAmount: r.UnusedAmount}
		if err := common.UnmarshalJsonStr(r.BeforeSnapshot, &v.Before); err != nil {
			return out, err
		}
		if err := common.UnmarshalJsonStr(r.AfterSnapshot, &v.After); err != nil {
			return out, err
		}
		out.Items = append(out.Items, v)
	}
	return out, nil
}

// canvasPackRows 仅用同一用户的成功订单、发放凭证和真实批次做关联。剩余及到期直接来自账本。
func canvasPackRows(db *gorm.DB, now int64) *gorm.DB {
	expired := db.Table("point_flow AS x").Select("1").Joins("JOIN point_record AS r ON r.id=x.point_record_id AND r.user_id=b.user_id").Where("x.point_batch_id=b.id AND r.action=? AND x.deleted=0 AND r.deleted=0", "expire")
	return db.Table("canvas_order_record AS o").Joins("JOIN canvas_order_flow AS f ON f.canvas_order_id=o.id AND f.deleted=0 AND f.status='fulfilled'").
		Joins("JOIN point_batch_info AS b ON b.point_record_id=f.point_record_id AND b.user_id=o.user_id AND b.deleted=0 AND b.source='recharge'").
		Where("o.kind='pack' AND o.status='fulfilled' AND o.deleted=0").
		Select(`o.id AS order_id,o.user_id,o.actor_name,o.product_name,o.quote_snapshot,b.create_time,b.expires_at,b.unit_price,b.price_cents,b.price_points,b.price_ratio,
            CASE WHEN b.expires_at<=? THEN 0 ELSE b.remaining END AS remaining,
            CASE WHEN b.status='expired' OR (b.remaining>0 AND b.expires_at<=?) THEN 'expired'
            WHEN b.remaining>0 THEN 'available' WHEN COALESCE(b.status,'')='' AND EXISTS (?) THEN 'expired' ELSE 'used' END AS state`, now, now, expired)
}

// CanvasCustomerRow 按用户汇总所有可用超市批次，与是否开通会员无关。
type CanvasCustomerRow struct {
	UserID   int    `json:"user_id"`
	Username string `json:"username"`
	Balance  int64  `json:"balance,string"`
}

// CanvasCustomers 状态筛选匹配有该状态购买的用户，不改变其余额汇总范围。
func CanvasCustomers(ctx context.Context, f CanvasShopFilter) (CanvasShopPage[CanvasCustomerRow], error) {
	var out CanvasShopPage[CanvasCustomerRow]
	if !slices.Contains([]string{"", "available", "used", "expired"}, f.Status) {
		return out, ErrPointInput
	}
	db := DB.WithContext(ctx)
	packs := db.Table("(?) AS p", canvasPackRows(db, db.NowFunc().Unix())).Select("p.user_id,SUM(p.remaining) AS balance").Group("p.user_id")
	if f.Status != "" {
		packs = packs.Having("SUM(CASE WHEN p.state=? THEN 1 ELSE 0 END)>0", f.Status)
	}
	q := db.Table("users AS u").Joins("LEFT JOIN (?) AS totals ON u.id=totals.user_id", packs).Where("u.deleted_at IS NULL")
	if f.Status != "" {
		q = q.Where("totals.user_id IS NOT NULL")
	}
	if f.Username != "" {
		q = q.Where("u.username LIKE ?", "%"+strings.TrimSpace(f.Username)+"%")
	}
	q = q.Select("u.id AS user_id,u.username,COALESCE(totals.balance,0) AS balance").Order("u.created_at DESC,u.id DESC")
	err := out.pageQuery(q, f, &out.Items)
	return out, err
}

// CanvasPurchaseRow 分别展示商品价格快照和订单实付，测试额度实付为零。
type CanvasPurchaseRow struct {
	Offer           CanvasOffer `json:"offer"`
	PaidCents       int64       `json:"paid_cents"`
	UnitPrice       string      `json:"unit_price"`
	PaidAt          int64       `json:"paid_at"`
	ExpiresAt       int64       `json:"expires_at"`
	Remaining       int64       `json:"remaining,string"`
	RemainingAmount string      `json:"remaining_amount"`
	Status          string      `json:"status"`
	Actor           string      `json:"actor"`
}

// CanvasPurchases 以发放时刻倒序，实付取原始应付快照，同一笔消费或退回不产生新的购买行。
func CanvasPurchases(ctx context.Context, uid int, f CanvasShopFilter) (CanvasShopPage[CanvasPurchaseRow], error) {
	var out CanvasShopPage[CanvasPurchaseRow]
	if uid <= 0 || !slices.Contains([]string{"", "available", "used", "expired"}, f.Status) {
		return out, ErrPointInput
	}
	db := DB.WithContext(ctx)
	q := db.Table("(?) AS p", canvasPackRows(db, db.NowFunc().Unix())).Joins("JOIN users AS u ON u.id=p.user_id").Where("p.user_id=?", uid)
	if f.Status != "" {
		q = q.Where("p.state=?", f.Status)
	}
	if f.Name != "" {
		q = q.Where("p.product_name LIKE ?", "%"+strings.TrimSpace(f.Name)+"%")
	}
	// 到账记录以支付生效时刻为准。SQLite 旧行可能带本地时区，须统一到 UTC 再比较。
	createdAt, bound := "p.create_time", "?"
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		createdAt, bound = "datetime(p.create_time)", "datetime(?)"
	}
	if f.StartTime > 0 {
		q = q.Where(createdAt+">="+bound, time.Unix(f.StartTime, 0).UTC())
	}
	if f.EndTime > 0 {
		q = q.Where(createdAt+"<="+bound, time.Unix(f.EndTime, 0).UTC())
	}
	var rows []struct {
		ActorName, Username, QuoteSnapshot, UnitPrice, PriceRatio, State string
		PriceCents, PricePoints, Remaining, ExpiresAt                    int64
		CreateTime                                                       time.Time
	}
	if err := out.pageQuery(q.Select("p.*,u.username").Order(createdAt+" DESC,p.order_id DESC"), f, &rows); err != nil {
		return out, err
	}
	for _, r := range rows {
		var quote CanvasPurchaseQuote
		if err := common.UnmarshalJsonStr(r.QuoteSnapshot, &quote); err != nil {
			return out, err
		}
		unit, err := canvasUnitPrice(PointBatch{Source: "recharge", UnitPrice: r.UnitPrice, PriceCents: r.PriceCents, PricePoints: r.PricePoints, PriceRatio: r.PriceRatio}, "")
		if err != nil {
			return out, err
		}
		unit, _ = new(big.Rat).SetString(unit.FloatString(8))
		amount := new(big.Rat).Mul(unit, big.NewRat(r.Remaining, 1))
		actor := r.ActorName
		if actor == "" {
			actor = r.Username
		}
		if r.State == "expired" {
			actor = "system"
		}
		quote.Offer.ValidMonths = quote.Offer.months()
		out.Items = append(out.Items, CanvasPurchaseRow{quote.Offer, quote.PayableCents, unit.FloatString(8), r.CreateTime.Unix(), r.ExpiresAt, r.Remaining, amount.FloatString(8), r.State, actor})
	}
	return out, nil
}

// CanvasOrderForActor 仅创建代购的管理员可重取付款材料及关单。
func CanvasOrderForActor(ctx context.Context, actor, uid int, id string) (string, error) {
	o, err := canvasOrderByID(DB.WithContext(ctx), uid, id)
	if err != nil {
		return "", err
	}
	if o.CreateBy != strconv.Itoa(actor) {
		return "", ErrCanvasNotFound
	}
	return o.Kind, nil
}
