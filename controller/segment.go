package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// SegmentList 返回管理列表或已发布的投放选项。
func SegmentList(c *gin.Context) {
	data, err := model.ListSegments(c.Request.Context(), c.Query("published") == "1")
	operationResponse(c, data, err)
}

// SegmentWrite 路由固定动作，用户身份只取自验证后的本地会话。
func SegmentWrite(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in model.SegmentCommand
		if common.DecodeJson(c.Request.Body, &in) != nil {
			common.ApiError(c, model.ErrOperation)
			return
		}
		if action == "preview" {
			data, err := model.PreviewSegment(c.Request.Context(), in)
			operationResponse(c, data, err)
			return
		}
		data, err := model.ChangeSegment(c.Request.Context(), &model.User{Id: c.GetInt("id")}, action, in)
		operationResponse(c, data, err)
	}
}
