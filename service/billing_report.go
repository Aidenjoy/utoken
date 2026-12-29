package service

import (
	"context"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/billing_report_setting"
)

// 月度账单邮件：每月按自然月（配置时区）把账期内消耗类型日志导出为一份 Excel
// 附件（.xlsx，列口径与使用日志页/异步导出对齐），正文按日志类型汇总费用、
// 渠道实收与利润（费用 − 渠道实收），发送给财务收件人。通过系统任务框架执行：
// 任务行即发送历史，active_key 去重避免并发重复触发；同一账期已成功发送过则跳过
// （除非显式重发）。

const (
	BillingReportTriggerSchedule = "schedule"
	BillingReportTriggerManual   = "manual"
)

// sendBillingReportEmail 是测试替身：默认走真实 SMTP 附件发送；发件人显示名固定为
// 云大师（不随站点 SystemName 变化）。
var sendBillingReportEmail = func(subject, receiver, content string, attachments []common.EmailAttachment) error {
	return common.SendEmailWithSenderName(billingReportBrand, subject, receiver, content, attachments)
}

// billingReportRetryDelays 是 SMTP 投递失败后的重试间隔；第一条为首次尝试前的等待。
var billingReportRetryDelays = []time.Duration{0, 2 * time.Second, 5 * time.Second}

// BillingReportPayload 任务参数：Month 留空表示上一个自然月（定时任务口径）；
// Resend 为 true 时忽略「同账期已发送」去重检查。
type BillingReportPayload struct {
	Month       string `json:"month,omitempty"`
	Resend      bool   `json:"resend,omitempty"`
	Trigger     string `json:"trigger,omitempty"`
	RequestedBy string `json:"requested_by,omitempty"`
}

// BillingReportResult 任务结果：记录本次账单的账期、收件人、导出条数与按类型汇总，
// 供系统任务面板展示。
type BillingReportResult struct {
	Month       string                  `json:"month"`
	PeriodStart int64                   `json:"period_start"`
	PeriodEnd   int64                   `json:"period_end"`
	Recipients  []string                `json:"recipients,omitempty"`
	LogCount    int                     `json:"log_count"`
	TypeStats   []BillingReportTypeStat `json:"type_stats,omitempty"`
	Sent        bool                    `json:"sent"`
	Skipped     string                  `json:"skipped,omitempty"`
}

type billingReportHandler struct{}

func (billingReportHandler) Type() string { return model.SystemTaskTypeBillingReport }

func (billingReportHandler) Enabled() bool {
	return billing_report_setting.IsEnabled() && len(billing_report_setting.GetRecipients()) > 0
}

// Interval 由调度器用于判断「距上次任务行是否已到下一次发送时刻」：返回
// now 距本月（或最近一次）发送时刻的间隔 +1s，等价于要求 latest.updated_at 早于
// 本月发送时刻。发送日限制在 28 号以内，跨月计算不会溢出。
func (billingReportHandler) Interval() time.Duration {
	return billing_report_setting.ScheduleInterval(time.Now())
}

func (billingReportHandler) NewPayload() any {
	return BillingReportPayload{Trigger: BillingReportTriggerSchedule}
}

func (billingReportHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	runBillingReportTask(ctx, task, runnerID)
}

func init() {
	RegisterSystemTaskHandler(billingReportHandler{})
}

// StartBillingReportTask 手动触发一次月度账单发送，返回新任务或同类型活动任务。
func StartBillingReportTask(month string, resend bool, requestedBy string) (*model.SystemTask, bool, error) {
	payload := BillingReportPayload{
		Month:       strings.TrimSpace(month),
		Resend:      resend,
		Trigger:     BillingReportTriggerManual,
		RequestedBy: requestedBy,
	}
	return EnqueueSystemTask(model.SystemTaskTypeBillingReport, payload)
}

func runBillingReportTask(ctx context.Context, task *model.SystemTask, runnerID string) {
	payload := BillingReportPayload{}
	if err := task.DecodePayload(&payload); err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	if payload.Trigger != BillingReportTriggerManual && !billing_report_setting.IsSendDue(time.Now()) {
		result := BillingReportResult{Sent: false, Skipped: "未到本月发送时间"}
		if err := model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, result, ""); err != nil {
			logSystemTaskLockError(context.Background(), task, err)
		}
		return
	}
	result, err := sendBillingReport(ctx, payload, task.TaskID)
	if err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	if err := model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, result, ""); err != nil {
		logSystemTaskLockError(context.Background(), task, err)
	}
}

