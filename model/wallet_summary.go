package model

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

// UserConsumeRequests 按「实际由哪个资金池扣费」统计消费日志条数，四项互不重叠。
// 只有真正从该池扣了钱（子列 > 0）的行才计数：企业池、渠道测试与未计费（金额为 0）
// 的行不落进任何一项，总请求数即四项之和。
type UserConsumeRequests struct {
	Recharge     int
	Test         int
	Coupon       int
	Subscription int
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

// consumeRequestsSelect 四分流次数的唯一 SELECT 口径（真列优先，历史行回退 other JSON）。
// 占位符顺序必须与片段出现顺序一致：subscription×2 → coupon → notWallet×2，
// 调整任何一个 append 都会让三种数据库一起错绑来源。
func consumeRequestsSelect() (string, []interface{}) {
	subscriptionCond, subscriptionArgs := logFundingSourceMatch(FundingSourceSubscription)
	couponCond, couponArgs := logFundingSourceMatch(FundingSourceCoupon)
	organizationCond, organizationArgs := logFundingSourceMatch(FundingSourceOrganization)
	// 非个人钱包行：订阅、优惠券与企业池承担的行不参与钱包两行的次数。
	notWallet := "subscription_quota > 0 OR " + subscriptionCond + " OR " + couponCond + " OR " + organizationCond
	notWalletArgs := make([]interface{}, 0, len(subscriptionArgs)+len(couponArgs)+len(organizationArgs))
	notWalletArgs = append(notWalletArgs, subscriptionArgs...)
	notWalletArgs = append(notWalletArgs, couponArgs...)
	notWalletArgs = append(notWalletArgs, organizationArgs...)

	selectSQL := `COALESCE(SUM(CASE WHEN subscription_quota > 0 OR ` + subscriptionCond + ` THEN 1 ELSE 0 END), 0) AS subscription,
		COALESCE(SUM(CASE WHEN subscription_quota > 0 OR ` + subscriptionCond + ` THEN 0 WHEN ` + couponCond + ` THEN 1 ELSE 0 END), 0) AS coupon,
		COALESCE(SUM(CASE WHEN ` + notWallet + ` THEN 0 WHEN COALESCE(test_quota, 0) > 0 THEN 1 ELSE 0 END), 0) AS test,
		COALESCE(SUM(CASE WHEN ` + notWallet + ` THEN 0 WHEN COALESCE(test_quota, 0) = 0 AND COALESCE(balance_quota, 0) > 0 THEN 1 ELSE 0 END), 0) AS recharge`
	selectArgs := make([]interface{}, 0, len(subscriptionArgs)*2+len(couponArgs)+len(notWalletArgs)*2)
	selectArgs = append(selectArgs, subscriptionArgs...)
	selectArgs = append(selectArgs, subscriptionArgs...)
	selectArgs = append(selectArgs, couponArgs...)
	selectArgs = append(selectArgs, notWalletArgs...)
	selectArgs = append(selectArgs, notWalletArgs...)
	return selectSQL, selectArgs
}

// consumeRequestsRow 四分流次数的扫描行；按用户分组时带 user_id，单用户查询时恒为 0。
type consumeRequestsRow struct {
	UserId       int `gorm:"column:user_id"`
	Subscription int `gorm:"column:subscription"`
	Coupon       int `gorm:"column:coupon"`
	Test         int `gorm:"column:test"`
	Recharge     int `gorm:"column:recharge"`
}

// CountUserConsumeRequests 按「实际由哪个资金池扣费」统计消费日志条数（真列优先，
// 历史行回退 other JSON 空白无关匹配，兼容 SQLite/MySQL/PostgreSQL/ClickHouse）。
// 钱包两行只认子列 > 0 的行：混合行归测试额度行（先扣测试额度），因此四项互不重叠。
func CountUserConsumeRequests(userId int) (UserConsumeRequests, error) {
	var counts UserConsumeRequests
	if userId <= 0 {
		return counts, nil
	}
	selectSQL, selectArgs := consumeRequestsSelect()
	var row consumeRequestsRow
	err := LOG_DB.Table("logs").
		Select(selectSQL, selectArgs...).
		Where("user_id = ? AND type = ?", userId, LogTypeConsume).
		Scan(&row).Error
	if err != nil {
		return counts, err
	}
	counts.Subscription = row.Subscription
	counts.Coupon = row.Coupon
	counts.Test = row.Test
	counts.Recharge = row.Recharge
	return counts, nil
}

// CountConsumeRequestsByUser 全站消费行按用户分组的四分流次数，口径与
// CountUserConsumeRequests 完全一致（共用同一段 SELECT），用于全部用户汇总。
func CountConsumeRequestsByUser() (map[int]UserConsumeRequests, error) {
	selectSQL, selectArgs := consumeRequestsSelect()
	var rows []consumeRequestsRow
	err := LOG_DB.Table("logs").
		Select("user_id, "+selectSQL, selectArgs...).
		Where("type = ?", LogTypeConsume).
		Group("user_id").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	counts := make(map[int]UserConsumeRequests, len(rows))
	for _, row := range rows {
		counts[row.UserId] = UserConsumeRequests{
			Subscription: row.Subscription,
			Coupon:       row.Coupon,
			Test:         row.Test,
			Recharge:     row.Recharge,
		}
	}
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

// SumTestQuotaUsedByUser 全站按用户分组的测试额度已消耗净额，口径与 SumUserTestQuotaUsed 一致。
func SumTestQuotaUsedByUser() (map[int]int, error) {
	type userUsedRow struct {
		UserId int   `gorm:"column:user_id"`
		Used   int64 `gorm:"column:used"`
	}
	var rows []userUsedRow
	err := LOG_DB.Table("logs").
		Select("user_id, COALESCE(SUM(CASE WHEN type = ? THEN COALESCE(test_quota, 0) ELSE -COALESCE(test_quota, 0) END), 0) AS used", LogTypeConsume).
		Where("type IN ?", []int{LogTypeConsume, LogTypeRefund}).
		Group("user_id").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	used := make(map[int]int, len(rows))
	for _, row := range rows {
		used[row.UserId] = int(row.Used)
	}
	return used, nil
}

// GetAllUsersCouponSummaries 全站按用户分组的优惠券汇总，口径与 GetUserCouponSummary 逐字段一致：
// used_up 只进发放/已扣减，active 但已过期的券按过期作废处理。
// 全部用 SUM(CASE ...) + COALESCE 表达，不用 GREATEST / FILTER，SQLite 同样可跑。
func GetAllUsersCouponSummaries(now int64) (map[int]UserCouponSummary, error) {
	remaining := "CASE WHEN amount_total - amount_used < 0 THEN 0 ELSE amount_total - amount_used END"
	type couponSummaryRow struct {
		UserId        int   `gorm:"column:user_id"`
		Granted       int64 `gorm:"column:granted"`
		Used          int64 `gorm:"column:used"`
		Usable        int64 `gorm:"column:usable"`
		UsableCount   int   `gorm:"column:usable_count"`
		Expired       int64 `gorm:"column:expired"`
		ExpiredCount  int   `gorm:"column:expired_count"`
		Revoked       int64 `gorm:"column:revoked"`
		TotalCount    int   `gorm:"column:total_count"`
		NextExpiresAt int64 `gorm:"column:next_expires_at"`
	}
	var rows []couponSummaryRow
	err := DB.Model(&Coupon{}).
		Select(`user_id,
			COALESCE(SUM(amount_total), 0) AS granted,
			COALESCE(SUM(amount_used), 0) AS used,
			COALESCE(SUM(CASE WHEN status = ? AND (expires_at <= 0 OR expires_at > ?) THEN `+remaining+` ELSE 0 END), 0) AS usable,
			COALESCE(SUM(CASE WHEN status = ? AND (expires_at <= 0 OR expires_at > ?) THEN 1 ELSE 0 END), 0) AS usable_count,
			COALESCE(SUM(CASE WHEN status = ? OR (status = ? AND expires_at > 0 AND expires_at <= ?) THEN `+remaining+` ELSE 0 END), 0) AS expired,
			COALESCE(SUM(CASE WHEN status = ? OR (status = ? AND expires_at > 0 AND expires_at <= ?) THEN 1 ELSE 0 END), 0) AS expired_count,
			COALESCE(SUM(CASE WHEN status = ? THEN `+remaining+` ELSE 0 END), 0) AS revoked,
			COUNT(*) AS total_count,
			COALESCE(MIN(CASE WHEN status = ? AND expires_at > 0 AND expires_at > ? THEN expires_at END), 0) AS next_expires_at`,
			CouponStatusActive, now,
			CouponStatusActive, now,
			CouponStatusExpired, CouponStatusActive, now,
			CouponStatusExpired, CouponStatusActive, now,
			CouponStatusRevoked,
			CouponStatusActive, now).
		Group("user_id").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	summaries := make(map[int]UserCouponSummary, len(rows))
	for _, row := range rows {
		summaries[row.UserId] = UserCouponSummary{
			GrantedQuota:  row.Granted,
			UsedQuota:     row.Used,
			UsableQuota:   row.Usable,
			UsableCount:   row.UsableCount,
			ExpiredQuota:  row.Expired,
			ExpiredCount:  row.ExpiredCount,
			RevokedQuota:  row.Revoked,
			TotalCount:    row.TotalCount,
			NextExpiresAt: row.NextExpiresAt,
		}
	}
	return summaries, nil
}

// UserWalletPool 单个用户的钱包池快照，全部用户汇总按行遍历的输入。
type UserWalletPool struct {
	Id              int    `gorm:"column:id"`
	Quota           int    `gorm:"column:quota"`
	TestQuota       int    `gorm:"column:test_quota"`
	UsedQuota       int    `gorm:"column:used_quota"`
	CouponQuotaUsed int    `gorm:"column:coupon_quota_used"`
	IdentityTag     string `gorm:"column:identity_tag"`
}

// GetAllUserWalletPools 读取全部用户的钱包池快照，含软删除用户：
// logs 不能与 users join，软删除用户的消费日志仍在统计里，钱包侧必须同口径纳入。
func GetAllUserWalletPools() ([]UserWalletPool, error) {
	var pools []UserWalletPool
	err := DB.Unscoped().Model(&User{}).
		Select("id, COALESCE(quota, 0) AS quota, COALESCE(test_quota, 0) AS test_quota, COALESCE(used_quota, 0) AS used_quota, COALESCE(coupon_quota_used, 0) AS coupon_quota_used, COALESCE(identity_tag, '') AS identity_tag").
		Find(&pools).Error
	return pools, err
}
