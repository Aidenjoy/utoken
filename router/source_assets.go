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
}
