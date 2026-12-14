package controller

import (
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// parseWorkbenchRange 解析 start/end 秒级时间戳，0/缺省表示全时段；非法区间返回 false。
func parseWorkbenchRange(c *gin.Context) (start, end int64, ok bool) {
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

// GetOperationsWorkbench 运营工作台总览 + 用户 tab。
func GetOperationsWorkbench(c *gin.Context) {
	start, end, ok := parseWorkbenchRange(c)
	if !ok {
		return
	}
	data, err := service.GetOperationsWorkbench(start, end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}

// GetOperationsWorkbenchBreakdown 模型/渠道/企业维度表（dim=model|channel|org）。
func GetOperationsWorkbenchBreakdown(c *gin.Context) {
	dim := c.Query("dim")
	if dim != "model" && dim != "channel" && dim != "org" {
		common.ApiErrorMsg(c, "dim must be model, channel or org")
		return
	}
	start, end, ok := parseWorkbenchRange(c)
	if !ok {
		return
	}
	data, err := service.GetOperationsWorkbenchBreakdown(dim, start, end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}

// GetOperationsWorkbenchPromotion 增长与活动 tab。
func GetOperationsWorkbenchPromotion(c *gin.Context) {
	start, end, ok := parseWorkbenchRange(c)
	if !ok {
		return
	}
	data, err := service.GetOperationsWorkbenchPromotion(start, end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}

// GetOperationsWorkbenchDetail 下钻详情（kind=user|org|model；user/org 用 id，model 用 model 名）。
func GetOperationsWorkbenchDetail(c *gin.Context) {
	kind := c.Query("kind")
	if kind != "user" && kind != "org" && kind != "model" {
		common.ApiErrorMsg(c, "kind must be user, org or model")
		return
	}
	id, _ := strconv.Atoi(c.Query("id"))
	modelName := c.Query("model")
	if kind == "model" {
		if modelName == "" {
			common.ApiErrorMsg(c, "model detail requires model name")
			return
		}
	} else if id <= 0 {
		common.ApiErrorMsg(c, "id must be positive")
		return
	}
	start, end, ok := parseWorkbenchRange(c)
	if !ok {
		return
	}
	data, err := service.GetOperationsWorkbenchDetail(kind, id, modelName, start, end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}