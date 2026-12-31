package model

import (
	"fmt"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"

	"gorm.io/gorm"
)

// 渠道账单中心：与上游对账的用量聚合查询模型。
//
// 口径（见 Log.UpstreamPromptTokens/TaskSettle/CacheHit 注释）：
//   - 聚合只计 consume 且非 settle 行：每个上游交互恰好一行——普通 relay 请求
//     一条 consume；异步任务的预扣行（成功时回填为上游真实用量）计入，差额结算
//     行（task_settle）与整单退款行都排除，避免同一任务 tokens 双计。这与既有
//     下游账单 total_tokens 只统计 consume 行的约定一致（见 model/billing.go）。
//     失败任务的预扣行从不回填（backfill 仅成功路径），tokens 保持 0，净额自然为 0。
//   - 排除缓存命中回放（cache_hit）：不打上游、quota=0；
//   - tokens 用上游真实值：upstream 列非 0 优先，为 0 回退计费 tokens 列
//     （历史数据与无费率缩放链路两者一致）；
//   - 费用是估算值：按渠道级上游合同费率卡（channels.upstream_prices）计算，
//     与售价（模型广场价）严格分离；未配置价格的行费用为 0 且显式标记，
//     不静默按 $0 漏计。
//   - 明细视图（GetChannelBillingDetails）另含退款/结算行供审计追溯，其
//     tokens 展示走 Log.UpstreamTokenUsage（结算行显示 0，表示不计入对账）。

// channelBillingRowCap 聚合结果（日期×渠道×模型×测试期桶）行数上限。
// 聚合在 SQL 侧 GROUP BY 完成，传回行数只随桶数增长、与原始日志行数无关；
// 上限仅防异常脏数据撑爆内存，超限报错提示缩小范围，不静默截断导致对不上账。
const channelBillingRowCap = 100000

// ChannelBillingFilter 渠道账单查询条件。ChannelIds 为空表示全部渠道；
// ModelNames 为空表示全部模型（非空时精确匹配 IN 列表）；ModelType 为空表示
// 全部类型，取值 text/image/video，分类口径见 channelBillingVideoPatterns /
// channelBillingImagePatterns；FundingSources 为空表示全部资金来源（非空时按
// logs.funding_source 真列精确筛选，取值见 IsFundingSource）。
type ChannelBillingFilter struct {
	ChannelIds     []int
	ModelNames     []string
	ModelType      string
	FundingSources []string
	Start          int64
	End            int64
}

// 模型类型分类口径与前端 web/default/src/lib/model-category.ts（价格页与本页
// 共用同一套分类）保持一致：模式均为纯子串、视频优先于图片。修改时必须两处
// 同步，否则同一模型在价格页与渠道账单会落进不同类型。
var (
	channelBillingVideoPatterns = channelVideoModelKeywords
	channelBillingImagePatterns = []string{"seedream", "dall-e", "gpt-image", "cogview", "flux", "imagen", "stable-diffusion", "sdxl", "kolors", "qwen-image", "hunyuan-image", "step-1x", "ideogram", "recraft", "t2i", "image"}
)

// IsChannelBillingModelType 校验 model_type 查询参数取值。
func IsChannelBillingModelType(value string) bool {
	switch value {
	case "text", "image", "video":
		return true
	}
	return false
}

// IsChannelBillingFundingSource 校验 funding_source 查询参数取值（枚举唯一出口在
// model/wallet_funding.go，这里只做渠道账单入口的别名转发）。
func IsChannelBillingFundingSource(value string) bool {
	return IsFundingSource(value)
}

// likeAnyCondition 拼大小写不敏感的子串 OR 条件：LOWER(col) LIKE ? OR …。
// 模式均为不含 %/_ 的小写字面量，无需 ESCAPE；LOWER 与 LIKE 在三库及
// ClickHouse 都可用（Postgres 的 LIKE 区分大小写，故两侧统一 LOWER）。
func likeAnyCondition(column string, patterns []string) (string, []any) {
	conds := make([]string, 0, len(patterns))
	args := make([]any, 0, len(patterns))
	for _, pattern := range patterns {
		conds = append(conds, "LOWER("+column+") LIKE ?")
		args = append(args, "%"+pattern+"%")
	}
	return "(" + strings.Join(conds, " OR ") + ")", args
}

