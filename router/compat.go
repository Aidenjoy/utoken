package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// 只注册已核对的协议。不可将未匹配的路径或调用方提供的 URL 透传给服务端凭证。
func registerCompatRoutes(r *gin.Engine, api *gin.RouterGroup) {
	registerCompatAssets(r, api)
	desktop := api.Group("/desktop-auth")
	desktop.POST("/session", middleware.CriticalRateLimit(), middleware.CompatDesktopAuth(), controller.CompatDesktopSession)
	desktop.GET("/balance", middleware.CompatDesktopOrUserAuth(), controller.CompatDesktopBalance)
	desktop.GET("/topup/info", middleware.CompatDesktopAuth(), controller.CompatTopUpInfo)
	desktop.POST("/pay", middleware.CriticalRateLimit(), middleware.CompatDesktopAuth(), middleware.AnonymousRequestBodyLimit(), controller.CompatRequestEpay)
	desktop.GET("/topup/:tradeNo", middleware.CompatDesktopAuth(), controller.CompatTopUpStatus)
	api.GET("/user/epay/notify", controller.CompatEpayNotify)
	api.POST("/user/epay/notify", middleware.AnonymousRequestBodyLimit(), controller.CompatEpayNotify)
	api.POST("/token/:tokenID/access-key", middleware.CriticalRateLimit(), middleware.UserAuth(), middleware.AnonymousRequestBodyLimit(), controller.CompatTokenAccessKey)
	api.GET("/pricing", middleware.TryUserAuth(), controller.CompatPricing)
	r.GET("/wallet", controller.CompatWalletPage)
	r.GET("/usage-logs", controller.CompatUsagePage)

	v := r.Group("/v1", middleware.RouteTag("relay"), middleware.GlobalAPIRateLimit(), middleware.BodyStorageCleanup())
	v.GET("/videos/:id/content", middleware.CompatTokenOrUserAuth(), controller.CompatTask)
	v.Use(middleware.CompatTokenAuth())
	v.GET("/models", controller.CompatModels)
	v.GET("/modelsinfo/canvas", controller.CompatModels)
	for _, path := range []string{"/chat/completions", "/responses", "/messages", "/images/generations", "/images/edits", "/videos", "/videos/:id/remix", "/video/generations", "/audio/speech", "/audio/transcriptions", "/audio/translations", "/tasks"} {
		v.POST(path, controller.CompatRelay)
	}
	for _, path := range []string{"/videos/:id", "/video/generations/:id", "/tasks/:id"} {
		v.GET(path, controller.CompatTask)
	}
	api.POST("/v3/contents/generations/tasks", middleware.CompatTokenAuth(), controller.CompatRelay)
	api.GET("/v3/contents/generations/tasks/:id", middleware.CompatTokenAuth(), controller.CompatTask)
	api.POST("/v1/services/aigc/video-generation/video-synthesis", middleware.CompatTokenAuth(), controller.CompatRelay)
	api.GET("/v1/tasks/:id", middleware.CompatTokenAuth(), controller.CompatTask)
}
