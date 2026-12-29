package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// registerCanvasExports 导出是列表读权限下的个人任务，创建和删除仍要求同源 JSON 写保护。
func registerCanvasExports(api *gin.RouterGroup) {
	exports := api.Group("/operation/canvas/exports/:kind", middleware.UserAuth(), middleware.AuditOperationFailures,
		middleware.OperationAuth(false), controller.CanvasAccess, controller.CanvasExportScope)
	exports.GET("", controller.CanvasExportList)
	exports.GET("/:id/download", controller.CanvasExportDownload)
	exports.Use(middleware.OperationWrite, middleware.AnonymousRequestBodyLimit())
	exports.POST("", controller.CanvasExportCreate)
	exports.POST("/:id/delete", controller.CanvasExportDelete)
}
