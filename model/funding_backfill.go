package model

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// 历史资金来源清洗（逐用户重放）
//
// 目标：把改造前只记「钱包扣了多少」的 consume/refund 日志补齐
// logs.funding_source + logs.test_quota，使统计与账单直接读原始列，
// 不再靠 other JSON LIKE + 累计优先现场推算。
//
// 做法：按用户把四类影响「测试额度」子池的事件合并后按时间重放——
//  ① logs type=3 调额审计行（quota_adjust_marks 为事后改标的覆盖层）：
//     未标记 = 测试额度授予/扣减，标记为线下 = 余额池，不动测试池；
//  ② logs type=2 钱包消费行（排除 coupon/subscription/organization 与渠道测试行）：
//     先扣测试池、不足再扣余额池；
//  ③ logs type=6 退款行：按同 task_id 已归属测试的净额对称回补；
//  ④ quota_transfers 与余额兑换的 subscription_orders：按普通钱包扣减先扣测试池。
//
// 行的资金来源判定以 tasks.private_data 为权威（任务行的 other 常常不带
// billing_source）；企业池计费行与任务行查不到任务的行既不推进钱包池也不改写——
// 企业池的测试/充值拆分取决于企业资金各自的来源（管理员发放/用户转入/线上充值），
// 需按企业整体重放，不能在逐用户重放里一刀切。
//
// 每行都从基准重算（非增量叠加），因此重复执行结果一致，天然幂等。
//
// 已知限制（清洗报告如实输出）：
//   - 「日志写了但钱包扣减失败/被跳过」的路径（MJ、SettleBilling 失败、批量刷写
//     余额不足跳过）在 logs 内不可判别，重放按日志视为已扣；
//   - WSS 分段多扣的部分无法从日志还原；
//   - 两者都靠收尾把测试池钳制到 [0, users.quota] 与重跑收敛。
// ---------------------------------------------------------------------------

const (
	// fundingBackfillOption 记录清洗任务的 cutoff 与完成标记（Option 表）。
	fundingBackfillOption = "FundingSourceBackfillV1"
	// fundingBackfillLogChunk 单次读取日志的批大小（按 id 游标）。
	fundingBackfillLogChunk = 5000
	// fundingBackfillUpdateChunk 单个事务内写回日志行的上限。
	fundingBackfillUpdateChunk = 500
)

// 事件类别：同一秒内按此顺序稳定排序（发放先于扣减、消费先于退款），
// 保证同秒事件的重放结果可复现。
const (
	fundingEventAdjust = iota
	fundingEventTransfer
	fundingEventSubscriptionOrder
	fundingEventConsume
	fundingEventRefund
)

// FundingBackfillScope 冻结的清洗范围（任务创建时刻快照，续跑保持不变）。
type FundingBackfillScope struct {
	// SourceMaxLogId 是发起时刻 logs 的最大 id：id <= 它的行属于历史行，
	// 会被重放并写回 funding_source/test_quota；id 更大的行由写入侧落列，
	// 重放只锚定其真实拆分参与池运算，绝不改写（避免用重放值覆盖权威值）。
	SourceMaxLogId int `json:"source_max_log_id"`
	// MinLogId 是发起时刻 logs 的最小 id。
	MinLogId int `json:"min_log_id"`
	// LogsTruncated 为 true 表示早期日志已被清理（MIN(id) > 1）：测试池起点不可知，
	// 此时钱包行一律留空（由读取侧回退 other JSON 兜底），且不写 users.test_quota。
	LogsTruncated bool `json:"logs_truncated"`
}

// NewFundingBackfillScope 冻结清洗范围。
func NewFundingBackfillScope() (FundingBackfillScope, error) {
	var scope FundingBackfillScope
	var row struct {
		MaxId int `gorm:"column:max_id"`
		MinId int `gorm:"column:min_id"`
	}
	if err := LOG_DB.Table("logs").
		Select("COALESCE(MAX(id), 0) AS max_id, COALESCE(MIN(id), 0) AS min_id").
		Scan(&row).Error; err != nil {
		return scope, err
	}
	scope.SourceMaxLogId = row.MaxId
	scope.MinLogId = row.MinId
	scope.LogsTruncated = row.MinId > 1
	return scope, nil
}

