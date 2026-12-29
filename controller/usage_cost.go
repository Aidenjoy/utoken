package controller

import (
	"fmt"
	"math"
	"net/http"
	"net/url"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// GetUsageCost 仅按认证身份分页查询渠道实收。重复的 client_request_id 用于整页批量对账。
func GetUsageCost(c *gin.Context) {
	// 步骤1。拒绝无效筛选，防止请求号拼错后意外退化为全量查询。
	params, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid_query"})
		return
	}
	for key, values := range params {
		switch key {
		case "client_request_id":
			for _, id := range values {
				if !common.ValidUsageCostRequestID(id) {
					c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid_client_request_id"})
					return
				}
			}
		case "start_timestamp", "end_timestamp", "p", "page_size":
			if len(values) != 1 || values[0] == "" {
				c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid_query"})
				return
			}
		default:
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid_query"})
			return
		}
	}
	var query dto.UsageCostQuery
	if c.ShouldBindQuery(&query) != nil || query.EndTimestamp > 0 && query.StartTimestamp > query.EndTimestamp {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid_query"})
		return
	}
	if !params.Has("page_size") {
		query.PageSize = max(query.PageSize, len(query.ClientRequestIDs))
	}
	if query.Page > math.MaxInt/query.PageSize {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid_pagination"})
		return
	}

	// 步骤2。只使用专用鉴权提供的身份，错误响应不含密钥、日志原文或数据库信息。
	userID, tokenID := c.GetInt("id"), c.GetInt("token_id")
	items, total, err := service.GetUsageCost(c.Request.Context(), userID, tokenID, query)
	if err != nil {
		common.SysError(fmt.Sprintf("usage cost query failed user=%d token=%d request=%q: %v", userID, tokenID, c.GetString(common.RequestIdKey), err))
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "usage_cost_unavailable"})
		return
	}
	common.ApiSuccess(c, common.PageInfo{Page: query.Page, PageSize: query.PageSize, Total: int(total), Items: items})
}
