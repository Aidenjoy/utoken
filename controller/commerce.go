package controller

import (
	"errors"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/internal/payment"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// ShopRead 个人查询始终按会话限定范围，管理接口由路由层额外验证权限。
func ShopRead(resource string, admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		var f model.ShopFilter
		if c.ShouldBindQuery(&f) != nil {
			common.ApiError(c, model.ErrOperation)
			return
		}
		data, err := model.ShopRead(c.Request.Context(), c.GetInt("id"), admin, resource, f)
		operationResponse(c, data, err)
	}
}

// ShopWrite 只接收购买意图和管理员配置，拒绝透传客户端金额和支付结果。
func ShopWrite(action string, admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in model.ShopCommand
		if common.DecodeJson(c.Request.Body, &in) != nil {
			common.ApiError(c, model.ErrOperation)
			return
		}
		receipt, err := service.ShopAction(c.Request.Context(), c.GetInt("id"), admin, action, in)
		if errors.Is(err, model.ErrShop) || errors.Is(err, model.ErrReview) {
			common.ApiError(c, err)
			return
		}
		operationResponse(c, receipt, err)
	}
}

// PaymentNotify 由渠道签名认证，未配置渠道时拒绝所有回调，不使用浏览器状态。
func PaymentNotify(c *gin.Context) {
	var n payment.Signed
	if !model.ShopSandbox() || common.DecodeJson(c.Request.Body, &n) != nil {
		c.AbortWithStatus(403)
		return
	}
	o, err := model.ConfirmPayment(c.Request.Context(), n)
	if err != nil {
		c.AbortWithStatus(400)
		return
	}
	common.ApiSuccess(c, service.ShopReceipt{ID: o.ID, Status: o.Status})
}
