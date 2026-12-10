package router

import (
	"github.com/QuantumNous/new-api/controller"

	"github.com/gin-gonic/gin"
)

// SetRouter registers the standalone creative platform routes only.
// 中转站转发、渠道、计费、资金与管理后台路由已整体移除。
func SetRouter(router *gin.Engine, assets WebAssets) {
	// 健康探测路由直接挂在 engine 根上，不进入任何分组，因此不经过 gzip、限流与鉴权中间件。
	router.GET("/healthz", controller.GetHealth)
	setCreativeRouter(router)
	SetWebRouter(router, assets)
}
