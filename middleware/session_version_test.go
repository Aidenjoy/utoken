package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 管理员重置密码后，此前签发的网页会话必须被拒绝并要求重新登录。
func TestStaleSessionRejectedAfterPasswordChange(t *testing.T) {
	require.NoError(t, i18n.Init())
	gin.SetMode(gin.TestMode)
	require.NoError(t, model.DB.AutoMigrate(&model.User{}))
	t.Cleanup(func() { model.DB.Exec("DELETE FROM users") })

	user := model.User{
		Id:       1,
		Username: "stale-session-user",
		Password: "old-password-123",
		AffCode:  "stalesess",
		Role:     common.RoleCommonUser,
		Status:   common.UserStatusEnabled,
	}
	require.NoError(t, model.DB.Create(&user).Error)

	router := gin.New()
	router.Use(sessions.Sessions("session", cookie.NewStore([]byte("stale-session-test-secret"))))
	// 登录时把用户当前的凭证版本写进会话，与 controller.setupLogin 的写法保持一致。
	router.POST("/login", func(c *gin.Context) {
		sessionVersion, err := model.GetUserSessionVersion(user.Id)
		if err != nil {
			c.Status(http.StatusInternalServerError)
			return
		}
		session := sessions.Default(c)
		session.Set("id", user.Id)
		session.Set("username", user.Username)
		session.Set("role", user.Role)
		session.Set("status", user.Status)
		session.Set("group", user.Group)
		session.Set("session_version", sessionVersion)
		if err := session.Save(); err != nil {
			c.Status(http.StatusInternalServerError)
			return
		}
		c.Status(http.StatusOK)
	})
	router.GET("/protected", UserAuth(), func(c *gin.Context) { c.Status(http.StatusOK) })

	loginAndGetCookie := func() string {
		login := httptest.NewRecorder()
		router.ServeHTTP(login, httptest.NewRequest(http.MethodPost, "/login", nil))
		require.Equal(t, http.StatusOK, login.Code)
		sessionCookie := login.Header().Get("Set-Cookie")
		require.NotEmpty(t, sessionCookie)
		return sessionCookie
	}

	callProtected := func(sessionCookie string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/protected", nil)
		request.Header.Set("New-Api-User", "1")
		request.Header.Set("Cookie", sessionCookie)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder
	}

	oldCookie := loginAndGetCookie()
	assert.Equal(t, http.StatusOK, callProtected(oldCookie).Code, "改密前已登录的会话应继续可用")

	require.NoError(t, user.Edit(true))

	assert.Equal(t, http.StatusUnauthorized, callProtected(oldCookie).Code, "改密后旧会话必须失效并要求重新登录")
	assert.Equal(t, http.StatusOK, callProtected(loginAndGetCookie()).Code, "重新登录后的新会话应可用")
}
