package controller

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

// 渠道账单中心：管理员按渠道/时间/模型统计上游真实 token 消耗与估算成本，
// 用于与上游对账。口径见 model/channel_billing.go 顶部注释：
// tokens 永远取上游真实值（不受用户费率缩放影响），费用只是按渠道合同
// 费率卡的估算，未配置价格时纯 token 对账。

// parseChannelBillingFilter 解析渠道账单查询参数：
// channel_ids 逗号列表（缺省全部）、model_names 逗号精确列表（缺省全部）、
// model_type（text/image/video，缺省全部）、funding_source 逗号列表（缺省全部，
// 只读 logs.funding_source 真列）、时间戳范围。
// 参数非法时已写出错误响应并返回 false，调用方直接 return。
func parseChannelBillingFilter(c *gin.Context) (model.ChannelBillingFilter, bool) {
	filter := model.ChannelBillingFilter{}
	if raw := c.Query("channel_ids"); raw != "" {
		filter.ChannelIds = parseIntList(raw)
	}
	if raw := c.Query("model_names"); raw != "" {
		for _, name := range strings.Split(raw, ",") {
			if name = strings.TrimSpace(name); name != "" {
				filter.ModelNames = append(filter.ModelNames, name)
			}
		}
	}
	if raw := c.Query("model_type"); raw != "" {
		if !model.IsChannelBillingModelType(raw) {
			common.ApiErrorMsg(c, "model_type 无效")
			return filter, false
		}
		filter.ModelType = raw
	}
	if raw := c.Query("funding_source"); raw != "" {
		for _, source := range strings.Split(raw, ",") {
			if source = strings.TrimSpace(source); source != "" {
				if !model.IsChannelBillingFundingSource(source) {
					common.ApiErrorMsg(c, "funding_source 无效")
					return filter, false
				}
				filter.FundingSources = append(filter.FundingSources, source)
			}
		}
	}
	filter.Start, _ = strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	filter.End, _ = strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	return filter, true
}

// GetChannelBillingModels 返回日志中出现过的去重模型名，供账单页模型多选下拉。
func GetChannelBillingModels(c *gin.Context) {
	models, err := model.GetChannelBillingModelOptions()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    gin.H{"models": models},
	})
}

func GetChannelBilling(c *gin.Context) {
	filter, ok := parseChannelBillingFilter(c)
	if !ok {
		return
	}
	records, stat, err := model.GetChannelBillingRecords(filter)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    gin.H{"records": records, "stat": stat},
	})
}

func GetChannelBillingDetail(c *gin.Context) {
	filter, ok := parseChannelBillingFilter(c)
	if !ok {
		return
	}
	pageInfo := common.GetPageQuery(c)
	logs, total, err := model.GetChannelBillingDetails(filter, pageInfo)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    gin.H{"items": logs, "total": total},
	})
}

func ExportChannelBilling(c *gin.Context) {
	filter, ok := parseChannelBillingFilter(c)
	if !ok {
		return
	}
	records, stat, err := model.GetChannelBillingRecords(filter)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	header := []string{"日期", "渠道", "模型", "请求数", "上游输入tokens", "上游输出tokens", "上游总tokens", "估算费用(正式)", "测试期免费成本", "价格已配置"}
	rows := make([][]string, 0, len(records)+1)
	for _, record := range records {
		rows = append(rows, []string{
			time.Unix(record.Date, 0).UTC().Format("2006-01-02"),
			channelDisplayName(record.ChannelId, record.ChannelName),
			record.ModelName,
			strconv.FormatInt(record.RequestCount, 10),
			strconv.FormatInt(record.PromptTokens, 10),
			strconv.FormatInt(record.CompletionTokens, 10),
			strconv.FormatInt(record.TotalTokens, 10),
			logger.FormatQuota(record.EstimatedCostQuota),
			logger.FormatQuota(record.TrialCostQuota),
			strconv.FormatBool(record.PriceConfigured),
		})
	}
	rows = append(rows, []string{
		"合计", "", "",
		strconv.FormatInt(stat.RequestCount, 10),
		strconv.FormatInt(stat.PromptTokens, 10),
		strconv.FormatInt(stat.CompletionTokens, 10),
		strconv.FormatInt(stat.TotalTokens, 10),
		logger.FormatQuota(int(stat.EstimatedCost)),
		logger.FormatQuota(int(stat.TrialCost)),
		"",
	})
	writeBillingCSV(c, "channel-billing-"+time.Now().Format("20060102-150405")+".csv", header, rows)
}

