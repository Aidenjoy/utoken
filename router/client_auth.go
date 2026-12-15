package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// registerClientRoutes 区分网页同源确认、桌面换票、Bearer 本人访问和管理操作。
func registerClientRoutes(api *gin.RouterGroup) {
	desktop := api.Group("/desktop-auth", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("Referrer-Policy", "no-referrer")
		c.Next()
	})
	desktop.GET("/authorize", middleware.CriticalRateLimit(), controller.ClientAuthorize)
	desktop.POST("/token", middleware.CriticalRateLimit(), controller.ClientToken)
	for _, resource := range []string{"me", "balance", "membership"} {
		desktop.GET("/"+resource, middleware.DesktopBearer(), controller.ClientSelf(resource))
	}
	for _, action := range []string{"session", "revoke"} {
		desktop.POST("/"+action, middleware.DesktopBearer(), controller.ClientSelf(action))
	}
	web := desktop.Group("", middleware.UserAuth())
	web.GET("/authorizations", controller.ClientAuthorizations(false))
	web.Use(middleware.OperationWrite, middleware.AnonymousRequestBodyLimit())
	web.POST("/approve", controller.ClientApprove)
	web.POST("/disconnect", controller.ClientManagement("disconnect"))
	admin := api.Group("/operation/clients", middleware.UserAuth(), middleware.OperationAuth(true))
	admin.GET("", controller.ClientAuthorizations(true))
	admin.Use(middleware.RootOperation, middleware.OperationWrite, middleware.AnonymousRequestBodyLimit())
	admin.POST("/policy", controller.ClientManagement("policy"))
	admin.POST("/revoke", controller.ClientManagement("revoke"))
}
