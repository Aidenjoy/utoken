package billingreport

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
)

// 账单 CSV 的统一渲染：后台手动导出与月度邮件附件共用同一份列定义与金额口径，
// 避免两处各自维护导致财务收到的附件与后台导出的表格对不上。
// 时间列按 loc 渲染；loc 为 nil 时回落到进程本地时区（与历史导出一致）。

func Timestamp(ts int64, loc *time.Location) string {
	if ts == 0 {
		return ""
	}
	if loc == nil {
		loc = time.Local
	}
	return time.Unix(ts, 0).In(loc).Format("2006-01-02 15:04:05")
}

func RechargeSourceText(source string) string {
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

// RechargeOriginText 资金性质：钱是用户自助线上付的、线下打款后由管理员调额
// 并已标记为线下充值/线下退款的，还是只在客户自己账户之间搬运。
// 未标记的调额行是测试额度增减，不属于外部资金。
func RechargeOriginText(record *model.BillingRechargeRecord) string {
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

// RechargeTargetText 渲染"对象"列。转移记录带上对手方，
// 一行就能看出钱从谁的钱包搬进了哪个企业池。
func RechargeTargetText(record *model.BillingRechargeRecord) string {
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

// ConsumptionAmount 渲染实际订单金额，避免二次货币换算。
func ConsumptionAmount(log *model.Log, quota int) string {
	if log.BillingPurchaseAmount != nil {
		return logger.FormatLocalCurrency(*log.BillingPurchaseAmount)
	}
	return logger.FormatQuota(quota)
}

// EncodeCSV 写 UTF-8 BOM 开头，Excel 直接打开不乱码（同日志导出惯例）。
func EncodeCSV(header []string, rows [][]string) ([]byte, error) {
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	writer := csv.NewWriter(&buf)
	if err := writer.Write(header); err != nil {
		return nil, err
	}
	for _, row := range rows {
		if err := writer.Write(row); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// BuildRechargeCSV 生成充值/加额流水 CSV（含合计行），列与后台导出完全一致。
func BuildRechargeCSV(records []*model.BillingRechargeRecord, stat model.BillingRechargeStat, loc *time.Location) ([]byte, error) {
	header := []string{"时间", "类型", "资金性质", "对象", "金额", "支付金额", "支付方式", "订单号", "操作人"}
	rows := make([][]string, 0, len(records)+1)
	var totalMoney float64
	for _, record := range records {
		totalMoney += record.Money
		rows = append(rows, []string{
			Timestamp(record.CreatedAt, loc),
			RechargeSourceText(record.Source),
			RechargeOriginText(record),
			RechargeTargetText(record),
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
	return EncodeCSV(header, rows)
}

// BuildConsumptionCSV 生成消耗明细 CSV，列与后台导出完全一致。
// 「优惠券消耗」与「测试额度消耗」是「金额」列的资金来源拆分，口径与汇总一致：
//   - 优惠券消耗：仅计消耗行的券支付金额（与 CouponQuota 一致，券退款不冲减该列）；
//   - 测试额度消耗：消耗行取 logs.test_quota，退款行取负冲销（与 TestQuota 净额一致）。
func BuildConsumptionCSV(logs []*model.Log, userOrg map[int]int, orgNames map[int]string, loc *time.Location) ([]byte, error) {
	header := []string{"时间", "用户", "企业", "令牌", "模型", "类型", "金额", "优惠券消耗", "测试额度消耗", "输入tokens", "输出tokens", "请求ID", "支付方式"}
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
		couponQuota := 0
		if log.Type == model.LogTypeConsume && model.LogFundingSourceMatches(log, model.FundingSourceCoupon) {
			couponQuota = log.Quota
		}
		testQuota := 0
		switch log.Type {
		case model.LogTypeConsume:
			testQuota = log.TestQuota
		case model.LogTypeRefund:
			testQuota = -log.TestQuota
		}
		orgName := ""
		if orgId, ok := userOrg[log.UserId]; ok {
			orgName = orgNames[orgId]
		}
		rows = append(rows, []string{
			Timestamp(log.CreatedAt, loc),
			log.Username,
			orgName,
			log.TokenName,
			log.ModelName,
			typeText,
			ConsumptionAmount(log, quota),
			logger.FormatQuota(couponQuota),
			logger.FormatQuota(testQuota),
			strconv.Itoa(log.PromptTokens),
			strconv.Itoa(log.CompletionTokens),
			log.RequestId,
			log.BillingPaymentMethod,
		})
	}
	return EncodeCSV(header, rows)
}
