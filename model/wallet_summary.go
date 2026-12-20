package model

import (
	"fmt"

	"github.com/QuantumNous/new-api/common"
)

// UserRechargeInflow 用户真实资金入账：线上支付、已标记线下充值的调增、兑换码，
// 以及已标记线下退款的调减（负值）。企业池入账不计入个人钱包。
type UserRechargeInflow struct {
	OnlineQuota     int
	OfflineQuota    int
	RedemptionQuota int
	RefundQuota     int
	OnlineCount     int
	RedemptionCount int
}

// UserQuotaAdjustment 管理员调额按线下标记分流后的净额。
// TestQuota 为未标记调额的带符号净额，即平台发放的测试额度。
type UserQuotaAdjustment struct {
	OfflineQuota int
	RefundQuota  int
	TestQuota    int
	OfflineCount int
	TestCount    int
}

// UserCouponSummary 用户优惠券汇总。金额均为 quota 整数，
// 恒满足 GrantedQuota = UsedQuota + UsableQuota + ExpiredQuota + RevokedQuota。
type UserCouponSummary struct {
	GrantedQuota  int64
	UsedQuota     int64
	UsableQuota   int64
	ExpiredQuota  int64
	RevokedQuota  int64
	TotalCount    int
	UsableCount   int
	ExpiredCount  int
	NextExpiresAt int64
}

// UserConsumeRequests 按资金来源统计的消费日志条数。
type UserConsumeRequests struct {
	Wallet       int
	Coupon       int
	Subscription int
	// Test 是钱包行中由测试额度子池承担（logs.test_quota > 0）的条数，是 Wallet 的子集。
	Test int
}

const walletSummaryRowCap = 20000

// GetUserRechargeInflow 汇总用户真实资金入账。订单到账额度按支付渠道还原，
// 与补单/对账口径 (topUpGrantedQuota) 保持一致。
func GetUserRechargeInflow(userId int) (UserRechargeInflow, error) {
	var inflow UserRechargeInflow
	if userId <= 0 {
		return inflow, nil
	}
	var topUps []*TopUp
	err := DB.Model(&TopUp{}).
		Select("id, amount, money, payment_provider").
		Where("user_id = ? AND status = ? AND org_id = 0", userId, common.TopUpStatusSuccess).
		Limit(walletSummaryRowCap).
		Find(&topUps).Error
	if err != nil {
		return inflow, err
	}
	for _, topUp := range topUps {
		inflow.OnlineQuota += topUpGrantedQuota(topUp)
	}
	inflow.OnlineCount = len(topUps)

	type redemptionStat struct {
		Quota int64 `gorm:"column:quota"`
		Count int   `gorm:"column:count"`
	}
	var redeemed redemptionStat
	err = DB.Model(&Redemption{}).
		Select("COALESCE(SUM(quota), 0) AS quota, COUNT(*) AS count").
		Where("used_user_id = ? AND status = ?", userId, common.RedemptionCodeStatusUsed).
		Scan(&redeemed).Error
	if err != nil {
		return inflow, err
	}
	inflow.RedemptionQuota = int(redeemed.Quota)
	inflow.RedemptionCount = redeemed.Count
	return inflow, nil
}

// GetUserQuotaAdjustment 汇总管理员对该用户的调额。性质在调额时随审计日志落库，
// quota_adjust_marks 是事后更正的覆盖层：线下充值/退款算真实资金，其余算测试额度。
// 先按 action + target_user_id 做 SQL 粗过滤（超集），解析后再精确校验用户 ID，
// 避免 "target_user_id":1 命中 12/123 这类前缀。
func GetUserQuotaAdjustment(userId int) (UserQuotaAdjustment, error) {
	var result UserQuotaAdjustment
	if userId <= 0 {
		return result, nil
	}
	condition, args := quotaAdjustActionCondition()
	var rows []manageAuditRow
	err := LOG_DB.Model(&Log{}).
		Select("id, created_at, username, other").
		Where("type = ?", LogTypeManage).
		Where("("+condition+")", args...).
		Where("other LIKE ?", fmt.Sprintf(`%%"target_user_id":%d%%`, userId)).
		Limit(walletSummaryRowCap).
		Find(&rows).Error
	if err != nil {
		return result, err
	}

	records := make([]*BillingRechargeRecord, 0, len(rows))
	logIds := make([]int, 0, len(rows))
	for i := range rows {
		record := parseManageAuditRow(&rows[i])
		if record == nil || record.Source != BillingSourceUserAdjust || record.UserId != userId {
			continue
		}
		records = append(records, record)
		logIds = append(logIds, record.LogId)
	}
	marks, err := GetQuotaAdjustMarks(logIds)
	if err != nil {
		return result, err
	}
	for _, record := range records {
		mark := record.Mark
		if item, ok := marks[record.LogId]; ok && item != nil {
			mark = item.Mark
		}
		switch mark {
		case QuotaAdjustMarkOfflineRecharge:
			if record.Quota > 0 {
				result.OfflineQuota += record.Quota
				result.OfflineCount++
			}
		case QuotaAdjustMarkOfflineRefund:
			if record.Quota < 0 {
				result.RefundQuota += -record.Quota
			}
		default:
			result.TestQuota += record.Quota
			result.TestCount++
		}
	}
	return result, nil
}

