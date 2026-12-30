package service

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/billing_report_setting"
	"github.com/QuantumNous/new-api/setting/config"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

type sentBillingEmail struct {
	subject     string
	receiver    string
	content     string
	attachments []common.EmailAttachment
}

func applyBillingReportSetting(t *testing.T, s billing_report_setting.BillingReportSetting) {
	t.Helper()
	cfg := config.GlobalConfig.Get("billing_report_setting")
	require.NotNil(t, cfg, "billing_report_setting 必须已注册到配置中心")
	require.NoError(t, config.UpdateConfigFromMap(cfg, map[string]string{
		"enabled":    strconv.FormatBool(s.Enabled),
		"recipients": s.Recipients,
		"send_day":   strconv.Itoa(s.SendDay),
		"send_hour":  strconv.Itoa(s.SendHour),
		"timezone":   s.Timezone,
	}))
}

// withBillingReportSetting 在测试期间应用月度账单配置并在结束后恢复。
func withBillingReportSetting(t *testing.T, s billing_report_setting.BillingReportSetting) {
	t.Helper()
	saved := billing_report_setting.GetSetting()
	t.Cleanup(func() { applyBillingReportSetting(t, saved) })
	applyBillingReportSetting(t, s)
}

// stubBillingReportEmail 替换 SMTP 发送，记录每次调用并返回按尝试次数决定的错误。
func stubBillingReportEmail(t *testing.T, attemptErr func(attempt int) error) *[]sentBillingEmail {
	t.Helper()
	saved := sendBillingReportEmail
	t.Cleanup(func() { sendBillingReportEmail = saved })

	sent := make([]sentBillingEmail, 0, 2)
	sendBillingReportEmail = func(subject, receiver, content string, attachments []common.EmailAttachment) error {
		attempt := len(sent) + 1
		sent = append(sent, sentBillingEmail{
			subject: subject, receiver: receiver, content: content, attachments: attachments,
		})
		if attemptErr != nil {
			return attemptErr(attempt)
		}
		return nil
	}
	return &sent
}

func withBillingReportRetryDelays(t *testing.T, delays ...time.Duration) {
	t.Helper()
	saved := billingReportRetryDelays
	billingReportRetryDelays = delays
	t.Cleanup(func() { billingReportRetryDelays = saved })
}

// billingReportTablesOnce 保证订阅套餐等带 decimal 列的表只迁移一次：
// glebarez SQLite 驱动对已存在的 decimal 列再次 AutoMigrate 会走 ALTER COLUMN 路径并报
// "invalid DDL, unbalanced brackets"，因此不能每个用例都重复建表。
var (
	billingReportTablesOnce sync.Once
	billingReportTablesErr  error
)

func setupBillingReportFixture(t *testing.T) {
	t.Helper()
	truncate(t)
	billingReportTablesOnce.Do(func() {
		billingReportTablesErr = model.DB.AutoMigrate(
			&model.Organization{},
			&model.OrgMember{},
			&model.QuotaTransfer{},
			&model.QuotaAdjustMark{},
			&model.SubscriptionOrder{},
			&model.SubscriptionPlan{},
		)
	})
	require.NoError(t, billingReportTablesErr)
	cleanup := func() {
		model.DB.Exec("DELETE FROM organizations")
		model.DB.Exec("DELETE FROM org_members")
		model.DB.Exec("DELETE FROM quota_transfers")
		model.DB.Exec("DELETE FROM quota_adjust_marks")
		model.DB.Exec("DELETE FROM subscription_orders")
		model.DB.Exec("DELETE FROM subscription_plans")
	}
	cleanup()
	t.Cleanup(cleanup)
}

func claimAndRunBillingReportTask(t *testing.T, payload BillingReportPayload) *model.SystemTask {
	t.Helper()
	task, err := model.CreateSystemTask(model.SystemTaskTypeBillingReport, payload, nil)
	require.NoError(t, err)
	claimed, ok, err := model.ClaimSystemTask(task.ID, task.Type, "runner-billing", common.GetTimestamp()+120)
	require.NoError(t, err)
	require.True(t, ok)
	runBillingReportTask(context.Background(), claimed, "runner-billing")
	reloaded, err := model.GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloaded)
	return reloaded
}

func decodeBillingReportResult(t *testing.T, task *model.SystemTask) BillingReportResult {
	t.Helper()
	var result BillingReportResult
	require.NoError(t, common.UnmarshalJsonStr(task.Result, &result))
	return result
}