func ExportChannelBillingDetail(c *gin.Context) {
	filter, ok := parseChannelBillingFilter(c)
	if !ok {
		return
	}
	logs, err := model.GetChannelBillingDetailsAll(filter)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	// 金额口径不变（上游对账按 tokens/上游实付）；资金来源仅作为审计维度导出。
	header := []string{"时间", "渠道", "模型", "类型", "资金来源", "上游输入tokens", "上游输出tokens", "请求ID", "上游请求ID"}
	rows := make([][]string, 0, len(logs))
	for _, log := range logs {
		typeText := "消耗"
		if log.Type == model.LogTypeRefund {
			typeText = "退款"
		}
		if log.TaskSettle {
			typeText += "(结算行,对账不计)"
		}
		// 只导出计入对账的上游 tokens（结算行 UpstreamTokenUsage 恒 0），
		// 不导出计费 tokens 快照：消耗行与结算行的计费值相同，Excel 直接
		// 加和会把同一次上游交互计两次。
		upstreamPrompt, upstreamCompletion := log.UpstreamTokenUsage()
		rows = append(rows, []string{
			billingTimestamp(log.CreatedAt),
			channelDisplayName(log.ChannelId, log.ChannelName),
			log.ModelName,
			typeText,
			model.FundingSourceLabel(log.FundingSource),
			strconv.Itoa(upstreamPrompt),
			strconv.Itoa(upstreamCompletion),
			log.RequestId,
			log.UpstreamRequestId,
		})
	}
	writeBillingCSV(c, "channel-billing-detail-"+time.Now().Format("20060102-150405")+".csv", header, rows)
}

func channelDisplayName(channelId int, name string) string {
	if name == "" {
		return "渠道 #" + strconv.Itoa(channelId)
	}
	return name + "(#" + strconv.Itoa(channelId) + ")"
}

// GetChannelUpstreamPrices 返回渠道的上游合同费率卡（美元/百万 tokens）。
// 渠道列表接口因 MaskedJSON 掩码拿不到本列，读写只走这两个专用接口。
func GetChannelUpstreamPrices(c *gin.Context) {
	channelId, err := strconv.Atoi(c.Query("channel_id"))
	if err != nil || channelId <= 0 {
		common.ApiErrorMsg(c, "channel_id 无效")
		return
	}
	prices, err := model.GetChannelUpstreamPricesRaw(channelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if prices == nil {
		prices = model.ChannelUpstreamPrices{}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    gin.H{"channel_id": channelId, "prices": prices},
	})
}

type saveChannelUpstreamPricesRequest struct {
	ChannelId int                         `json:"channel_id"`
	Prices    model.ChannelUpstreamPrices `json:"prices"`
}

// validateChannelUpstreamPrices 校验费率卡：单价必须是非负有限数（负价会让
// 成本估算倒贴、NaN/Inf 会污染整行合计，同 PriceData.AddOtherRatio 的防御
// 口径），模型名不能为空。空 map 合法，表示清空配置回到纯 token 对账。
func validateChannelUpstreamPrices(prices model.ChannelUpstreamPrices) error {
	for modelName, price := range prices {
		if modelName == "" {
			return errors.New("模型名不能为空")
		}
		for _, value := range []float64{price.Input, price.Output} {
			if value < 0 || math.IsNaN(value) || math.IsInf(value, 0) {
				return fmt.Errorf("模型 %s 的单价必须是非负有限数", modelName)
			}
		}
	}
	return nil
}

