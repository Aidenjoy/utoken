package model

import "context"

// BillingCost 是按日、平台与模型汇总的只读结果。Actual 为 nil 表示没有已确认成本。
type BillingCost struct {
	Day, Service, Model                                             string
	Orders, Calls, Settled, Estimated, Reserved, Completed, Missing int64
	Actual                                                          *int64
}

// BillingCosts 只在鉴权后的管理路径调用，保留按订单计数和已确认金额口径。
func BillingCosts(ctx context.Context) ([]BillingCost, error) {
	db := DB.WithContext(ctx)
	var rows []BillingCost
	err := db.Model(&ConsumeOrder{}).Select("day,service,model,COUNT(*) AS orders,COUNT(CASE WHEN EXISTS (SELECT 1 FROM consume_order_log l WHERE l.consume_order_id=consume_order_info.id AND l.status='submitting') THEN 1 END) AS calls,SUM(settled) AS settled,SUM(estimated) AS estimated,SUM(CASE WHEN status NOT IN ('settled','refunded') THEN estimated ELSE 0 END) AS reserved,SUM(CASE WHEN status='settled' THEN estimated ELSE 0 END) AS completed,SUM(actual) AS actual,COUNT(*)-COUNT(actual) AS missing").Group("day,service,model").Order("day DESC,service,model").Limit(500).Scan(&rows).Error
	return rows, err
}
