package service

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"golang.org/x/sync/singleflight"
)

// 运营工作台组装：消耗/上游成本来自主库 quota_data，充值侧来自账单中心 helpers。
// 收入 = 个人现金消耗 + 企业池实付；利润 = 收入 − 全部上游成本（含企业池）。
// 企业只计池实付，成员回落个人钱包归个人，绝不双计；订阅点数/券单列、不进利润。
// 查询保护：全部走预聚合表，5 分钟 TTL 缓存 + singleflight 防击穿，各维度封顶。

const (
	workbenchPerUserCap    = 500
	workbenchBreakdownCap  = 200
	workbenchDailyCap      = 400
	workbenchGroupCap      = 50
	workbenchDetailListCap = 100
	workbenchCacheTTL      = 5 * time.Minute
)

var (
	workbenchCacheMu sync.Mutex
	workbenchCache   = map[string]workbenchCacheItem{}
	workbenchFlight  singleflight.Group
)

type workbenchCacheItem struct {
	value     any
	expiresAt time.Time
}

// workbenchCached 带 TTL 缓存 + singleflight 的查询包装：同一 key 并发只落一次库，
// 命中缓存直接返回，避免大时间范围聚合被高频刷新打垮。
func workbenchCached(key string, fn func() (any, error)) (any, error) {
	now := time.Now()
	workbenchCacheMu.Lock()
	if item, ok := workbenchCache[key]; ok && now.Before(item.expiresAt) {
		workbenchCacheMu.Unlock()
		return item.value, nil
	}
	workbenchCacheMu.Unlock()

	v, err, _ := workbenchFlight.Do(key, func() (any, error) {
		workbenchCacheMu.Lock()
		if item, ok := workbenchCache[key]; ok && time.Now().Before(item.expiresAt) {
			workbenchCacheMu.Unlock()
			return item.value, nil
		}
		workbenchCacheMu.Unlock()
		val, err := fn()
		if err != nil {
			return nil, err
		}
		workbenchCacheMu.Lock()
		workbenchCache[key] = workbenchCacheItem{value: val, expiresAt: time.Now().Add(workbenchCacheTTL)}
		workbenchCacheMu.Unlock()
		return val, nil
	})
	return v, err
}

// workbenchUserRow 把单用户聚合行拆成测试/现金并算利润（个人现金 + 企业池 − 全部上游）。
// 测试/现金直接读 quota_data.test_quota 原始列（写入时一次算定），不再做累计优先推算；
// 钳制保证 TestConsume ∈ [0, WalletConsume] 且 TestConsume + CashConsume == WalletConsume。
func workbenchUserRow(row model.WorkbenchConsumptionRow) dto.OperationsWorkbenchUserRow {
	testUsed := row.TestQuota
	if testUsed < 0 || row.WalletQuota <= 0 {
		testUsed = 0
	} else if testUsed > row.WalletQuota {
		testUsed = row.WalletQuota
	}
	cashUsed := row.WalletQuota - testUsed
	return dto.OperationsWorkbenchUserRow{
		UserID:              row.UserID,
		TestConsume:         testUsed,
		CashConsume:         cashUsed,
		CouponConsume:       row.CouponQuota,
		SubscriptionConsume: row.SubscriptionQuota,
		WalletConsume:       row.WalletQuota,
		OrgPoolConsume:      row.OrgPaidQuota,
		TotalConsume:        row.WalletQuota + row.OrgPaidQuota,
		UpstreamCost:        row.UpstreamPaidQuota,
		Profit:              cashUsed + row.OrgPaidQuota - row.UpstreamPaidQuota,
		RequestCount:        row.RequestCount,
		OrgRequestCount:     row.OrgRequestCount,
	}
}

// workbenchAttachUsernames 回填用户名（封顶后的行才查，避免全量扫描）。
func workbenchAttachUsernames(rows []dto.OperationsWorkbenchUserRow) error {
	if len(rows) == 0 {
		return nil
	}
	ids := make([]int, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.UserID)
	}
	names, err := model.GetUserNamesByIds(ids)
	if err != nil {
		return err
	}
	for i := range rows {
		rows[i].Username = names[rows[i].UserID]
	}
	return nil
}

