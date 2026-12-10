package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// setCreativeRouter 注册纯创作平台的全部 HTTP 接口。
// 平台自带身份认证，所有模型调用直连用户配置的外部服务，
// 不注册任何中转站转发、渠道、计费、资金或支付路由。
func setCreativeRouter(r *gin.Engine) {
	api := r.Group("/api", middleware.RouteTag("api"), middleware.BodyStorageCleanup(), middleware.GlobalAPIRateLimit())
	api.GET("/status", controller.GetStatus)
	api.GET("/setup", controller.GetSetup)
	api.GET("/user-agreement", controller.GetUserAgreement)
	api.GET("/privacy-policy", controller.GetPrivacyPolicy)
	api.POST("/setup", middleware.AnonymousRequestBodyLimit(), controller.PostSetup)
	api.POST("/user/login", middleware.CriticalRateLimit(), middleware.AnonymousRequestBodyLimit(), middleware.TurnstileCheck(), controller.Login)
	api.POST("/user/register", middleware.CriticalRateLimit(), middleware.AnonymousRequestBodyLimit(), middleware.TurnstileCheck(), controller.Register)
	api.POST("/user/logout", controller.Logout)

	// 创作平台只认自身会话 Cookie；媒体标签无法携带自定义头，故其 handler 使用会话兜底。
	api.GET("/user/self", middleware.UserAuth(), controller.CreativeGetSelf)
	api.PUT("/user/self", middleware.UserAuth(), controller.CreativeUpdateSelf)
	registerCanvasRoutes(api)
	registerSourceAssetRoutes(r)
	registerDirectorRoutes(api)

	r.Use(middleware.BodyStorageCleanup())
	// 图片工作台（模特穿搭/爆款主图/爆款设计）：直连用户配置的模型服务，无本地计费链路
	r.POST("/pg/images/generations", middleware.UserAuth(), controller.CreativeImageGeneration)
}
