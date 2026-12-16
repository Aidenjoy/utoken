package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
	"net/http"
)

// setCreativeRouter 注册纯创作平台的全部 HTTP 接口。
// 平台自带身份认证，所有模型调用直连用户配置的外部服务，
// 不注册中转站路由。创作积分与独立商城使用本地用户身份。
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
	registerReachRoutes(api)
	registerCommunityRoutes(api)
	registerContestRoutes(api)
	registerMarketRoutes(api)
	registerSegmentRoutes(api)
	registerNotificationRoutes(api)
	registerBillingRoutes(api)
	registerAccountRoutes(api)
	registerClientRoutes(api)
	registerCanvasRoutes(api)
	registerCommerceRoutes(api)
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
	for _, k := range []string{"growth", "invites", "redeemed"} {
		user.GET("/"+k, controller.GrowthRead(k, true))
	}
	for _, k := range []string{"bind", "check", "redeem"} {
		user.POST("/"+k, middleware.OperationWrite, middleware.AnonymousRequestBodyLimit(), controller.GrowthWrite(k))
	}
	for _, resource := range []string{"ledger", "participations", "benefits", "wallet", "activities", "tasks", "progress", "rewards", "checkin"} {
		user.GET("/"+resource, controller.OperationRead(resource, true))
	}
	for _, action := range []string{"join", "checkin", "claim"} {
		user.POST("/"+action, middleware.OperationWrite, middleware.AnonymousRequestBodyLimit(), controller.JoinActivity(action))
	}
	admin := api.Group("/operation/admin", middleware.UserAuth(), middleware.OperationAuth(false))
	for _, resource := range []string{"overview", "insights", "settings", "activities", "tasks", "users", "versions", "progress", "rewards", "batches", "records", "account"} {
		admin.GET("/"+resource, controller.OperationRead(resource, false))
	}
	for _, resource := range []string{"events", "risk", "sweeps"} {
		admin.GET("/"+resource, middleware.OperationAuth(true), controller.OperationRead(resource, false))
	}
	for _, k := range []string{"growth", "invites", "vouchers", "redeemed", "deliveries"} {
		admin.GET("/"+k, controller.GrowthRead(k, false))
	}
	for _, k := range []string{"preview", "queue", "retry", "issue", "block", "allow"} {
		admin.POST("/growth/"+k, middleware.OperationAuth(true), middleware.OperationWrite, middleware.AnonymousRequestBodyLimit(), controller.GrowthWrite(k))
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

// registerBillingRoutes 独立积分模式只接受显式提交，所有写入复用同源防护。
func registerBillingRoutes(api *gin.RouterGroup) {
	user := api.Group("/billing", middleware.UserAuth())
	for _, k := range []string{"catalog", "orders"} {
		user.GET("/"+k, controller.BillingRead(k, true))
	}
	user.Use(middleware.OperationWrite, func(c *gin.Context) { c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 12<<20) })
	for _, k := range []string{"quote", "submit", "cancel"} {
		user.POST("/"+k, controller.BillingWrite(k))
	}
	admin := api.Group("/operation/billing", middleware.UserAuth(), middleware.OperationAuth(false))
	for _, k := range []string{"services", "prices", "orders", "costs"} {
		admin.GET("/"+k, controller.BillingRead(k, false))
	}
	admin.GET("/settings", middleware.RootOperation, controller.BillingRead("settings", false))
	admin.Use(middleware.OperationWrite, middleware.AnonymousRequestBodyLimit())
	for _, k := range []string{"price", "preview", "refund", "settle", "query"} {
		admin.POST("/"+k, middleware.OperationAuth(true), controller.BillingWrite(k))
	}
	for _, k := range []string{"service", "policy", "verify", "cost"} {
		admin.POST("/"+k, middleware.RootOperation, controller.BillingWrite(k))
	}
}
