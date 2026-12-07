package router

import (
	"bytes"
	"embed"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-contrib/gzip"
	"github.com/gin-contrib/static"
	"github.com/gin-gonic/gin"
)

// WebAssets holds the embedded frontend assets.
type WebAssets struct {
	BuildFS   embed.FS
	IndexPage []byte
}

func SetWebRouter(router *gin.Engine, assets WebAssets) {
	webFS := common.EmbedFolder(assets.BuildFS, "web/default/dist")
	mode := common.AppMode()
	creativeMode := mode == common.AppModeCreative
	indexPage := bytes.Replace(assets.IndexPage, []byte("</head>"),
		[]byte(`<meta name="app-mode" content="`+mode+`"></head>`), 1)

	router.Use(gzip.Gzip(gzip.DefaultCompression))
	router.Use(middleware.GlobalWebRateLimit())
	router.Use(middleware.Cache())
	if creativeMode {
		router.Use(func(c *gin.Context) {
			// The embedded static middleware would otherwise serve the raw index.
			if c.Request.URL.Path == "/index.html" {
				handleCreativePage(c)
				c.Abort()
			}
		})
	}
	router.Use(static.Serve("/", webFS))
	router.NoRoute(func(c *gin.Context) {
		c.Set(middleware.RouteTagKey, "web")
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/v1") || strings.HasPrefix(path, "/api") || strings.HasPrefix(path, "/assets") ||
			(creativeMode && strings.HasPrefix(path, "/pg/")) {
			controller.RelayNotFound(c)
			return
		}
		if creativeMode && handleCreativePage(c) {
			return
		}
		c.Header("Cache-Control", "no-cache")
		c.Data(http.StatusOK, "text/html; charset=utf-8", indexPage)
	})
}
