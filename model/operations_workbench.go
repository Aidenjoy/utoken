package model

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

// 运营工作台聚合：以主库 quota_data 为消耗/上游成本 backbone（跨三库安全），
// 充值侧复用账单中心 collect/accumulate helpers 并补兑换码口径。
// 个人钱包 = quota − coupon_quota − org_paid_quota（全部行：企业成员回落个人钱包的
// 消耗归个人，企业池实付剔除）；企业口径只认 org_paid_quota（池实付），绝不双计。
// 上游成本统计全部（含企业池）。

const workbenchDaySeconds = 86400

// 收入侧列：个人钱包按付费方精确剔除券/订阅/企业池；券/订阅/个人次数仍只认 org_id=0。
const (
	workbenchWalletSelect   = "COALESCE(SUM(quota - coupon_quota - org_paid_quota), 0)"
	workbenchCouponSelect   = "COALESCE(SUM(CASE WHEN org_id = 0 THEN coupon_quota ELSE 0 END), 0)"
	workbenchSubSelect      = "COALESCE(SUM(CASE WHEN org_id = 0 THEN subscription_quota ELSE 0 END), 0)"
	workbenchCountSelect    = "COALESCE(SUM(CASE WHEN org_id = 0 THEN count ELSE 0 END), 0)"
	workbenchOrgPaidSelect  = "COALESCE(SUM(org_paid_quota), 0)"
	workbenchOrgCountSelect = "COALESCE(SUM(CASE WHEN org_id > 0 THEN count ELSE 0 END), 0)"
	// 上游成本含企业池消耗产生的成本，不过滤 org。
	workbenchUpstreamSelect = "COALESCE(SUM(upstream_paid_quota), 0)"
)

// WorkbenchFilter 聚合筛选：时间范围 + 下钻维度（0/空表示不限）。
// 所有工作台查询共用，保证总览与下钻口径一致。
type WorkbenchFilter struct {
	Start int64
	End   int64
	// EndExclusive 为 true 时 End 是开区间（created_at < End），
	// 供渠道看板半开区间 [start, end) 使用；默认 false 保持闭区间（<=），
	// 兼容运营工作台既有口径。
	EndExclusive bool
	UserID       int
	OrgID        int
	ModelName    string
	ChannelID    int
	// ChannelIDs 多渠道过滤（channel_id IN），空表示不限；与 ChannelID 二选一，
	// 由调用方保证。单条 GROUP BY 聚合查询即可，不逐渠道查询。
	ChannelIDs []int
}

type WorkbenchConsumptionRow struct {
	UserID            int   `gorm:"column:user_id"`
	WalletQuota       int64 `gorm:"column:wallet_quota"`
	CouponQuota       int64 `gorm:"column:coupon_quota"`
	SubscriptionQuota int64 `gorm:"column:subscription_quota"`
	OrgPaidQuota      int64 `gorm:"column:org_paid_quota"`
	UpstreamPaidQuota int64 `gorm:"column:upstream_paid_quota"`
	RequestCount      int64 `gorm:"column:request_count"`
	OrgRequestCount   int64 `gorm:"column:org_request_count"`
}

type WorkbenchDailyRow struct {
	Day               int64 `gorm:"column:day"`
	WalletQuota       int64 `gorm:"column:wallet_quota"`
	CouponQuota       int64 `gorm:"column:coupon_quota"`
	SubscriptionQuota int64 `gorm:"column:subscription_quota"`
	OrgPaidQuota      int64 `gorm:"column:org_paid_quota"`
	UpstreamPaidQuota int64 `gorm:"column:upstream_paid_quota"`
	RequestCount      int64 `gorm:"column:request_count"`
}

type WorkbenchOrgRow struct {
	OrgID         int   `gorm:"column:org_id"`
	PoolConsume   int64 `gorm:"column:pool_consume"`
	UpstreamCost  int64 `gorm:"column:upstream_cost"`
	RequestCount  int64 `gorm:"column:request_count"`
	ActiveMembers int64 `gorm:"column:active_members"`
}