// FundingBackfillUserIds 按 id 游标取下一批用户。
func FundingBackfillUserIds(afterId int, limit int) ([]int, error) {
	if limit <= 0 {
		limit = 250
	}
	ids := make([]int, 0, limit)
	err := DB.Model(&User{}).Where("id > ?", afterId).Order("id").Limit(limit).Pluck("id", &ids).Error
	return ids, err
}

// FundingBackfillUserResult 单个用户的重放结果（汇总进清洗报告）。
type FundingBackfillUserResult struct {
	UserId int `json:"user_id"`
	// Pool 是重放所得的测试额度子池余额（未钳制）。
	Pool int `json:"pool"`
	// Written 是实际写入 users.test_quota 的值；PoolApplied=false 时不写。
	Written     int  `json:"written"`
	PoolApplied bool `json:"pool_applied"`
	// Clamped 表示重放池超出 [0, users.quota] 被钳制（历史脏数据的收敛点）。
	Clamped bool `json:"clamped"`
	// LogUpdated/LogSkipped/LogBlank 是日志行写回计数（写回/值未变跳过/留空）。
	LogUpdated int `json:"log_updated"`
	LogSkipped int `json:"log_skipped"`
	LogBlank   int `json:"log_blank"`
	// LogNotWallet 是不碰个人钱包因而既不推进测试池也不改写的行数（企业池计费行、
	// 任务行查不到任务）。
	LogNotWallet int `json:"log_not_wallet"`
}

// fundingLogEvent 单条 consume/refund 日志行的重放输入。
// other 原文在解析后即丢弃，避免大户的日志把内存撑爆。
type fundingLogEvent struct {
	id                int
	at                int64
	logType           int
	quota             int
	subscriptionQuota int
	fundingSource     string
	testQuota         int
	balanceQuota      int
	// fixedSource 非空表示本行不碰钱包（coupon/subscription/channel_test）。
	fixedSource string
	// notWallet 为 true 表示本行不碰个人钱包：企业池计费行（其测试/充值拆分由企业
	// 资金各自来源决定，需按企业整体重放）或任务行查不到任务（无法判定归属）。
	// 两者都既不推进钱包测试池，也不改写。
	notWallet bool
	// undecidable 为 true 表示 other 无法解析：既不能排除券/订阅/企业池，
	// 也不能确认真实扣了钱包，按「无法重建」留空。
	undecidable bool
	taskId      string
	// inScope 表示 id <= SourceMaxLogId，需要写回。
	inScope bool
}

// fundingReplayEvent 重放事件（日志行或非日志的钱包流出）。
type fundingReplayEvent struct {
	kind int
	at   int64
	id   int
	// quota：调额行带符号；消费/退款/转移/兑换为正 magnitude。
	quota int
	// testGrant：调额行未标记线下性质 = 测试额度授予/扣减。
	testGrant bool
	log       *fundingLogEvent
}

func (e fundingReplayEvent) less(o fundingReplayEvent) bool {
	if e.at != o.at {
		return e.at < o.at
	}
	if e.kind != o.kind {
		return e.kind < o.kind
	}
	return e.id < o.id
}

type fundingLogRow struct {
	Id                int
	CreatedAt         int64
	Type              int
	Quota             int
	SubscriptionQuota int
	FundingSource     string
	TestQuota         int
	BalanceQuota      int
	TokenName         string
	Content           string
	TokenId           int
	Other             string
}

type fundingLogOther struct {
	BillingSource string `json:"billing_source"`
	TaskId        string `json:"task_id"`
	OrgId         int    `json:"org_id"`
}

// fundingLogUpdate 一条待写回的日志行。needsWrite 为 false 表示目标值与现值一致，
// 跳过写入（重跑收敛时零写入）。
type fundingLogUpdate struct {
	logId               int
	source              string
	test                int
	balance             int
	migrateSubscription bool
	quota               int
	needsWrite          bool
}

// appendFundingLogUpdate 追加写回项，并按「目标值是否与现值不同」统计更新/跳过。
func appendFundingLogUpdate(updates *[]fundingLogUpdate, result *FundingBackfillUserResult, row *fundingLogEvent, update fundingLogUpdate) {
	update.needsWrite = update.migrateSubscription ||
		update.source != row.fundingSource || update.test != row.testQuota ||
		update.balance != row.balanceQuota
	if !update.needsWrite {
		result.LogSkipped++
		return
	}
	*updates = append(*updates, update)
}

