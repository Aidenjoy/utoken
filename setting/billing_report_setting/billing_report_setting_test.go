package billing_report_setting

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func withSetting(t *testing.T, setting BillingReportSetting) {
	t.Helper()
	saved := billingReportSetting
	billingReportSetting = setting
	t.Cleanup(func() { billingReportSetting = saved })
}

func TestGetSettingReturnsDefaults(t *testing.T) {
	withSetting(t, BillingReportSetting{
		Enabled: false, Recipients: "", SendDay: DefaultSendDay, SendHour: DefaultSendHour, Timezone: DefaultTimezone,
	})
	setting := GetSetting()
	assert.False(t, setting.Enabled)
	assert.Empty(t, setting.Recipients)
	assert.Equal(t, 1, setting.SendDay)
	assert.Equal(t, 9, setting.SendHour)
	assert.Equal(t, "Asia/Shanghai", setting.Timezone)
	assert.False(t, IsEnabled())
	assert.Empty(t, GetRecipients())
}

func TestParseRecipientsSplitsOnSemicolon(t *testing.T) {
	assert.Equal(t, []string{"finance@example.com", "billing@example.com"},
		ParseRecipients("finance@example.com; billing@example.com"))
	assert.Equal(t, []string{"finance@example.com"},
		ParseRecipients(" ; finance@example.com ;; "))
	assert.Empty(t, ParseRecipients("   "))
}

func TestNormalizeSendDayClampsOutOfRange(t *testing.T) {
	assert.Equal(t, 1, NormalizeSendDay(0))
	assert.Equal(t, 28, NormalizeSendDay(28))
	assert.Equal(t, DefaultSendDay, NormalizeSendDay(29))
	assert.Equal(t, DefaultSendDay, NormalizeSendDay(-3))
}

func TestNormalizeSendHourClampsOutOfRange(t *testing.T) {
	assert.Equal(t, 0, NormalizeSendHour(0))
	assert.Equal(t, 23, NormalizeSendHour(23))
	assert.Equal(t, DefaultSendHour, NormalizeSendHour(24))
	assert.Equal(t, DefaultSendHour, NormalizeSendHour(-1))
}

func TestLocationFallsBackToConfiguredZone(t *testing.T) {
	withSetting(t, BillingReportSetting{Timezone: ""})
	loc := Location()
	require.NotNil(t, loc)
	_, offset := time.Date(2025, 1, 1, 0, 0, 0, 0, loc).Zone()
	assert.Equal(t, 8*3600, offset, "空时区应回落东八区")

	withSetting(t, BillingReportSetting{Timezone: "Not/AZone"})
	loc = Location()
	require.NotNil(t, loc)
	assert.Equal(t, time.Local, loc, "非法时区回落进程本地时区，不得 panic")
}

func TestNextSendTimeMovesToNextMonthAfterDue(t *testing.T) {
	withSetting(t, BillingReportSetting{SendDay: 5, SendHour: 9, Timezone: DefaultTimezone})
	loc := Location()

	before := time.Date(2025, 3, 4, 23, 0, 0, 0, loc)
	next := NextSendTime(before)
	assert.Equal(t, time.Date(2025, 3, 5, 9, 0, 0, 0, loc), next.In(loc))

	atDue := time.Date(2025, 3, 5, 9, 0, 0, 0, loc)
	next = NextSendTime(atDue)
	assert.Equal(t, time.Date(2025, 4, 5, 9, 0, 0, 0, loc), next.In(loc), "到达发送时刻后应指向下月")
}

func TestIsSendDueAndScheduleInterval(t *testing.T) {
	withSetting(t, BillingReportSetting{SendDay: 5, SendHour: 9, Timezone: DefaultTimezone})
	loc := Location()

	beforeDue := time.Date(2025, 3, 5, 8, 59, 59, 0, loc)
	assert.False(t, IsSendDue(beforeDue))
	assert.Equal(t, 365*24*time.Hour, ScheduleInterval(beforeDue), "未到发送时刻返回极大间隔，避免提前建任务")

	due := time.Date(2025, 3, 5, 9, 0, 0, 0, loc)
	assert.True(t, IsSendDue(due))
	assert.Equal(t, time.Second, ScheduleInterval(due), "刚到发送时刻返回最小间隔，调度器可立即建任务")

	later := due.Add(2 * time.Hour)
	assert.True(t, IsSendDue(later))
	assert.Equal(t, 2*time.Hour+time.Second, ScheduleInterval(later),
		"到达发送时刻后返回距该时刻的时长：仅 updated_at 早于发送时刻的旧行会被判到期")
}

func TestIsSendDueRespectsConfiguredTimezone(t *testing.T) {
	withSetting(t, BillingReportSetting{SendDay: 5, SendHour: 9, Timezone: "UTC"})
	utc := time.UTC
	// 2025-03-05 09:00 UTC 对应东八区 17:00；同一绝对时刻在 UTC 配置下已到期。
	due := time.Date(2025, 3, 5, 9, 0, 0, 0, utc)
	assert.True(t, IsSendDue(due))
	// 东八区 2025-03-05 09:00 = UTC 01:00，此时 UTC 口径下未到期。
	assert.False(t, IsSendDue(time.Date(2025, 3, 5, 1, 0, 0, 0, utc)))
}

func TestValidateRecipients(t *testing.T) {
	assert.NoError(t, ValidateRecipients(""))
	assert.NoError(t, ValidateRecipients("   "))
	assert.NoError(t, ValidateRecipients("finance@example.com"))
	assert.NoError(t, ValidateRecipients("finance@example.com; billing@example.com"))

	assert.Error(t, ValidateRecipients("finance@example.com; not-an-email"))
	assert.Error(t, ValidateRecipients("finance@example.com,"))
	assert.Error(t, ValidateRecipients("@example.com"))
	assert.Error(t, ValidateRecipients("finance@"))
	assert.Error(t, ValidateRecipients("finance@localhost"))
}

func TestValidateSendDayAndHour(t *testing.T) {
	assert.NoError(t, ValidateSendDay("1"))
	assert.NoError(t, ValidateSendDay(" 28 "))
	assert.Error(t, ValidateSendDay("0"))
	assert.Error(t, ValidateSendDay("29"))
	assert.Error(t, ValidateSendDay("abc"))

	assert.NoError(t, ValidateSendHour("0"))
	assert.NoError(t, ValidateSendHour("23"))
	assert.Error(t, ValidateSendHour("-1"))
	assert.Error(t, ValidateSendHour("24"))
	assert.Error(t, ValidateSendHour("nine"))
}

func TestValidateTimezone(t *testing.T) {
	assert.NoError(t, ValidateTimezone(""))
	assert.NoError(t, ValidateTimezone("Asia/Shanghai"))
	assert.NoError(t, ValidateTimezone("UTC"))
	assert.Error(t, ValidateTimezone("Mars/Olympus"))
}
