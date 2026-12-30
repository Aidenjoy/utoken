package service

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/xuri/excelize/v2"
)

// 月度账单使用日志附件与按类型汇总：账期内的消耗类型日志（logs.type =
// LogTypeConsume，不含充值/退款/登录等其他类型）导出为 Excel（.xlsx，逐条列出
// 时间、类型、用户、原价、折扣、费用、渠道官方价、渠道折扣、渠道应收、渠道实收、
// 利润与优惠状态），同一遍扫描同时累计每个日志类型的费用、渠道实收与利润，供
// 邮件正文表格使用。
//
// 金额口径（与使用日志页、异步导出一致）：
//   - 费用：logs.quota，退款行取负冲销（订阅抵扣行 quota=0，费用为 0）；
//   - 原价：other.original_quota（用户折扣折前额，缺失回退 quota），退款行取负；
//     订阅抵扣行页面显示「-」，不计入原价（Excel 留空）；
//   - 折扣：other.discount（用户模型折扣比例，未打折按 100%），订阅行不适用留空；
//   - 渠道官方价：other.admin_info.upstream_official_quota 快照（带符号）；
//   - 渠道折扣：other.admin_info.upstream_discount 快照因子（含分时系数与未优惠
//     窗口内的 100%）；
//   - 渠道应收/渠道实收：other.admin_info 快照（已带符号），老快照无应收列时
//     回退实收；无快照（未配置渠道折扣、或充值/审计日志的 admin_info）不计入。
// 无快照行绝不按当前配置现算，汇总与附件逐行口径完全一致。

const (
	billingReportXLSXContentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	billingReportUsageSheet      = "使用日志"
	billingReportUsageMaxRows    = 100000
)

// BillingReportTypeStat 单个使用日志类型的汇总（正文表格与任务结果共用）。
type BillingReportTypeStat struct {
	Type            int    `json:"type"`
	Label           string `json:"label"`
	Count           int    `json:"count"`
	OriginalQuota   int64  `json:"original_quota"`
	CostQuota       int64  `json:"cost_quota"`
	ReceivableQuota int64  `json:"receivable_quota"`
	PaidQuota       int64  `json:"paid_quota"`
	// ProfitQuota 利润 = 费用 − 渠道实收，仅计有渠道快照的计费行（与附件「利润」列同口径）。
	ProfitQuota int64 `json:"profit_quota"`
}

// usageLogTypeLabel 使用日志类型中文名（与前端使用日志页类型筛选文案一致）。
func usageLogTypeLabel(logType int) string {
	switch logType {
	case model.LogTypeUnknown:
		return "未知"
	case model.LogTypeTopup:
		return "充值"
	case model.LogTypeConsume:
		return "消耗"
	case model.LogTypeManage:
		return "管理"
	case model.LogTypeSystem:
		return "系统"
	case model.LogTypeError:
		return "错误"
	case model.LogTypeRefund:
		return "退款"
	case model.LogTypeLogin:
		return "登录"
	case model.LogTypeApiCall:
		return "API 调用"
	case model.LogTypeApiQuery:
		return "API 查询"
	}
	return fmt.Sprintf("类型 %d", logType)
}

// usageLogExportRecord 单条使用日志的解析结果：Excel 行与类型汇总共用同一份
// 解析，避免两处各算一遍导致附件与正文数字对不上。
type usageLogExportRecord struct {
	log                *model.Log
	originalQuota      int
	originalApplicable bool
	userDiscount       float64
	costQuota          int
	officialQuota      int
	hasOfficial        bool
	channelDiscount    float64
	hasChannelDiscount bool
	receivable         int
	paid               int
	hasSnapshot        bool
	discountStatus     string
}