// applyChannelBillingModelType 按前端 getModelCategory 的优先级收窄模型类型：
// video 命中视频模式；image 命中图片模式但排除视频模式（如 seedance-image 归
// 视频）；text 两者都排除。空类型不加条件。
func applyChannelBillingModelType(tx *gorm.DB, modelType string) *gorm.DB {
	videoCond, videoArgs := likeAnyCondition("model_name", channelBillingVideoPatterns)
	videoCond = "(" + videoCond + " OR LOWER(model_name) = ?)"
	videoArgs = append(videoArgs, constant.Magi25Model)
	imageCond, imageArgs := likeAnyCondition("model_name", channelBillingImagePatterns)
	switch modelType {
	case "video":
		return tx.Where(videoCond, videoArgs...)
	case "image":
		return tx.Where(imageCond, imageArgs...).Where("NOT "+videoCond, videoArgs...)
	case "text":
		return tx.Where("NOT "+videoCond, videoArgs...).Where("NOT "+imageCond, imageArgs...)
	}
	return tx
}

// ChannelBillingRecord 按「日期 × 渠道 × 模型」聚合的一行。
// Date 为当日 UTC 零点时间戳：time.Truncate(24h) 按绝对时间对齐到 UTC 午夜，
// 与服务器/浏览器时区无关。前端与 CSV 导出都必须按 UTC 格式化该字段，
// 否则负时区偏移下会显示成前一天，与分桶口径不一致。
type ChannelBillingRecord struct {
	Date             int64  `json:"date"`
	ChannelId        int    `json:"channel_id"`
	ChannelName      string `json:"channel_name"`
	ModelName        string `json:"model_name"`
	RequestCount     int64  `json:"request_count"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	TotalTokens      int64  `json:"total_tokens"`
	// EstimatedCostQuota 为按渠道费率卡估算的正式（转商用后）上游成本（quota 口径）。
	// 未配置该渠道价格时为 0 且 PriceConfigured=false，前端据此区分
	// 「估算为 0」与「无法估算」，成本估算永远只是参考、token 才是对账主体。
	EstimatedCostQuota int `json:"estimated_cost_quota"`
	// TrialCostQuota 为测试期免费成本：行时间早于渠道转正截点（额度模式实际
	// 转正时刻/时间模式配置时刻）的成本。展示按时间近似，边界请求的精确拆分
	// 以渠道持久计数器为准（upstream_trial_cost/upstream_paid_cost）。
	TrialCostQuota  int  `json:"trial_cost_quota"`
	PriceConfigured bool `json:"price_configured"`
}

// ChannelBillingStat 筛选范围内的汇总。
type ChannelBillingStat struct {
	RequestCount      int64 `json:"request_count"`
	TotalTokens       int64 `json:"total_tokens"`
	PromptTokens      int64 `json:"prompt_tokens"`
	CompletionTokens  int64 `json:"completion_tokens"`
	EstimatedCost     int64 `json:"estimated_cost_quota"`
	TrialCost         int64 `json:"trial_cost_quota"`
	ChannelCount      int   `json:"channel_count"`
	PricedChannelCnt  int   `json:"priced_channel_count"`
	UnpricedRecordCnt int64 `json:"unpriced_record_count"`
}

// channelBillingBucket SQL 侧按「UTC 天 × 渠道 × 模型 × 测试期标记」GROUP BY
// 的聚合行。天级分桶用 created_at - created_at % 86400（整数取模在 SQLite/
// MySQL/PostgreSQL/ClickHouse 通用，避免各自的日期函数差异，且与 Go 侧
// time.Truncate(24h) 的绝对时间对齐一致）；tokens 的 upstream 回退在 SUM 内
// 用 CASE 完成。行已按「consume 且非 settle」过滤，无需再判类型。
type channelBillingBucket struct {
	Date             int64  `gorm:"column:bucket_day"`
	ChannelId        int    `gorm:"column:channel_id"`
	ModelName        string `gorm:"column:model_name"`
	Trial            int    `gorm:"column:is_trial"`
	RequestCount     int64  `gorm:"column:request_count"`
	PromptTokens     int64  `gorm:"column:prompt_tokens"`
	CompletionTokens int64  `gorm:"column:completion_tokens"`
}

// channelBillingBaseQuery 构造对账行公共过滤：真实渠道、排除缓存命中、渠道/模型/类型/时间。
// cache_hit 为新增列，存量行是 NULL，用 COALESCE 兼容三库。
// recordsOnly=true 时额外限定「consume 且非 task_settle」（聚合口径）；
// false 时纳入 consume+refund 全部行（明细审计视图）。
func channelBillingBaseQuery(filter ChannelBillingFilter, recordsOnly bool) *gorm.DB {
	tx := LOG_DB.Model(&Log{}).
		Where("channel_id > 0").
		Where("COALESCE(cache_hit, " + commonFalseVal + ") = " + commonFalseVal)
	if recordsOnly {
		tx = tx.Where("type = ?", LogTypeConsume).
			Where("COALESCE(task_settle, " + commonFalseVal + ") = " + commonFalseVal)
	} else {
		tx = tx.Where("type IN ?", []int{LogTypeConsume, LogTypeRefund})
	}
	if len(filter.ChannelIds) > 0 {
		tx = tx.Where("channel_id IN ?", filter.ChannelIds)
	}
	if len(filter.ModelNames) > 0 {
		tx = tx.Where("model_name IN ?", filter.ModelNames)
	}
	// 资金来源筛选只读真列（金额口径不变）：历史未清洗行 funding_source 为空，
	// 不参与筛选，如实反映「该来源仅统计已标记行」。
	if len(filter.FundingSources) > 0 {
		tx = tx.Where("COALESCE(funding_source, '') IN ?", filter.FundingSources)
	}
	tx = applyChannelBillingModelType(tx, filter.ModelType)
	if filter.Start != 0 {
		tx = tx.Where("created_at >= ?", filter.Start)
	}
	if filter.End != 0 {
		tx = tx.Where("created_at <= ?", filter.End)
	}
	return tx
}

// channelBillingTokenExpr 上游真实 tokens 的 SQL 口径：
// upstream 列非 0 优先，否则回退计费列（结算行已在 WHERE 过滤，此处无需再判）。
func channelBillingTokenExpr(column, upstreamColumn string) string {
	return fmt.Sprintf(
		"CASE WHEN COALESCE(%s, 0) > 0 THEN %s ELSE COALESCE(%s, 0) END",
		upstreamColumn, upstreamColumn, column)
}

// fetchChannelBillingBuckets 在 SQL 侧完成聚合：原始日志行不再进入 Go 内存，
// 超大时间范围也只传回有限桶行。测试期标记按渠道转正截点在 CASE 内判定，
// 截点来自 channels 表内部数据，直接内联为整数字面量（无用户输入，无注入面）。
func fetchChannelBillingBuckets(filter ChannelBillingFilter) ([]channelBillingBucket, error) {
	cutoffs, err := channelBillingTrialCutoffs(filter.ChannelIds)
	if err != nil {
		return nil, err
	}
	trialIds := make([]int, 0, len(cutoffs))
	for id, cutoff := range cutoffs {
		if cutoff > 0 {
			trialIds = append(trialIds, id)
		}
	}
	sort.Ints(trialIds)
	trialExpr := "0"
	if len(trialIds) > 0 {
		conds := make([]string, 0, len(trialIds))
		for _, id := range trialIds {
			conds = append(conds, fmt.Sprintf("(channel_id = %d AND created_at < %d)", id, cutoffs[id]))
		}
		trialExpr = "CASE WHEN " + strings.Join(conds, " OR ") + " THEN 1 ELSE 0 END"
	}
	dayExpr := "created_at - (created_at % 86400)"
	// 无测试期渠道时 is_trial 恒为常量 0，不入 GROUP BY：SQLite 会把分组项
	// 里的整数字面量解释为列序号（GROUP BY 0 越界报错）。
	groupExpr := dayExpr + ", channel_id, model_name"
	if len(trialIds) > 0 {
		groupExpr += ", " + trialExpr
	}
	var buckets []channelBillingBucket
	err = channelBillingBaseQuery(filter, true).Select(
		dayExpr + " AS bucket_day, channel_id, model_name, " + trialExpr + " AS is_trial, " +
			"COUNT(*) AS request_count, " +
			"SUM(" + channelBillingTokenExpr("prompt_tokens", "upstream_prompt_tokens") + ") AS prompt_tokens, " +
			"SUM(" + channelBillingTokenExpr("completion_tokens", "upstream_completion_tokens") + ") AS completion_tokens",
	).Group(groupExpr).
		Limit(channelBillingRowCap + 1).Find(&buckets).Error
	if err != nil {
		return nil, err
	}
	if len(buckets) > channelBillingRowCap {
		return nil, fmt.Errorf("查询范围过大（聚合 %d 行，上限 %d），请缩小时间范围或指定渠道", len(buckets), channelBillingRowCap)
	}
	return buckets, nil
}

// GetChannelBillingRecords 返回「日期 × 渠道 × 模型」聚合行与汇总，
// 并按渠道费率卡估算成本、按渠道转正截点拆分测试期免费成本与正式成本。
// 聚合在 SQL 侧完成（见 fetchChannelBillingBuckets），Go 侧只合并测试期/
// 正式两个子桶并估算成本。排序：日期倒序、渠道升序、模型升序（稳定输出）。
func GetChannelBillingRecords(filter ChannelBillingFilter) (records []ChannelBillingRecord, stat ChannelBillingStat, err error) {
	buckets, err := fetchChannelBillingBuckets(filter)
	if err != nil {
		return nil, stat, err
	}
	type bucketKey struct {
		Day       int64
		ChannelId int
		ModelName string
	}
	merged := make(map[bucketKey]*ChannelBillingRecord)
	channelSet := make(map[int]bool)
	type bucketCost struct {
		trialUSD float64
		paidUSD  float64
		priced   bool
	}
	costs := make(map[bucketKey]*bucketCost)
	pricedChannels := make(map[int]bool)
	priceCache := make(map[int]ChannelUpstreamPrices)
	for _, bucket := range buckets {
		key := bucketKey{Day: bucket.Date, ChannelId: bucket.ChannelId, ModelName: bucket.ModelName}
		record, ok := merged[key]
		if !ok {
			record = &ChannelBillingRecord{Date: bucket.Date, ChannelId: bucket.ChannelId, ModelName: bucket.ModelName}
			merged[key] = record
		}
		record.RequestCount += bucket.RequestCount
		record.PromptTokens += bucket.PromptTokens
		record.CompletionTokens += bucket.CompletionTokens
		record.TotalTokens += bucket.PromptTokens + bucket.CompletionTokens
		channelSet[bucket.ChannelId] = true
		stat.RequestCount += bucket.RequestCount
		stat.PromptTokens += bucket.PromptTokens
		stat.CompletionTokens += bucket.CompletionTokens
		stat.TotalTokens += bucket.PromptTokens + bucket.CompletionTokens

		// 成本估算：单价在渠道×模型内恒定，桶级 tokens 合计乘单价与逐行累加
		// 等价（浮点累加后每桶一次饱和转换，避免逐桶截断损失精度）；
		// 测试期/正式按 SQL 侧截点标记分桶。
		prices, ok := priceCache[bucket.ChannelId]
		if !ok {
			if prices, err = GetChannelUpstreamPricesRaw(bucket.ChannelId); err != nil {
				return nil, stat, err
			}
			priceCache[bucket.ChannelId] = prices
		}
		if len(prices) == 0 {
			continue
		}
		pricedChannels[bucket.ChannelId] = true
		price, ok := prices[bucket.ModelName]
		if !ok {
			continue
		}
		cost, ok := costs[key]
		if !ok {
			cost = &bucketCost{}
			costs[key] = cost
		}
		cost.priced = true
		usd := float64(bucket.PromptTokens)/1e6*price.Input + float64(bucket.CompletionTokens)/1e6*price.Output
		if bucket.Trial == 1 {
			cost.trialUSD += usd
		} else {
			cost.paidUSD += usd
		}
	}

	records = make([]ChannelBillingRecord, 0, len(merged))
	for key, record := range merged {
		if cost, ok := costs[key]; ok {
			record.PriceConfigured = cost.priced
			record.EstimatedCostQuota = common.QuotaFromFloat(cost.paidUSD * common.QuotaPerUnit)
			record.TrialCostQuota = common.QuotaFromFloat(cost.trialUSD * common.QuotaPerUnit)
		}
		records = append(records, *record)
	}
	sort.Slice(records, func(i, j int) bool {
		if records[i].Date != records[j].Date {
			return records[i].Date > records[j].Date
		}
		if records[i].ChannelId != records[j].ChannelId {
			return records[i].ChannelId < records[j].ChannelId
		}
		return records[i].ModelName < records[j].ModelName
	})

	if err := attachChannelBillingNames(records); err != nil {
		return nil, stat, err
	}
	stat.ChannelCount = len(channelSet)
	stat.PricedChannelCnt = len(pricedChannels)
	for _, record := range records {
		stat.EstimatedCost += int64(record.EstimatedCostQuota)
		stat.TrialCost += int64(record.TrialCostQuota)
		if !record.PriceConfigured {
			stat.UnpricedRecordCnt++
		}
	}
	return records, stat, nil
}

// attachChannelBillingNames 回填渠道名（渠道数量有限，直接查表，不走缓存）。
func attachChannelBillingNames(records []ChannelBillingRecord) error {
	if len(records) == 0 {
		return nil
	}
	ids := make([]int, 0, len(records))
	seen := make(map[int]bool)
	for _, record := range records {
		if !seen[record.ChannelId] {
			seen[record.ChannelId] = true
			ids = append(ids, record.ChannelId)
		}
	}
	type channelRow struct {
		Id   int    `gorm:"column:id"`
		Name string `gorm:"column:name"`
	}
	var channels []channelRow
	if err := DB.Table("channels").Select("id, name").Where("id IN ?", ids).Find(&channels).Error; err != nil {
		return err
	}
	nameById := make(map[int]string, len(channels))
	for _, channel := range channels {
		nameById[channel.Id] = channel.Name
	}
	for i := range records {
		records[i].ChannelName = nameById[records[i].ChannelId]
	}
	return nil
}

// GetChannelBillingDetails 分页查询对账明细日志（consume+refund 全部行，供审计追溯），
// 并回填渠道名。行内 tokens 的前端展示用 Log.UpstreamTokenUsage 同一口径
// （结算行显示 0，表示不计入对账；退款行显示被退的上游用量）。
func GetChannelBillingDetails(filter ChannelBillingFilter, pageInfo *common.PageInfo) (logs []*Log, total int64, err error) {
	tx := channelBillingBaseQuery(filter, false)
	if err = tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	order := "created_at desc, id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("")
	}
	if err = tx.Order(order).Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&logs).Error; err != nil {
		return nil, 0, err
	}
	if len(logs) == 0 {
		return logs, total, nil
	}
	ids := make([]int, 0, len(logs))
	seen := make(map[int]bool)
	for _, log := range logs {
		if !seen[log.ChannelId] {
			seen[log.ChannelId] = true
			ids = append(ids, log.ChannelId)
		}
	}
	type channelRow struct {
		Id   int    `gorm:"column:id"`
		Name string `gorm:"column:name"`
	}
	var channels []channelRow
	if err = DB.Table("channels").Select("id, name").Where("id IN ?", ids).Find(&channels).Error; err != nil {
		return nil, 0, err
	}
	nameById := make(map[int]string, len(channels))
	for _, channel := range channels {
		nameById[channel.Id] = channel.Name
	}
	for _, log := range logs {
		log.ChannelName = nameById[log.ChannelId]
	}
	return logs, total, nil
}

// channelBillingModelOptionCap 模型下拉选项上限：distinct 模型名本身有限，
// 上限只是防止异常脏数据把下拉撑到不可用。
const channelBillingModelOptionCap = 2000

// GetChannelBillingModelOptions 返回日志中出现过的去重模型名（升序），
// 供渠道账单的模型多选下拉使用；包含已下线模型，保证历史对账仍可选到。
func GetChannelBillingModelOptions() ([]string, error) {
	var models []string
	err := LOG_DB.Model(&Log{}).
		Where("model_name != ''").
		Distinct("model_name").
		Order("model_name").
		Limit(channelBillingModelOptionCap).
		Pluck("model_name", &models).Error
	if err != nil {
		return nil, err
	}
	return models, nil
}

// GetChannelBillingDetailsAll 导出用：不分页拉取明细（带上限保护）。
func GetChannelBillingDetailsAll(filter ChannelBillingFilter) (logs []*Log, err error) {
	pageInfo := &common.PageInfo{}
	pageInfo.Page = 1
	pageInfo.PageSize = channelBillingRowCap
	logs, _, err = GetChannelBillingDetails(filter, pageInfo)
	return logs, err
}
