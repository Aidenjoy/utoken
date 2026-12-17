package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"

	"github.com/gin-gonic/gin"
)

func SetVideoRouter(router *gin.Engine) {
	videoSharedRouter := router.Group("/v1")
	videoSharedRouter.Use(middleware.RouteTag("relay"))
	videoSharedRouter.Use(middleware.TokenAuth())
	videoSharedRouter.Use(middleware.SystemPerformanceCheck())
	videoSharedRouter.POST(
		"/video/generations",
		middleware.PinTaskPluginEndpoint(),
		middleware.TaskPluginEndpointOnly(middleware.ModelRequestRateLimit()),
		middleware.PrepareTaskPluginEndpoint(),
		middleware.Distribute(),
		func(c *gin.Context) {
			controller.RelayTaskPluginEndpoint(c, controller.RelayTask)
		},
	)

	videoV1Router := router.Group("/v1")
	videoV1Router.Use(middleware.RouteTag("relay"))
	videoV1Router.Use(middleware.TokenAuth(), middleware.Distribute())
	{
		videoV1Router.GET("/video/generations/:task_id", controller.RelayTaskFetch)
		videoV1Router.POST("/videos/:video_id/remix", controller.RelayTask)
	}
	// OpenAI-compatible /v1/videos routes and the Kling/Jimeng official-protocol
	// routes are served by SetTaskPluginProtocolRouter and the built-in task
	// plugins' dispatcher (see SetPluginRouter); the former KlingRequestConvert /
	// JimengRequestConvert middlewares were removed upstream.

	// Volcengine Ark official-protocol routes — clients of the official Ark API
	// can point their base_url at this server and keep the exact same paths.
	arkNativeRouter := router.Group("/api/v3")
	arkNativeRouter.Use(middleware.RouteTag("relay"))
	arkNativeRouter.Use(middleware.TokenAuth(), middleware.Distribute())
	{
		arkNativeRouter.POST("/contents/generations/tasks", controller.RelayTask)
		arkNativeRouter.GET("/contents/generations/tasks", controller.ArkVideoTaskList)
		arkNativeRouter.GET("/contents/generations/tasks/:task_id", controller.RelayTaskFetch)
		arkNativeRouter.DELETE("/contents/generations/tasks/:task_id", controller.ArkVideoTaskDelete)
	}

	// Ali DashScope Wan official-protocol routes — clients of the official
	// DashScope video API can point their base_url at this server and keep
	// the exact same paths (no list/delete: DashScope has no such protocol).
	wanNativeRouter := router.Group("/api/v1")
	wanNativeRouter.Use(middleware.RouteTag("relay"))
	wanNativeRouter.Use(middleware.TokenAuth(), middleware.Distribute())
	{
		wanNativeRouter.POST("/services/aigc/video-generation/video-synthesis", controller.RelayTask)
		wanNativeRouter.GET("/tasks/:task_id", controller.RelayTaskFetch)
	}

	// 中转站风格素材库对外 API（兼容 ctaigw 契约）：下游客户端/下级网关
	// 用 Bearer token 注册与查询素材，本站可作为其素材协议的中转上游。
	relayAssetRouter := router.Group("/v1/api/assets")
	relayAssetRouter.Use(middleware.RouteTag("relay"))
	relayAssetRouter.Use(middleware.TokenAuth())
	{
		relayAssetRouter.POST("/upload", controller.RelayUploadAsset)
		relayAssetRouter.GET("/:id", controller.RelayGetAsset)
		relayAssetRouter.DELETE("/:id", controller.RelayDeleteAsset)
	}
}
