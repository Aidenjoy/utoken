package model

import (
	"github.com/QuantumNous/new-api/common"
)

// 运营工作台「增长与活动」及企业充值聚合：全部走主库业务表（订阅订单/优惠券/
// 邀请/签到/充值），不扫原始 logs；时间范围列均已建索引或数据量有界。

// WorkbenchOrgRecharge 企业额度池入账：线上企业充值 + 管理员调池净额（带符号）。
// 个人钱包→企业池的自助转移不计入（不是新资金，与账单中心口径一致）。
type WorkbenchOrgRecharge struct {
	OnlineQuota int64 `json:"online_quota"`
	AdjustQuota int64 `json:"adjust_quota"`
}

func (s WorkbenchOrgRecharge) Total() int64 {
	return s.OnlineQuota + s.AdjustQuota
}

// GetWorkbenchOrgRecharge 按企业聚合范围内池入账。
func GetWorkbenchOrgRecharge(start, end int64) (map[int]WorkbenchOrgRecharge, error) {
	result := make(map[int]WorkbenchOrgRecharge)
	topups, err := collectOnlineTopupRecords(BillingScope{Mode: BillingScopeAll}, start, end)
	if err != nil {
		return nil, err
	}
	for _, r := range topups {
		if r.OrgId <= 0 || r.Quota <= 0 {
			continue
		}
		s := result[r.OrgId]
		s.OnlineQuota += int64(r.Quota)
		result[r.OrgId] = s
	}
	adjusts, err := collectAdjustRecords(BillingScope{Mode: BillingScopeNone}, BillingScope{Mode: BillingScopeAll}, start, end)
	if err != nil {
		return nil, err
	}
	for _, r := range adjusts {
		if r.Source != BillingSourceOrgAdjust || r.OrgId <= 0 {
			continue
		}
		s := result[r.OrgId]
		s.AdjustQuota += int64(r.Quota)
		result[r.OrgId] = s
	}
	return result, nil
}

// WorkbenchSubscriptionSales 订阅销售：成功订单笔数/实付金额，按支付方式拆
// 余额购买（消耗钱包额度，非新现金）与线上支付；活跃订阅为当前快照。
type WorkbenchSubscriptionSales struct {
	OrderCount          int64   `json:"order_count"`
	PaidMoney           float64 `json:"paid_money"`
	BalanceOrderCount   int64   `json:"balance_order_count"`
	BalanceMoney        float64 `json:"balance_money"`
	OnlineOrderCount    int64   `json:"online_order_count"`
	OnlineMoney         float64 `json:"online_money"`
	ActiveSubscriptions int64   `json:"active_subscriptions"`
}

// GetWorkbenchSubscriptionSales 范围内订阅订单聚合。订单时间取完成时刻，
// 历史订单无 complete_time 时回退下单时刻（与账单中心一致）。
func GetWorkbenchSubscriptionSales(start, end int64) (WorkbenchSubscriptionSales, error) {
	var sales WorkbenchSubscriptionSales
	orderTime := "CASE WHEN complete_time > 0 THEN complete_time ELSE create_time END"
	query := DB.Model(&SubscriptionOrder{}).
		Where("status = ?", common.TopUpStatusSuccess)
	if start > 0 {
		query = query.Where(orderTime+" >= ?", start)
	}
	if end > 0 {
		query = query.Where(orderTime+" <= ?", end)
	}
	var agg struct {
		OrderCount   int64   `gorm:"column:order_count"`
		PaidMoney    float64 `gorm:"column:paid_money"`
		BalanceCount int64   `gorm:"column:balance_count"`
		BalanceMoney float64 `gorm:"column:balance_money"`
	}
	if err := query.Select("COUNT(*) AS order_count, COALESCE(SUM(money), 0) AS paid_money, " +
		"COALESCE(SUM(CASE WHEN payment_method = ? THEN 1 ELSE 0 END), 0) AS balance_count, " +
		"COALESCE(SUM(CASE WHEN payment_method = ? THEN money ELSE 0 END), 0) AS balance_money",
		PaymentMethodBalance, PaymentMethodBalance).Scan(&agg).Error; err != nil {
		return sales, err
	}
	sales.OrderCount = agg.OrderCount
	sales.PaidMoney = agg.PaidMoney
	sales.BalanceOrderCount = agg.BalanceCount
	sales.BalanceMoney = agg.BalanceMoney
	sales.OnlineOrderCount = agg.OrderCount - agg.BalanceCount
	sales.OnlineMoney = agg.PaidMoney - agg.BalanceMoney
	if err := DB.Model(&UserSubscription{}).
		Where("status = ? AND end_time > ?", "active", common.GetTimestamp()).
		Count(&sales.ActiveSubscriptions).Error; err != nil {
		return sales, err
	}
	return sales, nil
}

// WorkbenchCouponStatusRow 优惠券按状态快照（发放面额/已核销面额/张数）。
type WorkbenchCouponStatusRow struct {
	Status      string `gorm:"column:status" json:"status"`
	Count       int64  `gorm:"column:count" json:"count"`
	AmountTotal int64  `gorm:"column:amount_total" json:"amount_total"`
	AmountUsed  int64  `gorm:"column:amount_used" json:"amount_used"`
}

