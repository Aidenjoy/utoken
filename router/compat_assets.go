package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// registerCompatAssets 只注册本次缺少的四条素材和提示词路由。
func registerCompatAssets(r *gin.Engine, api *gin.RouterGroup) {
	api.GET("/prompt/", middleware.UserAuth(), controller.GetPromptTemplates)
	api.POST("/desktop-auth/ark/action", middleware.CompatDesktopOrUserAuth(), controller.CompatArkAction)
	assets := r.Group("/v1/api/assets", middleware.RouteTag("relay"), middleware.GlobalAPIRateLimit(), middleware.CompatTokenAuth())
	assets.POST("/upload", controller.CompatUploadAsset)
	assets.GET("/:arkAssetId", controller.CompatGetAsset)
}
