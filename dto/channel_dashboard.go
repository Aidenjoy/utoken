package dto

// 渠道看板 DTO：回答「向用户收了多少 / 上游付了多少 / 利润多少」。
// 时间口径为半开区间 [start, end)（SQL created_at >= start AND created_at < end），
// 整月即 [当月 1 号 00:00, 次月 1 号 00:00)；0 表示该侧无界。
// 口径唯一出口在 model/channel_dashboard.go：
// 用户实收 = 消费日志 quota 全口径汇总（含券/订阅/企业池支付部分，退款冲销为负）；
// 上游实付 = upstream_paid_quota 快照汇总（测试渠道与未配置折扣模型为 0）；
// 利润 = 实收 − 上游实付。利润率由前端按 利润/实收 派生，不在后端重复实现。

// ChannelDashboardMetrics 渠道看板核心指标（额度单位均为 quota）。
// TestQuota 是实收中由钱包测试额度子池承担的部分，仅作拆分维度，
// revenue/profit 口径不变（测试额度仍计入实收）。
type ChannelDashboardMetrics struct {
	RevenueQuota      int64 `json:"revenue_quota"`
	UpstreamPaidQuota int64 `json:"upstream_paid_quota"`
	Profit            int64 `json:"profit"`
	RequestCount      int64 `json:"request_count"`
	TokenUsed         int64 `json:"token_used"`
	TestQuota         int64 `json:"test_quota"`
}

// ChannelDashboardTrendPoint 趋势点。Bucket 为桶起点秒级时间戳：
// day=UTC 午夜，week=UTC 周一午夜，month=UTC 月首午夜；前端按 UTC 格式化。
type ChannelDashboardTrendPoint struct {
	Bucket int64 `json:"bucket"`
	ChannelDashboardMetrics
}

// ChannelDashboardOverview 总览：本期合计 + 上一等长周期合计（环比）+ 趋势。
// Previous 为 null 表示无法计算环比（时间范围无界或为空）。Start/End 为半开区间边界。
type ChannelDashboardOverview struct {
	Current           ChannelDashboardMetrics      `json:"current"`
	Previous          *ChannelDashboardMetrics     `json:"previous"`
	Trend             []ChannelDashboardTrendPoint `json:"trend"`
	Granularity       string                       `json:"granularity"`
	TrendTruncated    bool                         `json:"trend_truncated"`
	DataExportEnabled bool                         `json:"data_export_enabled"`
	Start             int64                        `json:"start"`
	End               int64                        `json:"end"`
}

// ChannelDashboardFirstData 渠道最早数据时间（秒级时间戳）；0 表示无数据。
// 不受看板时间筛选影响，始终为该渠道（多选时取最小）的首条数据时刻。
type ChannelDashboardFirstData struct {
	FirstDataAt int64 `json:"first_data_at"`
}

// ChannelDashboardChannelRow 渠道明细行（含渠道名与类型，类型值与 channels.type 一致）。
type ChannelDashboardChannelRow struct {
	ChannelID   int    `json:"channel_id"`
	ChannelName string `json:"channel_name"`
	ChannelType int    `json:"channel_type"`
	ChannelDashboardMetrics
}

// ChannelDashboardChannels 渠道明细表数据；排序/分页由前端完成。
type ChannelDashboardChannels struct {
	Rows              []ChannelDashboardChannelRow `json:"rows"`
	Total             int                          `json:"total"`
	DataExportEnabled bool                         `json:"data_export_enabled"`
	Start             int64                        `json:"start"`
	End               int64                        `json:"end"`
}

// ChannelDashboardModelRow 下钻：渠道内按模型拆分。
type ChannelDashboardModelRow struct {
	ModelName string `json:"model_name"`
	ChannelDashboardMetrics
}

// ChannelDashboardUserRow 下钻：渠道内按用户拆分。
type ChannelDashboardUserRow struct {
	UserID   int    `json:"user_id"`
	Username string `json:"username"`
	ChannelDashboardMetrics
}

// ChannelDashboardDailyRow 下钻：渠道内按天拆分（UTC 午夜桶）。
type ChannelDashboardDailyRow struct {
	Day int64 `json:"day"`
	ChannelDashboardMetrics
}

// ChannelDashboardChannelDetail 渠道下钻数据：按模型 + 按用户 + 按天三张小表。
// 行集封顶，分页由前端完成；DailyTruncated 表示按天行超出上限被截断（保留最近）。
type ChannelDashboardChannelDetail struct {
	ChannelID         int                        `json:"channel_id"`
	ChannelName       string                     `json:"channel_name"`
	Models            []ChannelDashboardModelRow `json:"models"`
	ModelTotal        int                        `json:"model_total"`
	Users             []ChannelDashboardUserRow  `json:"users"`
	UserTotal         int                        `json:"user_total"`
	Daily             []ChannelDashboardDailyRow `json:"daily"`
	DailyTotal        int                        `json:"daily_total"`
	DailyTruncated    bool                       `json:"daily_truncated"`
	DataExportEnabled bool                       `json:"data_export_enabled"`
	Start             int64                      `json:"start"`
	End               int64                      `json:"end"`
}
