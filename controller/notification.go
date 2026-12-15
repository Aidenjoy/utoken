package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// NotificationRead 由固定路由选择个人收件箱或运营数据。
func NotificationRead(resource string, admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		var f model.NotificationFilter
		if c.ShouldBindQuery(&f) != nil {
			common.ApiError(c, model.ErrOperation)
			return
		}
		var data any
		var err error
		if admin {
			data, err = model.ReadNotificationAdmin(c.Request.Context(), resource, f)
		} else {
			data, err = model.ReadInbox(c.Request.Context(), c.GetInt("id"), resource, f)
		}
		operationResponse(c, data, err)
	}
}

// NotificationWrite 不允许通过请求体切换角色、身份或动作。
func NotificationWrite(action string, admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in model.NotificationCommand
		if common.DecodeJson(c.Request.Body, &in) != nil {
			common.ApiError(c, model.ErrOperation)
			return
		}
		uid := c.GetInt("id")
		var data any
		var err error
		if admin {
			data, err = model.ChangeNotification(c.Request.Context(), uid, action, in)
		} else {
			err = model.UpdateInbox(c.Request.Context(), uid, action, in)
		}
		operationResponse(c, data, err)
	}
}