// readBillingReportXLSX 解析月度账单 Excel 附件：校验工作表名，按单元格显示值
// （套用列数字格式，如金额 0.00000000）返回行。
func readBillingReportXLSX(t *testing.T, data []byte) [][]string {
	t.Helper()
	file, err := excelize.OpenReader(bytes.NewReader(data))
	require.NoError(t, err)
	t.Cleanup(func() { _ = file.Close() })
	assert.Equal(t, []string{billingReportUsageSheet}, file.GetSheetList())
	rows, err := file.GetRows(billingReportUsageSheet)
	require.NoError(t, err)
	return rows
}

func TestResolveBillingReportMonth(t *testing.T) {
	withBillingReportSetting(t, billing_report_setting.BillingReportSetting{
		SendDay: 1, SendHour: 9, Timezone: "Asia/Shanghai",
	})
	loc := billing_report_setting.Location()

	t.Run("explicit month uses configured location", func(t *testing.T) {
		label, start, end, err := resolveBillingReportMonth("2025-01", time.Now())
		require.NoError(t, err)
		assert.Equal(t, "2025-01", label)
		assert.Equal(t, time.Date(2025, 1, 1, 0, 0, 0, 0, loc), start)
		assert.Equal(t, time.Date(2025, 2, 1, 0, 0, 0, 0, loc), end)
	})

	t.Run("empty month resolves to previous natural month", func(t *testing.T) {
		now := time.Date(2025, 3, 15, 10, 0, 0, 0, loc)
		label, start, end, err := resolveBillingReportMonth("", now)
		require.NoError(t, err)
		assert.Equal(t, "2025-02", label)
		assert.Equal(t, time.Date(2025, 2, 1, 0, 0, 0, 0, loc), start)
		assert.Equal(t, time.Date(2025, 3, 1, 0, 0, 0, 0, loc), end)

		january := time.Date(2025, 1, 5, 0, 0, 0, 0, loc)
		label, _, _, err = resolveBillingReportMonth("", january)
		require.NoError(t, err)
		assert.Equal(t, "2024-12", label, "一月应回落到上一年 12 月")
	})

	t.Run("invalid month is rejected", func(t *testing.T) {
		_, _, _, err := resolveBillingReportMonth("2025/01", time.Now())
		require.Error(t, err)
	})
}

func TestBillingReportHandlerExposesScheduleMetadata(t *testing.T) {
	handler := billingReportHandler{}
	assert.Equal(t, model.SystemTaskTypeBillingReport, handler.Type())
	assert.Equal(t, BillingReportPayload{Trigger: BillingReportTriggerSchedule}, handler.NewPayload())
	assert.Greater(t, handler.Interval(), time.Duration(0))

	withBillingReportSetting(t, billing_report_setting.BillingReportSetting{
		Enabled: false, Recipients: "finance@example.com", SendDay: 1, SendHour: 9, Timezone: "Asia/Shanghai",
	})
	assert.False(t, handler.Enabled(), "关闭开关时不参与定时调度")

	withBillingReportSetting(t, billing_report_setting.BillingReportSetting{
		Enabled: true, Recipients: "", SendDay: 1, SendHour: 9, Timezone: "Asia/Shanghai",
	})
	assert.False(t, handler.Enabled(), "未配置收件人时不参与定时调度")

	withBillingReportSetting(t, billing_report_setting.BillingReportSetting{
		Enabled: true, Recipients: "finance@example.com", SendDay: 1, SendHour: 9, Timezone: "Asia/Shanghai",
	})
	assert.True(t, handler.Enabled())
}

func TestRunBillingReportTaskSkipsBeforeSendTime(t *testing.T) {
	setupBillingReportFixture(t)
	now := time.Now().In(billing_report_setting.Location())
	// 发送日 28 号 23 点：仅在该时刻已过时无法构造「未到期」，跳过该窄窗口。
	if now.Day() > 28 || (now.Day() == 28 && now.Hour() >= 23) {
		t.Skip("当前时间已过本月 28 日 23 点，无法构造未到期场景")
	}
	withBillingReportSetting(t, billing_report_setting.BillingReportSetting{
		Enabled: true, Recipients: "finance@example.com", SendDay: 28, SendHour: 23, Timezone: "Asia/Shanghai",
	})
	withBillingReportRetryDelays(t, 0)
	sent := stubBillingReportEmail(t, nil)

	task := claimAndRunBillingReportTask(t, BillingReportPayload{Trigger: BillingReportTriggerSchedule})
	require.Equal(t, model.SystemTaskStatusSucceeded, task.Status)
	result := decodeBillingReportResult(t, task)
	assert.False(t, result.Sent)
	assert.NotEmpty(t, result.Skipped)
	assert.Empty(t, *sent, "未到发送时间不得发信")
}

