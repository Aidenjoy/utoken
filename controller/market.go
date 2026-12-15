package controller

import (
	"io"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// MarketRead 不缓存涉及版本、权限、价格及私人输入的响应。
func MarketRead(resource string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		var q model.MarketQuery
		if c.ShouldBindQuery(&q) != nil {
			common.ApiError(c, model.ErrOperation)
			return
		}
		uid := c.GetInt("id")
		ctx := c.Request.Context()
		var out any
		var err error
		switch resource {
		case "sources":
			out, err = model.MarketSources(ctx, uid, q)
		case "projects":
			out, err = model.MarketProjects(ctx, uid, q.Page)
		default:
			out, err = model.MarketList(ctx, uid, q, resource == "admin")
		}
		billingResponse(c, out, err)
	}
}

// MarketWrite 仅画布执行接收媒体数据。权限和动作由路由决定，不能通过请求字段提升。
func MarketWrite(action string, admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		limit := int64(128 << 10)
		if action == "quote" || action == "run" {
			limit = 12 << 20
		}
		data, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, limit))
		if err != nil {
			common.ApiError(c, model.ErrOperation)
			return
		}
		actor := &model.User{Id: c.GetInt("id"), Role: c.GetInt("role")}
		ctx := c.Request.Context()
		if action == "quote" || action == "run" {
			var in model.MarketExecutionRequest
			if common.Unmarshal(data, &in) != nil {
				common.ApiError(c, model.ErrOperation)
				return
			}
			out, err := model.RunMarketProject(ctx, actor.Id, in, action == "run")
			billingResponse(c, out, err)
			return
		}
		var in model.MarketChange
		if common.Unmarshal(data, &in) != nil {
			common.ApiError(c, model.ErrOperation)
			return
		}
		if action == "copy" || action == "update" {
			out, err := model.ChangeMarketProject(ctx, actor.Id, action, in)
			billingResponse(c, out, err)
			return
		}
		out, err := model.MarketWrite(ctx, actor, action, in, admin)
		billingResponse(c, out, err)
	}
}
