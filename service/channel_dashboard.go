package service

import (
	"fmt"
	"sort"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
)

// 渠道看板组装：口径唯一出口在 model/channel_dashboard.go（实收=SUM(quota)、
// 上游实付=SUM(upstream_paid_quota)、利润=实收−上游实付），本层只做环比窗口、
// 趋势分桶与渠道信息回填，不重复实现金额算法。
// 查询保护：复用工作台 5 分钟 TTL 缓存 + singleflight，各维度封顶。

const (
	channelDashboardChannelCap  = 500
	channelDashboardModelCap    = 500
	channelDashboardUserCap     = 500
	channelDashboardDailyCap    = 1000
	channelDashboardTrendDayCap = 4000
	// 趋势自动粒度阈值：≤31 天按天，≤180 天按周（UTC 周一对齐），更长按自然月。
	channelDashboardWeekSpanDays  = 31
	channelDashboardMonthSpanDays = 180
)

// channelDashboardMetrics 聚合行 → DTO（利润经唯一出口 ChannelDashboardProfit）。
// TestQuota 仅透传拆分维度，不参与利润计算（实收口径不变）。
func channelDashboardMetrics(row model.ChannelDashboardMetricsRow) dto.ChannelDashboardMetrics {
	return dto.ChannelDashboardMetrics{
		RevenueQuota:      row.RevenueQuota,
		UpstreamPaidQuota: row.UpstreamPaidQuota,
		Profit:            model.ChannelDashboardProfit(row.RevenueQuota, row.UpstreamPaidQuota),
		RequestCount:      row.RequestCount,
		TokenUsed:         row.TokenUsed,
		TestQuota:         row.TestQuota,
	}
}

// channelDashboardPrevRange 上一等长半开窗口 [start-duration, start)。
// 仅当 start/end 均有界且 end>start 时可计算环比；prevStart 早于纪元时 clamp 到 0（上期不完整）。
func channelDashboardPrevRange(start, end int64) (prevStart, prevEnd int64, ok bool) {
	if start <= 0 || end <= start {
		return 0, 0, false
	}
	duration := end - start
	prevStart = start - duration
	if prevStart < 0 {
		prevStart = 0
	}
	return prevStart, start, true
}

// channelDashboardGranularity 按跨度天数选趋势粒度。
func channelDashboardGranularity(spanDays int64) string {
	if spanDays <= channelDashboardWeekSpanDays {
		return "day"
	}
	if spanDays <= channelDashboardMonthSpanDays {
		return "week"
	}
	return "month"
}

// channelDashboardSpanDays 范围跨度天数（end 为开边界，不足一天按一天计）；
// 无界范围用日桶首尾推算，无数据按 1 天。
func channelDashboardSpanDays(start, end int64, daily []model.ChannelDashboardDailyRow) int64 {
	if start > 0 && end > start {
		return (end - start + 86399) / 86400
	}
	if len(daily) == 0 {
		return 1
	}
	return (daily[len(daily)-1].Day-daily[0].Day)/86400 + 1
}

// channelDashboardBucketStart 天桶（UTC 午夜）→ 周/月桶起点。
// 周对齐 UTC 周一，月对齐 UTC 月首；在 Go 侧对日桶再聚合，避免三库日期函数方言。
func channelDashboardBucketStart(day int64, granularity string) int64 {
	if granularity == "day" {
		return day
	}
	t := time.Unix(day, 0).UTC()
	if granularity == "week" {
		offset := (int(t.Weekday()) + 6) % 7
		return day - int64(offset)*86400
	}
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC).Unix()
}

// bucketChannelDashboardTrend 日桶行 → 趋势点（按粒度再聚合，桶升序）。
func bucketChannelDashboardTrend(daily []model.ChannelDashboardDailyRow, granularity string) []dto.ChannelDashboardTrendPoint {
	merged := make(map[int64]model.ChannelDashboardMetricsRow, len(daily))
	for _, row := range daily {
		bucket := channelDashboardBucketStart(row.Day, granularity)
		acc := merged[bucket]
		acc.RevenueQuota += row.RevenueQuota
		acc.UpstreamPaidQuota += row.UpstreamPaidQuota
		acc.RequestCount += row.RequestCount
		acc.TokenUsed += row.TokenUsed
		acc.TestQuota += row.TestQuota
		merged[bucket] = acc
	}
	points := make([]dto.ChannelDashboardTrendPoint, 0, len(merged))
	for bucket, acc := range merged {
		points = append(points, dto.ChannelDashboardTrendPoint{
			Bucket:                  bucket,
			ChannelDashboardMetrics: channelDashboardMetrics(acc),
		})
	}
	sort.Slice(points, func(i, j int) bool { return points[i].Bucket < points[j].Bucket })
	return points
}

// GetChannelDashboardOverview 核心指标卡（本期+上期）与收入/成本/利润趋势。
// 时间为半开区间 [start, end)；channelIDs 为空表示全部渠道（controller 已去重排序）。
func GetChannelDashboardOverview(start, end int64, channelIDs []int) (*dto.ChannelDashboardOverview, error) {
	key := fmt.Sprintf("channel-dashboard:overview:%d:%d:%v", start, end, channelIDs)
	v, err := workbenchCached(key, func() (any, error) {
		return buildChannelDashboardOverview(start, end, channelIDs)
	})
	if err != nil {
		return nil, err
	}
	return v.(*dto.ChannelDashboardOverview), nil
}