func TestSendBillingReportGeneratesAttachmentsAndDeduplicates(t *testing.T) {
	setupBillingReportFixture(t)
	setupLogExportCurrency(t)
	seedChannel(t, 1)
	withBillingReportSetting(t, billing_report_setting.BillingReportSetting{
		Enabled: true, Recipients: "finance@example.com; billing@example.com",
		SendDay: 1, SendHour: 0, Timezone: "Asia/Shanghai",
	})
	withBillingReportRetryDelays(t, 0)
	sent := stubBillingReportEmail(t, nil)

	_, start, end, err := resolveBillingReportMonth("2025-01", time.Now())
	require.NoError(t, err)
	startUnix := start.Unix()
	endUnix := end.Unix()

	require.NoError(t, model.DB.Create(&model.User{
		Id: 7, Username: "alice", AffCode: "alice-aff", Status: common.UserStatusEnabled, Group: "default", Quota: 5000,
	}).Error)
	seedLogs := []model.Log{
		// 账期末秒的消耗（end-1，闭区间终点）：原价 12000（折扣 80% 折前），渠道官方价 6000、
		// 渠道折扣 80%、快照应收 5000 / 实收 4000。
		{CreatedAt: endUnix - 1, Type: model.LogTypeConsume, UserId: 7, Username: "alice", ChannelId: 1,
			ModelName: "gpt-4o", Quota: 10000, PromptTokens: 100, CompletionTokens: 50, RequestId: "req-in",
			Other: `{"discount":0.8,"original_quota":12000,"admin_info":{"upstream_paid_quota":4000,"upstream_discount":0.8,"upstream_official_quota":6000,"channel_receivable_quota":5000,"channel_credit_deducted":1000}}`},
		// 退款冲销行：原价/费用/快照均带负号。
		{CreatedAt: endUnix - 2, Type: model.LogTypeRefund, UserId: 7, Username: "alice", ChannelId: 1,
			ModelName: "gpt-4o", Quota: 10000, RequestId: "req-refund",
			Other: `{"discount":0.8,"original_quota":12000,"admin_info":{"upstream_paid_quota":-4000,"upstream_discount":0.8,"upstream_official_quota":-6000,"channel_receivable_quota":-5000,"channel_credit_deducted":-1000}}`},
		// 订阅抵扣行：页面原价显示「-」，不计入原价，折扣留空；费用取 quota（0）。
		{CreatedAt: endUnix - 3, Type: model.LogTypeConsume, UserId: 7, Username: "alice",
			ModelName: "gpt-4o", Quota: 0, SubscriptionQuota: 8000, FundingSource: model.FundingSourceSubscription, RequestId: "req-sub"},
		// 优惠券行：admin_info 无 upstream_paid_quota（如充值/审计行）视为无快照，
		// 渠道官方价/渠道折扣/应收/实收留空；原价回退 quota，未打折折扣 100%。
		{CreatedAt: endUnix - 4, Type: model.LogTypeConsume, UserId: 7, Username: "alice",
			ModelName: "gpt-4o", Quota: 3000, FundingSource: model.FundingSourceCoupon, RequestId: "req-coupon",
			Other: `{"admin_info":{"upstream_discount":0.8}}`},
		// 测试额度行：无 original_quota 回退 quota。
		{CreatedAt: endUnix - 5, Type: model.LogTypeConsume, UserId: 7, Username: "alice",
			ModelName: "gpt-4o", Quota: 2000, FundingSource: model.FundingSourceMixed,
			TestQuota: 1500, BalanceQuota: 500, RequestId: "req-test"},
		// 历史无 original_quota 行：原价回退 quota；老快照无应收列时应收回退实收，无官方价/渠道折扣留空。
		{CreatedAt: endUnix - 6, Type: model.LogTypeConsume, UserId: 7, Username: "alice", ChannelId: 1,
			ModelName: "gpt-4o-mini", Quota: 700, RequestId: "req-legacy",
			Other: `{"admin_info":{"upstream_paid_quota":300}}`},
		// 非计费类型（登录）：原价/折扣/费用/渠道列均留空，只计条数。
		{CreatedAt: endUnix - 7, Type: model.LogTypeLogin, UserId: 7, Username: "alice", RequestId: "req-login"},
		// 账期外：月末次日零点与上月末秒均不得计入。
		{CreatedAt: endUnix, Type: model.LogTypeConsume, UserId: 7, Username: "alice",
			ModelName: "gpt-4o", Quota: 20000, RequestId: "req-next-month"},
		{CreatedAt: startUnix - 1, Type: model.LogTypeConsume, UserId: 7, Username: "alice",
			ModelName: "gpt-4o", Quota: 30000, RequestId: "req-prev-month"},
	}
	for i := range seedLogs {
		require.NoError(t, model.LOG_DB.Create(&seedLogs[i]).Error)
	}

	emailCalled := 0
	*sent = nil
	sendBillingReportEmail = func(subject, receiver, content string, attachments []common.EmailAttachment) error {
		emailCalled++
		*sent = append(*sent, sentBillingEmail{subject: subject, receiver: receiver, content: content, attachments: attachments})
		return nil
	}

	task := claimAndRunBillingReportTask(t, BillingReportPayload{
		Month: "2025-01", Trigger: BillingReportTriggerManual, RequestedBy: "admin",
	})
	require.Equal(t, model.SystemTaskStatusSucceeded, task.Status, task.Error)
	result := decodeBillingReportResult(t, task)
	assert.Equal(t, "2025-01", result.Month)
	assert.Equal(t, startUnix, result.PeriodStart)
	assert.Equal(t, endUnix-1, result.PeriodEnd)
	assert.Equal(t, []string{"finance@example.com", "billing@example.com"}, result.Recipients)
	assert.Equal(t, 5, result.LogCount, "只导出账期内消耗类型日志 5 条（退款/登录不包含）")
	assert.True(t, result.Sent)
	assert.Empty(t, result.Skipped)

	require.Len(t, result.TypeStats, 1, "仅消耗一种类型")
	consumeStat := result.TypeStats[0]
	assert.Equal(t, "消耗", consumeStat.Label)
	assert.Equal(t, 5, consumeStat.Count)
	assert.Equal(t, int64(17700), consumeStat.OriginalQuota, "12000+0(订阅不计)+3000+2000+700")
	assert.Equal(t, int64(15700), consumeStat.CostQuota, "10000+0+3000+2000+700")
	assert.Equal(t, int64(5300), consumeStat.ReceivableQuota, "5000+300（历史行应收回退实收）")
	assert.Equal(t, int64(4300), consumeStat.PaidQuota, "4000+300")
	assert.Equal(t, int64(6400), consumeStat.ProfitQuota, "(10000-4000)+(700-300)，仅计有快照计费行")

	require.Len(t, *sent, 1)
	mail := (*sent)[0]
	assert.Equal(t, "finance@example.com; billing@example.com", mail.receiver)
	assert.Equal(t, "云大师月度账单2025年1月", mail.subject)
	assert.Contains(t, mail.content, "云大师月度账单（2025年1月）")
	assert.NotContains(t, mail.content, "New API", "账单标题固定为云大师，不随站点名变化")
	assert.NotContains(t, mail.content, "使用日志类型汇总", "正文不再展示汇总小标题")
	assert.Contains(t, mail.content, ">费用</th>")
	assert.Contains(t, mail.content, ">渠道实收</th>")
	assert.Contains(t, mail.content, ">利润</th>")
	assert.NotContains(t, mail.content, ">原价</th>", "正文只汇总费用、渠道实收与利润")
	assert.NotContains(t, mail.content, ">渠道应收</th>")
	assert.Contains(t, mail.content, "¥0.03140000", "消耗费用合计 15700 quota")
	assert.Contains(t, mail.content, "¥0.00860000", "消耗渠道实收合计 4300 quota")
	assert.Contains(t, mail.content, "¥0.01280000", "消耗利润合计 6400 quota")
	assert.NotContains(t, mail.content, "退款", "正文只汇总消耗类型")
	assert.NotContains(t, mail.content, "登录", "正文只汇总消耗类型")
	assert.NotContains(t, mail.content, "¥0.03540000", "正文不再汇总原价")
	assert.NotContains(t, mail.content, "¥0.01060000", "正文不再汇总渠道应收")
	assert.Contains(t, mail.content, "usage-logs-2025-01.xlsx")
	assert.Contains(t, mail.content, "账期内全部消耗类型日志")
	assert.Contains(t, mail.content, "用户实际支付费用=原价×折扣，渠道应收=渠道官方价×渠道折扣，渠道应收根据优惠情况得到渠道实收，利润=费用-渠道实收")
	require.Len(t, mail.attachments, 1)

	attachment := mail.attachments[0]
	assert.Equal(t, "usage-logs-2025-01.xlsx", attachment.Filename)
	assert.Equal(t, billingReportXLSXContentType, attachment.ContentType)
	rows := readBillingReportXLSX(t, attachment.Data)
	require.Len(t, rows, 6, "表头 + 账期内 5 条消耗日志（退款/登录/账期外行不得导出）")
	assert.Equal(t, []string{
		"时间", "类型", "用户",
		"原价(¥)", "折扣", "费用(¥)", "渠道官方价(¥)", "渠道折扣",
		"渠道应收(¥)", "优惠状态", "渠道实收(¥)", "利润(¥)",
	}, rows[0])

	byTime := map[string][]string{}
	for _, row := range rows[1:] {
		for len(row) < 12 {
			row = append(row, "")
		}
		require.Len(t, row, 12)
		byTime[row[0]] = row
	}
	timeKey := func(offset int64) string {
		return time.Unix(endUnix-offset, 0).In(start.Location()).Format("2006-01-02 15:04:05")
	}
	assert.NotContains(t, byTime, time.Unix(endUnix, 0).In(start.Location()).Format("2006-01-02 15:04:05"))
	assert.NotContains(t, byTime, time.Unix(startUnix-1, 0).In(start.Location()).Format("2006-01-02 15:04:05"))

	// 消耗行：原价取 other.original_quota，折扣取 other.discount，费用=quota，
	// 渠道官方价/渠道折扣取快照，优惠状态在渠道实收前，利润=费用−渠道实收。
	in := byTime[timeKey(1)]
	require.NotNil(t, in)
	assert.Equal(t, "消耗", in[1])
	assert.Equal(t, "alice", in[2])
	assert.Equal(t, []string{"0.02400000", "80%", "0.02000000", "0.01200000", "80%", "0.01000000"}, in[3:9])
	assert.Contains(t, in[9], "余额抵扣")
	assert.Equal(t, []string{"0.00800000", "0.01200000"}, in[10:12])

	// 退款行与登录行不属于消耗类型，附件中不得出现。
	assert.NotContains(t, byTime, timeKey(2), "退款日志不导出")
	assert.NotContains(t, byTime, timeKey(7), "登录日志不导出")
	for _, row := range rows[1:] {
		assert.Equal(t, "消耗", row[1], "附件只包含消耗类型日志")
	}

	// 订阅行：原价与折扣留空，费用为 0，无快照列留空、优惠状态 —。
	sub := byTime[timeKey(3)]
	require.NotNil(t, sub)
	assert.Equal(t, "", sub[3], "订阅抵扣行不计原价")
	assert.Equal(t, "", sub[4], "订阅抵扣行不展示折扣")
	assert.Equal(t, "0.00000000", sub[5])
	assert.Equal(t, []string{"", "", ""}, sub[6:9])
	assert.Equal(t, "—", sub[9])
	assert.Equal(t, []string{"", ""}, sub[10:12])

	// 优惠券行：admin_info 缺 upstream_paid_quota 视为无快照，绝不现算；
	// 原价回退 quota，未打折折扣按 100%。
	coupon := byTime[timeKey(4)]
	require.NotNil(t, coupon)
	assert.Equal(t, "0.00600000", coupon[3])
	assert.Equal(t, "100%", coupon[4])
	assert.Equal(t, "0.00600000", coupon[5])
	assert.Equal(t, []string{"", "", ""}, coupon[6:9])
	assert.Equal(t, "—", coupon[9])
	assert.Equal(t, []string{"", ""}, coupon[10:12])

	// 测试额度行：原价回退 quota，未打折折扣 100%。
	testQuota := byTime[timeKey(5)]
	require.NotNil(t, testQuota)
	assert.Equal(t, "0.00400000", testQuota[3])
	assert.Equal(t, "100%", testQuota[4])
	assert.Equal(t, "0.00400000", testQuota[5])

	// 历史行：无 original_quota 原价回退 quota；老快照无应收列应收回退实收；
	// 无官方价/渠道折扣快照留空；利润=700−300。
	legacy := byTime[timeKey(6)]
	require.NotNil(t, legacy)
	assert.Equal(t, []string{"0.00140000", "100%", "0.00140000", "", "", "0.00060000"}, legacy[3:9])
	assert.Equal(t, "无", legacy[9])
	assert.Equal(t, []string{"0.00060000", "0.00080000"}, legacy[10:12])

	// 同账期再次触发（未勾选重发）应跳过且不再发信。
	skippedTask := claimAndRunBillingReportTask(t, BillingReportPayload{
		Month: "2025-01", Trigger: BillingReportTriggerManual,
	})
	require.Equal(t, model.SystemTaskStatusSucceeded, skippedTask.Status)
	skippedResult := decodeBillingReportResult(t, skippedTask)
	assert.False(t, skippedResult.Sent)
	assert.NotEmpty(t, skippedResult.Skipped)
	assert.Equal(t, 1, emailCalled, "同账期去重后不得重复发信")

	// 显式重发应放行。
	resentTask := claimAndRunBillingReportTask(t, BillingReportPayload{
		Month: "2025-01", Resend: true, Trigger: BillingReportTriggerManual,
	})
	require.Equal(t, model.SystemTaskStatusSucceeded, resentTask.Status)
	assert.True(t, decodeBillingReportResult(t, resentTask).Sent)
	assert.Equal(t, 2, emailCalled)
}

