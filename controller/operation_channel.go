package controller

import (
	"errors"
	"io"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// GetOperationChannel 只返回超管可见的单渠道配置及最近一次获取的模型。
func GetOperationChannel(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	view, err := model.ReadChannel(c.Request.Context())
	operationResponse(c, view, err)
}

// UpdateOperationChannel 路由固定操作类型。严禁回传密钥、原始请求或上游错误正文。
func UpdateOperationChannel(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10))
		var in model.ChannelChange
		if err != nil || common.Unmarshal(body, &in) != nil {
			common.ApiError(c, model.ErrOperation)
			return
		}
		actor := &model.User{Id: c.GetInt("id"), Role: c.GetInt("role")}
		view, err := model.ChangeChannel(c.Request.Context(), actor, action, in)
		for _, known := range []error{model.ErrChannelConfig, model.ErrChannelMapping, model.ErrChannelCatalog, model.ErrChannelSize} {
			if errors.Is(err, known) {
				common.ApiError(c, known)
				return
			}
		}
		operationResponse(c, view, err)
	}
}
