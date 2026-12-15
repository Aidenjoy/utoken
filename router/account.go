package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

func registerAccountRoutes(api *gin.RouterGroup) {
	a := api.Group("/account")
	a.GET("/config", controller.AccountConfig)
	a.GET("/security", middleware.UserAuth(), controller.AccountSecurity)
	a.Use(middleware.OperationWrite, middleware.AnonymousRequestBodyLimit())
	a.POST("/code", middleware.TryUserAuth(), controller.AccountCode)
	for _, action := range []string{"login", "register", "reset"} {
		a.POST("/"+action, controller.AccountAccess(action))
	}
	a.Use(middleware.UserAuth())
	a.POST("/revoke", controller.AccountManage("self"))
	for _, action := range []string{"bind", "change"} {
		a.POST("/"+action, controller.AccountAccess(action))
	}
	m := api.Group("/operation/accounts", middleware.UserAuth(), middleware.OperationAuth(true))
	m.GET("", controller.AccountSecurity)
	m.Use(middleware.RootOperation, middleware.OperationWrite, middleware.AnonymousRequestBodyLimit())
	for _, action := range []string{"policy", "disable", "enable", "revoke"} {
		m.POST("/"+action, controller.AccountManage(action))
	}
}