// BackfillUserFunding 重放单个用户的全部钱包事件，回写日志行的 funding_source +
// test_quota（阶段 A）、把历史订阅行迁到 subscription_quota 真列（阶段 B），
// 并在行锁内把 users.test_quota 对齐为重放所得测试池（收尾钳制）。
func BackfillUserFunding(userId int, scope FundingBackfillScope) (FundingBackfillUserResult, error) {
	result := FundingBackfillUserResult{UserId: userId}
	if userId <= 0 {
		return result, nil
	}
	events, err := loadFundingReplayEvents(userId, scope)
	if err != nil {
		return result, err
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].less(events[j]) })

	pool := 0
	taskTestNet := make(map[string]int)
	updates := make([]fundingLogUpdate, 0, len(events))
	for i := range events {
		ev := &events[i]
		switch ev.kind {
		case fundingEventAdjust:
			if !ev.testGrant || scope.LogsTruncated {
				continue
			}
			if ev.quota > 0 {
				pool += ev.quota
			} else if ev.quota < 0 {
				// 调减与线上口径一致：先扣测试额度、不足再扣余额池。
				pool -= min(pool, -ev.quota)
			}
		case fundingEventTransfer, fundingEventSubscriptionOrder:
			if scope.LogsTruncated {
				continue
			}
			pool -= min(pool, ev.quota)
		case fundingEventConsume, fundingEventRefund:
			applyFundingLogEvent(ev.log, &pool, taskTestNet, &updates, &result, scope)
		}
	}

	updated, err := applyFundingLogUpdates(updates)
	if err != nil {
		return result, err
	}
	result.LogUpdated = updated
	result.Pool = pool

	if scope.LogsTruncated {
		// 早期日志已清理：测试池起点不可知，不写 users.test_quota（保持现值）。
		return result, nil
	}
	written, clamped, err := applyReplayedTestPool(userId, pool)
	if err != nil {
		return result, err
	}
	result.Written = written
	result.PoolApplied = true
	result.Clamped = clamped
	return result, nil
}

// applyFundingLogEvent 推进单条 consume/refund 日志行的池运算并生成写回值。
func applyFundingLogEvent(
	row *fundingLogEvent,
	pool *int,
	taskTestNet map[string]int,
	updates *[]fundingLogUpdate,
	result *FundingBackfillUserResult,
	scope FundingBackfillScope,
) {
	if row == nil {
		return
	}
	if row.notWallet {
		// 企业池行/无法判定归属的任务行：既不推进钱包测试池，也不改写。
		result.LogNotWallet++
		return
	}
	if !row.inScope {
		// 游标之后的新行已由写入侧落列：只锚定其真实拆分参与池运算，绝不改写。
		test := row.testQuota
		if test < 0 {
			test = 0
		}
		if test > row.quota {
			test = row.quota
		}
		if row.logType == LogTypeConsume {
			*pool -= test
			taskTestNet[row.taskId] += test
		} else {
			*pool += test
			taskTestNet[row.taskId] -= test
		}
		return
	}
	if row.undecidable {
		// other 无法解析：无法判定资金性质，留空由读取侧兜底，且不推进测试池。
		appendFundingLogUpdate(updates, result, row, fundingLogUpdate{logId: row.id, balance: row.quota})
		result.LogBlank++
		return
	}
	if row.fixedSource != "" {
		update := fundingLogUpdate{
			logId:   row.id,
			source:  row.fixedSource,
			balance: row.quota,
			// 历史订阅行把 quota 迁到 subscription_quota 真列（带 subscription_quota = 0
			// 守卫，重复执行不破坏已拆分行）。
			migrateSubscription: row.fixedSource == FundingSourceSubscription &&
				row.subscriptionQuota == 0 && row.quota != 0,
			quota: row.quota,
		}
		if update.migrateSubscription {
			update.balance = 0
		}
		if row.fixedSource == FundingSourceChannelTest {
			// 渠道测试行不扣任何用户/企业资金：两个子列恒 0。
			update.balance = 0
		}
		appendFundingLogUpdate(updates, result, row, update)
		return
	}
	if scope.LogsTruncated {
		// 早期日志已清理：钱包行的测试池起点不可知，留空由读取侧兜底。
		appendFundingLogUpdate(updates, result, row, fundingLogUpdate{logId: row.id, balance: row.quota})
		result.LogBlank++
		return
	}

	var test int
	if row.logType == LogTypeConsume {
		test = min(*pool, row.quota)
		if test < 0 {
			test = 0
		}
		*pool -= test
		taskTestNet[row.taskId] += test
	} else {
		// 退款按原扣减拆分对称回补：只回补该任务已由测试额度承担的净额，
		// 回查不到（缺消费行/历史未清洗）则全额回余额池，绝不虚增测试额度。
		test = min(row.quota, max(0, taskTestNet[row.taskId]))
		*pool += test
		taskTestNet[row.taskId] -= test
	}
	appendFundingLogUpdate(updates, result, row, fundingLogUpdate{
		logId:   row.id,
		source:  DeriveWalletFundingSource(row.quota, test),
		test:    test,
		balance: row.quota - test,
	})
}

