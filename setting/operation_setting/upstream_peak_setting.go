package operation_setting

import (
	"time"

	"github.com/QuantumNous/new-api/setting/config"
)

// UpstreamYearCalendar 单个年份的中国节假日安排（管理员按国务院公布维护）：
// Holidays 为放假日期（全天空闲，含与周末重叠的日期）；Workdays 为调休补班
// 日期（落在周末但按工作日判定高峰）。日期格式恒为 YYYY-MM-DD（北京时间）。
type UpstreamYearCalendar struct {
	Holidays []string `json:"holidays"`
	Workdays []string `json:"workdays"`
}

// UpstreamPeakSetting 渠道上游忙闲分时计价配置。Calendar 键为年份字符串
// （如 "2026"）；某年份未配置时按纯周一~五判定工作日（不视为错误，前端提示）。
type UpstreamPeakSetting struct {
	Calendar map[string]UpstreamYearCalendar `json:"calendar"`
}

var upstreamPeakSetting = UpstreamPeakSetting{
	Calendar: map[string]UpstreamYearCalendar{},
}

func init() {
	config.GlobalConfig.Register("upstream_peak_setting", &upstreamPeakSetting)
}

// GetUpstreamPeakCalendar 返回节假日日历（管理端读写与前端提示用）。
func GetUpstreamPeakCalendar() map[string]UpstreamYearCalendar {
	return upstreamPeakSetting.Calendar
}

// UpstreamOffpeakFactor 空闲时段应收系数：DeepSeek 式忙闲定价中空闲官方价
// 恒为高峰的一半。只作用于渠道应收/实收，C 端计费不受影响。
const UpstreamOffpeakFactor = 0.5

// upstreamPeakZone 固定北京时间（UTC+8），不依赖服务器时区与 tzdata。
var upstreamPeakZone = time.FixedZone("Asia/Shanghai", 8*3600)

// UpstreamOffpeakAt 判定时刻 at（秒级时间戳）是否为上游空闲时段。
// 口径：北京时间周一至周五（不含放假日期）9:00-12:00、14:00-18:00 为高峰
// （含起点不含终点）；调休补班的周末按工作日判定；其余时段全天空闲。
// 热路径按结算时刻、渠道重算按日志时间调用，与未优惠窗口判定同时点。
func UpstreamOffpeakAt(at int64) bool {
	t := time.Unix(at, 0).In(upstreamPeakZone)
	date := t.Format("2006-01-02")
	year := upstreamPeakSetting.Calendar[t.Format("2006")]
	for _, d := range year.Holidays {
		if d == date {
			return true
		}
	}
	weekday := t.Weekday()
	workday := weekday >= time.Monday && weekday <= time.Friday
	if !workday {
		for _, d := range year.Workdays {
			if d == date {
				workday = true
				break
			}
		}
	}
	if !workday {
		return true
	}
	minutes := t.Hour()*60 + t.Minute()
	if minutes >= 9*60 && minutes < 12*60 {
		return false
	}
	if minutes >= 14*60 && minutes < 18*60 {
		return false
	}
	return true
}