// SaveChannelUpstreamPrices 保存渠道费率卡。单价必须是非负有限数：
// 负价会让成本估算倒贴、NaN/Inf 会污染整行合计（同 PriceData.AddOtherRatio
// 的防御口径），在入口直接拒绝。空 map 视为清空配置（回到纯 token 对账）。
func SaveChannelUpstreamPrices(c *gin.Context) {
	var req saveChannelUpstreamPricesRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	if req.ChannelId <= 0 {
		common.ApiErrorMsg(c, "channel_id 无效")
		return
	}
	if err := validateChannelUpstreamPrices(req.Prices); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	if err := model.SaveChannelUpstreamPrices(req.ChannelId, req.Prices); err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": nil})
}

// ---------------------------------------------------------------------------
// 上游测试期额度：状态 / 充值 / 对账（盘点）
// ---------------------------------------------------------------------------

// 对账容差参数：查询上游余额到提交之间用户仍在消耗，容差按近期消耗速率估算
// 时间差损耗（最近 1 小时成本 / 60 × 5 分钟），并设 $2 下限兜底低流量渠道。
const (
	upstreamReconcileToleranceFloorUSD = 2
	upstreamReconcileRateWindowSeconds = 3600
	upstreamReconcileLagMinutes        = 5
)

func parseUpstreamBillingChannelId(c *gin.Context) (int, bool) {
	channelId, err := strconv.Atoi(c.Query("channel_id"))
	if err != nil || channelId <= 0 {
		common.ApiErrorMsg(c, "channel_id 无效")
		return 0, false
	}
	return channelId, true
}

// validateUpstreamAmountUSD 校验运营者录入的美元金额：有限数且在统一上限内，
// 防止换算成 quota 后溢出 int64 金额列。
func validateUpstreamAmountUSD(amount float64, allowZero bool) bool {
	if math.IsNaN(amount) || math.IsInf(amount, 0) || amount > dto.MaxUpstreamAmountUSD {
		return false
	}
	if allowZero {
		return amount >= 0
	}
	return amount > 0
}

func validateUpstreamNote(note string) bool {
	return utf8.RuneCountInString(note) <= 500
}

// GetChannelUpstreamBilling 返回渠道上游测试期状态与推算余额（对账基准）。
func GetChannelUpstreamBilling(c *gin.Context) {
	channelId, ok := parseUpstreamBillingChannelId(c)
	if !ok {
		return
	}
	status, err := model.GetChannelUpstreamBillingStatus(channelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": status})
}

type createChannelUpstreamRechargeRequest struct {
	ChannelId int     `json:"channel_id"`
	AmountUSD float64 `json:"amount_usd"`
	Note      string  `json:"note"`
}

// CreateChannelUpstreamRecharge 录入转商用后给上游的充值金额，纳入推算余额。
func CreateChannelUpstreamRecharge(c *gin.Context) {
	var req createChannelUpstreamRechargeRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	if req.ChannelId <= 0 {
		common.ApiErrorMsg(c, "channel_id 无效")
		return
	}
	if !validateUpstreamAmountUSD(req.AmountUSD, false) {
		common.ApiErrorMsg(c, "充值金额必须是大于 0 的有限数（美元）")
		return
	}
	if !validateUpstreamNote(req.Note) {
		common.ApiErrorMsg(c, "备注过长（最多 500 字）")
		return
	}
	status, err := model.GetChannelUpstreamBillingStatus(req.ChannelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if status.Phase != model.UpstreamPhaseCommercial {
		common.ApiErrorMsg(c, "渠道尚未转商用，测试期无需录入充值")
		return
	}
	recharge := &model.ChannelUpstreamRecharge{
		ChannelId:   req.ChannelId,
		UserId:      c.GetInt("id"),
		AmountQuota: common.QuotaFromFloatInt64(req.AmountUSD * common.QuotaPerUnit),
		Note:        strings.TrimSpace(req.Note),
	}
	if err := model.CreateChannelUpstreamRecharge(recharge); err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": recharge})
}

// GetChannelUpstreamRecharges 返回渠道充值流水（倒序）。
func GetChannelUpstreamRecharges(c *gin.Context) {
	channelId, ok := parseUpstreamBillingChannelId(c)
	if !ok {
		return
	}
	recharges, err := model.ListChannelUpstreamRecharges(channelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"items": recharges}})
}

