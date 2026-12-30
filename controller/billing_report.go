package controller

import (
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_report_setting"

	"github.com/gin-gonic/gin"
)

// SendBillingReport 手动触发月度账单邮件：按账期（YYYY-MM，空=上一个自然月）导出
// 账期内全部使用日志为 Excel 附件，并在正文按日志类型汇总原价、费用、渠道应收、
// 渠道实收，发送给配置的财务收件人。
// 实际执行走系统任务框架（异步、可重试、留痕），接口只负责入队。
func SendBillingReport(c *gin.Context) {
	var req struct {
		Month  string `json:"month"`
		Resend bool   `json:"resend"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "invalid request body: "+err.Error())
		return
	}
	req.Month = strings.TrimSpace(req.Month)
	if req.Month != "" {
		if _, err := time.Parse("2006-01", req.Month); err != nil {
			common.ApiErrorMsg(c, "month must be in YYYY-MM format")
			return
		}
	}
	if len(billing_report_setting.GetRecipients()) == 0 {
		common.ApiErrorMsg(c, "billing report recipients are not configured")
		return
	}
	task, created, err := service.StartBillingReportTask(req.Month, req.Resend, c.GetString("username"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if created {
		recordManageAudit(c, "billing.report_send", map[string]interface{}{
			"month":  nonEmptyMonthLabel(req.Month),
			"resend": req.Resend,
		})
	}
	c.JSON(200, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"created": created,
			"task":    task.ToResponse(),
		},
	})
}

func nonEmptyMonthLabel(month string) string {
	if month == "" {
		return "last_month"
	}
	return month
}

// GetBillingReportTask 查询当前的月度账单任务（活动任务或最近一次）用于展示进度与结果。
func GetBillingReportTask(c *gin.Context) {
	active, err := model.GetActiveSystemTask(model.SystemTaskTypeBillingReport)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	target := active
	if target == nil {
		latest, latestErr := model.GetLatestSystemTask(model.SystemTaskTypeBillingReport)
		if latestErr != nil {
			common.ApiError(c, latestErr)
			return
		}
		target = latest
	}
	if target == nil {
		common.ApiSuccess(c, nil)
		return
	}
	common.ApiSuccess(c, target.ToResponse())
}
