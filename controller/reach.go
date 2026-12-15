package controller

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// ReachRead 只从认证上下文取用户身份，图片和 JSON 都禁止共享缓存。
func ReachRead(resource string) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		uid := c.GetInt("id")
		var v any
		var err error
		switch resource {
		case "content":
			v, err = model.ReachAdmin(ctx)
		case "campaign":
			v, err = model.ReachCampaign(ctx, uid, c.Param("slug"), c.Query("visit"))
		case "feed":
			rows, e := model.ReachFeed(ctx, uid, c.Query("page"), c.Query("visit"))
			v, err = gin.H{"Rows": rows}, e
		case "image":
			c.Header("Cache-Control", "private, no-store")
			c.Header("X-Content-Type-Options", "nosniff")
			c.Header("Cross-Origin-Resource-Policy", "same-origin")
			raw, mime, e := model.ReachImage(ctx, uid, c.GetInt("role"), c.Param("digest"))
			if e != nil {
				c.Status(http.StatusNotFound)
				return
			}
			c.Data(http.StatusOK, mime, raw)
			return
		case "analytics":
			var filter model.ReachFilter
			if c.ShouldBindQuery(&filter) != nil {
				common.ApiError(c, model.ErrOperation)
				return
			}
			v, err = model.ReachAnalytics(ctx, filter)
		}
		billingResponse(c, v, err)
	}
}

// ReachManage 由固定管理路由指定操作，控制压缩图片与普通配置请求大小。
func ReachManage(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		limit := int64(128 << 10)
		if action == "image" {
			limit = 3 << 20
		}
		var in model.ReachChange
		if common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, limit), &in) != nil {
			common.ApiError(c, model.ErrOperation)
			return
		}
		actor := &model.User{Id: c.GetInt("id"), Role: c.GetInt("role")}
		if action == "image" {
			path, err := model.UploadReachImage(c.Request.Context(), actor, in)
			billingResponse(c, path, err)
			return
		}
		v, err := model.SaveReach(c.Request.Context(), actor, action, in)
		billingResponse(c, v, err)
	}
}

// ReachAction 展示行为与活动参与使用不同接口，此处不产生奖励。
func ReachAction(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in model.ReachSignal
		if common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, 4096), &in) != nil {
			common.ApiError(c, model.ErrOperation)
			return
		}
		uid := c.GetInt("id")
		if action == "open" {
			row, err := model.OpenReachPopup(c.Request.Context(), uid, in)
			billingResponse(c, row, err)
			return
		}
		err := model.TrackReach(c.Request.Context(), uid, action, in)
		billingResponse(c, err == nil, err)
	}
}