func workbenchSortUsers(rows []dto.OperationsWorkbenchUserRow) {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Profit != rows[j].Profit {
			return rows[i].Profit > rows[j].Profit
		}
		return rows[i].UserID < rows[j].UserID
	})
}

// GetOperationsWorkbench 总览 + 用户 tab：卡片合计、每日趋势、时段/分组分布、单用户表。
func GetOperationsWorkbench(start, end int64) (*dto.OperationsWorkbenchData, error) {
	key := fmt.Sprintf("overview:%d:%d", start, end)
	v, err := workbenchCached(key, func() (any, error) {
		return buildOperationsWorkbench(start, end)
	})
	if err != nil {
		return nil, err
	}
	return v.(*dto.OperationsWorkbenchData), nil
}

func buildOperationsWorkbench(start, end int64) (*dto.OperationsWorkbenchData, error) {
	f := model.WorkbenchFilter{Start: start, End: end}
	rows, err := model.GetWorkbenchConsumptionByUser(f)
	if err != nil {
		return nil, err
	}
	recharge, err := model.GetWorkbenchRechargeSplit(start, end)
	if err != nil {
		return nil, err
	}
	orgRecharge, err := model.GetWorkbenchOrgRecharge(start, end)
	if err != nil {
		return nil, err
	}
	dailyRows, err := model.GetWorkbenchDailyConsumption(f)
	if err != nil {
		return nil, err
	}
	hourlyRows, err := model.GetWorkbenchHourlyDistribution(f)
	if err != nil {
		return nil, err
	}
	groupRows, err := model.GetWorkbenchGroupDistribution(f)
	if err != nil {
		return nil, err
	}
	cacheStats, err := model.GetWorkbenchCacheStats(f)
	if err != nil {
		return nil, err
	}
	growth, err := model.GetWorkbenchUserGrowth(start, end)
	if err != nil {
		return nil, err
	}

	perUser := make([]dto.OperationsWorkbenchUserRow, 0, len(rows))
	var totals dto.OperationsWorkbenchTotals
	for _, row := range rows {
		u := workbenchUserRow(row)
		perUser = append(perUser, u)
		totals.TestConsume += u.TestConsume
		totals.CashConsume += u.CashConsume
		totals.CouponConsume += u.CouponConsume
		totals.SubscriptionConsume += u.SubscriptionConsume
		totals.WalletConsume += u.WalletConsume
		totals.OrgPoolConsume += u.OrgPoolConsume
		totals.UpstreamCost += u.UpstreamCost
		totals.Profit += u.Profit
		totals.RequestCount += u.RequestCount
		totals.OrgRequestCount += u.OrgRequestCount
	}
	totals.ActiveUsers = int64(len(rows))
	totals.TestRecharge = recharge.TestQuota
	totals.CashRecharge = recharge.CashQuota()
	totals.OnlineRecharge = recharge.OnlineQuota
	totals.OfflineRecharge = recharge.OfflineQuota
	totals.RedemptionRecharge = recharge.RedemptionQuota
	totals.OfflineRefund = recharge.RefundQuota
	for _, s := range orgRecharge {
		totals.OrgRecharge += s.Total()
	}
	totals.TotalRevenue = totals.CashConsume + totals.OrgPoolConsume
	totals.CacheSavedQuota = cacheStats.CacheSavedQuota
	totals.CacheHits = cacheStats.CacheHits
	totals.NewUsers = growth.NewUsers
	totals.PayingUsers = growth.PayingUsers

	perUserTotal := len(perUser)
	workbenchSortUsers(perUser)
	if len(perUser) > workbenchPerUserCap {
		perUser = perUser[:workbenchPerUserCap]
	}
	if err := workbenchAttachUsernames(perUser); err != nil {
		return nil, err
	}

	dailyTruncated := len(dailyRows) > workbenchDailyCap
	if dailyTruncated {
		dailyRows = dailyRows[len(dailyRows)-workbenchDailyCap:]
	}
	daily := make([]dto.OperationsWorkbenchDailyPoint, 0, len(dailyRows))
	for _, row := range dailyRows {
		daily = append(daily, dto.OperationsWorkbenchDailyPoint{
			Day:                 row.Day,
			WalletConsume:       row.WalletQuota,
			CouponConsume:       row.CouponQuota,
			SubscriptionConsume: row.SubscriptionQuota,
			OrgPoolConsume:      row.OrgPaidQuota,
			UpstreamCost:        row.UpstreamPaidQuota,
			// 日趋势利润为钱包+企业池口径（与卡片现金口径差异由 UI 注明）。
			Profit:       row.WalletQuota + row.OrgPaidQuota - row.UpstreamPaidQuota,
			RequestCount: row.RequestCount,
		})
	}

	hourly := make([]dto.OperationsWorkbenchHourlyPoint, 0, len(hourlyRows))
	for _, row := range hourlyRows {
		hourly = append(hourly, dto.OperationsWorkbenchHourlyPoint{
			Hour: row.Hour, Quota: row.Quota, RequestCount: row.RequestCount,
		})
	}

	sort.Slice(groupRows, func(i, j int) bool { return groupRows[i].Quota > groupRows[j].Quota })
	if len(groupRows) > workbenchGroupCap {
		groupRows = groupRows[:workbenchGroupCap]
	}
	group := make([]dto.OperationsWorkbenchGroupPoint, 0, len(groupRows))
	for _, row := range groupRows {
		group = append(group, dto.OperationsWorkbenchGroupPoint{
			UseGroup: row.UseGroup, Quota: row.Quota, RequestCount: row.RequestCount,
		})
	}

	return &dto.OperationsWorkbenchData{
		Totals:            totals,
		PerUser:           perUser,
		PerUserTotal:      perUserTotal,
		Daily:             daily,
		DailyTruncated:    dailyTruncated,
		Hourly:            hourly,
		Group:             group,
		DataExportEnabled: common.DataExportEnabled,
		Start:             start,
		End:               end,
	}, nil
}

