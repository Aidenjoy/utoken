package router

import (
	"github.com/QuantumNous/new-api/controller"

	"github.com/gin-gonic/gin"
)

// SetRouter registers the standalone creative platform routes only.
// 兼容入口由创作路由显式注册，不开放通用中转渠道和原站管理后台。
func SetRouter(router *gin.Engine, assets WebAssets) {
	// 健康探测路由直接挂在 engine 根上，不进入任何分组，因此不经过 gzip、限流与鉴权中间件。
	router.GET("/healthz", controller.GetHealth)
	registerDownloadRoutes(router)
	setCreativeRouter(router)
	SetWebRouter(router, assets)
}