func TestSendBillingReportRetriesTransientFailure(t *testing.T) {
	setupBillingReportFixture(t)
	setupLogExportCurrency(t)
	withBillingReportSetting(t, billing_report_setting.BillingReportSetting{
		Enabled: true, Recipients: "finance@example.com", SendDay: 1, SendHour: 0, Timezone: "Asia/Shanghai",
	})
	withBillingReportRetryDelays(t, 0, time.Millisecond, time.Millisecond)
	sent := stubBillingReportEmail(t, func(attempt int) error {
		if attempt == 1 {
			return fmt.Errorf("temporary SMTP failure")
		}
		return nil
	})

	task := claimAndRunBillingReportTask(t, BillingReportPayload{
		Month: "2025-01", Trigger: BillingReportTriggerManual,
	})
	require.Equal(t, model.SystemTaskStatusSucceeded, task.Status, task.Error)
	assert.Len(t, *sent, 2, "首次失败后应重试一次并成功")
	assert.True(t, decodeBillingReportResult(t, task).Sent)
}

func TestSendBillingReportFailsAfterRetriesExhausted(t *testing.T) {
	setupBillingReportFixture(t)
	setupLogExportCurrency(t)
	withBillingReportSetting(t, billing_report_setting.BillingReportSetting{
		Enabled: true, Recipients: "finance@example.com", SendDay: 1, SendHour: 0, Timezone: "Asia/Shanghai",
	})
	withBillingReportRetryDelays(t, 0, time.Millisecond)
	sent := stubBillingReportEmail(t, func(int) error {
		return fmt.Errorf("smtp down")
	})

	task := claimAndRunBillingReportTask(t, BillingReportPayload{
		Month: "2025-01", Trigger: BillingReportTriggerManual,
	})
	require.Equal(t, model.SystemTaskStatusFailed, task.Status)
	assert.Contains(t, task.Error, "smtp down")
	assert.Len(t, *sent, 2, "重试次数受限，邮件不会无限重投")
}