// GetOperationsWorkbenchBreakdown 模型/渠道/企业维度表（dim=model|channel|org）。
func GetOperationsWorkbenchBreakdown(dim string, start, end int64) (*dto.OperationsWorkbenchBreakdownData, error) {
	key := fmt.Sprintf("breakdown:%s:%d:%d", dim, start, end)
	v, err := workbenchCached(key, func() (any, error) {
		return buildOperationsWorkbenchBreakdown(dim, start, end)
	})
	if err != nil {
		return nil, err
	}
	return v.(*dto.OperationsWorkbenchBreakdownData), nil
}

func buildOperationsWorkbenchBreakdown(dim string, start, end int64) (*dto.OperationsWorkbenchBreakdownData, error) {
	f := model.WorkbenchFilter{Start: start, End: end}
	var rows []dto.OperationsWorkbenchBreakdownRow
	switch dim {
	case "model":
		modelRows, err := model.GetWorkbenchModelConsumption(f)
		if err != nil {
			return nil, err
		}
		for _, r := range modelRows {
			rows = append(rows, dto.OperationsWorkbenchBreakdownRow{
				Dim: "model", Key: r.ModelName,
				WalletConsume: r.WalletQuota, OrgPoolConsume: r.OrgPaidQuota,
				CouponConsume: r.CouponQuota, SubscriptionConsume: r.SubscriptionQuota,
				UpstreamCost: r.UpstreamPaidQuota,
				Profit:       r.WalletQuota + r.OrgPaidQuota - r.UpstreamPaidQuota,
				RequestCount: r.RequestCount, TokenUsed: r.TokenUsed,
				CacheHits: r.CacheHits, CacheSavedQuota: r.CacheSavedQuota,
			})
		}
		sort.Slice(rows, func(i, j int) bool {
			ri := rows[i].WalletConsume + rows[i].OrgPoolConsume
			rj := rows[j].WalletConsume + rows[j].OrgPoolConsume
			if ri != rj {
				return ri > rj
			}
			return rows[i].Key < rows[j].Key
		})
	case "channel":
		channelRows, err := model.GetWorkbenchChannelConsumption(f)
		if err != nil {
			return nil, err
		}
		ids := make([]int, 0, len(channelRows))
		for _, r := range channelRows {
			ids = append(ids, r.ChannelID)
		}
		names, err := model.GetChannelNamesByIds(ids)
		if err != nil {
			return nil, err
		}
		for _, r := range channelRows {
			name := names[r.ChannelID]
			if name == "" {
				name = fmt.Sprintf("#%d", r.ChannelID)
			}
			rows = append(rows, dto.OperationsWorkbenchBreakdownRow{
				Dim: "channel", Key: name, ID: r.ChannelID,
				WalletConsume: r.WalletQuota, OrgPoolConsume: r.OrgPaidQuota,
				UpstreamCost: r.UpstreamPaidQuota,
				Profit:       r.WalletQuota + r.OrgPaidQuota - r.UpstreamPaidQuota,
				RequestCount: r.RequestCount, TokenUsed: r.TokenUsed,
				CacheSavedQuota: r.CacheSavedQuota,
			})
		}
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].UpstreamCost != rows[j].UpstreamCost {
				return rows[i].UpstreamCost > rows[j].UpstreamCost
			}
			return rows[i].ID < rows[j].ID
		})
	case "org":
		orgRows, err := model.GetWorkbenchOrgConsumption(f)
		if err != nil {
			return nil, err
		}
		recharge, err := model.GetWorkbenchOrgRecharge(start, end)
		if err != nil {
			return nil, err
		}
		ids := make([]int, 0, len(orgRows))
		for _, r := range orgRows {
			ids = append(ids, r.OrgID)
		}
		names, err := model.GetOrgNamesByIds(ids)
		if err != nil {
			return nil, err
		}
		for _, r := range orgRows {
			name := names[r.OrgID]
			if name == "" {
				name = fmt.Sprintf("#%d", r.OrgID)
			}
			rows = append(rows, dto.OperationsWorkbenchBreakdownRow{
				Dim: "org", Key: name, ID: r.OrgID,
				OrgPoolConsume: r.PoolConsume, PoolRecharge: recharge[r.OrgID].Total(),
				UpstreamCost: r.UpstreamCost,
				// 企业利润 = 池实付 − 成员上游成本（上游按成员归属，含回落个人钱包请求，UI 注明）。
				Profit:        r.PoolConsume - r.UpstreamCost,
				RequestCount:  r.RequestCount,
				ActiveMembers: r.ActiveMembers,
			})
		}
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].OrgPoolConsume != rows[j].OrgPoolConsume {
				return rows[i].OrgPoolConsume > rows[j].OrgPoolConsume
			}
			return rows[i].ID < rows[j].ID
		})
	default:
		return nil, fmt.Errorf("invalid breakdown dim: %s", dim)
	}

	total := len(rows)
	if len(rows) > workbenchBreakdownCap {
		rows = rows[:workbenchBreakdownCap]
	}
	return &dto.OperationsWorkbenchBreakdownData{
		Dim: dim, Rows: rows, Total: total,
		DataExportEnabled: common.DataExportEnabled, Start: start, End: end,
	}, nil
}

