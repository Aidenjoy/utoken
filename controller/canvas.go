package controller

import (
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// CanvasRead 身份只取自认证中间件，历史与媒体查询都受本地用户范围限制。
func CanvasRead(resource string) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, uid := c.Request.Context(), c.GetInt("id")
		c.Header("Cache-Control", "private, no-store")
		if c.Query("user_id") != "" || c.Query("user") != "" {
			billingResponse(c, nil, model.ErrOperation)
			return
		}
		switch resource {
		case "catalog":
			data, err := model.ReadCanvasCatalog(ctx, uid)
			billingResponse(c, data, err)
		case "runs":
			id, e := strconv.ParseInt(c.DefaultQuery("id", "0"), 10, 64)
			before, f := strconv.ParseInt(c.DefaultQuery("before", "0"), 10, 64)
			if e != nil || f != nil || id < 0 || before < 0 {
				billingResponse(c, nil, model.ErrOperation)
				return
			}
			data, err := model.CanvasHistory(ctx, uid, id, before, c.Query("request_id"))
			billingResponse(c, data, err)
		case "audio":
			id, err := strconv.ParseInt(c.Param("id"), 10, 64)
			if err != nil || id <= 0 {
				c.Status(http.StatusNotFound)
				return
			}
			audio, err := model.CanvasAudio(ctx, uid, id)
			if err != nil {
				c.Status(http.StatusNotFound)
				return
			}
			c.Header("X-Content-Type-Options", "nosniff")
			c.Data(http.StatusOK, "audio/mpeg", audio)
		}
	}
}

// CanvasWrite 请求体仅支持已定义的任务与计量参数，不接受自报的成功结果。
func CanvasWrite(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, uid := c.Request.Context(), c.GetInt("id")
		body := http.MaxBytesReader(c.Writer, c.Request.Body, 12<<20)
		if action == "cancel" {
			var d model.OrderDecision
			if common.DecodeJson(body, &d) != nil {
				billingResponse(c, nil, model.ErrOperation)
				return
			}
			err := model.CancelCanvas(ctx, uid, d)
			billingResponse(c, err == nil, err)
			return
		}
		var in model.CanvasRequest
		if common.DecodeJson(body, &in) != nil {
			billingResponse(c, nil, model.ErrOperation)
			return
		}
		result, err := model.ReserveCanvas(ctx, uid, c.GetInt64("canvas_client_id"), in, action == "submit")
		if action == "submit" {
			billingResponse(c, gin.H{"ID": strconv.FormatInt(result.ID, 10)}, err)
			return
		}
		billingResponse(c, result, err)
	}
}
