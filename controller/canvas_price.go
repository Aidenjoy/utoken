package controller

import (
	"bytes"
	"encoding/json"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// canvasPricingEdit 区分可空基准和意外漏传配置，避免完整替换时丢失旧价格。
type canvasPricingEdit model.CanvasPricing

// UnmarshalJSON 检查编辑表的必填列。仅基准价分量允许显式 null。
func (p *canvasPricingEdit) UnmarshalJSON(raw []byte) error {
	var fields struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := common.Unmarshal(raw, &fields); err != nil {
		return err
	}
	for _, row := range fields.Items {
		for _, name := range []string{"model", "spec", "unit", "multiplier", "input", "output", "cache_read", "cache_write", "video_with_input", "video_without_input"} {
			if row[name] == nil || name == "spec" && bytes.Equal(row[name], []byte("null")) {
				return model.ErrPointInput
			}
		}
	}
	return common.Unmarshal(raw, (*model.CanvasPricing)(p))
}

// CanvasPrice 由路由区分管理员配置和本人试算、查账，不接收客户端指定的用户或结算金额。
func CanvasPrice(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, uid := c.Request.Context(), c.GetInt("id")
		var result any
		var err error
		// 本人原站模型不展示本站积分报价。仍可查询升级前已结算或冻结的历史账单。
		if action == "rates" || action == "quote" {
			upstream, e := model.UsesUtokenModels(ctx, uid)
			if e != nil {
				canvasError(c, e)
				return
			}
			if upstream {
				if action == "rates" {
					common.ApiSuccess(c, model.CanvasRates{Items: []model.CanvasRate{}})
				} else {
					c.JSON(422, gin.H{"success": false, "code": "PRICE_UNAVAILABLE", "message": "原站账号按原站余额结算，无需试算画布积分"})
				}
				return
			}
		}
		switch action {
		case "pricing":
			result, err = model.ReadCanvasPricing(ctx)
		case "rates":
			result, err = model.ReadCanvasRates(ctx)
		case "save_pricing":
			in := canvasPricingEdit{Revision: -1}
			if !canvasDecode(c, &in) {
				return
			}
			result, err = model.SaveCanvasPricing(ctx, uid, model.CanvasPricing(in))
		case "quote":
			// 0 为真实用量，负数哨兵让缺项、null 与显式 0 分离。
			in := model.CanvasEstimateRequest{Spec: "\x00", Usage: model.CanvasUsage{
				Input: -1, Output: -1, CacheRead: -1, CacheWrite: -1, VideoWithInput: -1, VideoWithoutInput: -1}}
			if !canvasDecode(c, &in) {
				return
			}
			result, err = model.QuoteCanvasPoints(ctx, uid, in)
		case "charge":
			id := taskNumber(c.Param("id"))
			if id == 0 {
				canvasError(c, model.ErrPointInput)
				return
			}
			result, err = model.ReadCanvasCharge(ctx, uid, id)
		default:
			err = model.ErrPointInput
		}
		if err != nil {
			canvasError(c, err)
			return
		}
		common.ApiSuccess(c, result)
	}
}

// canvasProtocolError 保持原模型协议的 error.code 封装，不将内部错误暴露给客户端。
func canvasProtocolError(c *gin.Context, err error) {
	switch err {
	case model.ErrCanvasConcurrency:
		c.Header("Retry-After", "3")
		protocolError(c, 429, "concurrency_limit", "画布任务达到并发上限，请等待已有任务完成")
	case model.ErrPointBalance:
		protocolError(c, 402, "insufficient_points", "可用积分不足")
	case model.ErrCanvasPrice:
		protocolError(c, 422, "price_unavailable", "模型价格未配置")
	case model.ErrCanvasPending:
		protocolError(c, 422, "rule_pending", "计量或结算规则待确认")
	case model.ErrPointInput:
		protocolError(c, 400, "invalid_spec", "模型用量或参数无效")
	default:
		protocolError(c, 503, "request_unavailable", "无法保存请求")
	}
}
