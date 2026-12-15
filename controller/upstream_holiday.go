package controller

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
)

// 渠道上游忙闲分时计价的节假日日历：管理员按年份维护中国法定节假日
// （放假日期，全天空闲）与调休补班日期（周末但按工作日判定高峰）。
// 存 options 键 upstream_peak_setting.calendar，经配置系统多节点同步。

const upstreamPeakCalendarOptionKey = "upstream_peak_setting.calendar"

// GetUpstreamHolidays 返回完整节假日日历（年份 → 放假/补班日期列表）。
func GetUpstreamHolidays(c *gin.Context) {
	calendar := operation_setting.GetUpstreamPeakCalendar()
	if calendar == nil {
		calendar = map[string]operation_setting.UpstreamYearCalendar{}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    gin.H{"calendar": calendar},
	})
}

type saveUpstreamHolidaysRequest struct {
	Year     int      `json:"year"`
	Holidays []string `json:"holidays"`
	Workdays []string `json:"workdays"`
}

// normalizeUpstreamYearCalendar 校验并归一化单年日历：日期必须是该年份的
// YYYY-MM-DD，去重排序；同一日期不得同时出现在放假与补班两列表。
func normalizeUpstreamYearCalendar(year int, holidays, workdays []string) (operation_setting.UpstreamYearCalendar, error) {
	result := operation_setting.UpstreamYearCalendar{}
	if year < 2000 || year > 2100 {
		return result, fmt.Errorf("年份无效")
	}
	normalize := func(dates []string, label string) ([]string, error) {
		seen := make(map[string]bool, len(dates))
		list := make([]string, 0, len(dates))
		for _, raw := range dates {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			d, err := time.Parse("2006-01-02", raw)
			if err != nil {
				return nil, fmt.Errorf("%s日期 %s 格式无效（须为 YYYY-MM-DD）", label, raw)
			}
			if d.Year() != year {
				return nil, fmt.Errorf("%s日期 %s 不属于 %d 年", label, raw, year)
			}
			if !seen[raw] {
				seen[raw] = true
				list = append(list, raw)
			}
		}
		sort.Strings(list)
		return list, nil
	}
	var err error
	result.Holidays, err = normalize(holidays, "放假")
	if err != nil {
		return result, err
	}
	result.Workdays, err = normalize(workdays, "补班")
	if err != nil {
		return result, err
	}
	holidaySet := make(map[string]bool, len(result.Holidays))
	for _, d := range result.Holidays {
		holidaySet[d] = true
	}
	for _, d := range result.Workdays {
		if holidaySet[d] {
			return result, fmt.Errorf("日期 %s 不能同时是放假日期与补班日期", d)
		}
	}
	return result, nil
}

// SaveUpstreamHolidays 保存单个年份的节假日安排（两列表皆空 = 删除该年份，
// 回到纯周一~五判定）。整表读改写后走 UpdateOption 落库并广播多节点失效。
func SaveUpstreamHolidays(c *gin.Context) {
	var req saveUpstreamHolidaysRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	year, err := normalizeUpstreamYearCalendar(req.Year, req.Holidays, req.Workdays)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	calendar := make(map[string]operation_setting.UpstreamYearCalendar)
	for k, v := range operation_setting.GetUpstreamPeakCalendar() {
		calendar[k] = v
	}
	key := fmt.Sprintf("%d", req.Year)
	if len(year.Holidays) == 0 && len(year.Workdays) == 0 {
		delete(calendar, key)
	} else {
		calendar[key] = year
	}
	data, err := common.Marshal(calendar)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.UpdateOption(upstreamPeakCalendarOptionKey, string(data)); err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": nil})
}

type upstreamHolidayCnDay struct {
	Name     string `json:"name"`
	Date     string `json:"date"`
	IsOffDay bool   `json:"isOffDay"`
}

// ImportUpstreamHolidays 服务端代理拉取公开数据集 NateScarlet/holiday-cn
// 的指定年份数据。管理员浏览器可能无法直连 jsDelivr/GitHub，故由服务器代拉；
// 只返回数据供前端填入编辑器核对，不落库。
func ImportUpstreamHolidays(c *gin.Context) {
	year, err := strconv.Atoi(c.Query("year"))
	if err != nil || year < 2000 || year > 2100 {
		common.ApiErrorMsg(c, "年份无效")
		return
	}
	urls := []string{
		fmt.Sprintf("https://cdn.jsdelivr.net/gh/NateScarlet/holiday-cn@master/%d.json", year),
		fmt.Sprintf("https://raw.githubusercontent.com/NateScarlet/holiday-cn/master/%d.json", year),
	}
	client := service.GetHttpClient()
	var days []upstreamHolidayCnDay
	var lastErr error
	for _, url := range urls {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			cancel()
			lastErr = err
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			lastErr = err
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			cancel()
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		var payload struct {
			Days []upstreamHolidayCnDay `json:"days"`
		}
		err = common.DecodeJson(resp.Body, &payload)
		resp.Body.Close()
		cancel()
		if err != nil {
			lastErr = err
			continue
		}
		if payload.Days == nil {
			lastErr = fmt.Errorf("数据源返回格式无效")
			continue
		}
		days = payload.Days
		lastErr = nil
		break
	}
	if lastErr != nil {
		common.SysError(fmt.Sprintf("节假日数据导入失败（year=%d）: %v", year, lastErr))
		common.ApiErrorMsg(c, "节假日数据拉取失败，请稍后重试或手动录入")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"days": days}})
}
