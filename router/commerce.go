package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// registerCommerceRoutes 隔离本人、运营、管理员与超级管理员权限，固定路由指定操作。
func registerCommerceRoutes(api *gin.RouterGroup) {
	api.POST("/shop/notify", middleware.AnonymousRequestBodyLimit(), controller.PaymentNotify)
	personal := api.Group("/shop", middleware.UserAuth())
	admin := api.Group("/operation/shop", middleware.UserAuth(), middleware.OperationAuth(false))
	for _, resource := range []string{"settings", "products", "orders", "members", "grants", "refunds"} {
		personal.GET("/"+resource, controller.ShopRead(resource, false))
		admin.GET("/"+resource, controller.ShopRead(resource, true))
	}
	for _, resource := range []string{"versions", "notices"} {
		admin.GET("/"+resource, controller.ShopRead(resource, true))
	}
	// 财务汇总只允许管理员和超级管理员读取，不能沿用运营人员的普通查询权限。
	admin.GET("/finance", middleware.OperationAuth(true), controller.ShopRead("finance", true))
	personal.Use(middleware.OperationWrite, middleware.AnonymousRequestBodyLimit())
	for _, action := range []string{"buy", "pay", "query", "refund"} {
		personal.POST("/"+action, controller.ShopWrite(action, false))
	}
	admin.Use(middleware.OperationWrite, middleware.AnonymousRequestBodyLimit())
	admin.POST("/save", controller.ShopWrite("save", true))
	admin.POST("/policy", middleware.RootOperation, controller.ShopWrite("policy", true))
	for _, action := range []string{"on", "off", "grant", "revoke", "approve", "reject", "query", "retry"} {
		admin.POST("/"+action, middleware.OperationAuth(true), controller.ShopWrite(action, true))
	}
}