func newUsageLogExportRecord(log *model.Log) usageLogExportRecord {
	other, adminInfo := parseUsageLogOther(log)
	receivable, paid, hasSnapshot := usageLogChannelSnapshot(adminInfo)
	originalQuota, originalApplicable := usageLogOriginalQuota(log, other)
	record := usageLogExportRecord{
		log:                log,
		originalQuota:      originalQuota,
		originalApplicable: originalApplicable,
		userDiscount:       1,
		costQuota:          usageLogCostQuota(log),
		receivable:         receivable,
		paid:               paid,
		hasSnapshot:        hasSnapshot,
		discountStatus:     usageLogDiscountStatus(adminInfo, hasSnapshot),
	}
	if ratio, ok := other["discount"].(float64); ok && ratio > 0 && ratio < 1 {
		record.userDiscount = ratio
	}
	if hasSnapshot {
		if value, ok := channelRecalcQuotaValue(adminInfo, "upstream_official_quota"); ok {
			record.officialQuota = value
			record.hasOfficial = true
		}
		if ratio := channelRecalcRatioValue(adminInfo["upstream_discount"]); ratio > 0 {
			record.channelDiscount = ratio
			record.hasChannelDiscount = true
		}
	}
	return record
}

// usageLogOriginalQuota 原价（折前额度，带符号）：仅计费行有意义；订阅抵扣行
// 不走钱包折扣（页面显示「-」），不计入原价；历史无 original_quota 回退 quota。
func usageLogOriginalQuota(log *model.Log, other map[string]interface{}) (int, bool) {
	if !usageLogBillingType(log) {
		return 0, false
	}
	if log.SubscriptionQuota > 0 || model.LogFundingSourceMatches(log, model.FundingSourceSubscription) {
		return 0, false
	}
	original := log.Quota
	if value, ok := channelRecalcQuotaValue(other, "original_quota"); ok && value > 0 {
		original = value
	}
	if log.Type == model.LogTypeRefund {
		original = -original
	}
	return original, true
}

// billingReportAmountCell Excel 金额单元格：统一按人民币展示（¥），数值 =
// quota / QuotaPerUnit × USDExchangeRate（人民币汇率，与站点展示类型无关），
// 写 8 位小数数值（列格式 0.00000000，可求和、不丢小额精度）；TOKENS 展示写整数额度。
func billingReportAmountCell(quota int) interface{} {
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		return quota
	}
	usd := float64(quota) / common.QuotaPerUnit
	value := usd * operation_setting.USDExchangeRate
	return math.Round(value*1e8) / 1e8
}

// billingReportAmountHeader 金额表头统一缀人民币单位（TOKENS 展示为额度）。
func billingReportAmountHeader(name string) string {
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		return name + "(tokens)"
	}
	return name + "(¥)"
}

// billingReportFormatQuota 邮件正文金额格式：统一 ¥ 8 位小数（TOKENS 为整数额度），
// 数值换算与附件金额列同口径（quota / QuotaPerUnit × USDExchangeRate）。
func billingReportFormatQuota(quota int64) string {
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		return strconv.FormatInt(quota, 10)
	}
	usd := float64(quota) / common.QuotaPerUnit
	value := usd * operation_setting.USDExchangeRate
	return fmt.Sprintf("¥%.8f", value)
}

// billingReportUsageHeader Excel 表头：时间/类型/用户 + 原价/折扣 + 费用 +
// 渠道官方价/渠道折扣/渠道应收 + 优惠状态 + 渠道实收/利润。
func billingReportUsageHeader() []interface{} {
	return []interface{}{
		"时间", "类型", "用户",
		billingReportAmountHeader("原价"), "折扣",
		billingReportAmountHeader("费用"),
		billingReportAmountHeader("渠道官方价"), "渠道折扣",
		billingReportAmountHeader("渠道应收"), "优惠状态",
		billingReportAmountHeader("渠道实收"), billingReportAmountHeader("利润"),
	}
}

// billingReportAmountValue Excel 金额单元格：amountStyle>0 时显式套用金额列格式
// （流式写入的单元格默认 S=0，仅靠列样式在部分读取器下不生效），TOKENS 模式不设格式。
func billingReportAmountValue(quota int, amountStyle int) interface{} {
	value := billingReportAmountCell(quota)
	if amountStyle > 0 {
		return excelize.Cell{StyleID: amountStyle, Value: value}
	}
	return value
}

// billingReportDiscountText 折扣展示文本（与日志页「折扣」列一致）：比例转百分比，
// 最多两位小数并去掉末尾多余的 0，如 0.8 → 80%、0.625 → 62.5%。
func billingReportDiscountText(ratio float64) string {
	text := strconv.FormatFloat(ratio*100, 'f', 2, 64)
	text = strings.TrimRight(text, "0")
	text = strings.TrimRight(text, ".")
	return text + "%"
}

