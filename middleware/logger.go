package middleware

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/gin-gonic/gin"
)

const RouteTagKey = "route_tag"

func RouteTag(tag string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set(RouteTagKey, tag)
		c.Next()
	}
}

// SetUpLogger 配置访问日志，对账请求只记录路径，不记录批量请求号或误传的凭据。
func SetUpLogger(server *gin.Engine) {
	server.Use(gin.LoggerWithConfig(gin.LoggerConfig{
		// 健康探测由 SLB 多个探测节点高频发起，无排查价值且会淹没真实请求日志，故跳过记录。
		SkipPaths: []string{"/healthz"},
		Formatter: func(param gin.LogFormatterParams) string {
			var requestID string
			var model string
			if param.Keys != nil {
				requestID, _ = param.Keys[common.RequestIdKey].(string)
				model, _ = param.Keys[string(constant.ContextKeyOriginalModel)].(string)
			}
			tag, _ := param.Keys[RouteTagKey].(string)
			if tag == "" {
				tag = "web"
			}
			if model == "" {
				model = "-"
			}
			if strings.HasPrefix(param.Path, "/api/usage/cost?") {
				param.Path = "/api/usage/cost"
			}
			// 访问日志只记元信息（request_id/模型/状态码/耗时），供与数据库日志对账；
			// 请求/响应正文一律不落文件日志。
			return fmt.Sprintf("[GIN] %s | %s | %s | %s | %3d | %13v | %15s | %7s %s\n",
				param.TimeStamp.Format("2006/01/02 - 15:04:05"),
				tag,
				requestID,
				model,
				param.StatusCode,
				param.Latency,
				param.ClientIP,
				param.Method,
				param.Path,
			)
		},
	}))
}