// GetUserCouponSummary 汇总用户全部优惠券：发放、扣减、当前可用，以及过期/撤销作废。
// 可用口径与计费侧一致：状态 active 且未过期；已过期但状态尚未被定时任务收敛的券同样排除。
func GetUserCouponSummary(userId int, now int64) (UserCouponSummary, error) {
	var summary UserCouponSummary
	coupons, err := GetUserCoupons(userId)
	if err != nil {
		return summary, err
	}
	summary.TotalCount = len(coupons)
	for _, coupon := range coupons {
		remaining := coupon.AmountTotal - coupon.AmountUsed
		if remaining < 0 {
			remaining = 0
		}
		summary.GrantedQuota += coupon.AmountTotal
		summary.UsedQuota += coupon.AmountUsed
		switch coupon.Status {
		case CouponStatusRevoked:
			summary.RevokedQuota += remaining
		case CouponStatusExpired:
			summary.ExpiredQuota += remaining
			summary.ExpiredCount++
		case CouponStatusActive:
			if coupon.ExpiresAt > 0 && coupon.ExpiresAt <= now {
				summary.ExpiredQuota += remaining
				summary.ExpiredCount++
				continue
			}
			summary.UsableQuota += remaining
			summary.UsableCount++
			if coupon.ExpiresAt > 0 && (summary.NextExpiresAt == 0 || coupon.ExpiresAt < summary.NextExpiresAt) {
				summary.NextExpiresAt = coupon.ExpiresAt
			}
		}
	}
	return summary, nil
}

// CountUserConsumeRequests 按 funding_source 统计消费日志条数（真列优先，
// 历史行回退 other JSON 空白无关匹配，兼容 SQLite/MySQL/PostgreSQL/ClickHouse）。
func CountUserConsumeRequests(userId int) (UserConsumeRequests, error) {
	var counts UserConsumeRequests
	if userId <= 0 {
		return counts, nil
	}
	subscriptionCond, subscriptionArgs := logFundingSourceMatch(FundingSourceSubscription)
	couponCond, couponArgs := logFundingSourceMatch(FundingSourceCoupon)
	type sourceCounts struct {
		Wallet       int `gorm:"column:wallet"`
		Coupon       int `gorm:"column:coupon"`
		Subscription int `gorm:"column:subscription"`
		Test         int `gorm:"column:test"`
	}
	var row sourceCounts
	selectArgs := make([]interface{}, 0, len(subscriptionArgs)*3+len(couponArgs)*3)
	selectArgs = append(selectArgs, subscriptionArgs...)
	selectArgs = append(selectArgs, couponArgs...)
	selectArgs = append(selectArgs, couponArgs...)
	selectArgs = append(selectArgs, subscriptionArgs...)
	selectArgs = append(selectArgs, subscriptionArgs...)
	selectArgs = append(selectArgs, couponArgs...)
	err := LOG_DB.Table("logs").
		Select(`COALESCE(SUM(CASE WHEN subscription_quota > 0 OR `+subscriptionCond+` THEN 0 WHEN `+couponCond+` THEN 0 ELSE 1 END), 0) AS wallet,
			COALESCE(SUM(CASE WHEN `+couponCond+` THEN 1 ELSE 0 END), 0) AS coupon,
			COALESCE(SUM(CASE WHEN subscription_quota > 0 OR `+subscriptionCond+` THEN 1 ELSE 0 END), 0) AS subscription,
			COALESCE(SUM(CASE WHEN subscription_quota > 0 OR `+subscriptionCond+` OR `+couponCond+` THEN 0 WHEN COALESCE(test_quota, 0) > 0 THEN 1 ELSE 0 END), 0) AS test`,
			selectArgs...).
		Where("user_id = ? AND type = ?", userId, LogTypeConsume).
		Scan(&row).Error
	if err != nil {
		return counts, err
	}
	counts.Wallet = row.Wallet
	counts.Coupon = row.Coupon
	counts.Subscription = row.Subscription
	counts.Test = row.Test
	return counts, nil
}

// SumUserTestQuotaUsed 用户钱包消耗中由测试额度子池承担的净额（consume − refund）。
// 直接汇总 logs.test_quota 原始列：退款行同样存正数，故按日志类型带符号求和。
// 历史行未清洗（列为 0）时返回 0，绝不按授予金额现场推算。
func SumUserTestQuotaUsed(userId int) (int, error) {
	if userId <= 0 {
		return 0, nil
	}
	var total int64
	err := LOG_DB.Table("logs").
		Select("COALESCE(SUM(CASE WHEN type = ? THEN COALESCE(test_quota, 0) ELSE -COALESCE(test_quota, 0) END), 0)", LogTypeConsume).
		Where("user_id = ? AND type IN ?", userId, []int{LogTypeConsume, LogTypeRefund}).
		Scan(&total).Error
	if err != nil {
		return 0, err
	}
	return int(total), nil
}