type WorkbenchModelRow struct {
	ModelName         string `gorm:"column:model_name"`
	WalletQuota       int64  `gorm:"column:wallet_quota"`
	OrgPaidQuota      int64  `gorm:"column:org_paid_quota"`
	CouponQuota       int64  `gorm:"column:coupon_quota"`
	SubscriptionQuota int64  `gorm:"column:subscription_quota"`
	UpstreamPaidQuota int64  `gorm:"column:upstream_paid_quota"`
	RequestCount      int64  `gorm:"column:request_count"`
	TokenUsed         int64  `gorm:"column:token_used"`
	CacheHits         int64  `gorm:"column:cache_hits"`
	CacheSavedQuota   int64  `gorm:"column:cache_saved_quota"`
}

type WorkbenchChannelRow struct {
	ChannelID         int   `gorm:"column:channel_id"`
	WalletQuota       int64 `gorm:"column:wallet_quota"`
	OrgPaidQuota      int64 `gorm:"column:org_paid_quota"`
	UpstreamPaidQuota int64 `gorm:"column:upstream_paid_quota"`
	RequestCount      int64 `gorm:"column:request_count"`
	TokenUsed         int64 `gorm:"column:token_used"`
	CacheSavedQuota   int64 `gorm:"column:cache_saved_quota"`
}

type WorkbenchHourlyRow struct {
	Hour         int   `gorm:"column:hour"`
	Quota        int64 `gorm:"column:quota"`
	RequestCount int64 `gorm:"column:request_count"`
}

type WorkbenchGroupRow struct {
	UseGroup     string `gorm:"column:use_group"`
	Quota        int64  `gorm:"column:quota"`
	RequestCount int64  `gorm:"column:request_count"`
}

type WorkbenchCacheStats struct {
	CacheHits       int64 `gorm:"column:cache_hits"`
	CacheSavedQuota int64 `gorm:"column:cache_saved_quota"`
	RequestCount    int64 `gorm:"column:request_count"`
}

func applyWorkbenchFilter(query *gorm.DB, f WorkbenchFilter) *gorm.DB {
	if f.Start > 0 {
		query = query.Where("created_at >= ?", f.Start)
	}
	if f.End > 0 {
		if f.EndExclusive {
			query = query.Where("created_at < ?", f.End)
		} else {
			query = query.Where("created_at <= ?", f.End)
		}
	}
	if f.UserID > 0 {
		query = query.Where("user_id = ?", f.UserID)
	}
	if f.OrgID > 0 {
		query = query.Where("org_id = ?", f.OrgID)
	}
	if f.ModelName != "" {
		query = query.Where("model_name = ?", f.ModelName)
	}
	if f.ChannelID > 0 {
		query = query.Where("channel_id = ?", f.ChannelID)
	}
	if len(f.ChannelIDs) > 0 {
		query = query.Where("channel_id IN ?", f.ChannelIDs)
	}
	return query
}

func workbenchConsumptionSelect() string {
	return strings.Join([]string{
		workbenchWalletSelect + " AS wallet_quota",
		workbenchCouponSelect + " AS coupon_quota",
		workbenchSubSelect + " AS subscription_quota",
		workbenchOrgPaidSelect + " AS org_paid_quota",
		workbenchUpstreamSelect + " AS upstream_paid_quota",
		workbenchCountSelect + " AS request_count",
		workbenchOrgCountSelect + " AS org_request_count",
	}, ", ")
}

// GetWorkbenchConsumptionByUser 按用户聚合范围内消耗与上游成本（下钻时带筛选）。
func GetWorkbenchConsumptionByUser(f WorkbenchFilter) ([]WorkbenchConsumptionRow, error) {
	var rows []WorkbenchConsumptionRow
	query := DB.Table("quota_data").
		Select("user_id, " + workbenchConsumptionSelect()).
		Group("user_id")
	query = applyWorkbenchFilter(query, f)
	err := query.Find(&rows).Error
	return rows, err
}

// GetWorkbenchWalletUsedCum 截至某时刻的个人钱包累计消耗（用于测试优先累计差值推算）。
// inclusive=true 表示 created_at<=until（end 边界）；false 表示 created_at<until（start 边界）。
// until==0 时：inclusive 视为无界（全量），exclusive 视为空（没有任何更早记录）。
func GetWorkbenchWalletUsedCum(until int64, inclusive bool) (map[int]int64, error) {
	result := make(map[int]int64)
	if until == 0 && !inclusive {
		return result, nil
	}
	var rows []struct {
		UserID      int   `gorm:"column:user_id"`
		WalletQuota int64 `gorm:"column:wallet_quota"`
	}
	query := DB.Table("quota_data").
		Select("user_id, " + workbenchWalletSelect + " AS wallet_quota").
		Group("user_id")
	if until > 0 {
		if inclusive {
			query = query.Where("created_at <= ?", until)
		} else {
			query = query.Where("created_at < ?", until)
		}
	}
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		result[r.UserID] = r.WalletQuota
	}
	return result, nil
}

