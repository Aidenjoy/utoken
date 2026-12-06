package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// GetSelfWalletSummary 本人钱包资金三分视图：真实充值、管理员测试额度、优惠券。
// 只读聚合，不改动任何余额。
func GetSelfWalletSummary(c *gin.Context) {
	id := c.GetInt("id")
	user, err := model.GetUserById(id, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, service.GetWalletFundingSummary(user))
}
