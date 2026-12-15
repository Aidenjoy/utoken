package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// registerCommunityRoutes 读取、用户操作、运营审核与全局策略分权。
func registerCommunityRoutes(api *gin.RouterGroup) {
	user := api.Group("/community", middleware.UserAuth())
	for _, k := range []string{"config", "sources", "source", "creator", "works", "work", "leaders", "blocks", "comments", "cases"} {
		user.GET("/"+k, controller.CommunityRead(k, false))
	}
	for _, k := range []string{"media", "cover", "avatar"} {
		user.GET("/"+k+"/:id", controller.CommunityRead(k, false))
	}
	for _, k := range []string{"profile", "save", "submit", "withdraw", "delete", "comment", "remove", "like", "savepoint", "follow", "block", "report", "appeal"} {
		user.POST("/"+k, middleware.OperationWrite, controller.CommunityWrite(k, false))
	}
	admin := api.Group("/operation/community", middleware.UserAuth(), middleware.OperationAuth(false))
	for _, k := range []string{"config", "works", "creators", "comments", "cases", "stats"} {
		admin.GET("/"+k, controller.CommunityRead(k, true))
	}
	for _, k := range []string{"media", "cover", "avatar"} {
		admin.GET("/"+k+"/:id", controller.CommunityRead(k, true))
	}
	admin.Use(middleware.OperationWrite, middleware.OperationAuth(true))
	for _, k := range []string{"work", "comment", "creator", "resolve"} {
		admin.POST("/"+k, controller.CommunityWrite(k, true))
	}
	admin.POST("/policy", middleware.RootOperation, controller.CommunityWrite("policy", true))
}
