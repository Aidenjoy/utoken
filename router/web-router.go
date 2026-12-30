package router

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/web/default/creative"
	"github.com/gin-contrib/gzip"
	"github.com/gin-contrib/static"
	"github.com/gin-gonic/gin"
)

// 优先重载完整地址以保留下载锚点，禁用脚本时空链接仍可重试原路径和查询参数。
const webRateLimitPage = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>访问过于频繁 · PLAVO</title>
<style>
body{display:grid;place-content:center;box-sizing:border-box;min-height:100vh;min-height:100svh;margin:0;padding:24px;background:#07080c;color:#f5f7fa;text-align:center;font:1rem/1.6 system-ui,"PingFang SC","Microsoft YaHei",sans-serif}
h1{margin:0;font-size:1.5rem;font-weight:600}p{margin:12px 0 20px}
a{display:inline-block;padding:10px 24px;border-radius:8px;background:#2563eb;color:#fff;text-decoration:none}
a:focus-visible{outline:2px solid #fff;outline-offset:3px}
</style></head>
<body><main><h1>暂时无法打开页面</h1><p>访问过于频繁，请稍后重试。</p>
<a href="" onclick="location.reload();return false">重新加载此页</a></main></body></html>`

// WebAssets holds the embedded frontend assets.
type WebAssets struct {
	BuildFS   embed.FS
	IndexPage []byte
}

// SetWebRouter 注册嵌入的前端资源和页面路由，仅让真实静态文件的读取免占页面访问额度。
func SetWebRouter(router *gin.Engine, assets WebAssets) {
	const distRoot = "web/default/dist"
	webFS := common.EmbedFolder(assets.BuildFS, distRoot)
	const mode = "creative"
	indexPage := bytes.Replace(assets.IndexPage, []byte("</head>"),
		[]byte(`<meta name="app-mode" content="`+mode+`"></head>`), 1)

	router.Use(gzip.Gzip(gzip.DefaultCompression))
	limitWeb := middleware.GlobalWebRateLimit()
	router.Use(func(c *gin.Context) {
		path := c.Request.URL.Path
		read := c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead
		// 只豁免嵌入构建产物中的普通文件，目录、入口和伪造的静态路径仍受限流保护。
		if read && path != "/index.html" {
			if info, err := fs.Stat(assets.BuildFS, distRoot+path); err == nil && info.Mode().IsRegular() {
				return
			}
		}
		limitWeb(c)
		if !read || !c.IsAborted() || c.Writer.Status() != http.StatusTooManyRequests || c.Writer.Written() {
			return
		}
		if path == "/" || path == "/index.html" || path == "/console" || path == "/console/" || creative.AllowsPage(path) {
			c.Header("Cache-Control", "no-store")
			c.Header("Retry-After", strconv.FormatInt(common.GlobalWebRateLimitDuration, 10))
			c.Data(http.StatusTooManyRequests, "text/html; charset=utf-8", []byte(webRateLimitPage))
		}
	})
	router.Use(middleware.Cache())
	router.Use(func(c *gin.Context) {
		// The embedded static middleware would otherwise serve the raw index.
		if c.Request.URL.Path == "/index.html" {
			handleCreativePage(c)
			c.Abort()
		}
	})
	router.Use(static.Serve("/", webFS))
	router.NoRoute(func(c *gin.Context) {
		c.Set(middleware.RouteTagKey, "web")
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/v1") || strings.HasPrefix(path, "/api") || strings.HasPrefix(path, "/assets") ||
			strings.HasPrefix(path, "/pg/") {
			controller.RelayNotFound(c)
			return
		}
		if handleCreativePage(c) {
			return
		}
		c.Header("Cache-Control", "no-cache")
		c.Data(http.StatusOK, "text/html; charset=utf-8", indexPage)
	})
}