// applyFundingLogUpdates 分批写回日志行，返回实际发生变更的行数。
func applyFundingLogUpdates(updates []fundingLogUpdate) (int, error) {
	updated := 0
	for start := 0; start < len(updates); start += fundingBackfillUpdateChunk {
		end := min(start+fundingBackfillUpdateChunk, len(updates))
		chunk := updates[start:end]
		err := LOG_DB.Transaction(func(tx *gorm.DB) error {
			for _, update := range chunk {
				values := map[string]any{
					"funding_source": update.source,
					"test_quota":     update.test,
					"balance_quota":  update.balance,
				}
				if update.migrateSubscription {
					values["subscription_quota"] = update.quota
					values["quota"] = 0
				}
				res := tx.Model(&Log{}).Where("id = ?", update.logId).Updates(values)
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected > 0 {
					updated++
				}
			}
			return nil
		})
		if err != nil {
			return updated, err
		}
	}
	return updated, nil
}

// applyReplayedTestPool 在行锁内把重放所得测试池写入 users.test_quota，
// 恒钳制在 [0, users.quota]（兜底一切可能破坏不变式的历史路径）。
func applyReplayedTestPool(userId int, pool int) (int, bool, error) {
	written := 0
	clamped := false
	err := DB.Transaction(func(tx *gorm.DB) error {
		var user User
		if err := lockForUpdate(tx).Select("id", "quota", "test_quota").
			Where("id = ?", userId).First(&user).Error; err != nil {
			return err
		}
		value := pool
		if value < 0 {
			value = 0
			clamped = true
		}
		if value > user.Quota {
			value = user.Quota
			clamped = true
		}
		written = value
		if user.TestQuota == value {
			return nil
		}
		return tx.Model(&User{}).Where("id = ?", userId).Update("test_quota", value).Error
	})
	return written, clamped, err
}

func loadFundingReplayEvents(userId int, scope FundingBackfillScope) ([]fundingReplayEvent, error) {
	adjustEvents, err := loadQuotaAdjustEvents(userId)
	if err != nil {
		return nil, err
	}
	logEvents, err := loadFundingLogEvents(userId, scope)
	if err != nil {
		return nil, err
	}
	outflowEvents, err := loadWalletOutflowEvents(userId)
	if err != nil {
		return nil, err
	}
	events := make([]fundingReplayEvent, 0, len(adjustEvents)+len(logEvents)+len(outflowEvents))
	events = append(events, adjustEvents...)
	events = append(events, logEvents...)
	events = append(events, outflowEvents...)
	return events, nil
}

// loadQuotaAdjustEvents 读取该用户的调额审计行（type=3）。性质以 quota_adjust_marks
// 覆盖层为准，无覆盖行时沿用审计日志 params 里记录的性质；未标记即测试额度。
func loadQuotaAdjustEvents(userId int) ([]fundingReplayEvent, error) {
	condition, args := quotaAdjustActionCondition()
	var rows []manageAuditRow
	err := LOG_DB.Model(&Log{}).
		Select("id, created_at, username, other").
		Where("type = ?", LogTypeManage).
		Where("("+condition+")", args...).
		Where("other LIKE ?", fmt.Sprintf(`%%"target_user_id":%d%%`, userId)).
		Order("id").
		Find(&rows).Error
	if err != nil {
		return nil, err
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
		return nil, err
	}
	events := make([]fundingReplayEvent, 0, len(records))
	for _, record := range records {
		mark := record.Mark
		if item, ok := marks[record.LogId]; ok && item != nil {
			mark = item.Mark
		}
		events = append(events, fundingReplayEvent{
			kind:      fundingEventAdjust,
			at:        record.CreatedAt,
			id:        record.LogId,
			quota:     record.Quota,
			testGrant: mark == "",
		})
	}
	return events, nil
}

