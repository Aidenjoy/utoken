package billing_report_setting

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/setting/config"
)

// 月度账单邮件配置：按自然月把全部使用日志导出为 Excel 附件，正文按日志类型汇总
// 原价、费用、渠道应收、渠道实收，发给财务邮箱。
// DB 键前缀 billing_report_setting.（enabled/recipients/send_day/send_hour/timezone）。
type BillingReportSetting struct {
	// Enabled 是否启用每月自动发送；关闭时仍可在后台手动触发。
	Enabled bool `json:"enabled"`
	// Recipients 财务收件人邮箱，分号分隔（同组织通知邮箱习惯）。
	Recipients string `json:"recipients"`
	// SendDay 每月几号发送，1-28（避开各月天数差异）。
	SendDay int `json:"send_day"`
	// SendHour 发送当天的小时（0-23，按 Timezone 计）。
	SendHour int `json:"send_hour"`
	// Timezone 统计区间与发送时间的时区，空则默认 Asia/Shanghai。
	Timezone string `json:"timezone"`
}

const (
	DefaultSendDay  = 1
	DefaultSendHour = 9
	DefaultTimezone = "Asia/Shanghai"
)

var billingReportSetting = BillingReportSetting{
	Enabled:    false,
	Recipients: "",
	SendDay:    DefaultSendDay,
	SendHour:   DefaultSendHour,
	Timezone:   DefaultTimezone,
}

func init() {
	config.GlobalConfig.Register("billing_report_setting", &billingReportSetting)
}

// GetSetting 返回当前配置副本。
func GetSetting() BillingReportSetting {
	return billingReportSetting
}

func IsEnabled() bool {
	return billingReportSetting.Enabled
}

// ParseRecipients 把分号分隔的收件人拆成邮箱列表，忽略空项与首尾空白。
func ParseRecipients(raw string) []string {
	parts := strings.Split(raw, ";")
	emails := make([]string, 0, len(parts))
	for _, part := range parts {
		if addr := strings.TrimSpace(part); addr != "" {
			emails = append(emails, addr)
		}
	}
	return emails
}

func GetRecipients() []string {
	return ParseRecipients(billingReportSetting.Recipients)
}

// NormalizeSendDay 把发送日收敛到 1-28，非法值回落默认值：
// 29-31 在 2 月不存在，直接限制在 28 以内避免某月整月不发送。
func NormalizeSendDay(day int) int {
	if day < 1 || day > 28 {
		return DefaultSendDay
	}
	return day
}

func NormalizeSendHour(hour int) int {
	if hour < 0 || hour > 23 {
		return DefaultSendHour
	}
	return hour
}

// resolveLocation 解析配置时区。容器缺少 tzdata 时 LoadLocation 会失败，
// 默认时区 Asia/Shanghai 用固定东八区兜底，保证调度不因时区数据缺失而退化到 UTC。
func resolveLocation(tz string) (*time.Location, error) {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		tz = DefaultTimezone
	}
	loc, err := time.LoadLocation(tz)
	if err == nil {
		return loc, nil
	}
	if tz == DefaultTimezone {
		return time.FixedZone("CST", 8*60*60), nil
	}
	return nil, err
}

// Location 返回统计与调度使用的时区；配置非法时回落进程本地时区。
func Location() *time.Location {
	loc, err := resolveLocation(billingReportSetting.Timezone)
	if err != nil {
		return time.Local
	}
	return loc
}

// NextSendTime 返回严格晚于 now 的下一次发送时刻（按配置时区与发送日/小时）。
// 调度器据此计算间隔，使每月只在设定时刻生成一次任务行。
func NextSendTime(now time.Time) time.Time {
	loc := Location()
	nowIn := now.In(loc)
	day := NormalizeSendDay(billingReportSetting.SendDay)
	hour := NormalizeSendHour(billingReportSetting.SendHour)
	candidate := time.Date(nowIn.Year(), nowIn.Month(), day, hour, 0, 0, 0, loc)
	if !candidate.After(nowIn) {
		// 发送日限制在 28 以内，跨月加一个月不会溢出（2 月也有 28 天）。
		candidate = time.Date(nowIn.Year(), nowIn.Month()+1, day, hour, 0, 0, 0, loc)
	}
	return candidate
}

// IsSendDue 判断 now 是否已到本月发送时刻：到了之后本月的上月账单即可发送。
func IsSendDue(now time.Time) bool {
	loc := Location()
	nowIn := now.In(loc)
	day := NormalizeSendDay(billingReportSetting.SendDay)
	hour := NormalizeSendHour(billingReportSetting.SendHour)
	threshold := time.Date(nowIn.Year(), nowIn.Month(), day, hour, 0, 0, 0, loc)
	return !nowIn.Before(threshold)
}

// ScheduleInterval 供系统任务调度器判断本月发送时刻是否已到且尚未有任务行：
// 调度器仅比较「距最近一次任务行的时长是否达到 Interval」。到达本月发送时刻后，
// 返回 now 距该时刻的时长（+1s），于是只有 updated_at 早于本月发送时刻的旧行
// 才会被判定到期、每月最多生成一条任务；未到发送时刻返回一个极大值，避免
// 发送日之前提前生成任务。
func ScheduleInterval(now time.Time) time.Duration {
	loc := Location()
	nowIn := now.In(loc)
	day := NormalizeSendDay(billingReportSetting.SendDay)
	hour := NormalizeSendHour(billingReportSetting.SendHour)
	due := time.Date(nowIn.Year(), nowIn.Month(), day, hour, 0, 0, 0, loc)
	if nowIn.Before(due) {
		return 365 * 24 * time.Hour
	}
	elapsed := nowIn.Sub(due) + time.Second
	if elapsed < time.Second {
		return time.Second
	}
	return elapsed
}

// ValidateRecipients 校验分号分隔的邮箱列表，用于保存配置时的即时校验。
func ValidateRecipients(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil // 允许暂不配置；启用时再要求至少一个收件人
	}
	for _, addr := range ParseRecipients(raw) {
		if err := validateEmail(addr); err != nil {
			return fmt.Errorf("收件邮箱 %q 格式不正确", addr)
		}
	}
	return nil
}

func validateEmail(addr string) error {
	if strings.ContainsAny(addr, " \t\r\n;,") {
		return errors.New("invalid email")
	}
	at := strings.LastIndex(addr, "@")
	if at <= 0 || at == len(addr)-1 {
		return errors.New("invalid email")
	}
	domain := addr[at+1:]
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return errors.New("invalid email")
	}
	return nil
}

// ValidateSendDay 解析并校验「每月几号发送」配置值。
func ValidateSendDay(raw string) error {
	day, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || day < 1 || day > 28 {
		return errors.New("发送日必须为 1 到 28 之间的整数")
	}
	return nil
}

// ValidateSendHour 解析并校验「发送小时」配置值。
func ValidateSendHour(raw string) error {
	hour, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || hour < 0 || hour > 23 {
		return errors.New("发送时间必须为 0 到 23 之间的整数")
	}
	return nil
}

// ValidateTimezone 校验时区名：空串表示回落默认时区，其余必须是可解析的 IANA 时区。
func ValidateTimezone(raw string) error {
	tz := strings.TrimSpace(raw)
	if tz == "" {
		return nil
	}
	if _, err := resolveLocation(tz); err != nil {
		return errors.New("无效的时区名称，请使用 IANA 时区（如 Asia/Shanghai）")
	}
	return nil
}