// GetWorkbenchDailyConsumption 按 UTC 午夜_day_桶聚合（与渠道账单先例一致）。
func GetWorkbenchDailyConsumption(f WorkbenchFilter) ([]WorkbenchDailyRow, error) {
	var rows []WorkbenchDailyRow
	bucket := rankingBucketExpr(workbenchDaySeconds)
	query := DB.Table("quota_data").
		Select(bucket + " AS day, " + workbenchConsumptionSelect()).
		Group(bucket).
		Order("day ASC")
	query = applyWorkbenchFilter(query, f)
	err := query.Find(&rows).Error
	return rows, err
}

// GetWorkbenchOrgConsumption 企业维度：只统计池实付（org_paid_quota），成员回落
// 个人钱包的消耗不计入企业收入；请求次数为成员活动量（org 归属）。
func GetWorkbenchOrgConsumption(f WorkbenchFilter) ([]WorkbenchOrgRow, error) {
	var rows []WorkbenchOrgRow
	query := DB.Table("quota_data").
		Select("org_id, " + workbenchOrgPaidSelect + " AS pool_consume, " +
			workbenchUpstreamSelect + " AS upstream_cost, " +
			"COALESCE(SUM(count), 0) AS request_count, COUNT(DISTINCT user_id) AS active_members").
		Where("org_id > 0").
		Group("org_id")
	query = applyWorkbenchFilter(query, f)
	err := query.Find(&rows).Error
	return rows, err
}

// GetWorkbenchModelConsumption 模型维度：收入拆个人钱包/企业池，成本全口径。
func GetWorkbenchModelConsumption(f WorkbenchFilter) ([]WorkbenchModelRow, error) {
	var rows []WorkbenchModelRow
	query := DB.Table("quota_data").
		Select("model_name, " + workbenchWalletSelect + " AS wallet_quota, " +
			workbenchOrgPaidSelect + " AS org_paid_quota, " +
			workbenchCouponSelect + " AS coupon_quota, " +
			workbenchSubSelect + " AS subscription_quota, " +
			workbenchUpstreamSelect + " AS upstream_paid_quota, " +
			"COALESCE(SUM(count), 0) AS request_count, COALESCE(SUM(token_used), 0) AS token_used, " +
			"COALESCE(SUM(cache_hits), 0) AS cache_hits, COALESCE(SUM(cache_saved_quota), 0) AS cache_saved_quota").
		Group("model_name")
	query = applyWorkbenchFilter(query, f)
	err := query.Find(&rows).Error
	return rows, err
}

// GetWorkbenchChannelConsumption 渠道维度：上游成本/缓存节省为主，收入供渠道毛利参考。
func GetWorkbenchChannelConsumption(f WorkbenchFilter) ([]WorkbenchChannelRow, error) {
	var rows []WorkbenchChannelRow
	query := DB.Table("quota_data").
		Select("channel_id, " + workbenchWalletSelect + " AS wallet_quota, " +
			workbenchOrgPaidSelect + " AS org_paid_quota, " +
			workbenchUpstreamSelect + " AS upstream_paid_quota, " +
			"COALESCE(SUM(count), 0) AS request_count, COALESCE(SUM(token_used), 0) AS token_used, " +
			"COALESCE(SUM(cache_saved_quota), 0) AS cache_saved_quota").
		Where("channel_id > 0").
		Group("channel_id")
	query = applyWorkbenchFilter(query, f)
	err := query.Find(&rows).Error
	return rows, err
}

// workbenchHourOfDayExpr UTC 小时桶（0-23），MySQL 除法产生小数需 FLOOR。
func workbenchHourOfDayExpr() string {
	if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
		return "FLOOR((created_at % 86400) / 3600)"
	}
	return "((created_at % 86400) / 3600)"
}

