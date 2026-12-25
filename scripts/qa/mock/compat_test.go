//go:build canvasqa

package main

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/router"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCanvasDesktopWorkbench 用真实网页会话完成桌面 PKCE 授权、换码、三个工作台计费归档及撤销。
func TestCanvasDesktopWorkbench(t *testing.T) {
	const desktop = "/api/desktop-auth/"
	const image = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+ipZsAAAAASUVORK5CYII="
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"doubao-seedream-5-5","type":"image"},{"id":"doubao-seedance-2.0","type":"video"},{"id":"glm-5.4","type":"text"}]}`)
		case "/v1/images/generations":
			calls.Add(1)
			fmt.Fprintf(w, `{"data":[{"b64_json":"%s"}]}`, image)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	t.Setenv("CANVAS_POINTS_BILLING", "true")
	t.Setenv("CREATIVE_MODEL_ALLOW_LOOPBACK", "true")
	t.Setenv("CRYPTO_SECRET", "local-workbench-qa-only")
	setup, login := constant.Setup, common.PasswordLoginEnabled
	t.Cleanup(func() { constant.Setup, common.PasswordLoginEnabled = setup, login })
	constant.Setup, common.PasswordLoginEnabled = true, true
	admin, _ := database(t)
	require.NoError(t, model.DB.Model(admin).Update("username", "qa_admin").Error)
	user, err := service.RegisterLocal(t.Context(), "qa_member", "QA-pass-1234")
	require.NoError(t, err)
	seedChannel(t.Context(), upstream.URL)
	require.NoError(t, i18n.Init())
	app := gin.New()
	app.Use(sessions.Sessions("session", cookie.NewStore([]byte("workbench-qa-only"))))
	router.SetRouter(app, router.WebAssets{IndexPage: []byte("<html></html>")})
	send := func(path, body, token, key string, session *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Operation", "1")
		if strings.HasPrefix(path, desktop) {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		if session != nil {
			req.AddCookie(session)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp := httptest.NewRecorder()
		app.ServeHTTP(resp, req)
		require.Equal(t, status, resp.Code, strings.Split(path, "?")[0])
		return resp
	}
	signin := send("/api/user/login", `{"username":"qa_member","password":"QA-pass-1234"}`, "", "", nil, 200)
	require.Len(t, signin.Result().Cookies(), 1)
	web := signin.Result().Cookies()[0]
	// 不跳转至本地回调地址，只读取服务端重定向中的授权码，防止访问其它进程。
	const verifier = "qa-test-verifier-43-characters-aaaaaaaaaaaaaaaa"
	digest := sha256.Sum256([]byte(verifier))
	params := url.Values{
		"client_id": {"yun-token-desktop"}, "response_type": {"code"}, "state": {"qa-testing-local-session-only"},
		"redirect_uri": {"http://127.0.0.1:19778/desktop-auth/callback"}, "code_challenge_method": {"S256"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(digest[:])},
	}
	consent := send(desktop+"authorize?"+params.Encode(), "", "", "", web, 200)
	assert.Equal(t, "no-store", consent.Header().Get("Cache-Control"))
	match := regexp.MustCompile(`name="csrf_token" value="([0-9a-f]+)"`).FindStringSubmatch(consent.Body.String())
	require.Len(t, match, 2)
	params.Set("decision", "approve")
	params.Set("csrf_token", match[1])
	approve := send(desktop+"authorize", params.Encode(), "", "", web, 303)
	redirect, err := url.Parse(approve.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, params.Get("state"), redirect.Query().Get("state"))
	code := redirect.Query().Get("code")
	require.NotEmpty(t, code)
	exchange := url.Values{"client_id": params["client_id"], "redirect_uri": params["redirect_uri"],
		"code": {code}, "code_verifier": {verifier}, "grant_type": {"authorization_code"}}
	token := send(desktop+"token", exchange.Encode(), "", "", nil, 200)
	var grant struct {
		Access string `json:"access_token"`
		Key    string `json:"api_key"`
		Points int64
		User   struct{ ID, Role int }
	}
	require.NoError(t, common.Unmarshal(token.Body.Bytes(), &grant))
	require.NotEmpty(t, grant.Access)
	require.True(t, strings.HasPrefix(grant.Key, "sk-"))
	assert.Equal(t, user.Id, grant.User.ID)
	assert.Equal(t, common.RoleCommonUser, grant.User.Role)
	assert.EqualValues(t, 100, grant.Points)
	send(desktop+"token", exchange.Encode(), "", "", nil, 400)
	send(desktop+"me", "", grant.Access, "", nil, 200)
	send(desktop+"me", "", grant.Key, "", nil, 401)
	// 桌面普通授权可调用模型目录，4K 与 4K-HDR 必须同样受限。
	send("/v1/modelsinfo/canvas?type=image", "", grant.Key, "", nil, 200)
	for _, spec := range []string{"4k", "4k-hdr"} {
		video := fmt.Sprintf(`{"model":"doubao-seedance-2.0","prompt":"QA","resolution":"%s","duration":5}`, spec)
		blocked := send("/v1/video/generations", video, grant.Key, "denied-"+spec, nil, 403)
		assert.Contains(t, blocked.Body.String(), "video_forbidden")
	}
	session := send(desktop+"session", "ok", grant.Access, "", nil, 200)
	require.Len(t, session.Result().Cookies(), 1)
	client := session.Result().Cookies()[0]
	send("/api/operation/canvas/accounts", "", "", "", client, 403)
	send("/api/user/self", "", "", "", client, 200)
	// 每个场景归档一个本地文件。重放必须返回原素材和任务号，且重放不会再次扣款。
	const body = `{"model":"doubao-seedream-5-5","prompt":"QA","n":1,"size":"2K"}`
	for _, module := range []string{"try-on", "viral-hero", "viral-design"} {
		path := "/pg/workbench/" + module + "/generations"
		first := send(path, body, "", module, client, 200)
		replay := send(path, body, "", module, client, 200)
		for _, header := range []string{"X-Asset-Ids", "X-Task-Id"} {
			require.NotEmpty(t, first.Header().Get(header), module+" "+header)
			assert.Equal(t, first.Header().Get(header), replay.Header().Get(header))
		}
		var asset model.SourceAsset
		require.NoError(t, model.DB.Where("user_id=? AND scene=?", user.Id, module).First(&asset).Error)
		require.NotNil(t, asset.DirectorAssetID)
		assert.Equal(t, fmt.Sprint(*asset.DirectorAssetID), first.Header().Get("X-Asset-Ids"))
		decoded, err := base64.StdEncoding.DecodeString(image)
		require.NoError(t, err)
		assert.EqualValues(t, len(decoded), asset.FileSize)
		file := send(asset.SourceURL, "", "", "", web, 200)
		assert.Equal(t, decoded, file.Body.Bytes())
	}
	assert.EqualValues(t, 3, calls.Load())
	wallet := send(desktop+"balance", "", grant.Access, "", nil, 200)
	var current struct{ Data struct{ Points int64 } }
	require.NoError(t, common.Unmarshal(wallet.Body.Bytes(), &current))
	assert.EqualValues(t, 79, current.Data.Points)
	send(desktop+"revoke", "ok", grant.Access, "", nil, 204)
	send(desktop+"me", "", grant.Access, "", nil, 401)
	send("/api/user/self", "", "", "", client, 401)
	send("/api/user/self", "", "", "", web, 200)
}