// GetOperationsWorkbenchPromotion 增长与活动 tab：订阅销售/优惠券效果/邀请增长/签到支出。
func GetOperationsWorkbenchPromotion(start, end int64) (*dto.OperationsWorkbenchPromotionData, error) {
	key := fmt.Sprintf("promotion:%d:%d", start, end)
	v, err := workbenchCached(key, func() (any, error) {
		return buildOperationsWorkbenchPromotion(start, end)
	})
	if err != nil {
		return nil, err
	}
	return v.(*dto.OperationsWorkbenchPromotionData), nil
}

func buildOperationsWorkbenchPromotion(start, end int64) (*dto.OperationsWorkbenchPromotionData, error) {
	sales, err := model.GetWorkbenchSubscriptionSales(start, end)
	if err != nil {
		return nil, err
	}
	coupons, err := model.GetWorkbenchCouponStats(start, end)
	if err != nil {
		return nil, err
	}
	invites, err := model.GetWorkbenchInviteStats(start, end)
	if err != nil {
		return nil, err
	}
	checkins, err := model.GetWorkbenchCheckinStats(start, end)
	if err != nil {
		return nil, err
	}
	couponRows := make([]dto.OperationsWorkbenchCouponStatusRow, 0, len(coupons.ByStatus))
	for _, r := range coupons.ByStatus {
		couponRows = append(couponRows, dto.OperationsWorkbenchCouponStatusRow{
			Status: r.Status, Count: r.Count, AmountTotal: r.AmountTotal, AmountUsed: r.AmountUsed,
		})
	}
	return &dto.OperationsWorkbenchPromotionData{
		Subscription: dto.OperationsWorkbenchSubscriptionSales{
			OrderCount: sales.OrderCount, PaidMoney: sales.PaidMoney,
			BalanceOrderCount: sales.BalanceOrderCount, BalanceMoney: sales.BalanceMoney,
			OnlineOrderCount: sales.OnlineOrderCount, OnlineMoney: sales.OnlineMoney,
			ActiveSubscriptions: sales.ActiveSubscriptions,
		},
		Coupons: dto.OperationsWorkbenchCouponStats{
			ByStatus: couponRows, IssuedCount: coupons.IssuedCount, IssuedAmount: coupons.IssuedAmount,
		},
		Invites: dto.OperationsWorkbenchInviteStats{
			InvitedRegistrations: invites.InvitedRegistrations, ActiveInviters: invites.ActiveInviters,
			InviteCodeUses: invites.InviteCodeUses,
		},
		Checkins: dto.OperationsWorkbenchCheckinStats{
			Count: checkins.Count, Users: checkins.Users, QuotaAwarded: checkins.QuotaAwarded,
		},
		DataExportEnabled: common.DataExportEnabled, Start: start, End: end,
	}, nil
}