// WorkbenchCouponStats 优惠券活动效果：全时段状态快照 + 范围内新发放。
// 券无「活动」实体，无法按发放批次归因核销，快照口径由 UI 注明。
type WorkbenchCouponStats struct {
	ByStatus     []WorkbenchCouponStatusRow `json:"by_status"`
	IssuedCount  int64                      `json:"issued_count"`
	IssuedAmount int64                      `json:"issued_amount"`
}

func GetWorkbenchCouponStats(start, end int64) (WorkbenchCouponStats, error) {
	var stats WorkbenchCouponStats
	if err := DB.Model(&Coupon{}).
		Select("status, COUNT(*) AS count, COALESCE(SUM(amount_total), 0) AS amount_total, COALESCE(SUM(amount_used), 0) AS amount_used").
		Group("status").Scan(&stats.ByStatus).Error; err != nil {
		return stats, err
	}
	query := DB.Model(&Coupon{})
	if start > 0 {
		query = query.Where("created_at >= ?", start)
	}
	if end > 0 {
		query = query.Where("created_at <= ?", end)
	}
	var issued struct {
		Count  int64 `gorm:"column:count"`
		Amount int64 `gorm:"column:amount"`
	}
	if err := query.Select("COUNT(*) AS count, COALESCE(SUM(amount_total), 0) AS amount").Scan(&issued).Error; err != nil {
		return stats, err
	}
	stats.IssuedCount = issued.Count
	stats.IssuedAmount = issued.Amount
	return stats, nil
}

// WorkbenchInviteStats 邀请增长：范围内经邀请注册的用户数/邀请人数，
// 邀请码累计使用次数为全时段快照（预聚合列）。
type WorkbenchInviteStats struct {
	InvitedRegistrations int64 `json:"invited_registrations"`
	ActiveInviters       int64 `json:"active_inviters"`
	InviteCodeUses       int64 `json:"invite_code_uses"`
}

func GetWorkbenchInviteStats(start, end int64) (WorkbenchInviteStats, error) {
	var stats WorkbenchInviteStats
	query := DB.Model(&User{}).Where("inviter_id > 0")
	if start > 0 {
		query = query.Where("created_at >= ?", start)
	}
	if end > 0 {
		query = query.Where("created_at <= ?", end)
	}
	var agg struct {
		Registrations int64 `gorm:"column:registrations"`
		Inviters      int64 `gorm:"column:inviters"`
	}
	if err := query.Select("COUNT(*) AS registrations, COUNT(DISTINCT inviter_id) AS inviters").Scan(&agg).Error; err != nil {
		return stats, err
	}
	stats.InvitedRegistrations = agg.Registrations
	stats.ActiveInviters = agg.Inviters
	if err := DB.Model(&InviteCode{}).Select("COALESCE(SUM(used_count), 0)").Scan(&stats.InviteCodeUses).Error; err != nil {
		return stats, err
	}
	return stats, nil
}

// WorkbenchCheckinStats 签到活动支出：范围内签到次数/人数/发放额度（钱包赠送）。
type WorkbenchCheckinStats struct {
	Count        int64 `json:"count"`
	Users        int64 `json:"users"`
	QuotaAwarded int64 `json:"quota_awarded"`
}

func GetWorkbenchCheckinStats(start, end int64) (WorkbenchCheckinStats, error) {
	var stats WorkbenchCheckinStats
	query := DB.Model(&Checkin{})
	if start > 0 {
		query = query.Where("created_at >= ?", start)
	}
	if end > 0 {
		query = query.Where("created_at <= ?", end)
	}
	err := query.Select("COUNT(*) AS count, COUNT(DISTINCT user_id) AS users, COALESCE(SUM(quota_awarded), 0) AS quota_awarded").Scan(&stats).Error
	return stats, err
}

// WorkbenchUserGrowth 用户增长与付费转化：范围内新注册、个人充值付费用户数。
type WorkbenchUserGrowth struct {
	NewUsers    int64 `json:"new_users"`
	PayingUsers int64 `json:"paying_users"`
}

func GetWorkbenchUserGrowth(start, end int64) (WorkbenchUserGrowth, error) {
	var growth WorkbenchUserGrowth
	query := DB.Model(&User{})
	if start > 0 {
		query = query.Where("created_at >= ?", start)
	}
	if end > 0 {
		query = query.Where("created_at <= ?", end)
	}
	if err := query.Count(&growth.NewUsers).Error; err != nil {
		return growth, err
	}
	topupQuery := DB.Model(&TopUp{}).Where("status = ? AND org_id = 0", common.TopUpStatusSuccess)
	if start > 0 {
		topupQuery = topupQuery.Where("create_time >= ?", start)
	}
	if end > 0 {
		topupQuery = topupQuery.Where("create_time <= ?", end)
	}
	err := topupQuery.Select("COUNT(DISTINCT user_id)").Scan(&growth.PayingUsers).Error
	return growth, err
}