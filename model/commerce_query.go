package model

import (
	"context"
	"gorm.io/gorm"
	"time"
)

// ShopFilter 只允许过滤指定字段，个人端由会话覆盖用户条件。
type ShopFilter struct {
	Page    int    `form:"page"`
	User    int    `form:"user"`
	Product int64  `form:"product"`
	Order   int64  `form:"order"`
	Amount  *int64 `form:"amount"`
	Status  string `form:"status"`
	Kind    string `form:"kind"`
}

// ShopPage 对外统一分页格式，个人记录移除内部定向名单。
type ShopPage[T any] struct {
	Rows  []T
	Total int64
}

// shopPage 先计数再按稳定顺序分页。结果记录仅保留当前查询允许看到的字段。
func shopPage[T any](q *gorm.DB, page int, admin bool) (ShopPage[T], error) {
	var data ShopPage[T]
	if err := q.Model(new(T)).Count(&data.Total).Error; err != nil {
		return data, err
	}
	if err := q.Order("id DESC").Limit(30).Offset((page - 1) * 30).Find(&data.Rows).Error; err != nil {
		return data, err
	}
	if !admin {
		for i := range data.Rows {
			switch row := any(&data.Rows[i]).(type) {
			case *PaymentOrder:
				row.Terms.Data.Users = nil
			case *UserMembership:
				row.Terms.Data.Users = nil
			}
		}
	}
	return data, nil
}

// ShopRead 公开目录按时间、范围及开关过滤，个人历史与是否继续销售解耦。
func ShopRead(ctx context.Context, uid int, admin bool, resource string, f ShopFilter) (any, error) {
	if uid <= 0 || f.Page < 0 || f.Page > 1000000 || f.Order < 0 || f.Product < 0 || f.User < 0 {
		return nil, ErrShop
	}
	f.Page = max(1, f.Page)
	db := DB.WithContext(ctx)
	if resource == "finance" && admin {
		return commerceFinance(db)
	}
	if resource == "settings" || resource == "products" && !admin {
		var c CommerceConfig
		if err := db.Where("scope=?", "shop").First(&c).Error; err != nil {
			return nil, err
		}
		if resource == "settings" {
			return struct {
				Revision int64
				Policy   ShopPolicy
				Sandbox  bool
			}{c.Revision, c.Policy.Data, ShopSandbox()}, nil
		}
		out := ShopPage[Product]{Rows: []Product{}}
		if !ShopSandbox() || !c.Policy.Data.Visible {
			return out, nil
		}
		now := time.Now().Unix()
		// 跨库 TEXT 快照无统一 JSON 查询语法。分批筛选后再分页，避免暴露定向用户。
		for offset := 0; ; offset += 100 {
			var rows []Product
			q := db.Where("status=?", "on")
			if f.Kind != "" {
				q = q.Where("kind=?", f.Kind)
			}
			if err := q.Order("sort DESC,id DESC").Offset(offset).Limit(100).Find(&rows).Error; err != nil {
				return nil, err
			}
			for _, p := range rows {
				if p.available(c.Policy.Data, uid, now) {
					if int(out.Total)/30 == f.Page-1 {
						p.Rule.Data.Users = nil
						out.Rows = append(out.Rows, p)
					}
					out.Total++
				}
			}
			if len(rows) < 100 {
				break
			}
		}
		return out, nil
	}
	q := db.Session(&gorm.Session{})
	if f.Status != "" {
		q = q.Where("status=?", f.Status)
	}
	if resource == "products" && admin {
		if f.Kind != "" {
			q = q.Where("kind=?", f.Kind)
		}
		return shopPage[Product](q.Order("sort DESC"), f.Page, true)
	}
	if resource == "versions" && admin && f.Product > 0 {
		return shopPage[ProductVersion](q.Where("product_id=?", f.Product), f.Page, true)
	}
	if !admin {
		f.User = uid
	}
	if resource == "notices" && admin {
		if f.Order != 0 {
			q = q.Where("payment_order_id=?", f.Order)
		}
		return shopPage[PaymentNotice](q, f.Page, true)
	}
	if f.User > 0 {
		q = q.Where("user_id=?", f.User)
	}
	if resource == "orders" {
		if f.Order > 0 {
			q = q.Where("id=?", f.Order)
		}
		if f.Amount != nil {
			q = q.Where("amount=?", *f.Amount)
		}
		if f.Kind != "" {
			q = q.Where("kind=?", f.Kind)
		}
		if f.Product > 0 {
			q = q.Where("product_id=?", f.Product)
		}
		return shopPage[PaymentOrder](q, f.Page, admin)
	}
	if f.Order > 0 {
		q = q.Where("payment_order_id=?", f.Order)
	}
	if f.Kind != "" || f.Product > 0 {
		orders := db.Model(&PaymentOrder{}).Select("id")
		if f.Kind != "" {
			orders = orders.Where("kind=?", f.Kind)
		}
		if f.Product > 0 {
			orders = orders.Where("product_id=?", f.Product)
		}
		q = q.Where("payment_order_id IN (?)", orders)
	}
	switch resource {
	case "members":
		return shopPage[UserMembership](q, f.Page, admin)
	case "grants":
		return shopPage[MemberGrant](q, f.Page, admin)
	case "refunds":
		return shopPage[PaymentRefund](q, f.Page, admin)
	}
	return nil, ErrShop
}