// resolveBillingReportMonth 把账期（YYYY-MM，空=上个自然月）解析为
// [start, end) 两个边界时刻；查询按闭区间过滤，结束时间戳取 end-1s 最后一个整秒。
func resolveBillingReportMonth(month string, now time.Time) (label string, start time.Time, end time.Time, err error) {
	loc := billing_report_setting.Location()
	month = strings.TrimSpace(month)
	if month == "" {
		nowIn := now.In(loc)
		start = time.Date(nowIn.Year(), nowIn.Month(), 1, 0, 0, 0, 0, loc).AddDate(0, -1, 0)
	} else {
		start, err = time.ParseInLocation("2006-01", month, loc)
		if err != nil {
			return "", time.Time{}, time.Time{}, fmt.Errorf("账期格式不正确，应为 YYYY-MM: %s", month)
		}
	}
	end = start.AddDate(0, 1, 0)
	return start.Format("2006-01"), start, end, nil
}

// billingReportAlreadySent 判断同一账期是否已有成功的发送记录；
// 定时任务与手动触发共用该去重，避免同一个月财务收到两封重复账单。
func billingReportAlreadySent(month string, currentTaskID string) bool {
	tasks, err := model.ListSystemTasksByType(model.SystemTaskTypeBillingReport, 100)
	if err != nil {
		return false
	}
	for _, past := range tasks {
		if past.TaskID == currentTaskID || past.Status != model.SystemTaskStatusSucceeded || past.Result == "" {
			continue
		}
		var result BillingReportResult
		if err := common.UnmarshalJsonStr(past.Result, &result); err != nil {
			continue
		}
		if result.Sent && result.Month == month {
			return true
		}
	}
	return false
}

// sendBillingReport 生成账单、渲染正文并通过 SMTP 附件发送。
func sendBillingReport(ctx context.Context, payload BillingReportPayload, taskID string) (BillingReportResult, error) {
	now := time.Now()
	label, start, end, err := resolveBillingReportMonth(payload.Month, now)
	if err != nil {
		return BillingReportResult{}, err
	}
	recipients := billing_report_setting.GetRecipients()
	if len(recipients) == 0 {
		return BillingReportResult{}, fmt.Errorf("未配置月度账单收件邮箱")
	}
	result := BillingReportResult{
		Month:       label,
		PeriodStart: start.Unix(),
		PeriodEnd:   end.Unix() - 1,
		Recipients:  recipients,
	}
	if !payload.Resend && billingReportAlreadySent(label, taskID) {
		result.Skipped = "该账期账单已发送，如需重发请选择重新发送"
		return result, nil
	}

	loc := start.Location()
	workbook, stats, logCount, err := buildBillingReportUsageWorkbook(ctx, start, end, loc)
	if err != nil {
		return result, fmt.Errorf("生成使用日志 Excel 失败: %w", err)
	}
	result.LogCount = logCount
	result.TypeStats = stats

	subject := billingReportSubject(label, loc)
	content := renderBillingReportHTML(label, start, end, stats, loc)
	attachments := []common.EmailAttachment{
		{Filename: "usage-logs-" + label + ".xlsx", ContentType: billingReportXLSXContentType, Data: workbook},
	}
	receiver := strings.Join(recipients, "; ")
	if err := sendBillingReportWithRetry(ctx, subject, receiver, content, attachments); err != nil {
		return result, fmt.Errorf("发送月度账单邮件失败: %w", err)
	}
	result.Sent = true
	return result, nil
}

// sendBillingReportWithRetry 对瞬时 SMTP 故障做有限次重试；邮件本身幂等（同一份附件），
// 重试不会造成重复入账，只提高偶发网络抖动下的送达率。
func sendBillingReportWithRetry(ctx context.Context, subject, receiver, content string, attachments []common.EmailAttachment) error {
	var lastErr error
	for attempt, delay := range billingReportRetryDelays {
		if delay > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}
		lastErr = sendBillingReportEmail(subject, receiver, content, attachments)
		if lastErr == nil {
			return nil
		}
		if attempt < len(billingReportRetryDelays)-1 {
			logger.LogWarn(ctx, fmt.Sprintf("billing report email attempt %d failed: %v", attempt+1, lastErr))
		}
	}
	return lastErr
}

// billingReportMonthTitle 把账期（YYYY-MM）转成中文年月，如 2025-01 → 2025年1月。
func billingReportMonthTitle(label string, loc *time.Location) string {
	if startTime, err := time.ParseInLocation("2006-01", label, loc); err == nil {
		return fmt.Sprintf("%d年%d月", startTime.Year(), int(startTime.Month()))
	}
	return label
}