// billingReportUsageRow 渲染一行 Excel 数据（列序同 billingReportUsageHeader）。
func billingReportUsageRow(record usageLogExportRecord, loc *time.Location, amountStyle int) []interface{} {
	log := record.log
	if loc == nil {
		loc = time.Local
	}
	row := make([]interface{}, 12)
	row[0] = time.Unix(log.CreatedAt, 0).In(loc).Format("2006-01-02 15:04:05")
	row[1] = usageLogTypeLabel(log.Type)
	row[2] = log.Username
	row[9] = record.discountStatus
	if record.originalApplicable {
		row[3] = billingReportAmountValue(record.originalQuota, amountStyle)
		row[4] = billingReportDiscountText(record.userDiscount)
	}
	if usageLogBillingType(log) {
		row[5] = billingReportAmountValue(record.costQuota, amountStyle)
	}
	if record.hasOfficial {
		row[6] = billingReportAmountValue(record.officialQuota, amountStyle)
	}
	if record.hasChannelDiscount {
		row[7] = billingReportDiscountText(record.channelDiscount)
	}
	if record.hasSnapshot {
		row[8] = billingReportAmountValue(record.receivable, amountStyle)
		row[10] = billingReportAmountValue(record.paid, amountStyle)
		if usageLogBillingType(log) {
			row[11] = billingReportAmountValue(record.costQuota-record.paid, amountStyle)
		}
	}
	return row
}

// billingReportUsageAccumulator 按日志类型累计汇总；types 保持首次出现顺序，
// 输出时按类型值升序排列（0..9 固定语义）。
type billingReportUsageAccumulator struct {
	byType map[int]*BillingReportTypeStat
	total  BillingReportTypeStat
}

func newBillingReportUsageAccumulator() *billingReportUsageAccumulator {
	return &billingReportUsageAccumulator{byType: map[int]*BillingReportTypeStat{}}
}

func (a *billingReportUsageAccumulator) add(record usageLogExportRecord) {
	log := record.log
	stat, ok := a.byType[log.Type]
	if !ok {
		stat = &BillingReportTypeStat{Type: log.Type, Label: usageLogTypeLabel(log.Type)}
		a.byType[log.Type] = stat
	}
	stat.Count++
	a.total.Count++
	if record.originalApplicable {
		stat.OriginalQuota += int64(record.originalQuota)
		a.total.OriginalQuota += int64(record.originalQuota)
	}
	if usageLogBillingType(log) {
		stat.CostQuota += int64(record.costQuota)
		a.total.CostQuota += int64(record.costQuota)
	}
	if record.hasSnapshot {
		stat.ReceivableQuota += int64(record.receivable)
		stat.PaidQuota += int64(record.paid)
		a.total.ReceivableQuota += int64(record.receivable)
		a.total.PaidQuota += int64(record.paid)
		if usageLogBillingType(log) {
			profit := int64(record.costQuota - record.paid)
			stat.ProfitQuota += profit
			a.total.ProfitQuota += profit
		}
	}
}

// stats 按类型值升序返回汇总；无日志时返回空切片。
func (a *billingReportUsageAccumulator) stats() []BillingReportTypeStat {
	result := make([]BillingReportTypeStat, 0, len(a.byType))
	for logType := 0; logType <= model.LogTypeApiQuery; logType++ {
		if stat, ok := a.byType[logType]; ok {
			result = append(result, *stat)
		}
	}
	extra := make([]int, 0)
	for logType := range a.byType {
		if logType > model.LogTypeApiQuery {
			extra = append(extra, logType)
		}
	}
	sort.Ints(extra)
	for _, logType := range extra {
		result = append(result, *a.byType[logType])
	}
	return result
}