func TestSendBillingReportRequiresRecipients(t *testing.T) {
	setupBillingReportFixture(t)
	setupLogExportCurrency(t)
	withBillingReportSetting(t, billing_report_setting.BillingReportSetting{
		Enabled: true, Recipients: "", SendDay: 1, SendHour: 0, Timezone: "Asia/Shanghai",
	})
	withBillingReportRetryDelays(t, 0)
	stubBillingReportEmail(t, nil)

	task := claimAndRunBillingReportTask(t, BillingReportPayload{
		Month: "2025-01", Trigger: BillingReportTriggerManual,
	})
	require.Equal(t, model.SystemTaskStatusFailed, task.Status)
	assert.Contains(t, task.Error, "收件邮箱")
}

func TestStartBillingReportTaskDedupsActiveTask(t *testing.T) {
	setupBillingReportFixture(t)

	task, created, err := StartBillingReportTask("2025-01", false, "admin")
	require.NoError(t, err)
	require.True(t, created)
	require.NotNil(t, task)
	assert.Equal(t, model.SystemTaskTypeBillingReport, task.Type)

	payload := BillingReportPayload{}
	require.NoError(t, task.DecodePayload(&payload))
	assert.Equal(t, "2025-01", payload.Month)
	assert.Equal(t, BillingReportTriggerManual, payload.Trigger)
	assert.Equal(t, "admin", payload.RequestedBy)

	again, createdAgain, err := StartBillingReportTask("2025-02", false, "admin")
	require.NoError(t, err)
	assert.False(t, createdAgain, "存在活动任务时不重复入队")
	require.NotNil(t, again)
	assert.Equal(t, task.TaskID, again.TaskID)
}