// billingReportBrand 账单标题固定前缀（不随站点 SystemName 变化，避免出现
// 默认的「New API」）。
const billingReportBrand = "云大师"

// billingReportSubject 邮件主题：月度账单<年份><月份>，如「云大师月度账单2025年1月」。
func billingReportSubject(label string, loc *time.Location) string {
	return fmt.Sprintf("%s月度账单%s", billingReportBrand, billingReportMonthTitle(label, loc))
}

func renderBillingReportHTML(label string, start, end time.Time, stats []BillingReportTypeStat, loc *time.Location) string {
	monthTitle := billingReportMonthTitle(label, loc)
	zone := loc.String()
	periodStart := start.Format("2006-01-02 15:04:05")
	periodEnd := end.Add(-time.Second).Format("2006-01-02 15:04:05")

	var builder strings.Builder
	builder.WriteString(`<div style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI','PingFang SC','Microsoft YaHei',sans-serif;font-size:14px;color:#1f2937;line-height:1.6">`)
	builder.WriteString(fmt.Sprintf(`<h2 style="margin:0 0 8px;font-size:18px">%s月度账单（%s）</h2>`, billingReportBrand, html.EscapeString(monthTitle)))
	builder.WriteString(fmt.Sprintf(`<p style="margin:0 0 16px;color:#4b5563">统计区间：%s ~ %s（%s）</p>`, periodStart, periodEnd, html.EscapeString(zone)))
	builder.WriteString(buildBillingReportTypeTable(stats))
	builder.WriteString(fmt.Sprintf(`<p style="margin:16px 0 0;color:#4b5563">明细见附件：usage-logs-%s.xlsx（账期内全部消耗类型日志，按时间、类型、用户逐条列出，并含原价、折扣、费用、渠道官方价、渠道折扣、渠道应收、优惠状态、渠道实收、利润）。用户实际支付费用=原价×折扣，渠道应收=渠道官方价×渠道折扣，渠道应收根据优惠情况得到渠道实收，利润=费用-渠道实收。</p>`, label))
	builder.WriteString(`</div>`)
	return builder.String()
}

// buildBillingReportTypeTable 邮件正文的类型汇总表：每个使用日志类型的费用、
// 渠道实收与利润（费用 − 渠道实收），末尾附合计行；金额统一按人民币（¥）格式化。
func buildBillingReportTypeTable(stats []BillingReportTypeStat) string {
	amount := func(quota int64) string { return billingReportFormatQuota(quota) }
	cell := `<td style="padding:4px 10px;text-align:right">%s</td>`
	var builder strings.Builder
	builder.WriteString(`<table border="1" cellpadding="6" cellspacing="0" style="border-collapse:collapse;border-color:#d1d5db;font-size:13px;min-width:520px">`)
	builder.WriteString(`<tr style="background:#f9fafb"><th style="padding:4px 10px;text-align:left">类型</th><th style="padding:4px 10px;text-align:right">日志条数</th><th style="padding:4px 10px;text-align:right">费用</th><th style="padding:4px 10px;text-align:right">渠道实收</th><th style="padding:4px 10px;text-align:right">利润</th></tr>`)
	for _, stat := range stats {
		builder.WriteString(fmt.Sprintf(`<tr><td style="padding:4px 10px">%s</td><td style="padding:4px 10px;text-align:right">%d</td>`, html.EscapeString(stat.Label), stat.Count))
		builder.WriteString(fmt.Sprintf(cell, html.EscapeString(amount(stat.CostQuota))))
		builder.WriteString(fmt.Sprintf(cell, html.EscapeString(amount(stat.PaidQuota))))
		builder.WriteString(fmt.Sprintf(cell, html.EscapeString(amount(stat.ProfitQuota))))
		builder.WriteString(`</tr>`)
	}
	total := billingReportUsageTotal(stats)
	builder.WriteString(fmt.Sprintf(`<tr style="background:#f9fafb;font-weight:600"><td style="padding:4px 10px">%s</td><td style="padding:4px 10px;text-align:right">%d</td>`, html.EscapeString(total.Label), total.Count))
	builder.WriteString(fmt.Sprintf(cell, html.EscapeString(amount(total.CostQuota))))
	builder.WriteString(fmt.Sprintf(cell, html.EscapeString(amount(total.PaidQuota))))
	builder.WriteString(fmt.Sprintf(cell, html.EscapeString(amount(total.ProfitQuota))))
	builder.WriteString(`</tr></table>`)
	return builder.String()
}