// buildBillingReportUsageWorkbook 扫描账期内的消耗类型日志（仅 LogTypeConsume），
// 生成 Excel 附件字节与按类型汇总。分批扫描（500 行/批 + 批间 50ms）与异步导出
// 口径一致，流式写入 StreamWriter；行数超过上限时报错，避免大账期拖垮任务与邮件网关。
func buildBillingReportUsageWorkbook(ctx context.Context, start, end time.Time, loc *time.Location) ([]byte, []BillingReportTypeStat, int, error) {
	file := excelize.NewFile()
	defer func() { _ = file.Close() }()
	if err := file.SetSheetName("Sheet1", billingReportUsageSheet); err != nil {
		return nil, nil, 0, err
	}
	headerStyle, err := file.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"F3F4F6"}},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})
	if err != nil {
		return nil, nil, 0, err
	}
	amountStyle := 0
	if operation_setting.GetQuotaDisplayType() != operation_setting.QuotaDisplayTypeTokens {
		format := "0.00000000"
		amountStyle, err = file.NewStyle(&excelize.Style{CustomNumFmt: &format})
		if err != nil {
			return nil, nil, 0, err
		}
	}
	stream, err := file.NewStreamWriter(billingReportUsageSheet)
	if err != nil {
		return nil, nil, 0, err
	}
	widths := map[int]float64{
		1: 20, 2: 10, 3: 14,
		4: 14, 5: 10, 6: 14, 7: 14, 8: 10,
		9: 14, 10: 14, 11: 14, 12: 16,
	}
	for col := 1; col <= 12; col++ {
		if err := stream.SetColWidth(col, col, widths[col]); err != nil {
			return nil, nil, 0, err
		}
	}
	if amountStyle > 0 {
		if err := stream.SetColStyle(4, 4, amountStyle); err != nil {
			return nil, nil, 0, err
		}
		if err := stream.SetColStyle(6, 7, amountStyle); err != nil {
			return nil, nil, 0, err
		}
		if err := stream.SetColStyle(9, 11, amountStyle); err != nil {
			return nil, nil, 0, err
		}
	}
	if err := stream.SetPanes(&excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return nil, nil, 0, err
	}
	if err := stream.SetRow("A1", billingReportUsageHeader(), excelize.RowOpts{Height: 20, StyleID: headerStyle}); err != nil {
		return nil, nil, 0, err
	}

	filter := model.LogListFilter{
		LogType:        model.LogTypeConsume,
		StartTimestamp: start.Unix(),
		EndTimestamp:   end.Unix() - 1,
	}
	accumulator := newBillingReportUsageAccumulator()
	var lastId int64
	offset := 0
	processed := 0
	rowIndex := 1
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, 0, err
		}
		logs, scanErr := model.ScanLogsForExport(filter, lastId, offset, logExportBatchSize)
		if scanErr != nil {
			return nil, nil, 0, scanErr
		}
		if len(logs) == 0 {
			break
		}
		for _, log := range logs {
			record := newUsageLogExportRecord(log)
			accumulator.add(record)
			rowIndex++
			if err := stream.SetRow(fmt.Sprintf("A%d", rowIndex), billingReportUsageRow(record, loc, amountStyle)); err != nil {
				return nil, nil, 0, err
			}
		}
		lastId = int64(logs[len(logs)-1].Id)
		offset += len(logs)
		processed += len(logs)
		if processed > billingReportUsageMaxRows {
			return nil, nil, 0, fmt.Errorf("账期使用日志超过上限 %d 条，无法生成月度账单附件", billingReportUsageMaxRows)
		}
		if len(logs) < logExportBatchSize {
			break
		}
		select {
		case <-ctx.Done():
			return nil, nil, 0, ctx.Err()
		case <-time.After(logExportBatchPause):
		}
	}
	if err := stream.Flush(); err != nil {
		return nil, nil, 0, err
	}
	buffer, err := file.WriteToBuffer()
	if err != nil {
		return nil, nil, 0, err
	}
	return buffer.Bytes(), accumulator.stats(), processed, nil
}

// billingReportUsageTotal 把按类型汇总再合计一次（正文合计行）。
func billingReportUsageTotal(stats []BillingReportTypeStat) BillingReportTypeStat {
	total := BillingReportTypeStat{Label: "合计"}
	for _, stat := range stats {
		total.Count += stat.Count
		total.OriginalQuota += stat.OriginalQuota
		total.CostQuota += stat.CostQuota
		total.ReceivableQuota += stat.ReceivableQuota
		total.PaidQuota += stat.PaidQuota
		total.ProfitQuota += stat.ProfitQuota
	}
	return total
}