// loadFundingLogEvents 按 id 游标读取该用户全部 consume/refund 日志行并解析资金性质。
func loadFundingLogEvents(userId int, scope FundingBackfillScope) ([]fundingReplayEvent, error) {
	events := make([]fundingReplayEvent, 0, 128)
	lastId := 0
	for {
		var rows []fundingLogRow
		err := LOG_DB.Table("logs").
			Select("id, created_at, type, quota, subscription_quota, funding_source, test_quota, balance_quota, token_name, content, token_id, other").
			Where("user_id = ? AND type IN ?", userId, []int{LogTypeConsume, LogTypeRefund}).
			Where("id > ?", lastId).
			Order("id").
			Limit(fundingBackfillLogChunk).
			Find(&rows).Error
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			break
		}
		chunk := make([]*fundingLogEvent, 0, len(rows))
		taskIds := make([]string, 0, len(rows))
		for i := range rows {
			row := &rows[i]
			if row.Id > lastId {
				lastId = row.Id
			}
			event := parseFundingLogRow(row, scope)
			chunk = append(chunk, event)
			if event.taskId != "" {
				taskIds = append(taskIds, event.taskId)
			}
		}
		taskMetas, err := loadFundingTaskMetas(taskIds)
		if err != nil {
			return nil, err
		}
		for _, event := range chunk {
			if event.taskId != "" {
				applyFundingTaskSource(event, taskMetas)
			}
			kind := fundingEventConsume
			if event.logType == LogTypeRefund {
				kind = fundingEventRefund
			}
			events = append(events, fundingReplayEvent{
				kind: kind,
				at:   event.at,
				id:   event.id,
				log:  event,
			})
		}
		if len(rows) < fundingBackfillLogChunk {
			break
		}
	}
	return events, nil
}

type fundingTaskMeta struct {
	BillingSource string
	OrgId         int
}

func loadFundingTaskMetas(taskIds []string) (map[string]fundingTaskMeta, error) {
	metas := make(map[string]fundingTaskMeta, len(taskIds))
	if len(taskIds) == 0 {
		return metas, nil
	}
	var tasks []struct {
		TaskID      string
		PrivateData TaskPrivateData
	}
	if err := DB.Table("tasks").Select("task_id, private_data").
		Where("task_id IN ?", taskIds).Find(&tasks).Error; err != nil {
		return nil, err
	}
	for _, task := range tasks {
		metas[task.TaskID] = fundingTaskMeta{
			BillingSource: task.PrivateData.BillingSource,
			OrgId:         task.PrivateData.OrgId,
		}
	}
	return metas, nil
}

// applyFundingTaskSource 用 tasks.private_data 覆盖任务行的资金来源判定：任务行以任务
// 为权威（other 常缺 billing_source）。查不到任务的行无法判定归属，按不碰钱包处理。
func applyFundingTaskSource(event *fundingLogEvent, metas map[string]fundingTaskMeta) {
	meta, ok := metas[event.taskId]
	if !ok {
		event.notWallet = true
		event.fixedSource = ""
		return
	}
	switch meta.BillingSource {
	case FundingSourceOrganization:
		event.notWallet = true
		event.fixedSource = ""
	case FundingSourceCoupon, FundingSourceSubscription:
		event.notWallet = false
		event.fixedSource = meta.BillingSource
	default:
		event.notWallet = false
		event.fixedSource = ""
	}
}

func parseFundingLogRow(row *fundingLogRow, scope FundingBackfillScope) *fundingLogEvent {
	event := &fundingLogEvent{
		id:                row.Id,
		at:                row.CreatedAt,
		logType:           row.Type,
		quota:             row.Quota,
		subscriptionQuota: row.SubscriptionQuota,
		fundingSource:     row.FundingSource,
		testQuota:         row.TestQuota,
		balanceQuota:      row.BalanceQuota,
		inScope:           row.Id <= scope.SourceMaxLogId,
	}
	other := fundingLogOther{}
	raw := strings.TrimSpace(row.Other)
	if raw != "" {
		if err := common.UnmarshalJsonStr(raw, &other); err != nil {
			// other 无法解析：既不能排除券/订阅/企业池，也不能确认真实扣了钱包。
			event.undecidable = true
			return event
		}
	}
	event.taskId = other.TaskId
	switch other.BillingSource {
	case FundingSourceCoupon, FundingSourceSubscription:
		event.fixedSource = other.BillingSource
		return event
	case FundingSourceOrganization:
		// 企业池行：拆分取决于企业资金各自的来源，不在逐用户重放里一刀切。
		event.notWallet = true
		return event
	}
	// 渠道测试行：不扣任何用户资金。判别式与写入侧一致（token_name/content 固定、
	// 无令牌、other 不带 billing_source）。
	if row.TokenName == "模型测试" && row.Content == "模型测试" && row.TokenId == 0 &&
		!strings.Contains(row.Other, `"billing_source"`) {
		event.fixedSource = FundingSourceChannelTest
	}
	return event
}