// CommerceFinance 按渠道划分收款，金额为分，模型成本保留原有单位。未核实成本用 null。
type CommerceFinance struct {
	Orders    int64  `json:",string"`
	Received  int64  `json:",string"`
	Refunded  int64  `json:",string"`
	Net       int64  `json:",string"`
	Purchased int64  `json:",string"`
	Bonus     int64  `json:",string"`
	Buyers    int64  `json:",string"`
	Active    int64  `json:",string"`
	Expired   int64  `json:",string"`
	Consumed  int64  `json:",string"`
	Estimated int64  `json:",string"`
	Missing   int64  `json:",string"`
	Review    int64  `json:",string"`
	Unused    int64  `json:",string"`
	Actual    *int64 `json:",string"`
	Sandbox   bool
}

// commerceFinance 正式环境排除模拟订单，后台授权没有销售收入。按用户去重统计有效和到期会员。
func commerceFinance(db *gorm.DB) (CommerceFinance, error) {
	f := CommerceFinance{Sandbox: ShopSandbox()}
	channel := "live"
	if f.Sandbox {
		channel = "sandbox"
	}
	now := time.Now().Unix()
	err := db.Transaction(func(tx *gorm.DB) error {
		orders := tx.Model(&PaymentOrder{}).Where("channel=?", channel).Session(&gorm.Session{})
		if err := orders.Where("kind='recharge'").Count(&f.Orders).Error; err != nil {
			return err
		}
		if err := orders.Where("paid_at>0").Select("COALESCE(SUM(amount),0)").Scan(&f.Received).Error; err != nil {
			return err
		}
		if err := orders.Where("status='refunded'").Select("COALESCE(SUM(amount),0)").Scan(&f.Refunded).Error; err != nil {
			return err
		}
		f.Net = f.Received - f.Refunded
		if err := orders.Where("status IN ? OR issue<>''", []string{"review", "paid", "processing", "refunding"}).Count(&f.Review).Error; err != nil {
			return err
		}
		if err := orders.Where("kind='member' AND paid_at>0").Distinct("user_id").Count(&f.Buyers).Error; err != nil {
			return err
		}
		for _, source := range []string{"purchase", "bonus"} {
			dest := &f.Purchased
			if source == "bonus" {
				dest = &f.Bonus
			}
			if err := tx.Table("point_batch_info AS b").Joins("JOIN point_record r ON r.id=b.point_record_id").Where("b.source=? AND b.payment_order_id IN (?)", source, orders.Select("id")).Select("COALESCE(SUM(r.amount),0)").Scan(dest).Error; err != nil {
				return err
			}
		}
		members := tx.Model(&UserMembership{}).Where("status='active' AND payment_order_id IN (?)", tx.Model(&PaymentOrder{}).Where("channel IN ?", []string{channel, "admin"}).Select("id")).Session(&gorm.Session{})
		active := members.Where("starts_at<=? AND ends_at>?", now, now).Session(&gorm.Session{})
		if err := active.Distinct("user_id").Count(&f.Active).Error; err != nil {
			return err
		}
		if err := members.Where("ends_at<=? AND user_id NOT IN (?)", now, active.Select("user_id")).Distinct("user_id").Count(&f.Expired).Error; err != nil {
			return err
		}
		q := tx.Model(&PointBatch{}).Where("remaining>0 AND (expires_at=0 OR expires_at>?)", now)
		if !f.Sandbox {
			q = q.Where("payment_order_id IS NULL OR payment_order_id NOT IN (?)", tx.Model(&PaymentOrder{}).Where("channel='sandbox'").Select("id"))
		}
		if err := q.Select("COALESCE(SUM(remaining),0)").Scan(&f.Unused).Error; err != nil {
			return err
		}
		if !billingReady.Load() {
			return nil
		}
		var costs struct {
			Estimated, Consumed, Missing int64
			Actual                       *int64
		}
		if err := tx.Model(&ConsumeOrder{}).Select("COALESCE(SUM(estimated),0) AS estimated, COALESCE(SUM(settled),0) AS consumed, SUM(actual) AS actual, COUNT(*)-COUNT(actual) AS missing").Scan(&costs).Error; err != nil {
			return err
		}
		f.Estimated, f.Consumed, f.Actual, f.Missing = costs.Estimated, costs.Consumed, costs.Actual, costs.Missing
		return nil
	})
	return f, err
}
