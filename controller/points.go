package controller

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// PointRequest 仅接受业务参数，操作人和动作由会话与固定路由提供。
type PointRequest struct {
	Source        string `json:"source"`
	Reason        string `json:"reason"`
	Confirm       bool   `json:"confirm"`
	RequestKey    string `json:"request_key"`
	Amount        int64  `json:"amount,string"`
	ExpiresAt     int64  `json:"expires_at"`
	DebitRecordID int64  `json:"debit_record_id,string"`
}

// Points 生成固定动作的积分接口。本人查询不接受请求中指定的用户身份。
func Points(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		actor := c.GetInt("id")
		user := actor
		if raw := c.Param("user"); raw != "" {
			id, err := strconv.Atoi(raw)
			if err != nil || id <= 0 {
				common.ApiErrorMsg(c, "用户 ID 无效")
				return
			}
			user = id
		}
		cmd := model.PointCommand{Action: action}
		var req PointRequest
		if c.Request.Method == http.MethodPost {
			if err := common.DecodeJson(c.Request.Body, &req); err != nil {
				common.ApiErrorMsg(c, "积分参数无效")
				return
			}
			cmd.RequestKey = req.RequestKey
			cmd.Source = req.Source
			cmd.Amount = req.Amount
			cmd.ExpiresAt = req.ExpiresAt
			cmd.DebitRecordID = req.DebitRecordID
		} else if before := c.Query("before"); before != "" {
			id, err := strconv.ParseInt(before, 10, 64)
			if err != nil || id <= 0 {
				common.ApiErrorMsg(c, "流水游标无效")
				return
			}
			cmd.Before = id
		}
		var result model.PointResult
		var err error
		if c.Request.Method == http.MethodPost {
			result, err = model.AdjustPoints(c.Request.Context(), &model.User{Id: actor}, user, cmd, req.Reason, req.Confirm)
		} else {
			result, err = model.ApplyPoints(c.Request.Context(), user, actor, cmd)
		}
		switch {
		case err == nil:
			common.ApiSuccess(c, result)
		case errors.Is(err, model.ErrOperation), errors.Is(err, model.ErrPointInput), errors.Is(err, model.ErrPointBalance), errors.Is(err, model.ErrPointConflict):
			common.ApiError(c, err)
		default:
			common.SysError(fmt.Sprintf("points %s failed user=%d actor=%d: %v", action, user, actor, err))
			c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": "积分服务暂不可用"})
		}
	}
}
