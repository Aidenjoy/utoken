package controller

import (
	"errors"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// DesktopPaymentAuth 仅接受有效桌面 Bearer，向复用的充值处理器注入真实用户 ID。
// 企业钱包权限查询失败时拒绝访问；不接受 Cookie、管理 API Token 或客户端用户 ID。
func DesktopPaymentAuth(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	user := desktopAuthenticatedUser(c, false)
	if user == nil {
		c.Abort()
		return
	}
	policy, err := model.GetUserOrgWalletPolicy(user.Id)
	if err != nil {
		logger.LogError(c.Request.Context(), "desktop payment wallet policy: "+err.Error())
		desktopOAuthError(c, http.StatusInternalServerError, "server_error")
		c.Abort()
		return
	}
	if !policy.CanTopUp() {
		desktopOAuthError(c, http.StatusForbidden, "payment_forbidden")
		c.Abort()
		return
	}
	c.Set("id", user.Id)
	c.Next()
}

// DesktopRequestEpay 在现有易支付下单前校验渠道可用性，响应保持 RequestEpay 原结构。
func DesktopRequestEpay(c *gin.Context) {
	if !isEpayTopUpEnabled() {
		desktopOAuthError(c, http.StatusForbidden, "payment_unavailable")
		return
	}
	RequestEpay(c)
}

// DesktopTopUpStatus 按当前用户和订单号联合查询本地到账状态，不查询网关或触发补单。
// 他人订单和不存在的订单统一返回 404，避免暴露订单归属。
func DesktopTopUpStatus(c *gin.Context) {
	var topup model.TopUp
	err := model.DB.Where("user_id = ? AND trade_no = ?", c.GetInt("id"), c.Param("trade_no")).First(&topup).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		desktopOAuthError(c, http.StatusNotFound, "order_not_found")
		return
	}
	if err != nil {
		logger.LogError(c.Request.Context(), "desktop payment order query: "+err.Error())
		desktopOAuthError(c, http.StatusInternalServerError, "server_error")
		return
	}
	common.ApiSuccess(c, topup)
}
