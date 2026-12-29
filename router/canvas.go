package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// registerCanvasRoutes 只开放本人操作。结算和奖励没有客户端回调。
func registerCanvasRoutes(api *gin.RouterGroup) {
	registerCanvasMembershipRoutes(api)
	canvas := api.Group("/canvas", middleware.UserAuth())
	canvas.GET("/catalog", controller.CanvasRead("catalog"))
	canvas.GET("/runs", controller.CanvasRead("runs"))
	canvas.GET("/audio/:id", controller.CanvasRead("audio"))
	canvas.Use(middleware.OperationWrite)
	for _, action := range []string{"quote", "submit", "cancel"} {
		canvas.POST("/"+action, controller.CanvasWrite(action))
	}
}

// registerCanvasMembershipRoutes 新账本与存量画布历史分开注册，无客户端发分、确认收款或结算入口。
func registerCanvasMembershipRoutes(api *gin.RouterGroup) {
	registerCanvasExports(api)
	self := api.Group("/canvas", middleware.UserAuth(), controller.CanvasAccess)
	self.GET("/permissions", controller.CanvasAccessSettings)
	self.GET("/points", controller.CanvasPanel)
	self.GET("/points/details", controller.CanvasDetails(false))
	self.GET("/points/purchases", controller.CanvasPurchaseHistory(true))
	self.GET("/points/export", controller.CanvasDetails(true))
	self.GET("/points/rates", controller.CanvasPrice("rates"))
	self.GET("/points/charges/:id", controller.CanvasPrice("charge"))
	self.GET("/shop", controller.CanvasShop("shop"))
	self.GET("/orders", controller.CanvasPurchaseHistory(false))
	self.GET("/orders/:id", controller.CanvasShop("order"))
	self.Use(middleware.OperationWrite)
	self.PUT("/points/order", controller.CanvasOrderPreference)
	self.POST("/points/quote", controller.CanvasPrice("quote"))
	self.POST("/shop/quote", controller.CanvasShop("quote"))
	self.POST("/orders", controller.CanvasShop("create"))
	self.POST("/orders/:id/cancel", controller.CanvasShop("cancel"))
	self.POST("/membership/cancel", controller.CanvasShop("renew"))

	admin := api.Group("/operation/canvas", middleware.UserAuth(), middleware.AuditOperationFailures, middleware.OperationAuth(false), controller.CanvasAccess, controller.CanvasAdminScope)
	admin.GET("/benefits", controller.CanvasBenefits)
	admin.GET("/benefits/audit", controller.CanvasConfigAudit)
	admin.GET("/products", controller.CanvasShop("products"))
	admin.GET("/products/audit", controller.CanvasConfigAudit)
	admin.GET("/pricing", controller.CanvasPrice("pricing"))
	admin.GET("/accounts", controller.CanvasAccountRead)
	admin.GET("/accounts/:id/batches", controller.CanvasAccountRead)
	admin.GET("/accounts/:id/flows", controller.CanvasAccountRead)
	admin.GET("/users", controller.CanvasAccessSettings)
	admin.GET("/access", controller.CanvasAccessSettings)
	registerCanvasShopAdmin(admin)
	admin.GET("/usage", controller.CanvasUsageLogs)
	admin.Use(middleware.OperationWrite)
	admin.POST("/users", middleware.AnonymousRequestBodyLimit(), controller.CanvasAccessSettings)
	admin.PUT("/access", controller.CanvasAccessSettings)
	admin.POST("/pricing/reset", controller.CanvasPrice("reset"))
	admin.PUT("/benefits", controller.CanvasBenefits)
	admin.PUT("/products", controller.CanvasShop("save_products"))
	admin.PUT("/pricing", controller.CanvasPrice("save_pricing"))
}
