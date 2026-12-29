package model

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// 账单中心：充值/加额流水与消耗明细的查询模型。
// 充值流水由四类来源合并：在线支付(top_ups)、管理员对用户手动调额、
// 管理员对企业额度池调额（后两者只有管理审计日志，无独立台账表）、
// 用户自助把钱包余额转入企业池(quota_transfers)。
// 每笔资金按来源定性为线上（用户自助刷卡）、线下（客户线下打款后由管理员调额，
// 且该调额行已被标记为线下充值/线下退款，见 quota_adjust_marks）或内部转移
// （客户账户之间搬运，不产生新资金）；未标记的调额行是测试额度增减，
// 不属于外部资金。各口径分开统计才能对得清账。
const (
	BillingSourceOnlineTopup = "online_topup"
	BillingSourceUserAdjust  = "user_adjust"
	BillingSourceOrgAdjust   = "org_adjust"
	// 自助转移：用户把自己钱包余额转进企业额度池，一次转移展开成两条明细。
	// 它不是新的资金流入（钱在入账那行已定性为线上或线下），所以单独归类为
	// "内部转移"，不计入 InflowQuota/OutflowQuota，避免同一笔钱被重复统计。
	BillingSourceWalletTransferIn  = "wallet_transfer_in"
	BillingSourceWalletTransferOut = "wallet_transfer_out"
)

// billingRechargeCap 单次查询每个来源最多返回的记录数，
// 防止无界扫描审计日志/充值表拖垮数据库。
const billingRechargeCap = 20000

type BillingRechargeRecord struct {
	Source        string  `json:"source"`
	CreatedAt     int64   `json:"created_at"`
	UserId        int     `json:"user_id"`
	Username      string  `json:"username"`
	OrgId         int     `json:"org_id"`
	OrgName       string  `json:"org_name"`
	Quota         int     `json:"quota"`
	Money         float64 `json:"money"`
	PaymentMethod string  `json:"payment_method"`
	TradeNo       string  `json:"trade_no"`
	Operator      string  `json:"operator"`
	Action        string  `json:"action"`
	// LogId 仅调额记录有值：对应审计日志行 ID，是线下标记（quota_adjust_marks）的键。
	LogId int `json:"log_id"`
	// Mark 为线下性质标记：offline_recharge/offline_refund，空串=未标记（测试额度增减）。
	Mark string `json:"mark"`
}

// BillingRechargeStat 充值流水汇总。
//
// 口径按资金来源三分，互不重叠：
//   - 线上 OnlineInflowQuota：用户自助在线支付入账
//   - 线下 OfflineInflowQuota：客户线下打款后由管理员调增、且已标记为线下充值
//   - 内部 TransferInQuota/TransferOutQuota：钱包 ↔ 企业池自助搬运，不产生新资金
//
// 未标记的调额行是测试额度增减，只进 TestQuotaTotal 与 TotalQuota，
// 不进任何外部资金口径；标记为线下退款（调减）计入 OutflowQuota。
// InflowQuota/OutflowQuota 只统计外部资金（线上+已标记线下），所以"总充值"永远是
// 真金白银的入口金额，不会被内部转移重复计入。
// TotalQuota 是全部带符号记录之和：两个维度都在筛选范围内时转移天然净零，
// 只筛一侧时只剩该侧那条记录，因此 TotalQuota 恒等于所选对象的余额变化。
type BillingRechargeStat struct {
	Count              int `json:"count"`
	TotalQuota         int `json:"total_quota"`
	InflowQuota        int `json:"inflow_quota"`
	OutflowQuota       int `json:"outflow_quota"`
	OnlineInflowQuota  int `json:"online_inflow_quota"`
	OfflineInflowQuota int `json:"offline_inflow_quota"`
	TransferInQuota    int `json:"transfer_in_quota"`
	TransferOutQuota   int `json:"transfer_out_quota"`
	TestQuotaTotal     int `json:"test_quota_total"`
	BalanceQuota       int `json:"balance_quota"`
}

// BillingConsumptionStat 消耗明细汇总。ConsumeQuota/RefundQuota 只统计日志消耗与退款，
// PurchaseQuota 单列「购买订阅」实付金额（读时合并的不可变订单行），两者不再相加。
// TestQuota 直接汇总 logs.test_quota 原始列（退款行按类型带符号冲销）。
type BillingConsumptionStat struct {
	RequestCount  int64 `json:"request_count"`
	ConsumeQuota  int64 `json:"consume_quota"`
	RefundQuota   int64 `json:"refund_quota"`
	CouponQuota   int64 `json:"coupon_quota"`
	TestQuota     int64 `json:"test_quota"`
	PurchaseQuota int64 `json:"purchase_quota"`
	TotalTokens   int64 `json:"total_tokens"`
	BalanceQuota  int   `json:"balance_quota"`
}

