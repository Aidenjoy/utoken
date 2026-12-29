package controller

import (
	"errors"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

// usageCost 仅返回对账标识和通用日志的渠道实收，缺失快照与实际零元分开表示。
type usageCost struct {
	ClientRequestID   string  `json:"client_request_id"`
	RequestID         string  `json:"request_id"`
	TaskID            string  `json:"task_id,omitempty"`
	ModelName         string  `json:"model_name"`
	CreatedAt         int64   `json:"created_at"`
	UpstreamPaidQuota *int64  `json:"upstream_paid_quota"`
	ChannelPaid       *string `json:"channel_paid"`
}

// GetUsageCost 仅分页返回当前 API Key 所属账号使用该 Key 产生的原消费行实收，人民币金额保留八位小数。
func GetUsageCost(c *gin.Context) {
	// 步骤1。只接受请求头中的完整密钥，沿用令牌 IP 限制。
	key, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	key = strings.TrimPrefix(key, "sk-")
	if !ok || len(c.Request.Header.Values("Authorization")) != 1 || len(key) < 12 || len(key) > 128 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "invalid_token"})
		return
	}
	ctx := c.Request.Context()
	token, err := model.UsageCostToken(ctx, key)
	if errors.Is(err, model.ErrTokenInvalid) {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "invalid_token"})
		return
	}
	if err != nil {
		common.SysError("usage cost token lookup failed")
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "usage_cost_unavailable"})
		return
	}
	if ips := token.GetIpLimits(); len(ips) > 0 && !common.IsIpInCIDRList(net.ParseIP(c.ClientIP()), ips) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "forbidden"})
		return
	}

	// 步骤2。一次可查询多个请求号，不按时间、模型猜测对应关系。
	var q model.UsageCostQuery
	params, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil || c.ShouldBindQuery(&q) != nil || (q.EndTimestamp > 0 && q.StartTimestamp > q.EndTimestamp) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid_query"})
		return
	}
	// 传错请求号参数时拒绝查询，避免误拿未筛选的第一页对账。
	for name, values := range params {
		if name == "client_request_id" {
			continue
		}
		if (name != "p" && name != "page_size" && name != "start_timestamp" && name != "end_timestamp") || len(values) != 1 || values[0] == "" {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid_query"})
			return
		}
	}
	for _, id := range q.ClientRequestIDs {
		if !model.ValidUsageCostRequestID(id) {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid_client_request_id"})
			return
		}
	}
	if !params.Has("page_size") {
		q.PageSize = max(q.PageSize, len(q.ClientRequestIDs))
	}
	if q.PageSize <= 0 || q.Page > math.MaxInt/q.PageSize {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid_pagination"})
		return
	}
	rows, total, err := model.ListUsageCosts(ctx, token, q)
	unit, rate := common.QuotaPerUnit, operation_setting.USDExchangeRate
	if err != nil || !(unit > 0 && rate > 0) || math.IsInf(unit, 0) || math.IsInf(rate, 0) {
		common.SysError("usage cost query failed or invalid currency configuration")
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "usage_cost_unavailable"})
		return
	}

	// 步骤3。只读取已保存的渠道实收，换算时不触发计费或抵扣。
	quotaUnit, cnyRate := decimal.NewFromFloat(unit), decimal.NewFromFloat(rate)
	items := make([]usageCost, len(rows))
	for i, row := range rows {
		item := &items[i]
		item.ClientRequestID, item.RequestID = row.ClientRequestId, row.RequestId
		item.ModelName, item.CreatedAt = row.ModelName, row.CreatedAt
		var other struct {
			TaskID string `json:"task_id"`
			Admin  struct {
				Paid *int64 `json:"upstream_paid_quota"`
			} `json:"admin_info"`
		}
		if common.UnmarshalJsonStr(row.Other, &other) != nil {
			continue
		}
		item.TaskID = other.TaskID
		if paid := other.Admin.Paid; paid != nil {
			value := decimal.NewFromInt(*paid).Mul(cnyRate).DivRound(quotaUnit, 8).StringFixed(8)
			item.UpstreamPaidQuota, item.ChannelPaid = paid, &value
		}
	}
	common.ApiSuccess(c, common.PageInfo{Page: q.Page, PageSize: q.PageSize, Total: int(total), Items: items})
}
