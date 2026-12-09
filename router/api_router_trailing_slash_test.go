package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGroupRootRoutesWithoutTrailingSlashResolve 回归：前端列表/新建请求使用
// 不带尾斜杠的分组根路径（GET /api/log、GET/POST/PUT /api/channel）。
// log-export、channel-discounts 等同前缀路由会拆分 gin 路由树节点，叠加根级
// /:mode/mj 通配路由的回溯后，gin 的尾斜杠重定向不再兜底，无斜杠路径会落入
// NoRoute 返回 404（生产事故：运营工作台使用日志/渠道列表打不开）。
// 这里按生产形态注册完整 API + Relay 路由树，断言这些请求命中鉴权中间件
// （未登录 401）而不是 NoRoute 404。
func TestGroupRootRoutesWithoutTrailingSlashResolve(t *testing.T) {
	previousRedisEnabled := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() { common.RedisEnabled = previousRedisEnabled })

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(sessions.Sessions("session", cookie.NewStore([]byte("trailing-slash-test-secret"))))
	require.NotPanics(t, func() {
		SetApiRouter(engine)
		SetRelayRouter(engine)
	})
	engine.NoRoute(func(c *gin.Context) { c.String(http.StatusNotFound, "not found") })

	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/log?p=1&page_size=100"},
		{http.MethodGet, "/api/log/?p=1&page_size=100"},
		{http.MethodGet, "/api/channel?p=1"},
		{http.MethodGet, "/api/channel/?p=1"},
		{http.MethodPost, "/api/channel"},
		{http.MethodPost, "/api/channel/"},
		{http.MethodPut, "/api/channel"},
		{http.MethodPut, "/api/channel/"},
	}
	for _, tc := range cases {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(tc.method, tc.path, nil)
		engine.ServeHTTP(recorder, request)
		assert.Equal(t, http.StatusUnauthorized, recorder.Code,
			"%s %s 应命中路由并进入鉴权（401），实际 %d（404 说明落入 NoRoute）",
			tc.method, tc.path, recorder.Code)
	}

	// 对照：真正不存在的路径仍应 404，证明上面的 401 确实来自路由命中。
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/no-such-route", nil))
	assert.Equal(t, http.StatusNotFound, recorder.Code)
}
