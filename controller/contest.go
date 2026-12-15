package controller

import (
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// ContestRead 路由指定管理视图，用户无法通过查询参数绕开作品可见性。
func ContestRead(admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		var id int64
		if raw := c.Param("id"); raw != "" {
			parsed, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || parsed <= 0 {
				common.ApiError(c, model.ErrOperation)
				return
			}
			id = parsed
		}
		v, err := model.ReadContests(c.Request.Context(), c.GetInt("id"), id, admin)
		operationResponse(c, v, err)
	}
}

// ContestWrite 复用本地用户、IP 风控、原有运营角色和同源写保护。
func ContestWrite(action string, admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in model.ContestCommand
		if common.DecodeJson(c.Request.Body, &in) != nil {
			common.ApiError(c, model.ErrOperation)
			return
		}
		ctx, uid := c.Request.Context(), c.GetInt("id")
		if admin {
			v, err := model.ChangeContest(ctx, &model.User{Id: uid}, action, in)
			operationResponse(c, v, err)
			return
		}
		if err := model.CheckRisk(ctx, uid, c.ClientIP()); err != nil {
			operationResponse(c, nil, err)
			return
		}
		v, err := model.PlayContest(ctx, uid, action, in)
		operationResponse(c, v, err)
	}
}