func buildChannelDashboardOverview(start, end int64, channelIDs []int) (*dto.ChannelDashboardOverview, error) {
	f := model.WorkbenchFilter{Start: start, End: end, EndExclusive: true, ChannelIDs: channelIDs}
	current, err := model.GetChannelDashboardTotals(f)
	if err != nil {
		return nil, err
	}
	data := &dto.ChannelDashboardOverview{
		Current:           channelDashboardMetrics(current),
		DataExportEnabled: common.DataExportEnabled,
		Start:             start,
		End:               end,
	}
	if prevStart, prevEnd, ok := channelDashboardPrevRange(start, end); ok {
		previous, err := model.GetChannelDashboardTotals(model.WorkbenchFilter{
			Start: prevStart, End: prevEnd, EndExclusive: true, ChannelIDs: channelIDs,
		})
		if err != nil {
			return nil, err
		}
		metrics := channelDashboardMetrics(previous)
		data.Previous = &metrics
	}
	daily, err := model.GetChannelDashboardDaily(f)
	if err != nil {
		return nil, err
	}
	if len(daily) > channelDashboardTrendDayCap {
		daily = daily[len(daily)-channelDashboardTrendDayCap:]
		data.TrendTruncated = true
	}
	granularity := channelDashboardGranularity(channelDashboardSpanDays(start, end, daily))
	data.Granularity = granularity
	data.Trend = bucketChannelDashboardTrend(daily, granularity)
	return data, nil
}

// GetChannelDashboardChannels 渠道明细表（名称/类型 + 核心指标），前端排序分页。
// 时间为半开区间 [start, end)；channelIDs 为空表示全部渠道。
func GetChannelDashboardChannels(start, end int64, channelIDs []int) (*dto.ChannelDashboardChannels, error) {
	key := fmt.Sprintf("channel-dashboard:channels:%d:%d:%v", start, end, channelIDs)
	v, err := workbenchCached(key, func() (any, error) {
		return buildChannelDashboardChannels(start, end, channelIDs)
	})
	if err != nil {
		return nil, err
	}
	return v.(*dto.ChannelDashboardChannels), nil
}

func buildChannelDashboardChannels(start, end int64, channelIDs []int) (*dto.ChannelDashboardChannels, error) {
	rows, err := model.GetChannelDashboardByChannel(model.WorkbenchFilter{
		Start: start, End: end, EndExclusive: true, ChannelIDs: channelIDs,
	})
	if err != nil {
		return nil, err
	}
	ids := make([]int, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ChannelID)
	}
	briefs, err := model.GetChannelDashboardChannelBriefs(ids)
	if err != nil {
		return nil, err
	}
	dtoRows := make([]dto.ChannelDashboardChannelRow, 0, len(rows))
	for _, row := range rows {
		brief := briefs[row.ChannelID]
		name := brief.Name
		if name == "" {
			name = fmt.Sprintf("#%d", row.ChannelID)
		}
		dtoRows = append(dtoRows, dto.ChannelDashboardChannelRow{
			ChannelID:               row.ChannelID,
			ChannelName:             name,
			ChannelType:             brief.Type,
			ChannelDashboardMetrics: channelDashboardMetrics(row.ChannelDashboardMetricsRow),
		})
	}
	sort.Slice(dtoRows, func(i, j int) bool {
		if dtoRows[i].RevenueQuota != dtoRows[j].RevenueQuota {
			return dtoRows[i].RevenueQuota > dtoRows[j].RevenueQuota
		}
		return dtoRows[i].ChannelID < dtoRows[j].ChannelID
	})
	total := len(dtoRows)
	if len(dtoRows) > channelDashboardChannelCap {
		dtoRows = dtoRows[:channelDashboardChannelCap]
	}
	return &dto.ChannelDashboardChannels{
		Rows: dtoRows, Total: total,
		DataExportEnabled: common.DataExportEnabled, Start: start, End: end,
	}, nil
}

// GetChannelDashboardChannelDetail 渠道下钻：按模型 + 按用户 + 按天三张小表（前端分页）。
// 时间为半开区间 [start, end)，与总览/明细表口径一致。
func GetChannelDashboardChannelDetail(channelID int, start, end int64) (*dto.ChannelDashboardChannelDetail, error) {
	key := fmt.Sprintf("channel-dashboard:detail:%d:%d:%d", channelID, start, end)
	v, err := workbenchCached(key, func() (any, error) {
		return buildChannelDashboardChannelDetail(channelID, start, end)
	})
	if err != nil {
		return nil, err
	}
	return v.(*dto.ChannelDashboardChannelDetail), nil
}

