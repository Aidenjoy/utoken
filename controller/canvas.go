package controller

import (
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// CanvasRead 保留本人历史与媒体。渠道模式不查询积分报价和余额。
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
			if err := model.RequirePersonalBilling(ctx, uid); err != nil {
				if err == model.ErrChannelOnly {
					billingResponse(c, model.CanvasCatalog{UserID: uid, Offers: []model.BillingOffer{}}, nil)
				} else {
					billingResponse(c, nil, err)
				}
				return
			}
			data, err := model.ReadCanvasCatalog(ctx, uid)
			billingResponse(c, data, err)
		case "runs":
			id, e := strconv.ParseInt(c.DefaultQuery("id", "0"), 10, 64)
			before, f := strconv.ParseInt(c.DefaultQuery("before", "0"), 10, 64)
			if e != nil || f != nil || id < 0 || before < 0 {
				billingResponse(c, nil, model.ErrOperation)
				return
			}
			if !model.BillingReady() && !model.DB.Migrator().HasTable(&model.CanvasRun{}) {
				billingResponse(c, []model.CanvasRunView{}, nil)
				return
			}
			data, err := model.CanvasHistory(ctx, uid, id, before, c.Query("request_id"))
			billingResponse(c, data, err)
		case "audio":
			id, err := strconv.ParseInt(c.Param("id"), 10, 64)
			if err != nil || id <= 0 || !model.BillingReady() {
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

// CanvasWrite 单渠道下只保留旧工作流的取消入口，不允许绕过渠道从旧平台提交新任务。
func CanvasWrite(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, uid := c.Request.Context(), c.GetInt("id")
		body := http.MaxBytesReader(c.Writer, c.Request.Body, 12<<20)
		if action == "cancel" {
			var d model.OrderDecision
			if !model.BillingReady() || common.DecodeJson(body, &d) != nil {
				billingResponse(c, nil, model.ErrOperation)
				return
			}
			err := model.CancelCanvas(ctx, uid, d)
			billingResponse(c, err == nil, err)
			return
		}
		if err := model.RequirePersonalBilling(ctx, uid); err != nil {
			common.ApiError(c, err)
			return
		}
		var in model.CanvasRequest
		if common.DecodeJson(body, &in) != nil {
			billingResponse(c, nil, model.ErrOperation)
			return
		}
		result, err := model.ReserveCanvas(ctx, uid, in, action == "submit")
		if action == "submit" {
			billingResponse(c, gin.H{"ID": strconv.FormatInt(result.ID, 10)}, err)
			return
		}
		billingResponse(c, result, err)
	}
}
