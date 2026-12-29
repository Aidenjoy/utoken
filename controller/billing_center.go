package controller

import (
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingreport"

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

// 以下包内薄包装保留原有调用点（agent_self/channel_billing/subscription_billing 与测试），
// 真正的渲染口径统一收敛到 pkg/billingreport，手动导出与月度邮件附件共用同一份实现。
func billingTimestamp(ts int64) string {
	return billingreport.Timestamp(ts, nil)
}

func rechargeSourceText(source string) string {
	return billingreport.RechargeSourceText(source)
}

func rechargeOriginText(record *model.BillingRechargeRecord) string {
	return billingreport.RechargeOriginText(record)
}

func rechargeTargetText(record *model.BillingRechargeRecord) string {
	return billingreport.RechargeTargetText(record)
}

func writeBillingCSV(c *gin.Context, filename string, header []string, rows [][]string) {
	data, err := billingreport.EncodeCSV(header, rows)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	_, _ = c.Writer.Write(data)
}

func ExportBillingRecharge(c *gin.Context) {
	filter := parseBillingFilter(c)
	records, stat, err := model.GetBillingRechargeRecords(filter.userScope, filter.orgScope, filter.start, filter.end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	data, err := billingreport.BuildRechargeCSV(records, stat, nil)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	writeBillingCSVBytes(c, "billing-recharge-"+time.Now().Format("20060102-150405")+".csv", data)
}

func ExportBillingConsumption(c *gin.Context) {
	filter := parseBillingFilter(c)
	logs, userOrg, orgNames, err := model.GetBillingConsumptionAll(filter.userScope, filter.orgScope, filter.start, filter.end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	data, err := billingreport.BuildConsumptionCSV(logs, userOrg, orgNames, nil)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	writeBillingCSVBytes(c, "billing-consumption-"+time.Now().Format("20060102-150405")+".csv", data)
}

func writeBillingCSVBytes(c *gin.Context, filename string, data []byte) {
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	_, _ = c.Writer.Write(data)
}

// billingConsumptionAmount renders actual order money without applying currency conversion twice.
func billingConsumptionAmount(log *model.Log, quota int) string {
	return billingreport.ConsumptionAmount(log, quota)
}
