package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// registerMarketRoutes 固定动作和身份来源，用户写入和审核写入不是同一权限。
func registerMarketRoutes(api *gin.RouterGroup) {
	user := api.Group("/market", middleware.UserAuth())
	user.GET("", controller.MarketRead("list"))
	user.GET("/sources", controller.MarketRead("sources"))
	user.GET("/projects", controller.MarketRead("projects"))
	for _, action := range []string{"save", "submit", "withdraw", "archive", "favorite", "copy", "update", "quote", "run"} {
		user.POST("/"+action, middleware.OperationWrite, controller.MarketWrite(action, false))
	}
	admin := api.Group("/operation/market", middleware.UserAuth(), middleware.OperationAuth(false))
	admin.GET("", controller.MarketRead("admin"))
	for _, action := range []string{"approve", "reject", "hide", "restore", "quality", "access"} {
		admin.POST("/"+action, middleware.OperationWrite, middleware.OperationAuth(true), controller.MarketWrite(action, true))
	}
}
