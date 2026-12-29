package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// registerCanvasShopAdmin 代购和测试额度共用管理员权限组，写入前还要核对商品对应的操作权限。
func registerCanvasShopAdmin(admin *gin.RouterGroup) {
	admin.GET("/members", controller.CanvasShopRecords("members"))
	admin.GET("/members/:user/changes", controller.CanvasShopRecords("changes"))
	admin.GET("/customers", controller.CanvasShopRecords("customers"))
	admin.GET("/customers/:user/purchases", controller.CanvasShopRecords("purchases"))
	users := admin.Group("/users/:user")
	users.GET("/shop", controller.CanvasShop("shop"))
	users.GET("/orders/:id", controller.CanvasShop("order"))
	users.Use(middleware.OperationWrite)
	users.POST("/shop/quote", controller.CanvasShop("quote"))
	users.POST("/orders", controller.CanvasShop("create"))
	users.POST("/orders/:id/cancel", controller.CanvasShop("cancel"))
}
