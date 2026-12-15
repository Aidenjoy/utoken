package router

import (
	"embed"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Fixture mirrors the production embed layout (web/default/dist) so SetWebRouter
// resolves it with the same prefix used for the real frontend build.
//
//go:embed web/default/dist/index.html web/default/dist/static/js/index.aaaaaaaa.js
var testWebDist embed.FS

// TestWebRouterMissingAssetReturns404NotIndexHTML 回归：滚动升级混版窗口内，
// 对端节点未嵌入本构建的 hash chunk 时，缺失资源必须返回真 404（no-store），
// 不能落 SPA 兜底把 index.html 以 200 text/html 返回给 .js/.css 请求
// （浏览器把 HTML 当 ES module 解析 → 白屏）。SPA 深链与存在的资源行为不变。
func TestWebRouterMissingAssetReturns404NotIndexHTML(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	SetWebRouter(engine, WebAssets{
		BuildFS:   testWebDist,
		IndexPage: []byte("<html>spa-index</html>"),
	})

	cases := []struct {
		path       string
		wantStatus int
		wantCache  string
		wantSPA    bool
	}{
		// 本构建存在的 hash chunk：正常静态服务，一周缓存不变
		{"/static/js/index.aaaaaaaa.js", http.StatusOK, "max-age=604800", false},
		// 对端构建的 hash chunk（本 embed 缺失）：真 404，禁止缓存
		{"/static/js/index.bbbbbbbb.js", http.StatusNotFound, "no-store", false},
		{"/static/css/675.bbbbbbbb.css", http.StatusNotFound, "no-store", false},
		{"/static/js/async/page.bbbbbbbb.js", http.StatusNotFound, "no-store", false},
		// 根级静态资源缺失同样 404
		{"/logo.png", http.StatusNotFound, "no-store", false},
		{"/favicon.ico", http.StatusNotFound, "no-store", false},
		// SPA 深链与根路径仍回 index.html
		{"/console", http.StatusOK, "no-cache", true},
		{"/", http.StatusOK, "no-cache", true},
	}
	for _, tc := range cases {
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, tc.path, nil))
		require.Equal(t, tc.wantStatus, recorder.Code, "path %s", tc.path)
		assert.Equal(t, tc.wantCache, recorder.Header().Get("Cache-Control"), "path %s", tc.path)
		body := recorder.Body.String()
		if tc.wantSPA {
			assert.Contains(t, body, "spa-index", "path %s 应回 SPA index", tc.path)
			assert.Contains(t, recorder.Header().Get("Content-Type"), "text/html", "path %s", tc.path)
		} else {
			assert.False(t, strings.Contains(body, "<html"), "path %s 不得把 HTML 当资源返回", tc.path)
		}
	}
}
