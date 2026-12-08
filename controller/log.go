package controller

import (
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"

	"github.com/gin-gonic/gin"
)

func GetAllLogs(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	logType, _ := strconv.Atoi(c.Query("type"))
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	username := c.Query("username")
	tokenName := c.Query("token_name")
	modelName := c.Query("model_name")
	channel, _ := strconv.Atoi(c.Query("channel"))
	group := c.Query("group")
	requestId := c.Query("request_id")
	upstreamRequestId := c.Query("upstream_request_id")
	taskID := c.Query("task_id")
	status := c.Query("status")
	logs, total, err := model.GetAllLogs(logType, startTimestamp, endTimestamp, modelName, username, tokenName, pageInfo.GetStartIdx(), pageInfo.GetPageSize(), channel, group, requestId, upstreamRequestId, taskID, status)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	// 管理员视图读时注入返利净值（other.admin_info.upstream_net_quota），不落库。
	service.EnrichLogsUpstreamNet(logs)
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(logs)
	common.ApiSuccess(c, pageInfo)
	return
}

func GetUserLogs(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	userId := c.GetInt("id")
	logType, _ := strconv.Atoi(c.Query("type"))
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	tokenName := c.Query("token_name")
	modelName := c.Query("model_name")
	group := c.Query("group")
	requestId := c.Query("request_id")
	upstreamRequestId := c.Query("upstream_request_id")
	taskID := c.Query("task_id")
	status := c.Query("status")
	logs, total, err := model.GetUserLogs(userId, logType, startTimestamp, endTimestamp, modelName, tokenName, pageInfo.GetStartIdx(), pageInfo.GetPageSize(), group, requestId, upstreamRequestId, taskID, status)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(logs)
	common.ApiSuccess(c, pageInfo)
	return
}

// Deprecated: SearchAllLogs 已废弃，前端未使用该接口。
func SearchAllLogs(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"success": false,
		"message": "该接口已废弃",
	})
}

// Deprecated: SearchUserLogs 已废弃，前端未使用该接口。
func SearchUserLogs(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"success": false,
		"message": "该接口已废弃",
	})
}

func GetLogByKey(c *gin.Context) {
	tokenId := c.GetInt("token_id")
	if tokenId == 0 {
		c.JSON(200, gin.H{
			"success": false,
			"message": "无效的令牌",
		})
		return
	}
	logs, err := model.GetLogByTokenId(tokenId)
	if err != nil {
		c.JSON(200, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(200, gin.H{
		"success": true,
		"message": "",
		"data":    logs,
	})
}

func GetLogsStat(c *gin.Context) {
	logType, _ := strconv.Atoi(c.Query("type"))
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	tokenName := c.Query("token_name")
	username := c.Query("username")
	modelName := c.Query("model_name")
	channel, _ := strconv.Atoi(c.Query("channel"))
	group := c.Query("group")
	stat, err := model.SumUsedQuota(logType, startTimestamp, endTimestamp, modelName, username, tokenName, channel, group)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	//tokenNum := model.SumUsedToken(logType, startTimestamp, endTimestamp, modelName, username, "")
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"quota":              stat.Quota,
			"subscription_quota": stat.SubscriptionQuota,
			"coupon_quota":       stat.CouponQuota,
			"rpm":                stat.Rpm,
			"tpm":                stat.Tpm,
		},
	})
	return
}

func GetLogsSelfStat(c *gin.Context) {
	username := c.GetString("username")
	logType, _ := strconv.Atoi(c.Query("type"))
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	tokenName := c.Query("token_name")
	modelName := c.Query("model_name")
	channel, _ := strconv.Atoi(c.Query("channel"))
	group := c.Query("group")
	quotaNum, err := model.SumUsedQuota(logType, startTimestamp, endTimestamp, modelName, username, tokenName, channel, group)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	//tokenNum := model.SumUsedToken(logType, startTimestamp, endTimestamp, modelName, username, tokenName)
	c.JSON(200, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"quota":              quotaNum.Quota,
			"subscription_quota": quotaNum.SubscriptionQuota,
			"coupon_quota":       quotaNum.CouponQuota,
			"rpm":                quotaNum.Rpm,
			"tpm":                quotaNum.Tpm,
			//"token": tokenNum,
		},
	})
	return
}

// GetLogBodies 使用日志详情的「传入/传出参数」快照查询：GET /api/log/bodies?request_id=...
// 协议快照仅对拥有运营工作台使用日志菜单权限的管理员可见。先按 request_id（已有索引
// idx_logs_request_id）定位日志行；查不到日志行返回 404，越权返回空数据（不泄露该
// request_id 是否有快照）。
func GetLogBodies(c *gin.Context) {
	requestId := c.Query("request_id")
	if requestId == "" {
		common.ApiErrorMsg(c, "request_id is required")
		return
	}

	_, found, err := model.GetLogUserIdByRequestId(requestId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !found {
		c.JSON(http.StatusNotFound, gin.H{
			"success": false,
			"message": "log not found",
		})
		return
	}

	if !canViewLogBodies(c) {
		// 越权：返回空数据而非 403，不泄露该 request_id 是否存在快照。
		common.ApiSuccess(c, gin.H{"request_data": "", "response_data": ""})
		return
	}

	body, ok, err := model.GetLogBodyByRequestId(requestId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !ok {
		// 历史日志、未开启快照、或冷数据已迁移/清空/不可读：统一成功回空 + 明确提示，
		// 绝不报错。message 为英文源串，前端按 i18n key 翻译展示。
		common.ApiSuccess(c, gin.H{
			"request_data":  "",
			"response_data": "",
			"message":       "No snapshot data. It may have been archived, migrated, or cleaned up.",
		})
		return
	}
	common.ApiSuccess(c, gin.H{
		"request_data":  body.RequestData,
		"response_data": body.ResponseData,
	})
}

// canViewLogBodies 与运营工作台使用日志列表同一权限口径：拥有 usage_logs 菜单
// 权限的管理员（超管恒通过）可查看协议快照；普通用户与代理商恒回空。
func canViewLogBodies(c *gin.Context) bool {
	role := c.GetInt("role")
	if role < common.RoleAdminUser {
		return false
	}
	return authz.Can(c.GetInt("id"), role, authz.MenuUsageLogs)
}
