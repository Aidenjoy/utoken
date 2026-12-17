package model

import (
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// QuotaData 柱状图数据
type QuotaData struct {
	SubscriptionQuota int64  `json:"subscription_quota" gorm:"not null;default:0"`
	CouponQuota       int64  `json:"coupon_quota" gorm:"not null;default:0"`
	Id                int    `json:"id"`
	UserID            int    `json:"user_id" gorm:"index"`
	OrgId             int    `json:"org_id" gorm:"index;default:0"`
	Username          string `json:"username" gorm:"index:idx_qdt_model_user_name,priority:2;size:64;default:''"`
	ModelName         string `json:"model_name" gorm:"index:idx_qdt_model_user_name,priority:1;size:64;default:''"`
	CreatedAt         int64  `json:"created_at" gorm:"bigint;index:idx_qdt_created_at,priority:2"`
	UseGroup          string `json:"use_group" gorm:"index;size:64;default:''"`
	TokenID           int    `json:"token_id" gorm:"index;default:0"`
	ChannelID         int    `json:"channel_id" gorm:"index;default:0"`
	NodeName          string `json:"node_name" gorm:"index;size:64;default:''"`
	TokenUsed         int    `json:"token_used" gorm:"default:0"`
	Count             int    `json:"count" gorm:"default:0"`
	Quota             int64  `json:"quota" gorm:"default:0"`
	// CacheHits 是本聚合行里命中响应缓存的请求次数，CacheSavedQuota 是这些请求
	// “如果打上游本应消耗的额度”。缓存命中行 Quota=0，不计入 Quota/TokenUsed 之外的口径，
	// 因此命中率与节省额度必须单独成列，不能从 logs.other 的 JSON 里反查（三库方言不一致）。
	CacheHits       int   `json:"cache_hits" gorm:"default:0"`
	CacheSavedQuota int64 `json:"cache_saved_quota" gorm:"default:0"`
	// UpstreamPaidQuota 是本聚合行对应请求的上游实付快照合计（带符号，退款冲销为负）。
	// 与 CacheHits 同理单独成列：logs.other 的 JSON 无法跨三库统一 SUM，运营工作台靠它聚合上游成本。
	UpstreamPaidQuota int64 `json:"upstream_paid_quota" gorm:"not null;default:0"`
	// OrgPaidQuota 是本聚合行里由企业额度池实付的额度合计（带符号，退款冲销为负），
	// 由日志 other.billing_source=="organization" 判定。OrgId 只表示成员归属：
	// 企业池不足回落个人钱包的行 OrgId>0 但 OrgPaidQuota=0，个人口径靠
	// quota-coupon_quota-org_paid_quota 精确剔除池实付，绝不双计。
	OrgPaidQuota        int64 `json:"org_paid_quota" gorm:"not null;default:0"`
	CacheReadTokens     int64 `json:"cache_read_tokens" gorm:"default:0"`
	CacheCreationTokens int64 `json:"cache_creation_tokens" gorm:"default:0"`
}

type QuotaDataLogParams struct {
	SubscriptionQuota int64
	CouponQuota       int64
	UserID            int
	OrgId             int
	Username          string
	ModelName         string
	Quota             int64
	CreatedAt         int64
	TokenUsed         int
	UseGroup          string
	TokenID           int
	ChannelID         int
	NodeName          string
	// CacheHit 为 true 时本次请求命中响应缓存，计入 CacheHits 与 CacheSavedQuota
	CacheHit        bool
	CacheSavedQuota int64
	// Adjustment 为 true 表示异步任务差额结算/退款的修正行：只修正提交时刻
	// 小时桶上的额度与 token，不计请求次数（Count 为 0），Quota 可为负。
	Adjustment bool
	// UpstreamPaidQuota 已带符号（退款冲销为负）；缓存命中行恒 0。
	UpstreamPaidQuota int64
	// OrgPaidQuota 已带符号（退款冲销为负）：仅企业池实付（billing_source=organization）
	// 非 0；缓存命中行照记（池照样扣费）。
	OrgPaidQuota        int64
	CacheReadTokens     int64
	CacheCreationTokens int64
}

func UpdateQuotaData() {
	for {
		if common.DataExportEnabled {
			common.SysLog(common.LogText("updating dashboard data..."))
			SaveQuotaDataCache()
		}
		time.Sleep(time.Duration(common.DataExportInterval) * time.Minute)
	}
}

var CacheQuotaData = make(map[string]*QuotaData)
var CacheQuotaDataLock = sync.Mutex{}

func logQuotaDataCache(quotaData *QuotaData) {
	key := fmt.Sprintf("%d\x00%d\x00%s\x00%s\x00%d\x00%s\x00%d\x00%d\x00%s",
		quotaData.UserID,
		quotaData.OrgId,
		quotaData.Username,
		quotaData.ModelName,
		quotaData.CreatedAt,
		quotaData.UseGroup,
		quotaData.TokenID,
		quotaData.ChannelID,
		quotaData.NodeName,
	)
	count := quotaData.Count
	quota := quotaData.Quota
	tokenUsed := quotaData.TokenUsed
	cacheHits := quotaData.CacheHits
	cacheSavedQuota := quotaData.CacheSavedQuota
	cachedQuotaData, ok := CacheQuotaData[key]
	if ok {
		cachedQuotaData.Count += count
		cachedQuotaData.Quota += quota
		cachedQuotaData.SubscriptionQuota += quotaData.SubscriptionQuota
		cachedQuotaData.CouponQuota += quotaData.CouponQuota
		cachedQuotaData.TokenUsed += tokenUsed
		cachedQuotaData.CacheHits += cacheHits
		cachedQuotaData.CacheSavedQuota += cacheSavedQuota
		cachedQuotaData.UpstreamPaidQuota += quotaData.UpstreamPaidQuota
		cachedQuotaData.OrgPaidQuota += quotaData.OrgPaidQuota
		cachedQuotaData.CacheReadTokens += quotaData.CacheReadTokens
		cachedQuotaData.CacheCreationTokens += quotaData.CacheCreationTokens
		quotaData = cachedQuotaData
	}
	CacheQuotaData[key] = quotaData
}

func LogQuotaData(params QuotaDataLogParams) {
	// 只精确到小时
	createdAt := params.CreatedAt - (params.CreatedAt % 3600)
	cacheHits := 0
	if params.CacheHit {
		cacheHits = 1
	}
	count := 1
	if params.Adjustment {
		count = 0
	}
	quotaData := &QuotaData{
		UserID:              params.UserID,
		OrgId:               params.OrgId,
		Username:            params.Username,
		ModelName:           params.ModelName,
		CreatedAt:           createdAt,
		UseGroup:            params.UseGroup,
		TokenID:             params.TokenID,
		ChannelID:           params.ChannelID,
		NodeName:            params.NodeName,
		Count:               count,
		Quota:               params.Quota,
		SubscriptionQuota:   params.SubscriptionQuota,
		CouponQuota:         params.CouponQuota,
		TokenUsed:           params.TokenUsed,
		CacheHits:           cacheHits,
		CacheSavedQuota:     params.CacheSavedQuota,
		UpstreamPaidQuota:   params.UpstreamPaidQuota,
		OrgPaidQuota:        params.OrgPaidQuota,
		CacheReadTokens:     max(0, params.CacheReadTokens),
		CacheCreationTokens: max(0, params.CacheCreationTokens),
	}

	CacheQuotaDataLock.Lock()
	defer CacheQuotaDataLock.Unlock()
	logQuotaDataCache(quotaData)
}

func SaveQuotaDataCache() {
	CacheQuotaDataLock.Lock()
	defer CacheQuotaDataLock.Unlock()
	size := len(CacheQuotaData)
	// 如果缓存中有数据，就保存到数据库中
	// 1. 先查询数据库中是否有数据
	// 2. 如果有数据，就更新数据
	// 3. 如果没有数据，就插入数据
	for _, quotaData := range CacheQuotaData {
		quotaDataDB := &QuotaData{}
		DB.Table("quota_data").
			Where("user_id = ? and org_id = ? and username = ? and model_name = ? and created_at = ? and use_group = ? and token_id = ? and channel_id = ? and node_name = ?",
				quotaData.UserID, quotaData.OrgId, quotaData.Username, quotaData.ModelName, quotaData.CreatedAt, quotaData.UseGroup, quotaData.TokenID, quotaData.ChannelID, quotaData.NodeName).
			First(quotaDataDB)
		if quotaDataDB.Id > 0 {
			//quotaDataDB.Count += quotaData.Count
			//quotaDataDB.Quota += quotaData.Quota
			//DB.Table("quota_data").Save(quotaDataDB)
			increaseQuotaData(quotaData)
		} else {
			DB.Table("quota_data").Create(quotaData)
		}
	}
	CacheQuotaData = make(map[string]*QuotaData)
	common.SysLog(common.LogText("saved dashboard data, %d records", size))
}

func increaseQuotaData(quotaData *QuotaData) {
	err := DB.Table("quota_data").
		Where("user_id = ? and org_id = ? and username = ? and model_name = ? and created_at = ? and use_group = ? and token_id = ? and channel_id = ? and node_name = ?",
			quotaData.UserID, quotaData.OrgId, quotaData.Username, quotaData.ModelName, quotaData.CreatedAt, quotaData.UseGroup, quotaData.TokenID, quotaData.ChannelID, quotaData.NodeName).
		Updates(map[string]any{
			"count":                 gorm.Expr("count + ?", quotaData.Count),
			"quota":                 gorm.Expr("quota + ?", quotaData.Quota),
			"subscription_quota":    gorm.Expr("subscription_quota + ?", quotaData.SubscriptionQuota),
			"coupon_quota":          gorm.Expr("coupon_quota + ?", quotaData.CouponQuota),
			"token_used":            gorm.Expr("token_used + ?", quotaData.TokenUsed),
			"cache_hits":            gorm.Expr("cache_hits + ?", quotaData.CacheHits),
			"cache_saved_quota":     gorm.Expr("cache_saved_quota + ?", quotaData.CacheSavedQuota),
			"upstream_paid_quota":   gorm.Expr("upstream_paid_quota + ?", quotaData.UpstreamPaidQuota),
			"org_paid_quota":        gorm.Expr("org_paid_quota + ?", quotaData.OrgPaidQuota),
			"cache_read_tokens":     gorm.Expr("cache_read_tokens + ?", quotaData.CacheReadTokens),
			"cache_creation_tokens": gorm.Expr("cache_creation_tokens + ?", quotaData.CacheCreationTokens),
		}).Error
	if err != nil {
		common.SysLog(common.LogText("increaseQuotaData error: %s", err))
	}
}

func GetQuotaDataByUsername(username string, startTime int64, endTime int64, group string) (quotaData []*QuotaData, err error) {
	var quotaDatas []*QuotaData
	// 从quota_data表中查询数据
	query := DB.Table("quota_data").
		Select("user_id, username, model_name, created_at, sum(count) as count, sum(quota) as quota, sum(subscription_quota) as subscription_quota, sum(coupon_quota) as coupon_quota, sum(token_used) as token_used, sum(cache_read_tokens) as cache_read_tokens, sum(cache_creation_tokens) as cache_creation_tokens").
		Where("username = ? and created_at >= ? and created_at <= ?", username, startTime, endTime)
	if group != "" {
		query = query.Where("use_group = ?", group)
	}
	err = query.Group("user_id, username, model_name, created_at").Find(&quotaDatas).Error
	return quotaDatas, err
}

func GetQuotaDataByUserId(userId int, startTime int64, endTime int64) (quotaData []*QuotaData, err error) {
	var quotaDatas []*QuotaData
	// 从quota_data表中查询数据
	err = DB.Table("quota_data").
		Select("user_id, username, model_name, created_at, sum(count) as count, sum(quota) as quota, sum(subscription_quota) as subscription_quota, sum(coupon_quota) as coupon_quota, sum(token_used) as token_used, sum(cache_read_tokens) as cache_read_tokens, sum(cache_creation_tokens) as cache_creation_tokens").
		Where("user_id = ? and created_at >= ? and created_at <= ?", userId, startTime, endTime).
		Group("user_id, username, model_name, created_at").
		Find(&quotaDatas).Error
	return quotaDatas, err
}

// GetQuotaDataGroupByUser 按用户聚合用量数据；orgId > 0 时只统计该企业成员的用量。
func GetQuotaDataGroupByUser(startTime int64, endTime int64, orgId int) (quotaData []*QuotaData, err error) {
	var quotaDatas []*QuotaData
	query := DB.Table("quota_data").
		Select("username, created_at, sum(count) as count, sum(quota) as quota, sum(subscription_quota) as subscription_quota, sum(coupon_quota) as coupon_quota, sum(token_used) as token_used, sum(cache_read_tokens) as cache_read_tokens, sum(cache_creation_tokens) as cache_creation_tokens").
		Where("created_at >= ? and created_at <= ?", startTime, endTime)
	if orgId > 0 {
		query = query.Where("org_id = ?", orgId)
	}
	err = query.Group("username, created_at").Find(&quotaDatas).Error
	return quotaDatas, err
}

// SumQuotaDataUpstreamPaid 汇总渠道在 [start, end] 内的上游实付快照合计
// （quota 口径，带符号，与运营工作台上游成本同源）。供返利按消耗占比分摊：
// DataExportEnabled 关闭时 quota_data 无行，合计为 0，调用方据此跳过分摊。
func SumQuotaDataUpstreamPaid(channelId int, start int64, end int64) (int64, error) {
	var total sql.NullInt64
	err := DB.Table("quota_data").
		Where("channel_id = ? AND created_at >= ? AND created_at <= ?", channelId, start, end).
		Select("COALESCE(SUM(upstream_paid_quota), 0)").Scan(&total).Error
	if err != nil {
		return 0, err
	}
	return total.Int64, nil
}

// ApplyUpstreamPaidDelta 把「重新计算」产生的上游实付修正量落到聚合行。
// 匹配键与 LogQuotaData 同源（用户×模型×小时×分组×令牌×渠道，不含 org/node）；
// 同键多行（多节点拆分）时落在首行，保证桶总额一致。DB 无行时回退修正内存
// 缓存里尚未落库的同键聚合行（当前小时桶），两者都无则跳过（日志已清理且
// 聚合不存在）。返回修正的行数（0 或 1）。
func ApplyUpstreamPaidDelta(userID int, username, modelName string, createdAt int64, useGroup string, tokenID, channelID int, delta int64) (int, error) {
	if delta == 0 {
		return 0, nil
	}
	hour := createdAt - createdAt%3600
	var row QuotaData
	err := DB.Table("quota_data").
		Where("user_id = ? AND username = ? AND model_name = ? AND created_at = ? AND use_group = ? AND token_id = ? AND channel_id = ?",
			userID, username, modelName, hour, useGroup, tokenID, channelID).
		Order("id").Select("id").First(&row).Error
	if err == nil {
		res := DB.Table("quota_data").Where("id = ?", row.Id).
			Update("upstream_paid_quota", gorm.Expr("upstream_paid_quota + ?", delta))
		return int(res.RowsAffected), res.Error
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, err
	}
	CacheQuotaDataLock.Lock()
	defer CacheQuotaDataLock.Unlock()
	for _, cached := range CacheQuotaData {
		if cached.UserID == userID && cached.Username == username && cached.ModelName == modelName &&
			cached.CreatedAt == hour && cached.UseGroup == useGroup && cached.TokenID == tokenID && cached.ChannelID == channelID {
			cached.UpstreamPaidQuota += delta
			return 1, nil
		}
	}
	return 0, nil
}

func GetAllQuotaDates(startTime int64, endTime int64, username string, group string) (quotaData []*QuotaData, err error) {
	if username != "" {
		return GetQuotaDataByUsername(username, startTime, endTime, group)
	}
	var quotaDatas []*QuotaData
	query := DB.Table("quota_data").Select("model_name, sum(count) as count, sum(quota) as quota, sum(subscription_quota) as subscription_quota, sum(coupon_quota) as coupon_quota, sum(token_used) as token_used, sum(cache_read_tokens) as cache_read_tokens, sum(cache_creation_tokens) as cache_creation_tokens, created_at").Where("created_at >= ? and created_at <= ?", startTime, endTime)
	if group != "" {
		query = query.Where("use_group = ?", group)
	}
	err = query.Group("model_name, created_at").Find(&quotaDatas).Error
	return quotaDatas, err
}
