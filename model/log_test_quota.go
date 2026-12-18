package model

import (
	"github.com/QuantumNous/new-api/common"
)

// 测试额度消耗推算。
//
// 消费日志只记录「钱包扣了多少」，不记录扣的是测试额度还是充值金额（钱包是单一资金池），
// 因此沿用钱包页口径（service.allocateWalletFunding）按「测试额度优先」推算：
// 每个用户先扣测试额度，用尽后才动真实充值。
//
// 筛选范围内的测试额度消耗 = 截至结束时刻已归属测试额度的累计钱包消耗
//   − 截至开始时刻已归属测试额度的累计钱包消耗，
// 其中「已归属测试额度的累计消耗」= min(累计钱包消耗, 测试额度净额)，净额为负按 0 计。
//
// 累计钱包消耗与范围内口径一致地套用模型/令牌/渠道/分组/用户筛选；订阅点数、优惠券
// 与企业池支付行不扣个人钱包，不参与推算。测试额度净额口径与 GetUserQuotaAdjustment
// 完全一致：管理员未标记线下性质的调额，quota_adjust_marks 为事后更正的覆盖层。

const (
	// testQuotaAdjustRowCap 单次扫描调额审计日志的行数上限，防止无界扫描拖垮数据库。
	testQuotaAdjustRowCap = 20000
	// testQuotaMarkBatchSize 覆盖层标记按批查询的每批行数，避免超长 IN 列表。
	testQuotaMarkBatchSize = 500
)

// logStatFilter 通用日志统计的筛选条件，与列表/统计端点的查询参数同构。
type logStatFilter struct {
	// userIds 非空时限定用户范围（代理商视角由服务端传入）；nil 表示不限。
	userIds   []int
	username  string
	modelName string
	tokenName string
	channel   int
	group     string
}

// sumTestQuotaUsed 推算筛选范围内的测试额度消耗（口径见文件头注释）。
func sumTestQuotaUsed(filter logStatFilter, startTimestamp int64, endTimestamp int64) (int, error) {
	walletEnd, err := sumWalletQuotaByUser(filter, endTimestamp, true)
	if err != nil {
		return 0, err
	}
	userIds := make([]int, 0, len(walletEnd))
	for userId := range walletEnd {
		userIds = append(userIds, userId)
	}
	if len(userIds) == 0 {
		return 0, nil
	}
	grantedEnd, err := sumTestQuotaGrantedByUser(userIds, endTimestamp, true)
	if err != nil {
		return 0, err
	}

	walletStart := map[int]int{}
	grantedStart := map[int]int{}
	if startTimestamp != 0 {
		// 范围前的累计只需覆盖范围内有消耗的用户：其余用户截至结束时刻消耗为 0，
		// 推算出的测试额度消耗必然为 0。
		beforeFilter := filter
		beforeFilter.userIds = userIds
		if walletStart, err = sumWalletQuotaByUser(beforeFilter, startTimestamp, false); err != nil {
			return 0, err
		}
		if grantedStart, err = sumTestQuotaGrantedByUser(userIds, startTimestamp, false); err != nil {
			return 0, err
		}
	}

	total := 0
	for _, userId := range userIds {
		usedEnd := min(max(walletEnd[userId], 0), max(grantedEnd[userId], 0))
		usedStart := min(max(walletStart[userId], 0), max(grantedStart[userId], 0))
		if usedEnd > usedStart {
			total += usedEnd - usedStart
		}
	}
	return total, nil
}