func containsInt(ids []int, target int) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}

// topUpGrantedQuota 按支付渠道还原订单实际到账额度，规则与补单逻辑保持一致。
func topUpGrantedQuota(topUp *TopUp) int {
	switch topUp.PaymentProvider {
	case PaymentProviderStripe:
		return int(math.Round(topUp.Money * common.QuotaPerUnit))
	case PaymentProviderCreem:
		return int(topUp.Amount)
	default:
		return int(math.Round(float64(topUp.Amount) * common.QuotaPerUnit))
	}
}

var quotaDisplayNumberRe = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?`)

// quotaFromDisplayValue 把审计日志中展示态金额（如 "＄12.000000 额度"）的数字部分
// 还原为 quota 整数。仅用于历史数据兜底：新写入的审计参数已带数值字段。
func quotaFromDisplayValue(value float64) int {
	switch operation_setting.GetQuotaDisplayType() {
	case operation_setting.QuotaDisplayTypeCNY:
		rate := operation_setting.USDExchangeRate
		if rate <= 0 {
			rate = 1
		}
		return int(math.Round(value / rate * common.QuotaPerUnit))
	case operation_setting.QuotaDisplayTypeCustom:
		rate := operation_setting.GetGeneralSetting().CustomCurrencyExchangeRate
		if rate <= 0 {
			rate = 1
		}
		return int(math.Round(value / rate * common.QuotaPerUnit))
	case operation_setting.QuotaDisplayTypeTokens:
		return int(math.Round(value))
	default:
		return int(math.Round(value * common.QuotaPerUnit))
	}
}

func parseQuotaDisplay(text string) (int, bool) {
	match := quotaDisplayNumberRe.FindString(text)
	if match == "" {
		return 0, false
	}
	value, err := strconv.ParseFloat(match, 64)
	if err != nil {
		return 0, false
	}
	return quotaFromDisplayValue(value), true
}

func paramInt(params map[string]interface{}, key string) (int, bool) {
	raw, ok := params[key]
	if !ok {
		return 0, false
	}
	switch v := raw.(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	case int64:
		return int(v), true
	}
	return 0, false
}

func paramString(params map[string]interface{}, key string) string {
	if raw, ok := params[key].(string); ok {
		return raw
	}
	return ""
}

// adjustQuotaFromParams 从调额审计参数还原带符号的额度变化：
// 优先数值字段（新数据），回退解析展示态字符串（历史数据）。
func adjustQuotaFromParams(action string, params map[string]interface{}) (int, bool) {
	switch action {
	case "user.quota_add":
		if v, ok := paramInt(params, "quota_value"); ok {
			return v, true
		}
		v, ok := parseQuotaDisplay(paramString(params, "quota"))
		return v, ok
	case "user.quota_subtract":
		if v, ok := paramInt(params, "quota_value"); ok {
			return -v, true
		}
		v, ok := parseQuotaDisplay(paramString(params, "quota"))
		return -v, ok
	case "user.quota_override":
		from, fromOk := paramInt(params, "from_value")
		to, toOk := paramInt(params, "to_value")
		if !fromOk || !toOk {
			fromParsed, fromParseOk := parseQuotaDisplay(paramString(params, "from"))
			toParsed, toParseOk := parseQuotaDisplay(paramString(params, "to"))
			if !fromParseOk || !toParseOk {
				return 0, false
			}
			from, to = fromParsed, toParsed
		}
		return to - from, true
	case "org.quota_adjust":
		return paramInt(params, "delta")
	}
	return 0, false
}

// BillingScopeMode 账单中心单个筛选维度（用户/企业）的模式。
type BillingScopeMode int

const (
	// BillingScopeAll 不限定该维度：纳入该维度全部对象。
	BillingScopeAll BillingScopeMode = iota
	// BillingScopeNone 排除该维度：不产生任何该维度记录。
	BillingScopeNone
	// BillingScopeIds 限定该维度：仅纳入 Ids 内对象。
	BillingScopeIds
)

// BillingScope 账单中心一个筛选维度的三态描述。
type BillingScope struct {
	Mode BillingScopeMode
	Ids  []int
}

// match 判断单个对象是否落在该维度筛选内。
func (s BillingScope) match(id int) bool {
	switch s.Mode {
	case BillingScopeNone:
		return false
	case BillingScopeIds:
		return containsInt(s.Ids, id)
	default:
		return true
	}
}

func collectOnlineTopupRecords(userScope BillingScope, startTimestamp, endTimestamp int64) ([]*BillingRechargeRecord, error) {
	if userScope.Mode == BillingScopeNone {
		return nil, nil
	}
	tx := DB.Model(&TopUp{}).Where("status = ?", common.TopUpStatusSuccess)
	if userScope.Mode == BillingScopeIds {
		tx = tx.Where("user_id IN ?", userScope.Ids)
	}
	if startTimestamp != 0 {
		tx = tx.Where("create_time >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("create_time <= ?", endTimestamp)
	}
	var topups []*TopUp
	if err := tx.Order("id desc").Limit(billingRechargeCap).Find(&topups).Error; err != nil {
		return nil, err
	}
	records := make([]*BillingRechargeRecord, 0, len(topups))
	for _, topUp := range topups {
		// 历史订单可能没有 complete_time，回退到下单时间避免时间列为空
		createdAt := topUp.CompleteTime
		if createdAt == 0 {
			createdAt = topUp.CreateTime
		}
		records = append(records, &BillingRechargeRecord{
			Source:        BillingSourceOnlineTopup,
			CreatedAt:     createdAt,
			UserId:        topUp.UserId,
			OrgId:         topUp.OrgId,
			Quota:         topUpGrantedQuota(topUp),
			Money:         topUp.Money,
			PaymentMethod: topUp.PaymentMethod,
			TradeNo:       topUp.TradeNo,
			Action:        topUp.PaymentProvider,
		})
	}
	return records, nil
}

type manageAuditRow struct {
	Id        int    `gorm:"column:id"`
	CreatedAt int64  `gorm:"column:created_at"`
	Username  string `gorm:"column:username"`
	Other     string `gorm:"column:other"`
}

var quotaAdjustActions = []string{"user.quota_add", "user.quota_subtract", "user.quota_override", "org.quota_adjust"}

// quotaAdjustActionCondition 拼审计日志的 action LIKE 过滤条件（other 列内嵌 JSON）。
func quotaAdjustActionCondition() (string, []interface{}) {
	condition := ""
	args := make([]interface{}, 0, len(quotaAdjustActions))
	for i, action := range quotaAdjustActions {
		if i > 0 {
			condition += " OR "
		}
		condition += "other LIKE ?"
		args = append(args, "%\"action\":\""+action+"\"%")
	}
	return condition, args
}

// parseManageAuditRow 把一行调额审计日志解析为充值流水记录；非调额行返回 nil。
func parseManageAuditRow(row *manageAuditRow) *BillingRechargeRecord {
	otherMap, _ := common.StrToMap(row.Other)
	op, _ := otherMap["op"].(map[string]interface{})
	if op == nil {
		return nil
	}
	action := paramString(op, "action")
	params, _ := op["params"].(map[string]interface{})
	if params == nil {
		return nil
	}
	quota, ok := adjustQuotaFromParams(action, params)
	if !ok {
		return nil
	}
	record := &BillingRechargeRecord{
		Source:    BillingSourceUserAdjust,
		CreatedAt: row.CreatedAt,
		Operator:  row.Username,
		Action:    action,
		Quota:     quota,
		LogId:     row.Id,
	}
	if action == "org.quota_adjust" {
		orgId, orgOk := paramInt(params, "id")
		if !orgOk {
			return nil
		}
		record.Source = BillingSourceOrgAdjust
		record.OrgId = orgId
		record.OrgName = paramString(params, "name")
	} else {
		targetUserId, _ := paramInt(params, "target_user_id")
		record.UserId = targetUserId
	}
	record.Mark = adjustMarkFromParams(quota, params)
	return record
}

// adjustMarkFromParams 读取调额时当场选择的资金性质。性质随审计日志落库，
// 因此在 logs.id 恒为 0 的 ClickHouse 上同样可用；quota_adjust_marks 仍可事后覆盖。
// 方向必须与额度符号一致，非法值一律退回未标记（测试额度），避免脏数据错记真实收入。
func adjustMarkFromParams(quota int, params map[string]interface{}) string {
	switch paramString(params, "mark") {
	case QuotaAdjustMarkOfflineRecharge:
		if quota > 0 {
			return QuotaAdjustMarkOfflineRecharge
		}
	case QuotaAdjustMarkOfflineRefund:
		if quota < 0 {
			return QuotaAdjustMarkOfflineRefund
		}
	}
	return ""
}

// LookupQuotaAdjustRecord 按审计日志行 ID 取单条调额记录及其带符号额度，
// 供线下标记接口校验目标确实是调额行。非调额行返回 (nil, 0, nil)。
func LookupQuotaAdjustRecord(logId int) (*BillingRechargeRecord, int, error) {
	var row manageAuditRow
	err := LOG_DB.Model(&Log{}).
		Select("id, created_at, username, other").
		Where("id = ? AND type = ?", logId, LogTypeManage).
		First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, 0, nil
		}
		return nil, 0, err
	}
	record := parseManageAuditRow(&row)
	if record == nil {
		return nil, 0, nil
	}
	return record, record.Quota, nil
}

func collectAdjustRecords(userScope, orgScope BillingScope, startTimestamp, endTimestamp int64) ([]*BillingRechargeRecord, error) {
	condition, args := quotaAdjustActionCondition()
	tx := LOG_DB.Model(&Log{}).
		Select("id, created_at, username, other").
		Where("type = ?", LogTypeManage).
		Where("("+condition+")", args...)
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}
	var rows []manageAuditRow
	if err := tx.Order("created_at desc").Limit(billingRechargeCap).Find(&rows).Error; err != nil {
		return nil, err
	}

	records := make([]*BillingRechargeRecord, 0, len(rows))
	for i := range rows {
		record := parseManageAuditRow(&rows[i])
		if record == nil {
			continue
		}
		if record.Source == BillingSourceOrgAdjust {
			if !orgScope.match(record.OrgId) {
				continue
			}
		} else if !userScope.match(record.UserId) {
			continue
		}
		records = append(records, record)
	}
	return records, nil
}

func attachBillingUsernames(records []*BillingRechargeRecord) error {
	ids := make([]int, 0, len(records))
	seen := make(map[int]bool)
	for _, record := range records {
		if record.UserId != 0 && !seen[record.UserId] {
			seen[record.UserId] = true
			ids = append(ids, record.UserId)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	type userRow struct {
		Id       int    `gorm:"column:id"`
		Username string `gorm:"column:username"`
	}
	var users []userRow
	if err := DB.Table("users").Select("id, username").Where("id IN ?", ids).Find(&users).Error; err != nil {
		return err
	}
	nameById := make(map[int]string, len(users))
	for _, user := range users {
		nameById[user.Id] = user.Username
	}
	for _, record := range records {
		record.Username = nameById[record.UserId]
		if record.Source == BillingSourceWalletTransferIn || record.Source == BillingSourceWalletTransferOut {
			// 自助转移没有管理员，操作人就是转出用户本人
			record.Operator = record.Username
		}
	}
	return nil
}

// attachBillingOrgNames 回填企业名（展示名优先，与 orgAuditName 一致）。
// 管理员调额记录已从审计参数带上操作当时的企业名，只在缺失时补当前名，
// 不覆盖历史快照。
func attachBillingOrgNames(records []*BillingRechargeRecord) error {
	ids := make([]int, 0, len(records))
	seen := make(map[int]bool)
	for _, record := range records {
		if record.OrgId != 0 && record.OrgName == "" && !seen[record.OrgId] {
			seen[record.OrgId] = true
			ids = append(ids, record.OrgId)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var orgs []Organization
	if err := DB.Select("id, name, display_name").Where("id IN ?", ids).Find(&orgs).Error; err != nil {
		return err
	}
	nameById := make(map[int]string, len(orgs))
	for _, org := range orgs {
		nameById[org.Id] = org.DisplayName
		if org.DisplayName == "" {
			nameById[org.Id] = org.Name
		}
	}
	for _, record := range records {
		if record.OrgName == "" {
			record.OrgName = nameById[record.OrgId]
		}
	}
	return nil
}

// collectWalletTransferRecords 把转移台账展开成成对明细。
// 两条记录各归属一个筛选维度：转出记录随用户维度、转入记录随企业维度，
// 所以只筛企业时看得到池的入账、只筛用户时看得到钱包的扣减，互不串台。
// 两条共用同一个 trade_no，便于在明细与 CSV 里把一对转移配上。
func collectWalletTransferRecords(userScope, orgScope BillingScope, startTimestamp, endTimestamp int64) ([]*BillingRechargeRecord, error) {
	if userScope.Mode == BillingScopeNone && orgScope.Mode == BillingScopeNone {
		return nil, nil
	}
	transfers, err := GetQuotaTransfers(startTimestamp, endTimestamp, billingRechargeCap)
	if err != nil {
		return nil, err
	}
	records := make([]*BillingRechargeRecord, 0, len(transfers)*2)
	for _, transfer := range transfers {
		tradeNo := "transfer-" + strconv.Itoa(transfer.Id)
		if userScope.match(transfer.UserId) {
			records = append(records, &BillingRechargeRecord{
				Source:    BillingSourceWalletTransferOut,
				CreatedAt: transfer.CreatedAt,
				UserId:    transfer.UserId,
				OrgId:     transfer.OrgId,
				Quota:     -transfer.Quota,
				TradeNo:   tradeNo,
			})
		}
		if orgScope.match(transfer.OrgId) {
			records = append(records, &BillingRechargeRecord{
				Source:    BillingSourceWalletTransferIn,
				CreatedAt: transfer.CreatedAt,
				UserId:    transfer.UserId,
				OrgId:     transfer.OrgId,
				Quota:     transfer.Quota,
				TradeNo:   tradeNo,
			})
		}
	}
	return records, nil
}

// accumulateRechargeStat 按资金来源分流累加。
// 内部转移不计入 Inflow/Outflow：一笔钱在客户自己账户之间搬运不是新资金，
// 计进去会让"总充值"随转移次数虚增，对账时无法还原真实入账。
// 调额行按线下标记分流：已标记才算线下充值/线下退款，
// 未标记的是测试额度增减，只进 TestQuotaTotal 与 TotalQuota。
func accumulateRechargeStat(stat *BillingRechargeStat, record *BillingRechargeRecord) {
	stat.Count++
	stat.TotalQuota += record.Quota
	switch record.Source {
	case BillingSourceOnlineTopup:
		if record.Quota > 0 {
			stat.OnlineInflowQuota += record.Quota
			stat.InflowQuota += record.Quota
		}
	case BillingSourceWalletTransferIn:
		stat.TransferInQuota += record.Quota
	case BillingSourceWalletTransferOut:
		stat.TransferOutQuota += record.Quota
	case BillingSourceUserAdjust, BillingSourceOrgAdjust:
		switch record.Mark {
		case QuotaAdjustMarkOfflineRecharge:
			if record.Quota > 0 {
				stat.OfflineInflowQuota += record.Quota
				stat.InflowQuota += record.Quota
			}
		case QuotaAdjustMarkOfflineRefund:
			if record.Quota < 0 {
				stat.OutflowQuota += record.Quota
			}
		default:
			stat.TestQuotaTotal += record.Quota
		}
	default:
		if record.Quota > 0 {
			stat.OfflineInflowQuota += record.Quota
			stat.InflowQuota += record.Quota
		} else {
			stat.OutflowQuota += record.Quota
		}
	}
}

// RechargeQueryOptions 充值流水查询的可选口径。
type RechargeQueryOptions struct {
	// AgentView 为代理商范围化视图：未标记的调额行（测试额度增减）
	// 属平台内部信息，记录与统计一并丢弃，代理商只见线上与已标记线下。
	AgentView bool
}

// attachQuotaAdjustMarks 批量回填调额记录的线下标记。
func attachQuotaAdjustMarks(records []*BillingRechargeRecord) error {
	logIds := make([]int, 0, len(records))
	for _, record := range records {
		if record.LogId != 0 {
			logIds = append(logIds, record.LogId)
		}
	}
	marks, err := GetQuotaAdjustMarks(logIds)
	if err != nil {
		return err
	}
	for _, record := range records {
		if mark, ok := marks[record.LogId]; ok {
			record.Mark = mark.Mark
		}
	}
	return nil
}

// GetBillingRechargeRecords 合并四类充值/加额来源，按时间倒序返回并汇总统计。
// 用户/企业两个维度各自独立纳入记录：全部=该维度全部对象，无=该维度不产生记录。
func GetBillingRechargeRecords(userScope, orgScope BillingScope, startTimestamp, endTimestamp int64, opts ...RechargeQueryOptions) (records []*BillingRechargeRecord, stat BillingRechargeStat, err error) {
	online, err := collectOnlineTopupRecords(userScope, startTimestamp, endTimestamp)
	if err != nil {
		return nil, stat, err
	}
	adjusts, err := collectAdjustRecords(userScope, orgScope, startTimestamp, endTimestamp)
	if err != nil {
		return nil, stat, err
	}
	transfers, err := collectWalletTransferRecords(userScope, orgScope, startTimestamp, endTimestamp)
	if err != nil {
		return nil, stat, err
	}
	records = append(online, adjusts...)
	records = append(records, transfers...)
	if err := attachQuotaAdjustMarks(records); err != nil {
		return nil, stat, err
	}
	if len(opts) > 0 && opts[0].AgentView {
		filtered := records[:0]
		for _, record := range records {
			isAdjust := record.Source == BillingSourceUserAdjust || record.Source == BillingSourceOrgAdjust
			if isAdjust && record.Mark == "" {
				continue
			}
			filtered = append(filtered, record)
		}
		records = filtered
	}
	if err := attachBillingUsernames(records); err != nil {
		return nil, stat, err
	}
	if err := attachBillingOrgNames(records); err != nil {
		return nil, stat, err
	}
	sort.SliceStable(records, func(i, j int) bool {
		return records[i].CreatedAt > records[j].CreatedAt
	})
	for _, record := range records {
		accumulateRechargeStat(&stat, record)
	}
	balance, err := computeBillingBalance(userScope, orgScope)
	if err != nil {
		return nil, stat, err
	}
	stat.BalanceQuota = balance
	return records, stat, nil
}

// computeBillingBalance 汇总选定对象当前剩余额度：用户个人钱包 + 企业额度池。
// 维度为 BillingScopeNone 时该侧计 0；余额是实时值，不受时间范围影响。
func computeBillingBalance(userScope, orgScope BillingScope) (int, error) {
	var userSum int64
	if userScope.Mode != BillingScopeNone {
		tx := DB.Model(&User{})
		if userScope.Mode == BillingScopeIds {
			tx = tx.Where("id IN ?", userScope.Ids)
		}
		if err := tx.Select("COALESCE(SUM(quota), 0)").Scan(&userSum).Error; err != nil {
			return 0, err
		}
	}
	var orgSum int64
	if orgScope.Mode != BillingScopeNone {
		tx := DB.Model(&Organization{})
		if orgScope.Mode == BillingScopeIds {
			tx = tx.Where("id IN ?", orgScope.Ids)
		}
		if err := tx.Select("COALESCE(SUM(quota), 0)").Scan(&orgSum).Error; err != nil {
			return 0, err
		}
	}
	return int(userSum + orgSum), nil
}

// GetBillingConsumption 按用户/企业维度分页查询消耗与退款明细。
// 企业维度通过成员关系展开为用户集合参与筛选；userOrg/orgNames 则按返回行
// 的用户当前归属回填，供前端展示企业列。
func GetBillingConsumption(userScope, orgScope BillingScope, startTimestamp, endTimestamp int64, pageInfo *common.PageInfo) (logs []*Log, total int64, stat BillingConsumptionStat, userOrg map[int]int, orgNames map[int]string, err error) {
	// Merging two databases requires sorted prefixes. Bound deep pagination before allocating them.
	if pageInfo.Page < 1 || pageInfo.PageSize < 1 || pageInfo.Page > billingConsumptionExportCap/pageInfo.PageSize {
		return nil, 0, stat, nil, nil, errors.New("too many records; narrow the billing filters")
	}
	userOrg = make(map[int]int)
	orgNames = make(map[int]string)
	constrained, mergedIds, mergeErr := billingConsumptionUserIds(userScope, orgScope)
	if mergeErr != nil {
		return nil, 0, stat, nil, nil, mergeErr
	}

	tx := LOG_DB.Model(&Log{}).Where("type IN ?", []int{LogTypeConsume, LogTypeRefund})
	// Point spending belongs to the subscription ledger, never the monetary ledger.
	// funding_source 真列优先，历史行（列为空）回退 other JSON 兜底。
	notSubscriptionCond, notSubscriptionArgs := logFundingSourceNotMatch(FundingSourceSubscription)
	tx = tx.Where("subscription_quota = 0 AND "+notSubscriptionCond, notSubscriptionArgs...)
	if constrained {
		if len(mergedIds) == 0 {
			return nil, 0, stat, userOrg, orgNames, nil
		}
		tx = tx.Where("user_id IN ?", mergedIds)
	}
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}

	statRow := struct {
		RequestCount int64 `gorm:"column:request_count"`
		ConsumeQuota int64 `gorm:"column:consume_quota"`
		RefundQuota  int64 `gorm:"column:refund_quota"`
		CouponQuota  int64 `gorm:"column:coupon_quota"`
		TestQuota    int64 `gorm:"column:test_quota"`
		TotalTokens  int64 `gorm:"column:total_tokens"`
	}{}
	couponCond, couponArgs := logFundingSourceMatch(FundingSourceCoupon)
	statArgs := make([]interface{}, 0, 8+len(couponArgs))
	statArgs = append(statArgs, LogTypeConsume, LogTypeConsume, LogTypeRefund, LogTypeConsume)
	statArgs = append(statArgs, couponArgs...)
	statArgs = append(statArgs, LogTypeConsume, LogTypeConsume, LogTypeRefund)
	if err = tx.Session(&gorm.Session{}).Select(
		"COALESCE(SUM(CASE WHEN type = ? THEN 1 ELSE 0 END), 0) request_count, "+
			"COALESCE(SUM(CASE WHEN type = ? THEN quota ELSE 0 END), 0) consume_quota, "+
			"COALESCE(SUM(CASE WHEN type = ? THEN quota ELSE 0 END), 0) refund_quota, "+
			"COALESCE(SUM(CASE WHEN type = ? AND "+couponCond+" THEN quota ELSE 0 END), 0) coupon_quota, "+
			"COALESCE(SUM(CASE WHEN type = ? THEN prompt_tokens + completion_tokens ELSE 0 END), 0) total_tokens, "+
			"COALESCE(SUM(CASE WHEN type = ? THEN COALESCE(test_quota, 0) WHEN type = ? THEN -COALESCE(test_quota, 0) ELSE 0 END), 0) test_quota",
		statArgs...,
	).Scan(&statRow).Error; err != nil {
		return nil, 0, stat, nil, nil, err
	}
	stat = BillingConsumptionStat{
		RequestCount: statRow.RequestCount,
		ConsumeQuota: statRow.ConsumeQuota,
		RefundQuota:  statRow.RefundQuota,
		CouponQuota:  statRow.CouponQuota,
		TestQuota:    statRow.TestQuota,
		TotalTokens:  statRow.TotalTokens,
	}
	balance, balanceErr := computeBillingBalance(userScope, orgScope)
	if balanceErr != nil {
		return nil, 0, stat, nil, nil, balanceErr
	}
	stat.BalanceQuota = balance

	if err = tx.Count(&total).Error; err != nil {
		return nil, 0, stat, nil, nil, err
	}
	order := "created_at desc, id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("")
	}
	if err = tx.Order(order).Limit(pageInfo.GetEndIdx()).Find(&logs).Error; err != nil {
		return nil, 0, stat, nil, nil, err
	}

	// Merge immutable successful orders at read time: no extra debit or payment callback side effect.
	purchases, purchaseCount, purchaseQuota, purchaseErr := billingSubscriptionPurchases(constrained, mergedIds, startTimestamp, endTimestamp, pageInfo.GetEndIdx())
	if purchaseErr != nil {
		return nil, 0, stat, nil, nil, purchaseErr
	}
	total += purchaseCount
	stat.PurchaseQuota = purchaseQuota
	logs = append(logs, purchases...)
	sort.SliceStable(logs, func(i, j int) bool {
		if logs[i].CreatedAt != logs[j].CreatedAt {
			return logs[i].CreatedAt > logs[j].CreatedAt
		}
		if logs[i].Type == LogTypeSubscriptionPurchase && logs[j].Type == LogTypeSubscriptionPurchase {
			return logs[i].Id < logs[j].Id
		}
		return logs[i].Id > logs[j].Id
	})
	start := pageInfo.GetStartIdx()
	if start > len(logs) {
		start = len(logs)
	}
	end := start + pageInfo.GetPageSize()
	if end > len(logs) {
		end = len(logs)
	}
	logs = logs[start:end]

	// 归属列以用户当前所属企业为准，所以不论按用户还是按企业筛选，
	// 都按返回行的 user_id 回填一次映射（展示名优先 display_name）。
	if len(logs) > 0 {
		rowUserIds := make([]int, 0, len(logs))
		seenUser := make(map[int]bool, len(logs))
		for _, log := range logs {
			if log.UserId > 0 && !seenUser[log.UserId] {
				seenUser[log.UserId] = true
				rowUserIds = append(rowUserIds, log.UserId)
			}
		}
		var rowUsers []*User
		if err = DB.Select("id, org_id").Where("id IN ?", rowUserIds).Find(&rowUsers).Error; err != nil {
			return nil, 0, stat, nil, nil, err
		}
		if err = AttachOrgNames(rowUsers); err != nil {
			return nil, 0, stat, nil, nil, err
		}
		for _, rowUser := range rowUsers {
			if rowUser.OrgId <= 0 {
				continue
			}
			userOrg[rowUser.Id] = rowUser.OrgId
			orgNames[rowUser.OrgId] = rowUser.OrgName
		}
	}

	return logs, total, stat, userOrg, orgNames, nil
}

// GetBillingConsumptionAll 导出用：不分页拉取消耗明细（带上限保护）。
const billingConsumptionExportCap = 100000

func GetBillingConsumptionAll(userScope, orgScope BillingScope, startTimestamp, endTimestamp int64) (logs []*Log, userOrg map[int]int, orgNames map[int]string, err error) {
	logs, _, userOrg, orgNames, err = GetBillingConsumptionReport(userScope, orgScope, startTimestamp, endTimestamp)
	return logs, userOrg, orgNames, err
}

// GetBillingConsumptionReport 月报与导出共用：不分页拉取消耗明细，并返回与账单中心
// 同一口径的汇总统计（含购买订阅实付与当前余额），避免月报正文自行重算口径漂移。
func GetBillingConsumptionReport(userScope, orgScope BillingScope, startTimestamp, endTimestamp int64) (logs []*Log, stat BillingConsumptionStat, userOrg map[int]int, orgNames map[int]string, err error) {
	pageInfo := &common.PageInfo{Page: 1, PageSize: billingConsumptionExportCap}
	logs, _, stat, userOrg, orgNames, err = GetBillingConsumption(userScope, orgScope, startTimestamp, endTimestamp, pageInfo)
	return logs, stat, userOrg, orgNames, err
}

// billingConsumptionUserIds 把用户/企业两个维度合并为消耗日志的用户 id 集合。
// constrained=false 表示用户维度为全部，不需要限定 user_id；否则集合为空时调用方直接返回空结果。
func billingConsumptionUserIds(userScope, orgScope BillingScope) (bool, []int, error) {
	if userScope.Mode == BillingScopeAll {
		return false, nil, nil
	}
	merged := append([]int{}, userScope.Ids...)
	if orgScope.Mode == BillingScopeNone {
		return true, merged, nil
	}
	orgIds := orgScope.Ids
	if orgScope.Mode == BillingScopeAll {
		if err := DB.Model(&Organization{}).Pluck("id", &orgIds).Error; err != nil {
			return false, nil, err
		}
	}
	for _, orgId := range orgIds {
		memberIds, memberErr := GetOrgMemberUserIds(orgId)
		if memberErr != nil {
			return false, nil, memberErr
		}
		for _, memberId := range memberIds {
			if !containsInt(merged, memberId) {
				merged = append(merged, memberId)
			}
		}
	}
	return true, merged, nil
}

// LogTypeSubscriptionPurchase is a virtual billing row, never persisted as a usage log.
const LogTypeSubscriptionPurchase = 100

// billingSubscriptionPurchases returns a sorted prefix of successful orders and their full-range sum.
// Orders live in the main database; usage logs may live in a separate database.
func billingSubscriptionPurchases(constrained bool, userIds []int, start, end int64, limit int) ([]*Log, int64, int64, error) {
	tx := DB.Model(&SubscriptionOrder{}).Where("status = ?", common.TopUpStatusSuccess)
	if constrained {
		tx = tx.Where("user_id IN ?", userIds)
	}
	if start > 0 {
		tx = tx.Where("complete_time >= ?", start)
	}
	if end > 0 {
		tx = tx.Where("complete_time <= ?", end)
	}
	var count int64
	if err := tx.Count(&count).Error; err != nil {
		return nil, 0, 0, err
	}
	var money float64
	if err := tx.Session(&gorm.Session{}).Select("COALESCE(SUM(money), 0)").Scan(&money).Error; err != nil {
		return nil, 0, 0, err
	}
	var orders []SubscriptionOrder
	if err := tx.Order("complete_time desc, id desc").Limit(limit).Find(&orders).Error; err != nil {
		return nil, 0, 0, err
	}
	userIds = nil
	planIds := []int{}
	for _, o := range orders {
		userIds = append(userIds, o.UserId)
		planIds = append(planIds, o.PlanId)
	}
	var users []User
	var plans []SubscriptionPlan
	if len(orders) > 0 {
		if err := DB.Select("id, username").Where("id IN ?", userIds).Find(&users).Error; err != nil {
			return nil, 0, 0, err
		}
		if err := DB.Select("id, title").Where("id IN ?", planIds).Find(&plans).Error; err != nil {
			return nil, 0, 0, err
		}
	}
	names := map[int]string{}
	titles := map[int]string{}
	for _, u := range users {
		names[u.Id] = u.Username
	}
	for _, p := range plans {
		titles[p.Id] = p.Title
	}
	rows := make([]*Log, 0, len(orders))
	for _, o := range orders {
		paid := o.Money
		title := titles[o.PlanId]
		if title == "" {
			title = fmt.Sprintf("#%d", o.PlanId)
		}
		rows = append(rows, &Log{Id: -o.Id, UserId: o.UserId, Username: names[o.UserId], CreatedAt: o.CompleteTime,
			Type: LogTypeSubscriptionPurchase, ModelName: title, RequestId: o.TradeNo,
			Quota: subscriptionPurchaseDisplayQuota(paid), BillingPurchaseAmount: &paid, BillingPaymentMethod: o.PaymentMethod})
	}
	// Reporting totals are int64 and may exceed a single request's int32 quota limit.
	// Validate before Int64 conversion instead of truncating a multi-order total at that limit.
	rate := operation_setting.GetUsdToCurrencyRate(operation_setting.USDExchangeRate)
	if math.IsNaN(money) || math.IsInf(money, 0) || math.IsNaN(rate) || math.IsInf(rate, 0) || rate <= 0 || common.QuotaPerUnit <= 0 {
		return nil, 0, 0, errors.New("invalid subscription billing currency configuration")
	}
	quotaTotal := decimal.NewFromFloat(money).Div(decimal.NewFromFloat(rate)).Mul(decimal.NewFromFloat(common.QuotaPerUnit)).Round(0).BigInt()
	if !quotaTotal.IsInt64() {
		return nil, 0, 0, errors.New("subscription billing total exceeds reporting range")
	}
	return rows, count, quotaTotal.Int64(), nil
}

// subscriptionPurchaseDisplayQuota converts a native-currency order amount solely for monetary reporting.
// It does not grant points, debit a wallet, or update used_quota.
func subscriptionPurchaseDisplayQuota(money float64) int {
	rate := 1.0
	switch operation_setting.GetQuotaDisplayType() {
	case operation_setting.QuotaDisplayTypeCNY:
		rate = operation_setting.USDExchangeRate
	case operation_setting.QuotaDisplayTypeCustom:
		rate = operation_setting.GetGeneralSetting().CustomCurrencyExchangeRate
	}
	if rate <= 0 {
		rate = 1
	}
	return common.QuotaRound(money / rate * common.QuotaPerUnit)
}
