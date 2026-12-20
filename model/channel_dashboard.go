package model

import "database/sql"

// 渠道看板聚合：回答「这个渠道向用户收了多少 / 上游付了多少 / 利润多少」。
//
// 数据源为主库 quota_data（消费日志的小时级预聚合，created_at/channel_id 有索引），
// 不直接扫 logs 大表：quota 列即消费日志 quota 汇总（退款冲销为负），
// upstream_paid_quota 列即日志 other.admin_info.upstream_paid_quota 快照汇总
//（历史日志由 backfillQuotaDataPaidColumns 回填；测试渠道与未配置折扣模型为 0）。
//
// 口径唯一出口：channelDashboardSelect 与 ChannelDashboardProfit。
// 「上游实收 / 优惠返利抵扣」分支合并后，只需替换这里的成本表达式与利润函数，
// 所有查询（总计/按渠道/按天/渠道×模型/渠道×天）自动跟随，不要另起第二套算法。

// channelDashboardSelect 渠道看板唯一聚合口径：
// 用户实收 = SUM(quota) 全口径（含券/订阅/企业池支付部分）；
// 上游实付 = SUM(upstream_paid_quota)；请求数 = SUM(count)；tokens = SUM(token_used)；
// 测试额度 = SUM(test_quota)，仅新增拆分维度（实收/利润口径不变，测试额度仍在实收内）。
const channelDashboardSelect = "COALESCE(SUM(quota), 0) AS revenue_quota, " +
	"COALESCE(SUM(upstream_paid_quota), 0) AS upstream_paid_quota, " +
	"COALESCE(SUM(count), 0) AS request_count, " +
	"COALESCE(SUM(token_used), 0) AS token_used, " +
	"COALESCE(SUM(test_quota), 0) AS test_quota"

// ChannelDashboardProfit 利润 = 用户实收 − 上游实付。聚合侧唯一利润计算点。
func ChannelDashboardProfit(revenueQuota, upstreamPaidQuota int64) int64 {
	return revenueQuota - upstreamPaidQuota
}

// ChannelDashboardMetricsRow 无维度合计行。
type ChannelDashboardMetricsRow struct {
	RevenueQuota      int64 `gorm:"column:revenue_quota"`
	UpstreamPaidQuota int64 `gorm:"column:upstream_paid_quota"`
	RequestCount      int64 `gorm:"column:request_count"`
	TokenUsed         int64 `gorm:"column:token_used"`
	// TestQuota 是实收中由钱包测试额度子池承担的部分（quota_data.test_quota 原始列汇总）。
	TestQuota int64 `gorm:"column:test_quota"`
}

// ChannelDashboardChannelRow 按渠道聚合行。
type ChannelDashboardChannelRow struct {
	ChannelID int `gorm:"column:channel_id"`
	ChannelDashboardMetricsRow
}

// ChannelDashboardDailyRow 按 UTC 午夜天桶聚合行（可带渠道过滤）。
type ChannelDashboardDailyRow struct {
	Day int64 `gorm:"column:day"`
	ChannelDashboardMetricsRow
}

// ChannelDashboardModelRow 渠道内按模型聚合行。
type ChannelDashboardModelRow struct {
	ModelName string `gorm:"column:model_name"`
	ChannelDashboardMetricsRow
}

// ChannelDashboardUserRow 渠道内按用户聚合行。
type ChannelDashboardUserRow struct {
	UserID int `gorm:"column:user_id"`
	ChannelDashboardMetricsRow
}

// GetChannelDashboardTotals 范围内全站合计（环比的本期/上期共用）。
func GetChannelDashboardTotals(f WorkbenchFilter) (ChannelDashboardMetricsRow, error) {
	var row ChannelDashboardMetricsRow
	query := DB.Table("quota_data").Select(channelDashboardSelect)
	query = applyWorkbenchFilter(query, f)
	err := query.Scan(&row).Error
	return row, err
}