// sumWalletQuotaByUser 按用户汇总截至 cutoff 的钱包消耗（quota）。
// cutoff 为 0 表示不设时间上限；inclusive 决定是否包含 cutoff 这一刻。
func sumWalletQuotaByUser(filter logStatFilter, cutoff int64, inclusive bool) (map[int]int, error) {
	tx := LOG_DB.Table("logs").Select(`user_id, COALESCE(SUM(CASE WHEN subscription_quota > 0 OR replace(COALESCE(other, ''), ' ', '') LIKE ? THEN 0 WHEN replace(COALESCE(other, ''), ' ', '') LIKE ? THEN 0 WHEN replace(COALESCE(other, ''), ' ', '') LIKE ? THEN 0 ELSE quota END), 0) AS wallet_quota`,
		`%"billing_source":"subscription"%`, `%"billing_source":"coupon"%`, `%"billing_source":"organization"%`).
		Where("type = ?", LogTypeConsume)

	var err error
	if len(filter.userIds) > 0 {
		tx = tx.Where("user_id IN ?", filter.userIds)
	}
	if tx, err = applyExplicitLogTextFilter(tx, "username", filter.username); err != nil {
		return nil, err
	}
	if filter.tokenName != "" {
		tx = tx.Where("token_name = ?", filter.tokenName)
	}
	if tx, err = applyExplicitLogTextFilter(tx, "model_name", filter.modelName); err != nil {
		return nil, err
	}
	if filter.channel != 0 {
		tx = tx.Where("channel_id = ?", filter.channel)
	}
	if filter.group != "" {
		tx = tx.Where(logGroupCol+" = ?", filter.group)
	}
	if cutoff != 0 {
		if inclusive {
			tx = tx.Where("created_at <= ?", cutoff)
		} else {
			tx = tx.Where("created_at < ?", cutoff)
		}
	}

	var rows []struct {
		UserId      int `gorm:"column:user_id"`
		WalletQuota int `gorm:"column:wallet_quota"`
	}
	if err := tx.Group("user_id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	result := make(map[int]int, len(rows))
	for _, row := range rows {
		result[row.UserId] = row.WalletQuota
	}
	return result, nil
}

// sumTestQuotaGrantedByUser 按用户汇总截至 cutoff 的测试额度净额：管理员未标记线下性质的
// 调额（user.quota_add / user.quota_subtract / user.quota_override）。
// 性质随审计日志 params 落库，quota_adjust_marks 有行则以其为准（空 mark = 显式改回测试额度）。
// action LIKE 是超集粗过滤，解析后必须精确校验用户 ID，避免 "target_user_id":1 命中 12。
func sumTestQuotaGrantedByUser(userIds []int, cutoff int64, inclusive bool) (map[int]int, error) {
	result := make(map[int]int, len(userIds))
	if len(userIds) == 0 {
		return result, nil
	}

	condition, args := quotaAdjustActionCondition()
	tx := LOG_DB.Model(&Log{}).
		Select("id, created_at, username, other").
		Where("type = ?", LogTypeManage).
		Where("("+condition+")", args...)
	if cutoff != 0 {
		if inclusive {
			tx = tx.Where("created_at <= ?", cutoff)
		} else {
			tx = tx.Where("created_at < ?", cutoff)
		}
	}
	var rows []manageAuditRow
	if err := tx.Order("id asc").Limit(testQuotaAdjustRowCap).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == testQuotaAdjustRowCap {
		common.SysError("test quota stat hit adjust audit row cap; test consumption may be understated")
	}

	records := make([]*BillingRechargeRecord, 0, len(rows))
	logIds := make([]int, 0, len(rows))
	for i := range rows {
		record := parseManageAuditRow(&rows[i])
		if record == nil || record.Source != BillingSourceUserAdjust || record.UserId <= 0 || !containsInt(userIds, record.UserId) {
			continue
		}
		records = append(records, record)
		logIds = append(logIds, record.LogId)
	}

	marks := make(map[int]*QuotaAdjustMark, len(logIds))
	for start := 0; start < len(logIds); start += testQuotaMarkBatchSize {
		batch, err := GetQuotaAdjustMarks(logIds[start:min(start+testQuotaMarkBatchSize, len(logIds))])
		if err != nil {
			return nil, err
		}
		for logId, mark := range batch {
			marks[logId] = mark
		}
	}

	for _, record := range records {
		mark := record.Mark
		if item, ok := marks[record.LogId]; ok && item != nil {
			mark = item.Mark
		}
		switch mark {
		case QuotaAdjustMarkOfflineRecharge, QuotaAdjustMarkOfflineRefund:
			// 已标记线下性质：真实资金，不计入测试额度。
		default:
			result[record.UserId] += record.Quota
		}
	}
	return result, nil
}