// GetWorkbenchHourlyDistribution 消费时段分布（促销投放时机参考），额度为钱包+企业池。
func GetWorkbenchHourlyDistribution(f WorkbenchFilter) ([]WorkbenchHourlyRow, error) {
	var rows []WorkbenchHourlyRow
	hourExpr := workbenchHourOfDayExpr()
	query := DB.Table("quota_data").
		Select(hourExpr + " AS hour, COALESCE(SUM(quota - coupon_quota), 0) AS quota, COALESCE(SUM(count), 0) AS request_count").
		Group(hourExpr).
		Order("hour ASC")
	query = applyWorkbenchFilter(query, f)
	err := query.Find(&rows).Error
	return rows, err
}

// GetWorkbenchGroupDistribution 分组维度消费分布（定价/分组运营参考）。
func GetWorkbenchGroupDistribution(f WorkbenchFilter) ([]WorkbenchGroupRow, error) {
	var rows []WorkbenchGroupRow
	query := DB.Table("quota_data").
		Select("use_group, COALESCE(SUM(quota - coupon_quota), 0) AS quota, COALESCE(SUM(count), 0) AS request_count").
		Group("use_group")
	query = applyWorkbenchFilter(query, f)
	err := query.Find(&rows).Error
	return rows, err
}

// GetWorkbenchCacheStats 缓存节省与命中率分子分母（全口径，含企业）。
func GetWorkbenchCacheStats(f WorkbenchFilter) (WorkbenchCacheStats, error) {
	var stats WorkbenchCacheStats
	query := DB.Table("quota_data").
		Select("COALESCE(SUM(cache_hits), 0) AS cache_hits, COALESCE(SUM(cache_saved_quota), 0) AS cache_saved_quota, COALESCE(SUM(count), 0) AS request_count")
	query = applyWorkbenchFilter(query, f)
	err := query.Scan(&stats).Error
	return stats, err
}

// GetChannelNamesByIds 批量取渠道名（内存缓存优先，与 fillFlowChannelNames 一致）。
func GetChannelNamesByIds(ids []int) (map[int]string, error) {
	names := make(map[int]string, len(ids))
	if len(ids) == 0 {
		return names, nil
	}
	if common.MemoryCacheEnabled {
		for _, id := range ids {
			if channel, err := CacheGetChannel(id); err == nil {
				names[id] = channel.Name
			}
		}
		return names, nil
	}
	var channels []struct {
		Id   int    `gorm:"column:id"`
		Name string `gorm:"column:name"`
	}
	if err := DB.Table("channels").Select("id, name").Where("id IN ?", ids).Find(&channels).Error; err != nil {
		return nil, err
	}
	for _, c := range channels {
		names[c.Id] = c.Name
	}
	return names, nil
}

// GetOrgNamesByIds 批量取企业展示名（DisplayName 优先，回退 Name）。
func GetOrgNamesByIds(ids []int) (map[int]string, error) {
	names := make(map[int]string, len(ids))
	if len(ids) == 0 {
		return names, nil
	}
	var orgs []Organization
	if err := DB.Select("id, name, display_name").Where("id IN ?", ids).Find(&orgs).Error; err != nil {
		return nil, err
	}
	for _, o := range orgs {
		if o.DisplayName != "" {
			names[o.Id] = o.DisplayName
		} else {
			names[o.Id] = o.Name
		}
	}
	return names, nil
}

// GetWorkbenchTestGrantedCum 返回测试额度授予的累计map：grantStart 为 start 之前、
// grantEnd 为 end 之前（含范围内）。只认未标记线下性质的用户调额（测试额度）。
func GetWorkbenchTestGrantedCum(start, end int64) (grantStart, grantEnd map[int]int64, err error) {
	grantStart = make(map[int]int64)
	grantEnd = make(map[int]int64)
	records, err := collectAdjustRecords(BillingScope{Mode: BillingScopeAll}, BillingScope{Mode: BillingScopeNone}, 0, end)
	if err != nil {
		return nil, nil, err
	}
	if err := attachQuotaAdjustMarks(records); err != nil {
		return nil, nil, err
	}
	for _, r := range records {
		if r.Source != BillingSourceUserAdjust || r.Mark != "" {
			continue
		}
		grantEnd[r.UserId] += r.Quota
		if start > 0 && r.CreatedAt < start {
			grantStart[r.UserId] += r.Quota
		}
	}
	return grantStart, grantEnd, nil
}

