package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"net/http"
)

// setCreativeRouter 注册纯创作平台的全部 HTTP 接口。
// 平台自带身份认证，模型默认通过站点渠道调用，
// 兼容协议仅注册指定路径。创作积分使用本地用户身份。
func setCreativeRouter(r *gin.Engine) {
	api := r.Group("/api", middleware.RouteTag("api"), middleware.BodyStorageCleanup(), middleware.GlobalAPIRateLimit())
	api.GET("/status", controller.GetStatus)
	api.GET("/setup", controller.GetSetup)
	api.GET("/user-agreement", controller.GetUserAgreement)
	api.GET("/privacy-policy", controller.GetPrivacyPolicy)
	api.POST("/setup", middleware.AnonymousRequestBodyLimit(), controller.PostSetup)
	api.POST("/user/login", middleware.WebAuthRateLimit("login"), middleware.AnonymousRequestBodyLimit(), middleware.TurnstileCheck(), controller.Login)
	api.POST("/user/register", middleware.WebAuthRateLimit("register"), middleware.AnonymousRequestBodyLimit(), middleware.TurnstileCheck(), controller.Register)
	api.POST("/user/verification", middleware.WebAuthRateLimit("verification"), middleware.AnonymousRequestBodyLimit(), controller.CanvasMail)
	api.POST("/user/reset", middleware.WebAuthRateLimit("reset"), middleware.AnonymousRequestBodyLimit(), controller.CanvasMail)
	api.POST("/user/logout", controller.Logout)

	// 网页使用自身 Cookie，迁移的受限桌面身份只能读取明确授权的资料。
	// 无 TOS 时素材地址由 SaveUploadLocalReader 生成，图片和视频使用本人会话读取。
	api.GET("/local-file/:name", middleware.TryUserAuth(), controller.LocalUploadFile)
	api.HEAD("/local-file/:name", middleware.TryUserAuth(), controller.LocalUploadFile)
	api.GET("/user/self", middleware.UserAuth(), controller.CreativeGetSelf)
	api.PUT("/user/self", middleware.UserAuth(), controller.CreativeUpdateSelf)
	registerPointRoutes(api)
	registerOperationRoutes(api)
	registerBillingRoutes(api)
	registerCanvasRoutes(api)
	registerSourceAssetRoutes(r)
	registerDirectorRoutes(api)
	registerCompatRoutes(r, api)

	r.Use(middleware.BodyStorageCleanup())
	// 三个图片工作台共用图片模型解析和渠道调用。
	r.POST("/pg/images/generations", middleware.UserAuth(), controller.CreativeImageGeneration)
	if !model.SharedCreativeDB() {
		r.POST("/pg/workbench/:module/generations", middleware.UserAuth(), controller.CreativeImageGeneration)
	}
}

// registerPointRoutes 本人查询与运营查写分组，统一使用实时本地用户权限。
func registerPointRoutes(api *gin.RouterGroup) {
	self := api.Group("/points", middleware.UserAuth())
	self.GET("", controller.Points("balance"))
	self.GET("/history", controller.Points("history"))

	management := api.Group("/operation/points/:user", middleware.UserAuth(), middleware.AuditOperationFailures, middleware.OperationAuth(false), controller.CanvasLegacyScope("accounts"))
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
	admin := api.Group("/operation/admin", middleware.UserAuth(), middleware.AuditOperationFailures, middleware.OperationAuth(false))
	admin.GET("/users", controller.CanvasLegacyScope("users"), controller.OperationRead("users", false))
	for _, resource := range []string{"batches", "records", "account"} {
		admin.GET("/"+resource, controller.CanvasLegacyScope("accounts"), controller.OperationRead(resource, false))
	}
	for _, resource := range []string{"overview", "settings", "activities", "tasks", "versions", "progress", "rewards"} {
		admin.GET("/"+resource, controller.OperationRead(resource, false))
	}
	for _, resource := range []string{"events", "risk", "sweeps"} {
		admin.GET("/"+resource, middleware.OperationAuth(true), controller.OperationRead(resource, false))
	}
	for _, k := range []string{"growth", "invites", "vouchers", "redeemed"} {
		admin.GET("/"+k, controller.GrowthRead(k, false))
	}
	for _, k := range []string{"issue", "block", "allow"} {
		admin.POST("/growth/"+k, middleware.OperationAuth(true), middleware.OperationWrite, middleware.AnonymousRequestBodyLimit(), controller.GrowthWrite(k))
	}
	admin.GET("/audit", middleware.RootOperation, controller.OperationRead("audit", false))
	admin.GET("/site", middleware.RootOperation, controller.OperationRead("site", false))
	admin.GET("/smtp", middleware.RootOperation, controller.GetOperationSMTP)
	admin.GET("/channel", middleware.RootOperation, controller.GetOperationChannel)
	admin.Use(middleware.OperationWrite, middleware.AnonymousRequestBodyLimit())
	admin.POST("/smtp", middleware.RootOperation, controller.UpdateOperationSMTP)
	admin.POST("/smtp/test", middleware.RootOperation, middleware.CriticalRateLimit(), controller.TestOperationSMTP)
	admin.POST("/channel", middleware.RootOperation, controller.UpdateOperationChannel("save"))
	admin.POST("/channel/models", middleware.RootOperation, controller.UpdateOperationChannel("sync"))
	admin.POST("/channel/clear", middleware.RootOperation, controller.UpdateOperationChannel("clear"))
	for _, action := range []string{"create", "edit", "copy", "submit", "propose", "adjust", "pause", "resume", "enable", "disable"} {
		admin.POST("/"+action, controller.OperationWrite(action))
	}
	for _, action := range []string{"publish", "accept", "decline", "reject", "end", "archive", "approve", "cancel", "retry", "event", "risk"} {
		admin.POST("/"+action, middleware.OperationAuth(true), controller.OperationWrite(action))
	}
	for _, action := range []string{"settings", "site", "role"} {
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
		if k != "cancel" && !model.SharedCreativeDB() {
			user.POST("/workbench/:module/"+k, controller.BillingWrite(k))
		}
	}
	admin := api.Group("/operation/billing", middleware.UserAuth(), middleware.AuditOperationFailures, middleware.OperationAuth(false))
	for _, k := range []string{"services", "prices", "orders"} {
		admin.GET("/"+k, controller.BillingRead(k, false))
	}
	admin.GET("/settings", middleware.RootOperation, controller.BillingRead("settings", false))
	admin.GET("/epay", middleware.RootOperation, controller.GetOperationEpay)
	admin.Use(middleware.OperationWrite, middleware.AnonymousRequestBodyLimit())
	admin.POST("/epay", middleware.RootOperation, controller.UpdateOperationEpay)
	for _, k := range []string{"price", "preview", "refund", "settle", "query"} {
		admin.POST("/"+k, middleware.OperationAuth(true), controller.BillingWrite(k))
	}
	for _, k := range []string{"service", "policy", "verify"} {
		admin.POST("/"+k, middleware.RootOperation, controller.BillingWrite(k))
	}
}
