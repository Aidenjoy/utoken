package controller

import (
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// GetOperationsWalletFunding 运营资金看板：选中用户时返回该用户的钱包三分视图并按身份
// 拆出测试额度子行，未选中（user_id 缺省或 0）时返回全部用户合计。只读聚合，不改动任何余额。
func GetOperationsWalletFunding(c *gin.Context) {
	userId := 0
	if raw := c.Query("user_id"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			common.ApiErrorMsg(c, "user_id must be a non-negative integer")
			return
		}
		userId = parsed
	}

	if userId == 0 {
		summary, err := service.GetAllUsersWalletFundingSummary()
		if err != nil {
			common.ApiError(c, err)
			return
		}
		common.ApiSuccess(c, summary)
		return
	}

	user, err := model.GetUserById(userId, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, service.GetOperationsWalletFundingSummary(user))
}
