package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// registerNotificationRoutes 登录用户只能管理自己的站内信，运营审批由中间件和事务双重校验。
func registerNotificationRoutes(api *gin.RouterGroup) {
	inbox := api.Group("/messages", middleware.UserAuth())
	for _, r := range []string{"list", "unread"} {
		inbox.GET("/"+r, controller.NotificationRead(r, false))
	}
	inbox.Use(middleware.OperationWrite, middleware.AnonymousRequestBodyLimit())
	for _, a := range []string{"read", "read-all", "preference"} {
		inbox.POST("/"+a, controller.NotificationWrite(a, false))
	}
	admin := api.Group("/operation/messages", middleware.UserAuth(), middleware.OperationAuth(false))
	for _, r := range []string{"settings", "templates", "tasks", "deliveries"} {
		admin.GET("/"+r, controller.NotificationRead(r, true))
	}
	admin.Use(middleware.OperationWrite, middleware.AnonymousRequestBodyLimit())
	for _, a := range []string{"save", "submit"} {
		admin.POST("/"+a, controller.NotificationWrite(a, true))
	}
	admin.POST("/settings", middleware.RootOperation, controller.NotificationWrite("settings", true))
	for _, a := range []string{"publish", "reject", "pause", "archive", "retry"} {
		admin.POST("/"+a, middleware.OperationAuth(true), controller.NotificationWrite(a, true))
	}
}