// GetOperationsWorkbenchDetail 下钻详情（kind=user|org|model）。
// user/org 用数字 id；model 用模型名 key。
func GetOperationsWorkbenchDetail(kind string, id int, key string, start, end int64) (*dto.OperationsWorkbenchDetailData, error) {
	cacheKey := fmt.Sprintf("detail:%s:%d:%s:%d:%d", kind, id, key, start, end)
	v, err := workbenchCached(cacheKey, func() (any, error) {
		return buildOperationsWorkbenchDetail(kind, id, key, start, end)
	})
	if err != nil {
		return nil, err
	}
	return v.(*dto.OperationsWorkbenchDetailData), nil
}

func buildOperationsWorkbenchDetail(kind string, id int, key string, start, end int64) (*dto.OperationsWorkbenchDetailData, error) {
	data := &dto.OperationsWorkbenchDetailData{
		Kind: kind, ID: id, DataExportEnabled: common.DataExportEnabled, Start: start, End: end,
	}
	switch kind {
	case "user":
		if id <= 0 {
			return nil, fmt.Errorf("invalid detail id: %d", id)
		}
		if err := buildUserDetail(data, id, start, end); err != nil {
			return nil, err
		}
	case "org":
		if id <= 0 {
			return nil, fmt.Errorf("invalid detail id: %d", id)
		}
		if err := buildOrgDetail(data, id, start, end); err != nil {
			return nil, err
		}
	case "model":
		if key == "" {
			return nil, fmt.Errorf("model detail requires model name")
		}
		data.Name = key
		if err := buildModelDetail(data, key, start, end); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("invalid detail kind: %s", kind)
	}
	return data, nil
}