type reconcileChannelUpstreamRequest struct {
	ChannelId        int     `json:"channel_id"`
	ActualBalanceUSD float64 `json:"actual_balance_usd"`
	Note             string  `json:"note"`
	Preview          bool    `json:"preview"`
}

// ReconcileChannelUpstreamBilling 对账（盘点）：录入上游真实余额与本地推算余额
// 对比。preview=true 只返回对比结果不落库；正式提交时差额超出容差必须填写备注
// （少了是亏损，多了是溢出），容差随流水快照留档。
func ReconcileChannelUpstreamBilling(c *gin.Context) {
	var req reconcileChannelUpstreamRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	if req.ChannelId <= 0 {
		common.ApiErrorMsg(c, "channel_id 无效")
		return
	}
	if !validateUpstreamAmountUSD(req.ActualBalanceUSD, true) {
		common.ApiErrorMsg(c, "上游余额必须是非负有限数（美元）")
		return
	}
	if !validateUpstreamNote(req.Note) {
		common.ApiErrorMsg(c, "备注过长（最多 500 字）")
		return
	}
	status, err := model.GetChannelUpstreamBillingStatus(req.ChannelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if status.Phase == model.UpstreamPhaseDisabled {
		common.ApiErrorMsg(c, "渠道未启用上游测试期，无法对账")
		return
	}
	if status.Mode == dto.UpstreamTestModeTime && status.Phase == model.UpstreamPhaseTrial {
		common.ApiErrorMsg(c, "时间模式渠道测试期内上游免费，转商用后才能对账")
		return
	}
	recentCost, err := model.EstimateRecentChannelUpstreamCost(req.ChannelId, upstreamReconcileRateWindowSeconds)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	tolerance := common.QuotaFromFloatInt64(upstreamReconcileToleranceFloorUSD * common.QuotaPerUnit)
	if lagCost := recentCost / 60 * upstreamReconcileLagMinutes; lagCost > tolerance {
		tolerance = lagCost
	}
	actual := common.QuotaFromFloatInt64(req.ActualBalanceUSD * common.QuotaPerUnit)
	diff := actual - status.ExpectedBalanceQuota
	noteRequired := diff > tolerance || diff < -tolerance
	data := gin.H{
		"expected_balance_quota": status.ExpectedBalanceQuota,
		"actual_balance_quota":   actual,
		"diff_quota":             diff,
		"tolerance_quota":        tolerance,
		"note_required":          noteRequired,
		"phase":                  status.Phase,
	}
	if req.Preview {
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": data})
		return
	}
	note := strings.TrimSpace(req.Note)
	if noteRequired && note == "" {
		common.ApiErrorMsg(c, "差额超出容差，请填写备注说明原因（少了是亏损，多了是溢出）")
		return
	}
	reconciliation := &model.ChannelUpstreamReconciliation{
		ChannelId:            req.ChannelId,
		UserId:               c.GetInt("id"),
		ActualBalanceQuota:   actual,
		ExpectedBalanceQuota: status.ExpectedBalanceQuota,
		DiffQuota:            diff,
		ToleranceQuota:       tolerance,
		Note:                 note,
		Phase:                status.Phase,
	}
	if err := model.CreateChannelUpstreamReconciliation(reconciliation); err != nil {
		common.ApiError(c, err)
		return
	}
	data["saved"] = true
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": data})
}

// GetChannelUpstreamReconciliations 返回渠道对账流水（倒序）。
func GetChannelUpstreamReconciliations(c *gin.Context) {
	channelId, ok := parseUpstreamBillingChannelId(c)
	if !ok {
		return
	}
	reconciliations, err := model.ListChannelUpstreamReconciliations(channelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"items": reconciliations}})
}