func buildChannelDashboardChannelDetail(channelID int, start, end int64) (*dto.ChannelDashboardChannelDetail, error) {
	if channelID <= 0 {
		return nil, fmt.Errorf("invalid channel id: %d", channelID)
	}
	f := model.WorkbenchFilter{Start: start, End: end, EndExclusive: true, ChannelID: channelID}
	modelRows, err := model.GetChannelDashboardChannelModels(f)
	if err != nil {
		return nil, err
	}
	userRows, err := model.GetChannelDashboardChannelUsers(f)
	if err != nil {
		return nil, err
	}
	dailyRows, err := model.GetChannelDashboardDaily(f)
	if err != nil {
		return nil, err
	}
	briefs, err := model.GetChannelDashboardChannelBriefs([]int{channelID})
	if err != nil {
		return nil, err
	}
	name := briefs[channelID].Name
	if name == "" {
		name = fmt.Sprintf("#%d", channelID)
	}

	models := make([]dto.ChannelDashboardModelRow, 0, len(modelRows))
	for _, row := range modelRows {
		models = append(models, dto.ChannelDashboardModelRow{
			ModelName:               row.ModelName,
			ChannelDashboardMetrics: channelDashboardMetrics(row.ChannelDashboardMetricsRow),
		})
	}
	sort.Slice(models, func(i, j int) bool {
		if models[i].RevenueQuota != models[j].RevenueQuota {
			return models[i].RevenueQuota > models[j].RevenueQuota
		}
		return models[i].ModelName < models[j].ModelName
	})
	modelTotal := len(models)
	if len(models) > channelDashboardModelCap {
		models = models[:channelDashboardModelCap]
	}

	users := make([]dto.ChannelDashboardUserRow, 0, len(userRows))
	for _, row := range userRows {
		users = append(users, dto.ChannelDashboardUserRow{
			UserID:                  row.UserID,
			ChannelDashboardMetrics: channelDashboardMetrics(row.ChannelDashboardMetricsRow),
		})
	}
	sort.Slice(users, func(i, j int) bool {
		if users[i].RevenueQuota != users[j].RevenueQuota {
			return users[i].RevenueQuota > users[j].RevenueQuota
		}
		return users[i].UserID < users[j].UserID
	})
	userTotal := len(users)
	if len(users) > channelDashboardUserCap {
		users = users[:channelDashboardUserCap]
	}
	// 用户名只回填封顶后的行，避免全量扫描。
	if len(users) > 0 {
		ids := make([]int, 0, len(users))
		for _, row := range users {
			ids = append(ids, row.UserID)
		}
		names, err := model.GetUserNamesByIds(ids)
		if err != nil {
			return nil, err
		}
		for i := range users {
			users[i].Username = names[users[i].UserID]
		}
	}

	daily := make([]dto.ChannelDashboardDailyRow, 0, len(dailyRows))
	for _, row := range dailyRows {
		daily = append(daily, dto.ChannelDashboardDailyRow{
			Day:                     row.Day,
			ChannelDashboardMetrics: channelDashboardMetrics(row.ChannelDashboardMetricsRow),
		})
	}
	// 按天表倒序（最近在前）；超上限保留最近的天。
	sort.Slice(daily, func(i, j int) bool { return daily[i].Day > daily[j].Day })
	dailyTotal := len(daily)
	dailyTruncated := len(daily) > channelDashboardDailyCap
	if dailyTruncated {
		daily = daily[:channelDashboardDailyCap]
	}

	return &dto.ChannelDashboardChannelDetail{
		ChannelID: channelID, ChannelName: name,
		Models: models, ModelTotal: modelTotal,
		Users: users, UserTotal: userTotal,
		Daily: daily, DailyTotal: dailyTotal, DailyTruncated: dailyTruncated,
		DataExportEnabled: common.DataExportEnabled, Start: start, End: end,
	}, nil
}

// GetChannelDashboardFirstData 渠道最早数据时间（秒级时间戳，0=无数据）。
// channelIDs 为空表示全部渠道；多选时取各渠道最早时间的最小值。
// 性能：不在 logs 大表上按渠道全量排序——先用 quota_data（小时级预聚合、
// channel_id 有索引）定位最早小时桶，再沿 logs 的 created_at 索引从桶起点
// 向后取第一条命中行得到精确秒级时间；结果走工作台 TTL 缓存 + singleflight，
// 同一渠道的高频切换/刷新不会重复落库。
func GetChannelDashboardFirstData(channelIDs []int) (int64, error) {
	ids := channelIDs
	if len(ids) == 0 {
		ids = []int{0} // 0 = 全部渠道
	}
	var first int64
	for _, id := range ids {
		v, err := workbenchCached(fmt.Sprintf("channel-dashboard:first:%d", id), func() (any, error) {
			bucket, err := model.GetChannelDashboardFirstBucket(id)
			if err != nil || bucket == 0 {
				return int64(0), err
			}
			at, err := model.GetChannelFirstLogAt(id, bucket)
			if err != nil {
				return int64(0), err
			}
			if at == 0 {
				at = bucket // 日志已清理时回退小时桶起点
			}
			return at, nil
		})
		if err != nil {
			return 0, err
		}
		at := v.(int64)
		if at > 0 && (first == 0 || at < first) {
			first = at
		}
	}
	return first, nil
}
