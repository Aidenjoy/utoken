package dto

// OperationsWorkbenchTotals 全站合计（卡片口径）。
// 收入 = 个人现金消耗 + 企业池实付；上游成本含企业池；利润 = 收入 − 全部上游成本。
// 企业只计池实付（billing_source=organization），成员回落个人钱包的消耗归个人，绝不双计。
type OperationsWorkbenchTotals struct {
	TestRecharge        int64 `json:"test_recharge"`
	CashRecharge        int64 `json:"cash_recharge"`
	OnlineRecharge      int64 `json:"online_recharge"`
	OfflineRecharge     int64 `json:"offline_recharge"`
	RedemptionRecharge  int64 `json:"redemption_recharge"`
	OfflineRefund       int64 `json:"offline_refund"`
	TestConsume         int64 `json:"test_consume"`
	CashConsume         int64 `json:"cash_consume"`
	CouponConsume       int64 `json:"coupon_consume"`
	SubscriptionConsume int64 `json:"subscription_consume"`
	WalletConsume       int64 `json:"wallet_consume"`
	OrgPoolConsume      int64 `json:"org_pool_consume"`
	OrgRecharge         int64 `json:"org_recharge"`
	TotalRevenue        int64 `json:"total_revenue"`
	UpstreamCost        int64 `json:"upstream_cost"`
	Profit              int64 `json:"profit"`
	RequestCount        int64 `json:"request_count"`
	OrgRequestCount     int64 `json:"org_request_count"`
	CacheSavedQuota     int64 `json:"cache_saved_quota"`
	CacheHits           int64 `json:"cache_hits"`
	ActiveUsers         int64 `json:"active_users"`
	NewUsers            int64 `json:"new_users"`
	PayingUsers         int64 `json:"paying_users"`
}

// OperationsWorkbenchUserRow 单用户明细。TestConsume/CashConsume 直接读
// quota_data.test_quota 原始列（写入时一次算定，仅个人钱包），不再现场推算。
// TotalConsume = 个人钱包 + 企业池实付；Profit = 个人现金 + 企业池 − 该用户全部上游成本。
type OperationsWorkbenchUserRow struct {
	UserID              int    `json:"user_id"`
	Username            string `json:"username"`
	TestConsume         int64  `json:"test_consume"`
	CashConsume         int64  `json:"cash_consume"`
	CouponConsume       int64  `json:"coupon_consume"`
	SubscriptionConsume int64  `json:"subscription_consume"`
	WalletConsume       int64  `json:"wallet_consume"`
	OrgPoolConsume      int64  `json:"org_pool_consume"`
	TotalConsume        int64  `json:"total_consume"`
	UpstreamCost        int64  `json:"upstream_cost"`
	Profit              int64  `json:"profit"`
	RequestCount        int64  `json:"request_count"`
	OrgRequestCount     int64  `json:"org_request_count"`
}

// OperationsWorkbenchDailyPoint 每日趋势点（UTC 午夜桶）。
// Profit 仍为钱包+企业池口径（wallet+org−upstream），与卡片现金口径不同，UI 注明。
type OperationsWorkbenchDailyPoint struct {
	Day                 int64 `json:"day"`
	WalletConsume       int64 `json:"wallet_consume"`
	CouponConsume       int64 `json:"coupon_consume"`
	SubscriptionConsume int64 `json:"subscription_consume"`
	OrgPoolConsume      int64 `json:"org_pool_consume"`
	UpstreamCost        int64 `json:"upstream_cost"`
	Profit              int64 `json:"profit"`
	RequestCount        int64 `json:"request_count"`
}

// OperationsWorkbenchHourlyPoint 消费时段分布（UTC 小时 0-23），额度为钱包+企业池。
type OperationsWorkbenchHourlyPoint struct {
	Hour         int   `json:"hour"`
	Quota        int64 `json:"quota"`
	RequestCount int64 `json:"request_count"`
}

// OperationsWorkbenchGroupPoint 分组维度消费分布。
type OperationsWorkbenchGroupPoint struct {
	UseGroup     string `json:"use_group"`
	Quota        int64  `json:"quota"`
	RequestCount int64  `json:"request_count"`
}

type OperationsWorkbenchData struct {
	Totals            OperationsWorkbenchTotals        `json:"totals"`
	PerUser           []OperationsWorkbenchUserRow     `json:"per_user"`
	PerUserTotal      int                              `json:"per_user_total"`
	Daily             []OperationsWorkbenchDailyPoint  `json:"daily"`
	DailyTruncated    bool                             `json:"daily_truncated"`
	Hourly            []OperationsWorkbenchHourlyPoint `json:"hourly"`
	Group             []OperationsWorkbenchGroupPoint  `json:"group"`
	DataExportEnabled bool                             `json:"data_export_enabled"`
	Start             int64                            `json:"start"`
	End               int64                            `json:"end"`
}

