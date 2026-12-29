package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// registerCompatRoutes 只注册已核对的协议。不可将未匹配的路径或调用方提供的 URL 透传给服务端凭证。
func registerCompatRoutes(r *gin.Engine, api *gin.RouterGroup) {
	registerCompatAssets(r, api)
	desktop := api.Group("/desktop-auth")
	// 桌面登录流程不接受查询串提交凭证，不允许浏览器缓存授权结果或向回调地址披露来路。
	auth := desktop.Group("", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("Pragma", "no-cache")
		c.Header("Referrer-Policy", "no-referrer")
		c.Header("X-Frame-Options", "DENY")
		c.Header("X-Content-Type-Options", "nosniff")
		if c.Request.Method == "POST" && c.Request.URL.RawQuery != "" {
			c.AbortWithStatusJSON(400, gin.H{"error": "invalid_request"})
			return
		}
		c.Next()
	})
	auth.GET("/authorize", controller.DesktopAuthorize)
	auth.POST("/authorize", middleware.DesktopAuthRateLimit("authorize"), middleware.AnonymousRequestBodyLimit(), controller.DesktopAuthorizeDecision)
	auth.POST("/token", middleware.DesktopAuthRateLimit("token"), middleware.AnonymousRequestBodyLimit(), controller.DesktopExchange)
	auth.GET("/me", middleware.CompatDesktopAuth(), controller.DesktopProfile)
	auth.GET("/models", middleware.CompatDesktopAuth(), controller.DesktopModels)
	auth.POST("/revoke", middleware.CompatDesktopAuth(), controller.DesktopRevoke)
	desktop.POST("/session", middleware.DesktopAuthRateLimit("session"), middleware.CompatDesktopAuth(), controller.CompatDesktopSession)
	desktop.GET("/balance", middleware.CompatDesktopOrUserAuth(), controller.CompatDesktopBalance)
	desktop.GET("/topup/info", middleware.CompatDesktopAuth(), controller.CompatTopUpInfo)
	desktop.POST("/pay", middleware.CriticalRateLimit(), middleware.CompatDesktopAuth(), middleware.AnonymousRequestBodyLimit(), controller.CompatRequestEpay)
	desktop.GET("/topup/:tradeNo", middleware.CompatDesktopAuth(), controller.CompatTopUpStatus)
	api.GET("/user/epay/notify", controller.CompatEpayNotify)
	api.POST("/user/epay/notify", middleware.AnonymousRequestBodyLimit(), controller.CompatEpayNotify)
	api.POST("/token/:tokenID/access-key", middleware.CriticalRateLimit(), middleware.UserAuth(), middleware.AnonymousRequestBodyLimit(), controller.CompatTokenAccessKey)
	api.GET("/pricing", middleware.TryUserAuth(), controller.CompatPricing)
	// 桌面会话按当前授权范围选择落地页，旧钱包入口仍保留原跳转。
	r.GET("/dashboard", middleware.TryUserAuth(), controller.CompatDashboardPage)
	r.GET("/dashboard/", middleware.TryUserAuth(), controller.CompatDashboardPage)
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