func buildUserDetail(data *dto.OperationsWorkbenchDetailData, id int, start, end int64) error {
	f := model.WorkbenchFilter{Start: start, End: end, UserID: id}
	rows, err := model.GetWorkbenchConsumptionByUser(f)
	if err != nil {
		return err
	}
	if len(rows) > 0 {
		u := workbenchUserRow(rows[0])
		names, _ := model.GetUserNamesByIds([]int{id})
		u.Username = names[id]
		data.UserSummary = &u
		data.Name = u.Username
		data.Summary = dto.OperationsWorkbenchBreakdownRow{
			Dim: "user", Key: u.Username, ID: id,
			WalletConsume: u.WalletConsume, OrgPoolConsume: u.OrgPoolConsume,
			CouponConsume: u.CouponConsume, SubscriptionConsume: u.SubscriptionConsume,
			UpstreamCost: u.UpstreamCost, Profit: u.Profit,
			RequestCount: u.RequestCount + u.OrgRequestCount,
		}
	}
	modelRows, err := model.GetWorkbenchModelConsumption(f)
	if err != nil {
		return err
	}
	data.Models = workbenchModelBreakdownRows(modelRows, workbenchDetailListCap)
	dailyRows, err := model.GetWorkbenchDailyConsumption(f)
	if err != nil {
		return err
	}
	data.Daily = workbenchDailyPoints(dailyRows, workbenchDailyCap)
	return nil
}

func buildOrgDetail(data *dto.OperationsWorkbenchDetailData, id int, start, end int64) error {
	f := model.WorkbenchFilter{Start: start, End: end, OrgID: id}
	orgRows, err := model.GetWorkbenchOrgConsumption(f)
	if err != nil {
		return err
	}
	recharge, err := model.GetWorkbenchOrgRecharge(start, end)
	if err != nil {
		return err
	}
	names, _ := model.GetOrgNamesByIds([]int{id})
	data.Name = names[id]
	if len(orgRows) > 0 {
		r := orgRows[0]
		data.Summary = dto.OperationsWorkbenchBreakdownRow{
			Dim: "org", Key: data.Name, ID: id,
			OrgPoolConsume: r.PoolConsume, PoolRecharge: recharge[id].Total(),
			UpstreamCost: r.UpstreamCost, Profit: r.PoolConsume - r.UpstreamCost,
			RequestCount: r.RequestCount, ActiveMembers: r.ActiveMembers,
		}
	}
	memberRows, err := model.GetWorkbenchConsumptionByUser(f)
	if err != nil {
		return err
	}
	members := make([]dto.OperationsWorkbenchUserRow, 0, len(memberRows))
	for _, row := range memberRows {
		members = append(members, workbenchUserRow(row))
	}
	workbenchSortUsers(members)
	if len(members) > workbenchDetailListCap {
		members = members[:workbenchDetailListCap]
	}
	if err := workbenchAttachUsernames(members); err != nil {
		return err
	}
	data.Members = members
	modelRows, err := model.GetWorkbenchModelConsumption(f)
	if err != nil {
		return err
	}
	data.Models = workbenchModelBreakdownRows(modelRows, workbenchDetailListCap)
	return nil
}

