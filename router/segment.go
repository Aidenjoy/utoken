package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// registerSegmentRoutes 运营可建草稿并送审，发布和名单提取仅允许管理员。
func registerSegmentRoutes(api *gin.RouterGroup) {
	segments := api.Group("/operation/segments", middleware.UserAuth(), middleware.OperationAuth(false))
	segments.GET("", controller.SegmentList)
	segments.Use(middleware.OperationWrite, middleware.AnonymousRequestBodyLimit())
	for _, action := range []string{"preview", "create", "edit", "submit"} {
		segments.POST("/"+action, controller.SegmentWrite(action))
	}
	for _, action := range []string{"publish", "reject", "pause", "resume", "archive", "users"} {
		segments.POST("/"+action, middleware.OperationAuth(true), controller.SegmentWrite(action))
	}
}
