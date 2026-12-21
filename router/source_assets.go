package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

func registerSourceAssetRoutes(r *gin.Engine) {
	pg := r.Group("/pg", middleware.GlobalAPIRateLimit(), middleware.UserAuth())
	pg.GET("/source-assets", controller.ListSourceAssets)
	pg.POST("/source-assets/upload", controller.UploadSourceAsset)
	pg.GET("/source-assets/:id", controller.GetSourceAsset)
	pg.DELETE("/source-assets/:id", controller.DeleteSourceAsset)
	pg.POST("/files/upload", controller.PlaygroundFileUpload)

	pg.GET("/source-assets/sync/status", controller.GetSourceAssetSyncStatus)
	pg.POST("/source-assets/sync", controller.SyncSourceAsset)
	pg.POST("/source-assets/ensure", controller.EnsureSourceAsset)
	pg.GET("/virtual-assets", controller.ListVirtualAssets)
	pg.POST("/virtual-assets", controller.SubmitVirtualAsset)
	pg.GET("/assets/providers", controller.GetAssetProviders)
	pg.GET("/assets", controller.ListAssets)
	pg.POST("/assets/upload", controller.UploadAsset)
	pg.GET("/assets/:id", controller.GetAsset)
	pg.DELETE("/assets/:id", controller.DeleteAsset)
}
