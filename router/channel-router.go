package router

import (
	"path"

	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/gin-gonic/gin"
)

// handlePermissionRoute registers a Casbin-guarded route and declares the same
// permission as the access token scope that route requires.
func handlePermissionRoute(group *gin.RouterGroup, method, relativePath string, permission authz.Permission, handlers ...gin.HandlerFunc) {
	middleware.DeclareAccessTokenPermissionRoute(method, joinPaths(group.BasePath(), relativePath), permission)
	group.Handle(method, relativePath, append([]gin.HandlerFunc{middleware.RequirePermission(permission)}, handlers...)...)
}

// joinPaths matches gin's route path joining, which keeps a trailing slash
// from the relative path, so declared keys equal c.FullPath().
func joinPaths(absolutePath, relativePath string) string {
	if relativePath == "" {
		return absolutePath
	}
	finalPath := path.Join(absolutePath, relativePath)
	if relativePath[len(relativePath)-1] == '/' && finalPath[len(finalPath)-1] != '/' {
		return finalPath + "/"
	}
	return finalPath
}

// 渠道菜单页面级权限：拥有 menu/channels 的管理员可使用该页全部增删改查接口；
// 渠道账单仅能共用列表与搜索接口，其它接口由 RequirePermission 在服务端强制拦截。
func registerChannelRoutes(apiRouter *gin.RouterGroup) {
	channelRoute := apiRouter.Group("/channel")
	channelRoute.Use(middleware.AdminAuth())
	{
		// 渠道账单/上游折扣需要渠道列表与搜索，但不能因此获得渠道菜单的其它管理能力。
		channelReadPermission := middleware.RequireAnyPermission(authz.MenuChannels, authz.MenuChannelBilling, authz.MenuUpstreamDiscounts)
		// 前端请求 /api/channel 不带尾斜杠：channel-discounts 同前缀路由拆分路由树节点后，
		// 根级 /:mode/mj 通配的回溯会吞掉 gin 的尾斜杠重定向，必须显式注册无斜杠路径。
		channelRoute.GET("", channelReadPermission, controller.GetAllChannels)
		channelRoute.GET("/", channelReadPermission, controller.GetAllChannels)
		channelRoute.GET("/search", channelReadPermission, controller.SearchChannels)
		// 新建/更新同样补无斜杠路径；管理权限与下方 channelManageRoute 一致。
		channelRoute.POST("", middleware.RequirePermission(authz.MenuChannels), controller.AddChannel)
		channelRoute.PUT("", middleware.RequirePermission(authz.MenuChannels), controller.UpdateChannel)

		channelManageRoute := channelRoute.Group("/", middleware.RequirePermission(authz.MenuChannels))
		// 渠道菜单授权覆盖整页能力；完整密钥仅超级管理员可查看，且须通过安全验证并保留审计。
		channelManageRoute.POST("/:id/key",
			middleware.RootAuth(),
			middleware.CriticalRateLimit(),
			middleware.DisableCache(),
			middleware.SecureVerificationRequired(),
			controller.GetChannelKey,
		)

		channelManageRoute.GET("/models", controller.ChannelListModels)
		// 渠道下线/删除前的绑定密钥影响评估与批量改派
		channelManageRoute.GET("/bound_tokens", controller.GetChannelBoundTokens)
		channelManageRoute.POST("/rebind_tokens", controller.RebindChannelTokens)
		channelManageRoute.GET("/models_enabled", controller.EnabledListModels)
		channelManageRoute.GET("/ops", controller.GetChannelOps)
		channelManageRoute.GET("/:id", controller.GetChannel)
		channelManageRoute.GET("/test", controller.TestAllChannels)
		channelManageRoute.GET("/test/:id", controller.TestChannel)
		channelManageRoute.GET("/update_balance", controller.UpdateAllChannelsBalance)
		channelManageRoute.GET("/update_balance/:id", controller.UpdateChannelBalance)
		channelManageRoute.POST("/", controller.AddChannel)
		channelManageRoute.PUT("/", controller.UpdateChannel)
		channelManageRoute.POST("/status/batch", controller.BatchUpdateChannelStatus)
		channelManageRoute.POST("/:id/status", controller.UpdateChannelStatus)
		channelManageRoute.DELETE("/disabled", controller.DeleteDisabledChannel)
		channelManageRoute.POST("/tag/disabled", controller.DisableTagChannels)
		channelManageRoute.POST("/tag/enabled", controller.EnableTagChannels)
		channelManageRoute.PUT("/tag", controller.EditTagChannels)
		channelManageRoute.DELETE("/:id", controller.DeleteChannel)
		channelManageRoute.POST("/batch", controller.DeleteChannelBatch)
		channelManageRoute.POST("/fix", controller.FixChannelsAbilities)
		channelManageRoute.GET("/fetch_models/:id", controller.FetchUpstreamModels)
		channelManageRoute.POST("/fetch_models", controller.FetchModels)
		channelManageRoute.POST("/:id/codex/refresh", controller.RefreshCodexChannelCredential)
		channelManageRoute.GET("/:id/codex/usage", controller.GetCodexChannelUsage)
		channelManageRoute.GET("/:id/codex/usage/reset-credits", controller.GetCodexChannelRateLimitResetCredits)
		channelManageRoute.POST("/:id/codex/usage/reset", controller.ResetCodexChannelUsage)
		channelManageRoute.POST("/ollama/pull", controller.OllamaPullModel)
		channelManageRoute.POST("/ollama/pull/stream", controller.OllamaPullModelStream)
		channelManageRoute.DELETE("/ollama/delete", controller.OllamaDeleteModel)
		channelManageRoute.GET("/ollama/version/:id", controller.OllamaVersion)
		channelManageRoute.POST("/batch/tag", controller.BatchSetChannelTag)
		channelManageRoute.GET("/tag/models", controller.GetTagModels)
		channelManageRoute.POST("/copy/:id", controller.CopyChannel)
		channelManageRoute.POST("/multi_key/manage", controller.ManageMultiKeys)
		channelManageRoute.POST("/upstream_updates/apply", controller.ApplyChannelUpstreamModelUpdates)
		channelManageRoute.POST("/upstream_updates/apply_all", controller.ApplyAllChannelUpstreamModelUpdates)
		channelManageRoute.POST("/upstream_updates/detect", controller.DetectChannelUpstreamModelUpdates)
		channelManageRoute.POST("/upstream_updates/detect_all", controller.DetectAllChannelUpstreamModelUpdates)
		// 上游新增的渠道能力，沿用本分支渠道菜单页面级权限模型。
		channelManageRoute.GET("/priority/order", controller.GetChannelPriorityOrder)
		channelManageRoute.POST("/priority/reorder", controller.ReorderChannelPriority)
		channelManageRoute.GET("/default_base_urls", controller.GetChannelDefaultBaseURLs)
		channelManageRoute.GET("/update_balance/task/:task_id", controller.GetChannelBalanceTask)
		channelManageRoute.GET("/:id/vllm/status", controller.GetVLLMChannelStatus)
		channelManageRoute.GET("/:id/sglang/status", controller.GetSGLangChannelStatus)
		channelManageRoute.POST("/:id/plugin_login", controller.StartPluginLogin)
		channelManageRoute.POST("/:id/plugin_login/continue", controller.ContinuePluginLogin)
		channelManageRoute.POST("/plugin_login/callback", controller.CompletePluginLoginCallback)
		channelManageRoute.GET("/:id/plugin_credentials", controller.GetPluginCredentials)
	}
}
