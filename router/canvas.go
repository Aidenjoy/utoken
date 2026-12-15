package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// registerCanvasRoutes 只开放本人操作。结算和奖励没有客户端回调。
func registerCanvasRoutes(api *gin.RouterGroup) {
	canvas := api.Group("/canvas", middleware.CanvasAuth())
	canvas.GET("/catalog", controller.CanvasRead("catalog"))
	canvas.GET("/runs", controller.CanvasRead("runs"))
	canvas.GET("/audio/:id", controller.CanvasRead("audio"))
	canvas.Use(middleware.OperationWrite)
	for _, action := range []string{"quote", "submit", "cancel"} {
		canvas.POST("/"+action, controller.CanvasWrite(action))
	}
}
