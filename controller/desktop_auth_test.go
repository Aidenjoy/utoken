package controller

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// desktopCookieByName 按名字取出响应下发的 Cookie，Cookie 名是 electron 客户端的契约。
func desktopCookieByName(cookies []*http.Cookie, name string) *http.Cookie {
	for _, issued := range cookies {
		if issued.Name == name {
			return issued
		}
	}
	return nil
}

func TestDesktopLoginBrowserAndToken(t *testing.T) {
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldMainType, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "desktop-auth.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.SetDatabaseTypes(oldMainType, oldLogType)
		_ = sqlDB.Close()
	})
	require.NoError(t, db.AutoMigrate(
		&model.User{}, &model.Token{}, &model.Log{}, &model.DesktopAuthCode{}, &model.DesktopAuthSession{},
		// POST /api/desktop-auth/session 走 main 的登录校验链路
		// (service.StartLoginVerification)，随后还要把会话写入 user_sessions，
		// 即使用例本身没有配置二次因子，这些表也必须存在。
		&model.TwoFA{}, &model.PasskeyCredential{}, &model.UserSession{}, &model.AuthFlow{},
	))
	user := model.User{Username: "desktop-tester", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default"}
	require.NoError(t, db.Create(&user).Error)

	router := gin.New()
	router.Use(sessions.Sessions("session", cookie.NewStore([]byte("desktop-auth-test-secret"))))
	router.GET("/test-existing-web-login", func(c *gin.Context) {
		session := sessions.Default(c)
		session.Set("id", user.Id)
		if err := session.Save(); err != nil {
			c.Status(http.StatusInternalServerError)
			return
		}
		c.Status(http.StatusNoContent)
	})
	router.GET(desktopAuthPath, DesktopAuthorize)
	router.POST(desktopAuthPath, DesktopAuthorizeDecision)
	router.POST("/api/desktop-auth/token", DesktopExchange)
	router.GET("/api/desktop-auth/me", DesktopProfile)
	router.POST("/api/desktop-auth/session", DesktopCreateDashboardSession)
	router.POST("/api/desktop-auth/revoke", DesktopRevoke)
	router.GET("/cookie-protected", middleware.UserAuth(), func(c *gin.Context) { c.Status(http.StatusNoContent) })

	send := func(method, path string, form url.Values, cookies []*http.Cookie, token string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		if form != nil {
			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		for _, cookie := range cookies {
			request.AddCookie(cookie)
		}
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder
	}

	verifier := strings.Repeat("a", 43)
	digest := sha256.Sum256([]byte(verifier))
	redirectURI := "http://127.0.0.1:49152/desktop-auth/callback"
	challenge := base64.RawURLEncoding.EncodeToString(digest[:])
	authorize := url.Values{
		"response_type": {"code"}, "client_id": {desktopClientID}, "redirect_uri": {redirectURI},
		"state": {strings.Repeat("s", 32)}, "code_challenge_method": {"S256"}, "code_challenge": {challenge},
	}
	anonymous := send(http.MethodGet, desktopAuthPath+"?"+authorize.Encode(), nil, nil, "")
	require.Equal(t, http.StatusOK, anonymous.Code)
	assert.NotContains(t, anonymous.Body.String(), "csrf_token")
	authorize.Set("redirect_uri", "http://127.0.0.1.example.com:49152/desktop-auth/callback")
	require.Equal(t, http.StatusBadRequest,
		send(http.MethodGet, desktopAuthPath+"?"+authorize.Encode(), nil, nil, "").Code)
	authorize.Set("redirect_uri", redirectURI)

	browserLogin := send(http.MethodGet, "/test-existing-web-login", nil, nil, "")
	require.Equal(t, http.StatusNoContent, browserLogin.Code)
	browserCookies := browserLogin.Result().Cookies()
	require.Len(t, browserCookies, 1)
	consent := send(http.MethodGet, desktopAuthPath+"?"+authorize.Encode(), nil, browserCookies, "")
	require.Equal(t, http.StatusOK, consent.Code)
	assert.Contains(t, consent.Header().Get("Content-Security-Policy"), "form-action 'self' "+redirectURI+";")
	assert.Contains(t, consent.Body.String(), user.Username)
	matches := regexp.MustCompile(`name="csrf_token" value="([a-f0-9]+)"`).FindStringSubmatch(consent.Body.String())
	require.Len(t, matches, 2)

	authorize.Set("decision", "approve")
	authorize.Set("csrf_token", "incorrect")
	assert.Equal(t, http.StatusForbidden, send(http.MethodPost, desktopAuthPath, authorize, browserCookies, "").Code)
	authorize.Set("csrf_token", matches[1])
	approve := send(http.MethodPost, desktopAuthPath, authorize, browserCookies, "")
	require.Equal(t, http.StatusSeeOther, approve.Code)
	location, err := url.Parse(approve.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, redirectURI, location.Scheme+"://"+location.Host+location.Path)
	assert.Equal(t, authorize.Get("state"), location.Query().Get("state"))
	code := location.Query().Get("code")
	require.NotEmpty(t, code)

	exchange := url.Values{
		"grant_type": {"authorization_code"}, "client_id": {desktopClientID}, "redirect_uri": {redirectURI},
		"code": {code}, "code_verifier": {strings.Repeat("b", 43)},
	}
	wrongVerifier := send(http.MethodPost, "/api/desktop-auth/token", exchange, nil, "")
	require.Equal(t, http.StatusBadRequest, wrongVerifier.Code)
	assert.JSONEq(t, `{"error":"invalid_grant"}`, wrongVerifier.Body.String())
	exchange.Set("code_verifier", verifier)
	exchange.Set("redirect_uri", "http://127.0.0.1:49153/desktop-auth/callback")
	assert.Equal(t, http.StatusBadRequest, send(http.MethodPost, "/api/desktop-auth/token", exchange, nil, "").Code)
	exchange.Set("redirect_uri", redirectURI)
	result := send(http.MethodPost, "/api/desktop-auth/token", exchange, nil, "")
	require.Equal(t, http.StatusOK, result.Code)
	assert.Equal(t, "no-store", result.Header().Get("Cache-Control"))
	var token struct {
		Value       string `json:"access_token"`
		LanguageKey string `json:"language_api_key"`
		Type        string `json:"token_type"`
		ExpiresIn   int64  `json:"expires_in"`
		User        struct {
			ID       int    `json:"id"`
			Username string `json:"username"`
			Role     int    `json:"role"`
		} `json:"user"`
	}
	require.NoError(t, common.Unmarshal(result.Body.Bytes(), &token))
	require.NotEmpty(t, token.Value)
	// 客户端直接在令牌响应里拿到账号，避免登录后多一次资料请求。
	require.Equal(t, user.Id, token.User.ID)
	require.Equal(t, user.Username, token.User.Username)
	require.Equal(t, user.Role, token.User.Role)
	var languageKey model.Token
	require.NoError(t, db.Where("user_id = ? AND key_type = ?", user.Id, model.TokenKeyTypeLanguage).First(&languageKey).Error)
	require.Equal(t, "sk-"+languageKey.Key, token.LanguageKey)
	require.True(t, languageKey.UnlimitedQuota)
	assert.Equal(t, "Bearer", token.Type)
	assert.EqualValues(t, 90*24*60*60, token.ExpiresIn)
	replay := send(http.MethodPost, "/api/desktop-auth/token", exchange, nil, "")
	assert.Equal(t, http.StatusBadRequest, replay.Code)
	assert.JSONEq(t, `{"error":"invalid_grant"}`, replay.Body.String())

	profile := send(http.MethodGet, "/api/desktop-auth/me", nil, nil, token.Value)
	require.Equal(t, http.StatusOK, profile.Code)
	assert.Contains(t, profile.Body.String(), user.Username)
	dashboard := send(http.MethodPost, "/api/desktop-auth/session", nil, nil, token.Value)
	require.Equal(t, http.StatusOK, dashboard.Code, dashboard.Body.String())
	assert.Equal(t, common.GetTheme(), dashboard.Header().Get("X-Desktop-Theme"))
	// electron 的 createDashboardSession() 会先校验 data.id 与账号字段，再保存
	// 名为 session 的 Set-Cookie；main 的 Refresh/Hint Cookie 必须同时下发，否则
	// 内置窗口的控制台冷启动后无法续期会话。
	var dashboardBody struct {
		Success bool `json:"success"`
		Data    struct {
			ID       int    `json:"id"`
			Username string `json:"username"`
			Role     int    `json:"role"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(dashboard.Body.Bytes(), &dashboardBody))
	require.True(t, dashboardBody.Success)
	assert.Equal(t, user.Id, dashboardBody.Data.ID)
	assert.Equal(t, user.Username, dashboardBody.Data.Username)
	assert.Equal(t, user.Role, dashboardBody.Data.Role)
	sessionCookies := dashboard.Result().Cookies()
	require.Len(t, sessionCookies, 3)
	for _, issued := range sessionCookies {
		assert.Contains(t, []string{"session", service.RefreshCookieName, service.SessionHintCookieName}, issued.Name)
	}
	browser := desktopCookieByName(sessionCookies, "session")
	require.NotNil(t, browser, "the desktop client looks the dashboard cookie up by name")
	assert.True(t, browser.HttpOnly)
	assert.Equal(t, "/", browser.Path)
	assert.Positive(t, browser.MaxAge, "electron derives the cookie expiry from Max-Age")
	assert.Equal(t, http.SameSiteStrictMode, browser.SameSite)
	assert.NotEmpty(t, browser.Value)
	// 同一份 Cookie 真的能驱动面板接口，New-Api-User 必须与它一致。
	cookieRequest := httptest.NewRequest(http.MethodGet, "/cookie-protected", nil)
	cookieRequest.AddCookie(browser)
	cookieRequest.Header.Set("New-Api-User", strconv.Itoa(user.Id))
	cookieRecorder := httptest.NewRecorder()
	router.ServeHTTP(cookieRecorder, cookieRequest)
	assert.Equal(t, http.StatusNoContent, cookieRecorder.Code, cookieRecorder.Body.String())
	cookieRequest.Header.Set("New-Api-User", strconv.Itoa(user.Id+1))
	mismatchRecorder := httptest.NewRecorder()
	router.ServeHTTP(mismatchRecorder, cookieRequest)
	assert.Equal(t, http.StatusUnauthorized, mismatchRecorder.Code)
	assert.Equal(t, http.StatusOK,
		send(http.MethodPost, "/api/desktop-auth/session", nil, nil, token.Value).Code)

	// 绑定 sid 的面板 Cookie 在系统浏览器里就是登录态：授权页不带 New-Api-User 头，
	// 只能依据 Cookie 显示当前账号，用户才能点“授权”。
	boundConsent := send(http.MethodGet, desktopAuthPath+"?"+authorize.Encode(), nil, []*http.Cookie{browser}, "")
	require.Equal(t, http.StatusOK, boundConsent.Code)
	assert.Contains(t, boundConsent.Body.String(), user.Username)
	assert.Contains(t, boundConsent.Body.String(), `name="csrf_token" value=`)

	// 恢复的 Cookie 不得绕过 main 的会话吊销语义：登录会话全部失效后，旧 Cookie
	// 既渲染不出已登录的授权页，也不能再签出新的授权码。这里用 Cookie 自身的
	// CSRF 提交，确保 403 来自会话校验而不是 CSRF 不匹配。
	var loginSessions []model.UserSession
	require.NoError(t, db.Where("user_id = ?", user.Id).Find(&loginSessions).Error)
	require.NotEmpty(t, loginSessions)
	for i := range loginSessions {
		revoked, revokeErr := model.RevokeUserSession(user.Id, loginSessions[i].SID, "test_revoked")
		require.NoError(t, revokeErr)
		require.True(t, revoked)
	}
	stale := desktopAuthorization{
		ResponseType: "code", ClientID: desktopClientID, RedirectURI: redirectURI,
		State: authorize.Get("state"), Challenge: challenge, Method: "S256", Decision: "approve",
	}
	stale.CSRF = stale.csrf(browser.Value)
	staleForm := url.Values{}
	for key, values := range authorize {
		staleForm[key] = values
	}
	staleForm.Set("decision", "approve")
	staleForm.Set("csrf_token", stale.CSRF)
	stalePage := send(http.MethodGet, desktopAuthPath+"?"+authorize.Encode(), nil, []*http.Cookie{browser}, "")
	require.Equal(t, http.StatusOK, stalePage.Code)
	// 退化为“请先登录”页：不再渲染带 CSRF 的授权表单（授权页的回显链接仍会带上
	// 请求里的 csrf_token 参数，因此只能断言表单本身）。
	assert.NotContains(t, stalePage.Body.String(), `name="csrf_token" value=`)
	assert.Equal(t, http.StatusForbidden,
		send(http.MethodPost, desktopAuthPath, staleForm, []*http.Cookie{browser}, "").Code)
	authorize.Set("csrf_token", matches[1])

	// Cookie exchange must leave the 90-day Bearer usable until explicit revocation.
	require.Equal(t, http.StatusOK, send(http.MethodGet, "/api/desktop-auth/me", nil, nil, token.Value).Code)
	require.Equal(t, http.StatusNoContent, send(http.MethodPost, "/api/desktop-auth/revoke", nil, nil, token.Value).Code)
	assert.Equal(t, http.StatusUnauthorized, send(http.MethodGet, "/api/desktop-auth/me", nil, nil, token.Value).Code)
	assert.Equal(t, http.StatusUnauthorized, send(http.MethodPost, "/api/desktop-auth/session", nil, nil, token.Value).Code)

	reapproval := send(http.MethodPost, desktopAuthPath, authorize, browserCookies, "")
	require.Equal(t, http.StatusSeeOther, reapproval.Code)
	reapprovalLocation, err := url.Parse(reapproval.Header().Get("Location"))
	require.NoError(t, err)
	exchange.Set("code", reapprovalLocation.Query().Get("code"))
	renewed := send(http.MethodPost, "/api/desktop-auth/token", exchange, nil, "")
	require.Equal(t, http.StatusOK, renewed.Code)
	var renewedToken struct {
		LanguageKey string `json:"language_api_key"`
	}
	require.NoError(t, common.Unmarshal(renewed.Body.Bytes(), &renewedToken))
	require.Equal(t, token.LanguageKey, renewedToken.LanguageKey)
	var count int64
	require.NoError(t, db.Model(&model.Token{}).Where("user_id = ? AND key_type = ?", user.Id, model.TokenKeyTypeLanguage).Count(&count).Error)
	require.EqualValues(t, 1, count)
	require.Equal(t, "客户端语言模型专用（不建议用于其他用途）", languageKey.Name)

	secondApproval := send(http.MethodPost, desktopAuthPath, authorize, browserCookies, "")
	require.Equal(t, http.StatusSeeOther, secondApproval.Code)
	expiringLocation, err := url.Parse(secondApproval.Header().Get("Location"))
	require.NoError(t, err)
	exchange.Set("code", expiringLocation.Query().Get("code"))
	require.NoError(t, db.Model(&model.DesktopAuthCode{}).Where("digest = ?", desktopDigest(exchange.Get("code"))).
		Update("expires_at", model.GetDBTimestamp()-1).Error)
	expired := send(http.MethodPost, "/api/desktop-auth/token", exchange, nil, "")
	require.Equal(t, http.StatusBadRequest, expired.Code)
	assert.JSONEq(t, `{"error":"invalid_grant"}`, expired.Body.String())
}