func TestRenderBillingReportHTMLIncludesSummary(t *testing.T) {
	withBillingReportSetting(t, billing_report_setting.BillingReportSetting{
		SendDay: 1, SendHour: 9, Timezone: "Asia/Shanghai",
	})
	setupLogExportCurrency(t)
	loc := billing_report_setting.Location()
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, loc)
	end := start.AddDate(0, 1, 0)

	savedSystemName := common.SystemName
	common.SystemName = "<New API>"
	t.Cleanup(func() { common.SystemName = savedSystemName })

	stats := []BillingReportTypeStat{
		{Type: model.LogTypeConsume, Label: "消耗", Count: 3, OriginalQuota: 12000, CostQuota: 10000, ReceivableQuota: 5000, PaidQuota: 4000, ProfitQuota: 6000},
		{Type: model.LogTypeRefund, Label: "退款<x>", Count: 1, OriginalQuota: -2000, CostQuota: -2000, ReceivableQuota: -1000, PaidQuota: -800, ProfitQuota: -1200},
	}
	body := renderBillingReportHTML("2025-01", start, end, stats, loc)

	assert.Contains(t, body, "2025年1月")
	assert.Contains(t, body, "云大师月度账单（2025年1月）")
	assert.NotContains(t, body, "New API", "账单标题固定为云大师，不随站点 SystemName 变化")
	assert.Contains(t, body, "2025-01-01 00:00:00 ~ 2025-01-31 23:59:59")
	assert.NotContains(t, body, "使用日志类型汇总", "正文不再展示汇总小标题")
	assert.Contains(t, body, "消耗")
	assert.Contains(t, body, "退款&lt;x&gt;", "类型名必须转义后再嵌入 HTML")
	assert.Contains(t, body, ">费用</th>")
	assert.Contains(t, body, ">渠道实收</th>")
	assert.Contains(t, body, ">利润</th>")
	assert.NotContains(t, body, ">原价</th>", "正文只汇总费用、渠道实收与利润")
	assert.NotContains(t, body, ">渠道应收</th>")
	assert.Contains(t, body, "¥0.02000000", "消耗费用 10000 quota")
	assert.Contains(t, body, "¥0.00800000", "消耗渠道实收 4000 quota")
	assert.Contains(t, body, "¥0.01200000", "消耗利润 6000 quota")
	assert.Contains(t, body, "¥-0.00400000", "退款费用带负号")
	assert.Contains(t, body, "¥-0.00160000", "退款渠道实收带负号")
	assert.Contains(t, body, "¥-0.00240000", "退款利润带负号")
	assert.Contains(t, body, "合计")
	assert.Contains(t, body, "¥0.01600000", "合计费用 8000 quota")
	assert.Contains(t, body, "¥0.00640000", "合计渠道实收 3200 quota")
	assert.Contains(t, body, "¥0.00960000", "合计利润 4800 quota")
	assert.Contains(t, body, "usage-logs-2025-01.xlsx")
	assert.Contains(t, body, "用户实际支付费用=原价×折扣，渠道应收=渠道官方价×渠道折扣，渠道应收根据优惠情况得到渠道实收，利润=费用-渠道实收")
	assert.NotContains(t, body, "¥0.02400000", "正文不再汇总原价")
	assert.NotContains(t, body, "¥0.01000000", "正文不再汇总渠道应收")
	assert.NotContains(t, body, "充值流水汇总")
	assert.NotContains(t, body, "用户剩余额度汇总")
}
