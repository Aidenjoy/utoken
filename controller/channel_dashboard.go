package controller

import (
	"sort"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// channelDashboardMaxChannelIDs 单次筛选的渠道数上限，防止超大 IN 子句。
const channelDashboardMaxChannelIDs = 500

// parseChannelDashboardRange 解析渠道看板半开区间 [start, end)：
// 0/缺省表示该侧无界；end 为开边界（SQL created_at < end），整月即 [月初, 次月初)。
func parseChannelDashboardRange(c *gin.Context) (start, end int64, ok bool) {
	start, _ = strconv.ParseInt(c.Query("start"), 10, 64)
	end, _ = strconv.ParseInt(c.Query("end"), 10, 64)
	if start < 0 {
		start = 0
	}
	if end < 0 {
		end = 0
	}
	if start > 0 && end > 0 && start > end {
		common.ApiErrorMsg(c, "start must not be after end")
		return 0, 0, false
	}
	return start, end, true
}

// parseChannelDashboardChannelIDs 解析 channel_ids（逗号分隔或重复参数），
// 去重排序后返回；空表示全部渠道。非法 ID 或超出上限返回 false。
func parseChannelDashboardChannelIDs(c *gin.Context) ([]int, bool) {
	seen := make(map[int]struct{})
	ids := make([]int, 0)
	for _, raw := range c.QueryArray("channel_ids") {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			id, err := strconv.Atoi(part)
			if err != nil || id <= 0 {
				common.ApiErrorMsg(c, "channel_ids must be positive integers")
				return nil, false
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	if len(ids) > channelDashboardMaxChannelIDs {
		common.ApiErrorMsg(c, "too many channel_ids")
		return nil, false
	}
	sort.Ints(ids)
	return ids, true
}

// GetChannelDashboardOverview 渠道看板总览：核心指标卡（本期+上期环比）与趋势。
// 时间为半开区间 [start, end)，channel_ids 为空表示全部渠道。
func GetChannelDashboardOverview(c *gin.Context) {
	start, end, ok := parseChannelDashboardRange(c)
	if !ok {
		return
	}
	channelIDs, ok := parseChannelDashboardChannelIDs(c)
	if !ok {
		return
	}
	data, err := service.GetChannelDashboardOverview(start, end, channelIDs)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}

// GetChannelDashboardChannels 渠道明细表（名称/类型 + 实收/上游实付/利润/请求数/tokens）。
func GetChannelDashboardChannels(c *gin.Context) {
	start, end, ok := parseChannelDashboardRange(c)
	if !ok {
		return
	}
	channelIDs, ok := parseChannelDashboardChannelIDs(c)
	if !ok {
		return
	}
	data, err := service.GetChannelDashboardChannels(start, end, channelIDs)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}

// GetChannelDashboardChannelDetail 渠道下钻：按模型 + 按用户 + 按天三张小表。
// 时间为半开区间 [start, end)，与总览/明细表口径一致。
func GetChannelDashboardChannelDetail(c *gin.Context) {
	channelID, _ := strconv.Atoi(c.Query("channel_id"))
	if channelID <= 0 {
		common.ApiErrorMsg(c, "channel_id must be positive")
		return
	}
	start, end, ok := parseChannelDashboardRange(c)
	if !ok {
		return
	}
	data, err := service.GetChannelDashboardChannelDetail(channelID, start, end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}

// GetChannelDashboardFirstData 渠道最早数据时间：channel_ids 为空表示全部渠道，
// 多选取各渠道最早时间的最小值；first_data_at=0 表示无数据。不受时间筛选影响。
func GetChannelDashboardFirstData(c *gin.Context) {
	channelIDs, ok := parseChannelDashboardChannelIDs(c)
	if !ok {
		return
	}
	at, err := service.GetChannelDashboardFirstData(channelIDs)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, dto.ChannelDashboardFirstData{FirstDataAt: at})
}
