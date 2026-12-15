package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// registerContestRoutes 投稿、投票和评审仅用已登录身份；审批和结算需管理员。
func registerContestRoutes(api *gin.RouterGroup) {
	user := api.Group("/contests", middleware.UserAuth())
	user.GET("", controller.ContestRead(false))
	user.GET("/:id", controller.ContestRead(false))
	user.Use(middleware.OperationWrite, middleware.AnonymousRequestBodyLimit())
	for _, action := range []string{"enter", "vote", "score"} {
		user.POST("/"+action, controller.ContestWrite(action, false))
	}
	admin := api.Group("/operation/contests", middleware.UserAuth(), middleware.OperationAuth(false))
	admin.GET("", controller.ContestRead(true))
	admin.GET("/:id", controller.ContestRead(true))
	admin.Use(middleware.OperationWrite, middleware.AnonymousRequestBodyLimit())
	for _, action := range []string{"create", "edit", "submit"} {
		admin.POST("/"+action, controller.ContestWrite(action, true))
	}
	for _, action := range []string{"reject", "publish", "pause", "resume", "cancel", "settle", "award"} {
		admin.POST("/"+action, middleware.OperationAuth(true), controller.ContestWrite(action, true))
	}
}