type WorkbenchRechargeSplit struct {
	OnlineQuota     int64 `json:"online_quota"`
	OfflineQuota    int64 `json:"offline_quota"`
	RedemptionQuota int64 `json:"redemption_quota"`
	RefundQuota     int64 `json:"refund_quota"`
	TestQuota       int64 `json:"test_quota"`
}

// CashQuota 现金充值 = 线上 + 线下标记 + 兑换码 − 线下退款。
func (s WorkbenchRechargeSplit) CashQuota() int64 {
	return s.OnlineQuota + s.OfflineQuota + s.RedemptionQuota - s.RefundQuota
}

// GetWorkbenchRechargeSplit 范围内充值三分：测试授予 vs 现金流入（含兑换码）。
func GetWorkbenchRechargeSplit(start, end int64) (WorkbenchRechargeSplit, error) {
	var split WorkbenchRechargeSplit
	var stat BillingRechargeStat
	topups, err := collectOnlineTopupRecords(BillingScope{Mode: BillingScopeAll}, start, end)
	if err != nil {
		return split, err
	}
	for _, r := range topups {
		// 企业池充值不属于个人现金流入，企业维度单独统计（GetWorkbenchOrgRecharge）。
		if r.OrgId > 0 {
			continue
		}
		accumulateRechargeStat(&stat, r)
	}
	adjusts, err := collectAdjustRecords(BillingScope{Mode: BillingScopeAll}, BillingScope{Mode: BillingScopeNone}, start, end)
	if err != nil {
		return split, err
	}
	if err := attachQuotaAdjustMarks(adjusts); err != nil {
		return split, err
	}
	for _, r := range adjusts {
		accumulateRechargeStat(&stat, r)
	}
	var redeemed int64
	query := DB.Model(&Redemption{}).
		Select("COALESCE(SUM(quota), 0)").
		Where("status = ?", common.RedemptionCodeStatusUsed)
	if start > 0 {
		query = query.Where("redeemed_time >= ?", start)
	}
	if end > 0 {
		query = query.Where("redeemed_time <= ?", end)
	}
	if err := query.Scan(&redeemed).Error; err != nil {
		return split, err
	}
	split.OnlineQuota = stat.OnlineInflowQuota
	split.OfflineQuota = stat.OfflineInflowQuota
	split.RedemptionQuota = redeemed
	// OutflowQuota 累加的是负数，退款口径取正 magnitude（与钱包页一致），CashQuota 再做减法。
	split.RefundQuota = -stat.OutflowQuota
	split.TestQuota = stat.TestQuotaTotal
	return split, nil
}

const quotaDataBackfillOption = "QuotaDataBackfillV2"

type backfillLogRow struct {
	Id        int
	UserId    int
	Username  string
	ModelName string
	CreatedAt int64
	Type      int
	Quota     int64
	Other     string
	UseGroup  string
	TokenId   int
	ChannelId int
}

type backfillOther struct {
	TaskId        string `json:"task_id"`
	OrgId         int    `json:"org_id"`
	BillingSource string `json:"billing_source"`
}

type backfillBucketKey struct {
	UserId    int
	OrgId     int
	Username  string
	ModelName string
	Hour      int64
	UseGroup  string
	TokenId   int
	ChannelId int
}

type backfillBucketPaid struct {
	Upstream int64
	OrgPaid  int64
}

