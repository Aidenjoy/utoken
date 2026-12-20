package model

import (
	"github.com/QuantumNous/new-api/common"
)

// 测试额度「授予侧」汇总。
//
// 消耗侧（每一笔扣的是测试额度还是充值金额）已随 logs.funding_source + logs.test_quota
// 在写入时一次算定并落库，统计、账单与看板直接读原始列，不再现场推算；
// 历史上的「测试额度优先累计推算」（sumTestQuotaUsed / sumWalletQuotaByUser）已退役。
//
// 这里只保留授予侧净额汇总，供钱包页与运营工作台展示平台发放了多少测试额度。
// 口径与 GetUserQuotaAdjustment 完全一致：管理员未标记线下性质的调额，
// quota_adjust_marks 为事后更正的覆盖层。

const (
	// testQuotaAdjustRowCap 单次扫描调额审计日志的行数上限，防止无界扫描拖垮数据库。
	testQuotaAdjustRowCap = 20000
	// testQuotaMarkBatchSize 覆盖层标记按批查询的每批行数，避免超长 IN 列表。
	testQuotaMarkBatchSize = 500
)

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