// loadWalletOutflowEvents 读取不经日志落库的钱包流出：钱包转企业池与余额兑换订阅。
// 两者按普通钱包扣减处理（先扣测试额度、不足再扣余额池）。
func loadWalletOutflowEvents(userId int) ([]fundingReplayEvent, error) {
	events := make([]fundingReplayEvent, 0, 16)
	var transfers []QuotaTransfer
	if err := DB.Model(&QuotaTransfer{}).
		Select("id, user_id, quota, created_at").
		Where("user_id = ?", userId).
		Order("id").
		Find(&transfers).Error; err != nil {
		return nil, err
	}
	for _, transfer := range transfers {
		if transfer.Quota <= 0 {
			continue
		}
		events = append(events, fundingReplayEvent{
			kind:  fundingEventTransfer,
			at:    transfer.CreatedAt,
			id:    transfer.Id,
			quota: transfer.Quota,
		})
	}

	var orders []SubscriptionOrder
	if err := DB.Model(&SubscriptionOrder{}).
		Select("id, user_id, status, create_time, complete_time, payment_provider, provider_payload").
		Where("user_id = ? AND payment_provider = ?", userId, PaymentProviderBalance).
		Order("id").
		Find(&orders).Error; err != nil {
		return nil, err
	}
	for _, order := range orders {
		if order.Status != common.TopUpStatusSuccess {
			continue
		}
		charged := parseChargedQuotaPayload(order.ProviderPayload)
		if charged <= 0 {
			continue
		}
		at := order.CompleteTime
		if at <= 0 {
			at = order.CreateTime
		}
		events = append(events, fundingReplayEvent{
			kind:  fundingEventSubscriptionOrder,
			at:    at,
			id:    order.Id,
			quota: charged,
		})
	}
	return events, nil
}

// parseChargedQuotaPayload 解析余额兑换订阅订单记录的实扣额度（charged_quota=N）。
func parseChargedQuotaPayload(payload string) int {
	const prefix = "charged_quota="
	index := strings.Index(payload, prefix)
	if index < 0 {
		return 0
	}
	rest := payload[index+len(prefix):]
	if end := strings.IndexAny(rest, "&;, "); end >= 0 {
		rest = rest[:end]
	}
	value, err := strconv.Atoi(strings.TrimSpace(rest))
	if err != nil || value < 0 {
		return 0
	}
	return value
}

// ---------------------------------------------------------------------------
// 阶段 C：quota_data.test_quota 回填
// ---------------------------------------------------------------------------

// FundingBackfillQuotaDataResult quota_data 回填结果。
type FundingBackfillQuotaDataResult struct {
	Buckets     int `json:"buckets"`
	RowsUpdated int `json:"rows_updated"`
	// Skipped 是没有任何 quota_data 行的桶（DataExport 曾关闭的部署）：不凭空造行。
	Skipped int `json:"skipped"`
}

type fundingQuotaDataLogRow struct {
	Id         int
	UserId     int
	Username   string
	ModelName  string
	CreatedAt  int64
	Type       int
	Other      string
	UseGroup   string
	TokenId    int
	ChannelId  int
	TestQuota  int
	TaskSettle bool
}

type fundingQuotaDataBucket struct {
	total   int64
	touched bool
}

