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
	registerPointRoutes(api)
	registerOperationRoutes(api)
	registerSourceAssetRoutes(r)
	registerDirectorRoutes(api)

	r.Use(middleware.BodyStorageCleanup())
	// 图片工作台（模特穿搭/爆款主图/爆款设计）：直连用户配置的模型服务，无本地计费链路
	r.POST("/pg/images/generations", middleware.UserAuth(), controller.CreativeImageGeneration)
}

// registerPointRoutes 本人查询与运营查写分组，统一使用实时本地用户权限。
func registerPointRoutes(api *gin.RouterGroup) {
	self := api.Group("/points", middleware.UserAuth())
	self.GET("", controller.Points("balance"))
	self.GET("/history", controller.Points("history"))

	management := api.Group("/operation/points/:user", middleware.UserAuth(), middleware.OperationAuth(false))
	management.GET("", controller.Points("balance"))
	management.GET("/history", controller.Points("history"))
	for _, action := range []string{"grant", "debit", "refund"} {
		management.POST("/"+action, middleware.OperationAuth(true), middleware.OperationWrite, middleware.AnonymousRequestBodyLimit(), controller.Points(action))
	}
}

// registerOperationRoutes 使用显式角色组，先认证再解析写请求。
func registerOperationRoutes(api *gin.RouterGroup) {
	user := api.Group("/operation/user", middleware.UserAuth())
	for _, resource := range []string{"ledger", "participations", "benefits", "wallet", "activities", "tasks", "progress", "rewards", "checkin"} {
		user.GET("/"+resource, controller.OperationRead(resource, true))
	}
	for _, action := range []string{"join", "checkin", "claim"} {
		user.POST("/"+action, middleware.OperationWrite, middleware.AnonymousRequestBodyLimit(), controller.JoinActivity(action))
	}
	admin := api.Group("/operation/admin", middleware.UserAuth(), middleware.OperationAuth(false))
	for _, resource := range []string{"overview", "settings", "activities", "tasks", "users", "versions", "progress", "rewards", "batches", "records", "account"} {
		admin.GET("/"+resource, controller.OperationRead(resource, false))
	}
	for _, resource := range []string{"events", "risk", "sweeps"} {
		admin.GET("/"+resource, middleware.OperationAuth(true), controller.OperationRead(resource, false))
	}
	admin.GET("/audit", middleware.RootOperation, controller.OperationRead("audit", false))
	admin.Use(middleware.OperationWrite, middleware.AnonymousRequestBodyLimit())
	for _, action := range []string{"create", "edit", "copy", "submit", "propose"} {
		admin.POST("/"+action, controller.OperationWrite(action))
	}
	for _, action := range []string{"publish", "accept", "decline", "reject", "pause", "resume", "end", "archive", "enable", "disable", "approve", "cancel", "retry", "event", "risk"} {
		admin.POST("/"+action, middleware.OperationAuth(true), controller.OperationWrite(action))
	}
	for _, action := range []string{"settings", "role"} {
		admin.POST("/"+action, middleware.RootOperation, controller.OperationWrite(action))
	}
}