// GetChannelDashboardByChannel 按渠道聚合（只统计真实渠道 channel_id>0）。
func GetChannelDashboardByChannel(f WorkbenchFilter) ([]ChannelDashboardChannelRow, error) {
	var rows []ChannelDashboardChannelRow
	query := DB.Table("quota_data").
		Select("channel_id, " + channelDashboardSelect).
		Where("channel_id > 0").
		Group("channel_id")
	query = applyWorkbenchFilter(query, f)
	err := query.Find(&rows).Error
	return rows, err
}

// GetChannelDashboardDaily 按 UTC 午夜天桶聚合；f.ChannelID>0 时即渠道下钻的按天拆分。
func GetChannelDashboardDaily(f WorkbenchFilter) ([]ChannelDashboardDailyRow, error) {
	var rows []ChannelDashboardDailyRow
	bucket := rankingBucketExpr(workbenchDaySeconds)
	query := DB.Table("quota_data").
		Select(bucket + " AS day, " + channelDashboardSelect).
		Group(bucket).
		Order("day ASC")
	query = applyWorkbenchFilter(query, f)
	err := query.Find(&rows).Error
	return rows, err
}

// GetChannelDashboardChannelModels 渠道下钻的按模型拆分（f.ChannelID 必须 >0）。
func GetChannelDashboardChannelModels(f WorkbenchFilter) ([]ChannelDashboardModelRow, error) {
	var rows []ChannelDashboardModelRow
	query := DB.Table("quota_data").
		Select("model_name, "+channelDashboardSelect).
		Where("channel_id = ?", f.ChannelID).
		Group("model_name")
	query = applyWorkbenchFilter(query, f)
	err := query.Find(&rows).Error
	return rows, err
}

// GetChannelDashboardChannelUsers 渠道下钻的按用户拆分（f.ChannelID 必须 >0）。
func GetChannelDashboardChannelUsers(f WorkbenchFilter) ([]ChannelDashboardUserRow, error) {
	var rows []ChannelDashboardUserRow
	query := DB.Table("quota_data").
		Select("user_id, "+channelDashboardSelect).
		Where("channel_id = ?", f.ChannelID).
		Group("user_id")
	query = applyWorkbenchFilter(query, f)
	err := query.Find(&rows).Error
	return rows, err
}

// GetChannelDashboardFirstBucket 渠道最早数据所在的小时桶起点（quota_data.created_at）。
// channelID>0 走 channel_id 索引取 MIN；channelID==0 表示全部渠道，沿 created_at
// 索引取第一条真实渠道行。无数据返回 0。供两段式首条日志定位使用，
// 避免在 logs 大表上按渠道全量排序。
func GetChannelDashboardFirstBucket(channelID int) (int64, error) {
	var bucket sql.NullInt64
	query := DB.Table("quota_data")
	if channelID > 0 {
		query = query.Select("MIN(created_at)").Where("channel_id = ?", channelID)
	} else {
		query = query.Select("created_at").Where("channel_id > 0").Order("created_at ASC").Limit(1)
	}
	err := query.Scan(&bucket).Error
	return bucket.Int64, err
}

// ChannelDashboardChannelBrief 渠道展示信息（名称 + 类型）。
type ChannelDashboardChannelBrief struct {
	Id   int    `gorm:"column:id"`
	Name string `gorm:"column:name"`
	Type int    `gorm:"column:type"`
}

// GetChannelDashboardChannelBriefs 批量取渠道名与类型。渠道数量有限，直接查表
// （不走内存缓存，保证已删除渠道的历史行仍能显示名称）。
func GetChannelDashboardChannelBriefs(ids []int) (map[int]ChannelDashboardChannelBrief, error) {
	briefs := make(map[int]ChannelDashboardChannelBrief, len(ids))
	if len(ids) == 0 {
		return briefs, nil
	}
	var rows []ChannelDashboardChannelBrief
	if err := DB.Table("channels").Select("id, name, type").Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		briefs[row.Id] = row
	}
	return briefs, nil
}