// backfillQuotaDataPaidColumns 把历史日志已有的上游快照与企业池实付复制进
// quota_data.upstream_paid_quota / org_paid_quota，使运营工作台全时段口径包含改造前
// 的历史数据。只复制日志已记录的事实，绝不为未配置折扣的模型造成本。
// 幂等：按日志重算聚合后对匹配行 overwrite（非累加），重复运行收敛；option 标记 done 后跳过。
// 企业归属：中继日志 other.org_id 直取；任务日志回查 tasks.private_data（结算时才有企业上下文）。
// node_name 统一落 ''：历史日志不记节点，多节点部署会多出纯快照行，但各口径均为跨行 SUM，
// 总额不受影响（与一期上游回填一致）。
func backfillQuotaDataPaidColumns() error {
	var opt Option
	err := DB.Where(commonKeyCol+" = ?", quotaDataBackfillOption).First(&opt).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if opt.Value == "done" {
		return nil
	}
	var cutoff int64
	if strings.HasPrefix(opt.Value, "pending:") {
		cutoff, _ = strconv.ParseInt(strings.TrimPrefix(opt.Value, "pending:"), 10, 64)
	}
	if cutoff <= 0 {
		cutoff = common.GetTimestamp()
		opt = Option{Key: quotaDataBackfillOption, Value: fmt.Sprintf("pending:%d", cutoff)}
		if err := DB.Save(&opt).Error; err != nil {
			return err
		}
	}

	buckets := make(map[backfillBucketKey]backfillBucketPaid)
	lastId := 0
	for {
		var rows []backfillLogRow
		query := LOG_DB.Table("logs").
			Select("id, user_id, username, model_name, created_at, type, quota, other, "+logGroupCol+" AS use_group, token_id, channel_id").
			Where("type IN ?", []int{LogTypeConsume, LogTypeRefund}).
			Where("(other LIKE ? OR other LIKE ?)", `%"upstream_paid_quota"%`, `%"billing_source":"organization"%`).
			Where("COALESCE(cache_hit, "+commonFalseVal+") = "+commonFalseVal).
			Where("COALESCE(task_settle, "+commonFalseVal+") = "+commonFalseVal).
			Where("created_at < ?", cutoff)
		if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
			query = query.Order(clickHouseLogOrder("")).Limit(5000)
		} else {
			query = query.Where("id > ?", lastId).Order("id ASC").Limit(5000)
		}
		if err := query.Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		// 任务行（含预扣回填的消费行与退款行）的企业归属/提交小时桶回查 tasks：
		// 任务日志 other 不记 org_id，结算时才有企业上下文。
		others := make([]backfillOther, len(rows))
		upstreamPaid := make([]int64, len(rows))
		parsed := make([]bool, len(rows))
		taskIds := make([]string, 0)
		for i := range rows {
			if common.UnmarshalJsonStr(rows[i].Other, &others[i]) != nil {
				continue
			}
			otherMap, _ := common.StrToMap(rows[i].Other)
			NormalizeLogMoney(otherMap)
			if adminInfo, _ := otherMap["admin_info"].(map[string]interface{}); adminInfo != nil {
				upstreamPaid[i], _ = microFromJSONValue(adminInfo["upstream_paid_quota"])
			}
			parsed[i] = true
			if others[i].TaskId != "" {
				taskIds = append(taskIds, others[i].TaskId)
			}
		}
		type taskMeta struct {
			Hour  int64
			OrgId int
		}
		taskMetas := make(map[string]taskMeta)
		if len(taskIds) > 0 {
			var tasks []struct {
				TaskID      string
				SubmitTime  int64
				PrivateData TaskPrivateData
			}
			if err := DB.Table("tasks").Select("task_id, submit_time, private_data").Where("task_id IN ?", taskIds).Find(&tasks).Error; err == nil {
				for _, t := range tasks {
					taskMetas[t.TaskID] = taskMeta{
						Hour:  t.SubmitTime - (t.SubmitTime % 3600),
						OrgId: t.PrivateData.OrgId,
					}
				}
			}
		}
		for i := range rows {
			if !parsed[i] {
				continue
			}
			o := others[i]
			hour := rows[i].CreatedAt - (rows[i].CreatedAt % 3600)
			orgId := o.OrgId
			if meta, ok := taskMetas[o.TaskId]; ok {
				if rows[i].Type == LogTypeRefund {
					hour = meta.Hour
				}
				if meta.OrgId > 0 {
					orgId = meta.OrgId
				}
			}
			key := backfillBucketKey{
				UserId:    rows[i].UserId,
				OrgId:     orgId,
				Username:  rows[i].Username,
				ModelName: rows[i].ModelName,
				Hour:      hour,
				UseGroup:  rows[i].UseGroup,
				TokenId:   rows[i].TokenId,
				ChannelId: rows[i].ChannelId,
			}
			paid := buckets[key]
			paid.Upstream += upstreamPaid[i]
			if o.BillingSource == "organization" {
				// 日志 quota 存正 magnitude，退款行按类型取负（与实时写入路径一致）。
				if rows[i].Type == LogTypeRefund {
					paid.OrgPaid -= rows[i].Quota
				} else {
					paid.OrgPaid += rows[i].Quota
				}
			}
			buckets[key] = paid
			if rows[i].Id > lastId {
				lastId = rows[i].Id
			}
		}
		if len(rows) < 5000 {
			break
		}
	}

	for key, paid := range buckets {
		existing := &QuotaData{}
		err := DB.Table("quota_data").
			Where("user_id = ? and org_id = ? and username = ? and model_name = ? and created_at = ? and use_group = ? and token_id = ? and channel_id = ? and node_name = ''",
				key.UserId, key.OrgId, key.Username, key.ModelName, key.Hour, key.UseGroup, key.TokenId, key.ChannelId).
			First(existing).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if existing.Id > 0 {
			// overwrite（非累加）保证中断重跑收敛；只改快照列，不动资金列。
			if err := DB.Table("quota_data").Where("id = ?", existing.Id).
				Updates(map[string]interface{}{
					"upstream_paid_quota": paid.Upstream,
					"org_paid_quota":      paid.OrgPaid,
				}).Error; err != nil {
				return err
			}
		} else {
			row := &QuotaData{
				UserID:            key.UserId,
				OrgId:             key.OrgId,
				Username:          key.Username,
				ModelName:         key.ModelName,
				CreatedAt:         key.Hour,
				UseGroup:          key.UseGroup,
				TokenID:           key.TokenId,
				ChannelID:         key.ChannelId,
				NodeName:          "",
				UpstreamPaidQuota: paid.Upstream,
				OrgPaidQuota:      paid.OrgPaid,
			}
			if err := DB.Table("quota_data").Create(row).Error; err != nil {
				return err
			}
		}
	}

	opt = Option{Key: quotaDataBackfillOption, Value: "done"}
	return DB.Save(&opt).Error
}