// BackfillQuotaDataTestQuota 按与实时写入（LogQuotaData）一致的桶键聚合
// logs.test_quota 并 overwrite quota_data.test_quota。
//
// 桶键 = 用户 × 企业 × 模型 × 小时 × 分组 × 令牌 × 渠道（不含 node_name）。
// 历史回填曾硬编码 node_name = ”，与实时写入键（common.NodeName）不一致，
// 多节点部署会漏行；此处按不含 node_name 的键匹配全部行，把桶总额写进首行、
// 其余行归零，保证跨行 SUM 恒等于日志聚合值。
//
// 只处理含游标内历史行的桶：纯新桶的 quota_data 已由写入侧维护，不重复改写。
// 桶内同时存在游标后的新行时，其真实 test_quota 一并计入总额，overwrite 不丢账。
// 幂等：每次都从日志重算总额后 overwrite，重复运行收敛。
func BackfillQuotaDataTestQuota(scope FundingBackfillScope) (FundingBackfillQuotaDataResult, error) {
	var result FundingBackfillQuotaDataResult
	buckets := make(map[backfillBucketKey]*fundingQuotaDataBucket)
	lastId := 0
	for {
		var rows []fundingQuotaDataLogRow
		err := LOG_DB.Table("logs").
			Select("id, user_id, username, model_name, created_at, type, other, "+logGroupCol+" AS use_group, token_id, channel_id, test_quota, COALESCE(task_settle, "+commonFalseVal+") AS task_settle").
			Where("type IN ?", []int{LogTypeConsume, LogTypeRefund}).
			Where("id > ?", lastId).
			Order("id").
			Limit(fundingBackfillLogChunk).
			Find(&rows).Error
		if err != nil {
			return result, err
		}
		if len(rows) == 0 {
			break
		}
		others := make([]fundingLogOther, len(rows))
		parsed := make([]bool, len(rows))
		taskIds := make([]string, 0, len(rows))
		for i := range rows {
			if strings.TrimSpace(rows[i].Other) == "" {
				parsed[i] = true
				continue
			}
			if common.UnmarshalJsonStr(rows[i].Other, &others[i]) != nil {
				continue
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
			if err := DB.Table("tasks").Select("task_id, submit_time, private_data").
				Where("task_id IN ?", taskIds).Find(&tasks).Error; err == nil {
				for _, task := range tasks {
					taskMetas[task.TaskID] = taskMeta{
						Hour:  task.SubmitTime - (task.SubmitTime % 3600),
						OrgId: task.PrivateData.OrgId,
					}
				}
			}
		}
		for i := range rows {
			if rows[i].Id > lastId {
				lastId = rows[i].Id
			}
			if !parsed[i] {
				continue
			}
			other := others[i]
			hour := rows[i].CreatedAt - (rows[i].CreatedAt % 3600)
			orgId := other.OrgId
			if meta, ok := taskMetas[other.TaskId]; ok {
				// 差额结算/退款行按任务提交时刻归桶（RecordTaskBillingLog 的
				// QuotaDataCreatedAt 口径），与实时写入一致。
				if rows[i].TaskSettle || rows[i].Type == LogTypeRefund {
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
			bucket := buckets[key]
			if bucket == nil {
				bucket = &fundingQuotaDataBucket{}
				buckets[key] = bucket
			}
			signed := int64(rows[i].TestQuota)
			if rows[i].Type == LogTypeRefund {
				signed = -signed
			}
			bucket.total += signed
			if rows[i].Id <= scope.SourceMaxLogId {
				bucket.touched = true
			}
		}
		if len(rows) < fundingBackfillLogChunk {
			break
		}
	}

	for key, bucket := range buckets {
		if !bucket.touched {
			continue
		}
		result.Buckets++
		var ids []int
		err := DB.Table("quota_data").Select("id").
			Where("user_id = ? AND org_id = ? AND username = ? AND model_name = ? AND created_at = ? AND use_group = ? AND token_id = ? AND channel_id = ?",
				key.UserId, key.OrgId, key.Username, key.ModelName, key.Hour, key.UseGroup, key.TokenId, key.ChannelId).
			Order("id").Pluck("id", &ids).Error
		if err != nil {
			return result, err
		}
		if len(ids) == 0 {
			result.Skipped++
			continue
		}
		for i, id := range ids {
			value := 0
			if i == 0 {
				value = int(bucket.total)
			}
			res := DB.Table("quota_data").Where("id = ?", id).Update("test_quota", value)
			if res.Error != nil {
				return result, res.Error
			}
			if res.RowsAffected > 0 {
				result.RowsUpdated++
			}
		}
	}
	return result, nil
}

// SetFundingBackfillOption 记录清洗任务的 cutoff/完成标记，供运维核对与重跑判断。
func SetFundingBackfillOption(value string) error {
	var opt Option
	err := DB.Where(commonKeyCol+" = ?", fundingBackfillOption).First(&opt).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	opt.Key = fundingBackfillOption
	opt.Value = value
	return DB.Save(&opt).Error
}
