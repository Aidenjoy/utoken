package middleware

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDashboardSessionCookieCredential 覆盖合并后恢复的面板会话 Cookie 凭证：
// 它必须是 main 会话体系的浏览器形态（受同一份吊销/过期语义约束），而合并前签发的
// 裸 Cookie 只能维持普通用户接口，永远不能满足 step-up 安全证明。
func TestDashboardSessionCookieCredential(t *testing.T) {
	setupDashboardAuthMiddlewareTest(t)
	gin.SetMode(gin.TestMode)

	user := createMiddlewarePATUser(t, "dashboard-cookie-user", "unrelated-pat")
	now := time.Now().Unix()
	session := &model.UserSession{
		SID:             "dashboard-cookie-session",
		UserID:          user.Id,
		Version:         1,
		UserAuthVersion: user.AuthVersion,
		Status:          model.UserSessionStatusActive,
		RefreshHash:     "dashboard-cookie-refresh-hash",
		LoginMethod:     "password",
		LastActiveAt:    now,
		ExpiresAt:       now + 3600,
	}
	require.NoError(t, model.CreateUserSession(session))

	var stepUp bool
	var sessionIdentity bool
	router := gin.New()
	router.Use(DashboardSessionStore())
	router.GET("/issue", func(c *gin.Context) {
		require.NoError(t, IssueDashboardSession(c, user, c.Query("sid")))
		c.Status(http.StatusNoContent)
	})
	// 合并前的 Cookie 形态：只有登录时的账号快照，没有任何服务端会话可复核。
	router.GET("/issue-legacy", func(c *gin.Context) {
		cookie := sessions.Default(c)
		cookie.Set(dashboardSessionUserIDKey, user.Id)
		require.NoError(t, cookie.Save())
		c.Status(http.StatusNoContent)
	})
	router.GET("/protected", UserAuth(), func(c *gin.Context) {
		_, stepUp = GetStepUpIdentity(c)
		_, sessionIdentity = GetSessionAuthIdentity(c)
		c.Status(http.StatusNoContent)
	})

	issue := func(path string) *http.Cookie {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusNoContent, recorder.Code)
		for _, issued := range recorder.Result().Cookies() {
			if issued.Name == DashboardSessionCookieName {
				return issued
			}
		}
		require.FailNow(t, "the dashboard session cookie was not issued", "path=%s", path)
		return nil
	}
	call := func(cookie *http.Cookie, header string) int {
		request := httptest.NewRequest(http.MethodGet, "/protected", nil)
		if cookie != nil {
			request.AddCookie(cookie)
		}
		if header != "" {
			request.Header.Set("New-Api-User", header)
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder.Code
	}
	userHeader := strconv.Itoa(user.Id)

	// 桌面契约要求 Cookie 自带过期时间与浏览器属性，electron 直接据此存储。
	bound := issue("/issue?sid=" + session.SID)
	assert.True(t, bound.HttpOnly)
	assert.Equal(t, "/", bound.Path)
	assert.Equal(t, http.SameSiteStrictMode, bound.SameSite)
	assert.Equal(t, int(service.LoginSessionTTL/time.Second), bound.MaxAge)

	require.Equal(t, http.StatusNoContent, call(bound, userHeader))
	assert.True(t, sessionIdentity, "a cookie bound to a live session is a dashboard session identity")
	assert.True(t, stepUp, "a live dashboard session may request and consume security proofs")

	// 契约缺一半就不算登录：New-Api-User 必须给出且与 Cookie 的账号一致。
	assert.Equal(t, http.StatusUnauthorized, call(bound, ""), "the cookie contract pins the account header")
	assert.Equal(t, http.StatusUnauthorized, call(bound, strconv.Itoa(user.Id+1)))
	assert.Equal(t, http.StatusUnauthorized, call(nil, userHeader), "the header alone is not a credential")

	revoked, err := model.RevokeUserSession(user.Id, session.SID, "test_revoked")
	require.NoError(t, err)
	require.True(t, revoked)
	require.Equal(t, http.StatusUnauthorized, call(bound, userHeader),
		"the restored cookie path must honour dashboard session revocation")

	legacy := issue("/issue-legacy")
	require.Equal(t, http.StatusNoContent, call(legacy, userHeader),
		"a cookie minted before the session table keeps an already signed-in desktop usable")
	assert.False(t, sessionIdentity)
	assert.False(t, stepUp, "an unbound legacy cookie can never satisfy step-up")

	// 禁用账号后 Cookie 立即失效：身份取自用户缓存，不是 Cookie 里的旧快照。
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", user.Id).
		Update("status", common.UserStatusDisabled).Error)
	assert.Equal(t, http.StatusUnauthorized, call(legacy, userHeader),
		"a banned account is rejected even when its cookie still parses")
}