func buildModelDetail(data *dto.OperationsWorkbenchDetailData, modelName string, start, end int64) error {
	f := model.WorkbenchFilter{Start: start, End: end, ModelName: modelName}
	modelRows, err := model.GetWorkbenchModelConsumption(f)
	if err != nil {
		return err
	}
	if len(modelRows) > 0 {
		r := modelRows[0]
		data.Summary = dto.OperationsWorkbenchBreakdownRow{
			Dim: "model", Key: r.ModelName,
			WalletConsume: r.WalletQuota, OrgPoolConsume: r.OrgPaidQuota,
			CouponConsume: r.CouponQuota, SubscriptionConsume: r.SubscriptionQuota,
			UpstreamCost: r.UpstreamPaidQuota,
			Profit:       r.WalletQuota + r.OrgPaidQuota - r.UpstreamPaidQuota,
			RequestCount: r.RequestCount, TokenUsed: r.TokenUsed,
			CacheHits: r.CacheHits, CacheSavedQuota: r.CacheSavedQuota,
		}
	}
	channelRows, err := model.GetWorkbenchChannelConsumption(f)
	if err != nil {
		return err
	}
	cids := make([]int, 0, len(channelRows))
	for _, r := range channelRows {
		cids = append(cids, r.ChannelID)
	}
	cnames, err := model.GetChannelNamesByIds(cids)
	if err != nil {
		return err
	}
	channels := make([]dto.OperationsWorkbenchBreakdownRow, 0, len(channelRows))
	for _, r := range channelRows {
		name := cnames[r.ChannelID]
		if name == "" {
			name = fmt.Sprintf("#%d", r.ChannelID)
		}
		channels = append(channels, dto.OperationsWorkbenchBreakdownRow{
			Dim: "channel", Key: name, ID: r.ChannelID,
			WalletConsume: r.WalletQuota, OrgPoolConsume: r.OrgPaidQuota,
			UpstreamCost: r.UpstreamPaidQuota,
			Profit:       r.WalletQuota + r.OrgPaidQuota - r.UpstreamPaidQuota,
			RequestCount: r.RequestCount, TokenUsed: r.TokenUsed, CacheSavedQuota: r.CacheSavedQuota,
		})
	}
	sort.Slice(channels, func(i, j int) bool { return channels[i].UpstreamCost > channels[j].UpstreamCost })
	if len(channels) > workbenchDetailListCap {
		channels = channels[:workbenchDetailListCap]
	}
	data.Channels = channels
	userRows, err := model.GetWorkbenchConsumptionByUser(f)
	if err != nil {
		return err
	}
	users := make([]dto.OperationsWorkbenchUserRow, 0, len(userRows))
	for _, row := range userRows {
		users = append(users, workbenchUserRow(row))
	}
	workbenchSortUsers(users)
	if len(users) > workbenchDetailListCap {
		users = users[:workbenchDetailListCap]
	}
	if err := workbenchAttachUsernames(users); err != nil {
		return err
	}
	data.Users = users
	return nil
}

func workbenchModelBreakdownRows(modelRows []model.WorkbenchModelRow, cap int) []dto.OperationsWorkbenchBreakdownRow {
	rows := make([]dto.OperationsWorkbenchBreakdownRow, 0, len(modelRows))
	for _, r := range modelRows {
		rows = append(rows, dto.OperationsWorkbenchBreakdownRow{
			Dim: "model", Key: r.ModelName,
			WalletConsume: r.WalletQuota, OrgPoolConsume: r.OrgPaidQuota,
			CouponConsume: r.CouponQuota, SubscriptionConsume: r.SubscriptionQuota,
			UpstreamCost: r.UpstreamPaidQuota,
			Profit:       r.WalletQuota + r.OrgPaidQuota - r.UpstreamPaidQuota,
			RequestCount: r.RequestCount, TokenUsed: r.TokenUsed,
			CacheHits: r.CacheHits, CacheSavedQuota: r.CacheSavedQuota,
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		ri := rows[i].WalletConsume + rows[i].OrgPoolConsume
		rj := rows[j].WalletConsume + rows[j].OrgPoolConsume
		if ri != rj {
			return ri > rj
		}
		return rows[i].Key < rows[j].Key
	})
	if len(rows) > cap {
		rows = rows[:cap]
	}
	return rows
}

func workbenchDailyPoints(dailyRows []model.WorkbenchDailyRow, cap int) []dto.OperationsWorkbenchDailyPoint {
	if len(dailyRows) > cap {
		dailyRows = dailyRows[len(dailyRows)-cap:]
	}
	daily := make([]dto.OperationsWorkbenchDailyPoint, 0, len(dailyRows))
	for _, row := range dailyRows {
		daily = append(daily, dto.OperationsWorkbenchDailyPoint{
			Day: row.Day, WalletConsume: row.WalletQuota, CouponConsume: row.CouponQuota,
			SubscriptionConsume: row.SubscriptionQuota, OrgPoolConsume: row.OrgPaidQuota,
			UpstreamCost: row.UpstreamPaidQuota,
			Profit:       row.WalletQuota + row.OrgPaidQuota - row.UpstreamPaidQuota,
			RequestCount: row.RequestCount,
		})
	}
	return daily
}
