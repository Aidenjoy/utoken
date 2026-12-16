package controller

import (
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

// 账单中心：管理员按用户/企业维度查询充值流水与消耗明细，支持 CSV 导出。

type billingFilter struct {
	userScope model.BillingScope
	orgScope  model.BillingScope
	start     int64
	end       int64
}

func parseBillingFilter(c *gin.Context) billingFilter {
	filter := billingFilter{
		userScope: parseBillingScope(c.Query("user_ids")),
		orgScope:  parseBillingScope(c.Query("org_ids")),
	}
	filter.start, _ = strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	filter.end, _ = strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	return filter
}

// parseBillingScope 解析单个维度参数：缺省或 all=全部，none=排除该维度，其余为 id 列表。
func parseBillingScope(raw string) model.BillingScope {
	switch strings.TrimSpace(raw) {
	case "", "all":
		return model.BillingScope{Mode: model.BillingScopeAll}
	case "none":
		return model.BillingScope{Mode: model.BillingScopeNone}
	}
	ids := parseIntList(raw)
	if len(ids) == 0 {
		return model.BillingScope{Mode: model.BillingScopeAll}
	}
	return model.BillingScope{Mode: model.BillingScopeIds, Ids: ids}
}

func parseIntList(raw string) []int {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	ids := make([]int, 0, len(parts))
	for _, part := range parts {
		id, err := strconv.Atoi(strings.TrimSpace(part))
		if err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	return ids
}

func GetBillingRecharge(c *gin.Context) {
	filter := parseBillingFilter(c)
	records, stat, err := model.GetBillingRechargeRecords(filter.userScope, filter.orgScope, filter.start, filter.end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(200, gin.H{
		"success": true,
		"message": "",
		"data":    gin.H{"records": records, "stat": stat},
	})
}

// MarkBillingRecharge 把一条超管调额记录标记为线下充值/线下退款，或撤销标记
// （恢复为测试额度增减）。目标必须是调额审计行，且标记方向须与额度符号一致。
func MarkBillingRecharge(c *gin.Context) {
	var req struct {
		LogId int    `json:"log_id"`
		Mark  string `json:"mark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "invalid request body: "+err.Error())
		return
	}
	switch req.Mark {
	case "", model.QuotaAdjustMarkOfflineRecharge, model.QuotaAdjustMarkOfflineRefund:
	default:
		common.ApiErrorMsg(c, "invalid mark")
		return
	}
	record, _, err := model.LookupQuotaAdjustRecord(req.LogId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if record == nil {
		common.ApiErrorMsg(c, "quota adjust record not found")
		return
	}
	if err := model.MarkQuotaAdjustOffline(req.LogId, req.Mark, c.GetString("username")); err != nil {
		common.ApiError(c, err)
		return
	}
	// 标记动作自身记审计，保证线下定性可追溯到操作人。
	recordManageAuditFor(c, record.UserId, "billing.adjust_mark", map[string]interface{}{
		"log_id": req.LogId,
		"mark":   req.Mark,
		"quota":  logger.LogQuota(record.Quota),
	})
	common.ApiSuccess(c, gin.H{"log_id": req.LogId, "mark": req.Mark})
}

func GetBillingConsumption(c *gin.Context) {
	filter := parseBillingFilter(c)
	pageInfo := common.GetPageQuery(c)
	logs, total, stat, userOrg, orgNames, err := model.GetBillingConsumption(filter.userScope, filter.orgScope, filter.start, filter.end, pageInfo)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(200, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"items":     logs,
			"total":     total,
			"stat":      stat,
			"user_org":  userOrg,
			"org_names": orgNames,
		},
	})
}

func billingTimestamp(ts int64) string {
	if ts == 0 {
		return ""
	}
	return time.Unix(ts, 0).Format("2006-01-02 15:04:05")
}

func rechargeSourceText(source string) string {
	switch source {
	case model.BillingSourceOnlineTopup:
		return "在线充值"
	case model.BillingSourceUserAdjust:
		return "用户调额"
	case model.BillingSourceOrgAdjust:
		return "企业调额"
	case model.BillingSourceWalletTransferIn:
		return "钱包转入企业"
	case model.BillingSourceWalletTransferOut:
		return "钱包转出"
	}
	return source
}

// rechargeOriginText 资金性质：钱是用户自助线上付的、线下打款后由管理员调额
// 并已标记为线下充值/线下退款的，还是只在客户自己账户之间搬运。
// 未标记的调额行是测试额度增减，不属于外部资金。
func rechargeOriginText(record *model.BillingRechargeRecord) string {
	switch record.Source {
	case model.BillingSourceOnlineTopup:
		return "线上"
	case model.BillingSourceWalletTransferIn, model.BillingSourceWalletTransferOut:
		return "内部转移"
	case model.BillingSourceUserAdjust, model.BillingSourceOrgAdjust:
		switch record.Mark {
		case model.QuotaAdjustMarkOfflineRecharge:
			return "线下充值"
		case model.QuotaAdjustMarkOfflineRefund:
			return "线下退款"
		}
		return "测试额度"
	}
	return "未知"
}

// rechargeTargetText 渲染"对象"列。转移记录带上对手方，
// 一行就能看出钱从谁的钱包搬进了哪个企业池。
func rechargeTargetText(record *model.BillingRechargeRecord) string {
	userText := fmt.Sprintf("ID %d", record.UserId)
	if record.Username != "" {
		userText = fmt.Sprintf("%s(ID %d)", record.Username, record.UserId)
	}
	orgText := fmt.Sprintf("ID %d", record.OrgId)
	if record.OrgName != "" {
		orgText = fmt.Sprintf("%s(ID %d)", record.OrgName, record.OrgId)
	}
	switch record.Source {
	case model.BillingSourceOrgAdjust, model.BillingSourceWalletTransferIn:
		return orgText
	case model.BillingSourceWalletTransferOut:
		return userText + " → " + orgText
	}
	return userText
}

func writeBillingCSV(c *gin.Context, filename string, header []string, rows [][]string) {
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	_, _ = c.Writer.Write([]byte{0xEF, 0xBB, 0xBF})
	writer := csv.NewWriter(c.Writer)
	_ = writer.Write(header)
	for _, row := range rows {
		_ = writer.Write(row)
	}
	writer.Flush()
}

func ExportBillingRecharge(c *gin.Context) {
	filter := parseBillingFilter(c)
	records, stat, err := model.GetBillingRechargeRecords(filter.userScope, filter.orgScope, filter.start, filter.end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	header := []string{"时间", "类型", "资金性质", "对象", "金额", "支付金额", "支付方式", "订单号", "操作人"}
	rows := make([][]string, 0, len(records)+1)
	var totalMoney float64
	for _, record := range records {
		totalMoney += record.Money
		rows = append(rows, []string{
			billingTimestamp(record.CreatedAt),
			rechargeSourceText(record.Source),
			rechargeOriginText(record),
			rechargeTargetText(record),
			logger.FormatQuota(record.Quota),
			logger.FormatLocalCurrency(record.Money),
			record.PaymentMethod,
			record.TradeNo,
			record.Operator,
		})
	}
	rows = append(rows, []string{
		"合计", "", "", "",
		logger.FormatQuota(stat.TotalQuota),
		logger.FormatLocalCurrency(totalMoney),
		"", "", "",
	})
	writeBillingCSV(c, "billing-recharge-"+time.Now().Format("20060102-150405")+".csv", header, rows)
}

func ExportBillingConsumption(c *gin.Context) {
	filter := parseBillingFilter(c)
	logs, userOrg, orgNames, err := model.GetBillingConsumptionAll(filter.userScope, filter.orgScope, filter.start, filter.end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	header := []string{"时间", "用户", "企业", "令牌", "模型", "类型", "金额", "输入tokens", "输出tokens", "请求ID", "支付方式"}
	rows := make([][]string, 0, len(logs))
	for _, log := range logs {
		quota := log.Quota
		typeText := "消耗"
		if log.Type == model.LogTypeSubscriptionPurchase {
			typeText = "购买订阅"
		}
		if log.Type == model.LogTypeRefund {
			quota = -quota
			typeText = "退款"
		}
		orgName := ""
		if orgId, ok := userOrg[log.UserId]; ok {
			orgName = orgNames[orgId]
		}
		rows = append(rows, []string{
			billingTimestamp(log.CreatedAt),
			log.Username,
			orgName,
			log.TokenName,
			log.ModelName,
			typeText,
			billingConsumptionAmount(log, quota),
			strconv.Itoa(log.PromptTokens),
			strconv.Itoa(log.CompletionTokens),
			log.RequestId,
			log.BillingPaymentMethod,
		})
	}
	writeBillingCSV(c, "billing-consumption-"+time.Now().Format("20060102-150405")+".csv", header, rows)
}

// billingConsumptionAmount renders actual order money without applying currency conversion twice.
func billingConsumptionAmount(log *model.Log, quota int64) string {
	if log.BillingPurchaseAmount != nil {
		return logger.FormatLocalCurrency(*log.BillingPurchaseAmount)
	}
	return logger.FormatQuota(quota)
}