// OperationsWorkbenchBreakdownRow 模型/渠道/企业维度通用行。按 Dim 填充相关字段：
//   - model：钱包/企业池/券/订阅/上游/利润/次数/tokens/缓存
//   - channel：钱包/企业池/上游/利润/次数/tokens/缓存节省
//   - org：池消耗/池充值/上游/利润/成员请求/活跃成员
//
// Profit：model/channel 为钱包+企业池−上游（wallet 口径）；org 为池消耗−成员上游
// （上游按成员归属，含回落个人钱包请求，UI 注明）。
type OperationsWorkbenchBreakdownRow struct {
	Dim                 string `json:"dim"`
	Key                 string `json:"key"`
	ID                  int    `json:"id"`
	WalletConsume       int64  `json:"wallet_consume"`
	OrgPoolConsume      int64  `json:"org_pool_consume"`
	CouponConsume       int64  `json:"coupon_consume"`
	SubscriptionConsume int64  `json:"subscription_consume"`
	PoolRecharge        int64  `json:"pool_recharge"`
	UpstreamCost        int64  `json:"upstream_cost"`
	Profit              int64  `json:"profit"`
	RequestCount        int64  `json:"request_count"`
	TokenUsed           int64  `json:"token_used"`
	CacheHits           int64  `json:"cache_hits"`
	CacheSavedQuota     int64  `json:"cache_saved_quota"`
	ActiveMembers       int64  `json:"active_members"`
}

type OperationsWorkbenchBreakdownData struct {
	Dim               string                            `json:"dim"`
	Rows              []OperationsWorkbenchBreakdownRow `json:"rows"`
	Total             int                               `json:"total"`
	DataExportEnabled bool                              `json:"data_export_enabled"`
	Start             int64                             `json:"start"`
	End               int64                             `json:"end"`
}

// OperationsWorkbenchSubscriptionSales 订阅销售（成功订单）。
type OperationsWorkbenchSubscriptionSales struct {
	OrderCount          int64   `json:"order_count"`
	PaidMoney           float64 `json:"paid_money"`
	BalanceOrderCount   int64   `json:"balance_order_count"`
	BalanceMoney        float64 `json:"balance_money"`
	OnlineOrderCount    int64   `json:"online_order_count"`
	OnlineMoney         float64 `json:"online_money"`
	ActiveSubscriptions int64   `json:"active_subscriptions"`
}

// OperationsWorkbenchCouponStatusRow 优惠券按状态快照。
type OperationsWorkbenchCouponStatusRow struct {
	Status      string `json:"status"`
	Count       int64  `json:"count"`
	AmountTotal int64  `json:"amount_total"`
	AmountUsed  int64  `json:"amount_used"`
}

type OperationsWorkbenchCouponStats struct {
	ByStatus     []OperationsWorkbenchCouponStatusRow `json:"by_status"`
	IssuedCount  int64                                `json:"issued_count"`
	IssuedAmount int64                                `json:"issued_amount"`
}

type OperationsWorkbenchInviteStats struct {
	InvitedRegistrations int64 `json:"invited_registrations"`
	ActiveInviters       int64 `json:"active_inviters"`
	InviteCodeUses       int64 `json:"invite_code_uses"`
}

type OperationsWorkbenchCheckinStats struct {
	Count        int64 `json:"count"`
	Users        int64 `json:"users"`
	QuotaAwarded int64 `json:"quota_awarded"`
}

// OperationsWorkbenchPromotionData 增长与活动 tab。
type OperationsWorkbenchPromotionData struct {
	Subscription      OperationsWorkbenchSubscriptionSales `json:"subscription"`
	Coupons           OperationsWorkbenchCouponStats       `json:"coupons"`
	Invites           OperationsWorkbenchInviteStats       `json:"invites"`
	Checkins          OperationsWorkbenchCheckinStats      `json:"checkins"`
	DataExportEnabled bool                                 `json:"data_export_enabled"`
	Start             int64                                `json:"start"`
	End               int64                                `json:"end"`
}

// OperationsWorkbenchDetailData 下钻详情。Kind=user|org|model。
// Summary 为该对象汇总行；Models/Channels/Members/Users/Daily 按 Kind 填充。
type OperationsWorkbenchDetailData struct {
	Kind              string                            `json:"kind"`
	ID                int                               `json:"id"`
	Name              string                            `json:"name"`
	Summary           OperationsWorkbenchBreakdownRow   `json:"summary"`
	UserSummary       *OperationsWorkbenchUserRow       `json:"user_summary,omitempty"`
	Models            []OperationsWorkbenchBreakdownRow `json:"models,omitempty"`
	Channels          []OperationsWorkbenchBreakdownRow `json:"channels,omitempty"`
	Members           []OperationsWorkbenchUserRow      `json:"members,omitempty"`
	Users             []OperationsWorkbenchUserRow      `json:"users,omitempty"`
	Daily             []OperationsWorkbenchDailyPoint   `json:"daily,omitempty"`
	DataExportEnabled bool                              `json:"data_export_enabled"`
	Start             int64                             `json:"start"`
	End               int64                             `json:"end"`
}
