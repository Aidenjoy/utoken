package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// registerReachRoutes 按已登录用户、运营、管理员和超管划分发布权限。
func registerReachRoutes(api *gin.RouterGroup) {
	user := api.Group("/reach", middleware.UserAuth())
	user.GET("", controller.ReachRead("feed"))
	user.GET("/campaign/:slug", controller.ReachRead("campaign"))
	user.GET("/image/:digest", controller.ReachRead("image"))
	for _, action := range []string{"open", "close", "read", "click", "view"} {
		user.POST("/"+action, middleware.OperationWrite, controller.ReachAction(action))
	}
	admin := api.Group("/operation/content", middleware.UserAuth(), middleware.OperationAuth(false))
	admin.GET("", controller.ReachRead("content"))
	admin.GET("/analytics", controller.ReachRead("analytics"))
	admin.Use(middleware.OperationWrite)
	for _, action := range []string{"image", "create", "edit", "copy", "submit"} {
		admin.POST("/"+action, controller.ReachManage(action))
	}
	for _, action := range []string{"publish", "reject", "pause", "resume", "archive"} {
		admin.POST("/"+action, middleware.OperationAuth(true), controller.ReachManage(action))
	}
	admin.POST("/policy", middleware.RootOperation, controller.ReachManage("policy"))
}