const userUsedQuotaOrgCorrectionOption = "UserUsedQuotaOrgCorrectionV1"

// correctUserUsedQuotaOrgPaid 一次性修正历史 users.used_quota：改造前企业池实付被
// 错误累计进个人钱包用量（UpdateUserConsumption 只排除订阅），按 quota_data 全时段
// org_paid_quota 合计扣回，clamp 到 0。依赖回填先完成；DataExport 曾长期关闭的部署
// 无 quota_data 历史行，无法修正（注释口径）。历史 request_count 不修正（展示量）。
func correctUserUsedQuotaOrgPaid() error {
	var opt Option
	err := DB.Where(commonKeyCol+" = ?", userUsedQuotaOrgCorrectionOption).First(&opt).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if opt.Value == "done" {
		return nil
	}
	var rows []struct {
		UserID  int   `gorm:"column:user_id"`
		OrgPaid int64 `gorm:"column:org_paid"`
	}
	if err := DB.Table("quota_data").
		Select("user_id, COALESCE(SUM(org_paid_quota), 0) AS org_paid").
		Group("user_id").
		Having("COALESCE(SUM(org_paid_quota), 0) > 0").
		Find(&rows).Error; err != nil {
		return err
	}
	for i := 0; i < len(rows); i += 500 {
		end := i + 500
		if end > len(rows) {
			end = len(rows)
		}
		batch := rows[i:end]
		ids := make([]int, 0, len(batch))
		orgPaidByUser := make(map[int]int64, len(batch))
		for _, r := range batch {
			ids = append(ids, r.UserID)
			orgPaidByUser[r.UserID] = r.OrgPaid
		}
		var users []User
		if err := DB.Select("id, used_quota").Where("id IN ?", ids).Find(&users).Error; err != nil {
			return err
		}
		for _, u := range users {
			corrected := int64(u.UsedQuota) - orgPaidByUser[u.Id]
			if corrected < 0 {
				corrected = 0
			}
			if corrected == int64(u.UsedQuota) {
				continue
			}
			if err := DB.Model(&User{}).Where("id = ?", u.Id).Update("used_quota", corrected).Error; err != nil {
				return err
			}
		}
	}
	opt = Option{Key: userUsedQuotaOrgCorrectionOption, Value: "done"}
	return DB.Save(&opt).Error
}
