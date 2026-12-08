package controller

import (
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// GetChannelDashboardOverview 渠道看板总览：核心指标卡（本期+上期环比）与趋势。
func GetChannelDashboardOverview(c *gin.Context) {
	start, end, ok := parseWorkbenchRange(c)
	if !ok {
		return
	}
	data, err := service.GetChannelDashboardOverview(start, end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}

// GetChannelDashboardChannels 渠道明细表（名称/类型 + 实收/上游实付/利润/请求数/tokens）。
func GetChannelDashboardChannels(c *gin.Context) {
	start, end, ok := parseWorkbenchRange(c)
	if !ok {
		return
	}
	data, err := service.GetChannelDashboardChannels(start, end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}

// GetChannelDashboardChannelDetail 渠道下钻：按模型 + 按天两张小表。
func GetChannelDashboardChannelDetail(c *gin.Context) {
	channelID, _ := strconv.Atoi(c.Query("channel_id"))
	if channelID <= 0 {
		common.ApiErrorMsg(c, "channel_id must be positive")
		return
	}
	start, end, ok := parseWorkbenchRange(c)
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
