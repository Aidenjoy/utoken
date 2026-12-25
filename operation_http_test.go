package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/router"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestOperationHTTP 使用独立 SQLite 和本站账号，复用正式路由与 Cookie。
func TestOperationHTTP(t *testing.T) {
	dir := t.TempDir()
	live := os.Getenv("YH_E2E_DIR")
	if live != "" {
		require.True(t, strings.HasPrefix(live, "/tmp/yh2.") && filepath.Clean(live) == live)
		dir = live
	}
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "browser.sqlite")+"?_pragma=busy_timeout(5000)"), &gorm.Config{})
	require.NoError(t, err)
	model.DB = db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	model.InitCol()
	require.NoError(t, model.MigrateCreativeTables())
	require.NoError(t, model.InitPoints())
	require.NoError(t, model.InitOperations())
	common.PasswordLoginEnabled = true
	common.TurnstileCheckEnabled = false
	common.RedisEnabled = false
	require.NoError(t, i18n.Init())
	for i, name := range []string{"admin", "ops", "member", "second", "third", "fourth", "fifth", "sixth", "seventh", "eighth"} {
		u, e := model.CreateLocalAccount(t.Context(), name, "fixture-password")
		require.NoError(t, e)
		if i == 0 && u.Role != 100 {
			require.NoError(t, model.BootstrapOperationRoot(u.Id, name))
		}
		if i == 1 {
			require.NoError(t, db.Model(u).Update("role", 5).Error)
		}
	}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"gpt-image-1"},{"id":"mock-video"}]}`)
			return
		case "/v1/video/generations":
			fmt.Fprint(w, `{"id":"local-video"}`)
			return
		case "/v1/video/generations/local-video":
			fmt.Fprintf(w, `{"id":"local-video","status":"succeeded","content":{"video_url":"http://%s/result.mp4"}}`, r.Host)
			return
		case "/v1/images/generations":
			fmt.Fprint(w, `{"data":[{"b64_json":"fixture-image"}]}`)
			return
		}
		w.WriteHeader(404)
	}))
	defer fake.Close()
	common.CreativeChannelOnly = false
	t.Setenv("YUNDASHI_API_KEY", "")
	t.Setenv("CREATIVE_MODEL_ALLOW_LOOPBACK", "true")
	common.CryptoSecret = "fixture"
	t.Setenv("CREATIVE_MODEL_ALLOWED_HOSTS", "127.0.0.1")
	for uid := 1; uid <= 10; uid++ {
		svc := model.CreativeModelService{Name: "fixture", BaseURL: fake.URL, ImageModel: "gpt-image-1", VideoModel: "mock-video"}
		require.NoError(t, model.CreateCreativeModelService(uid, &svc, "test-model-only"))
		require.NoError(t, model.UpsertDirectorModelSettings(uid, &model.DirectorModelSettings{
			ImageServiceID: svc.ID, ImageModel: svc.ImageModel, VideoServiceID: svc.ID, VideoModel: svc.VideoModel,
		}))
	}
	model.CheckSetup()
	gin.SetMode(gin.TestMode)
	app := gin.New()
	store := cookie.NewStore([]byte("temporary-local-fixture"))
	store.Options(sessions.Options{Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	app.Use(sessions.Sessions("session", store))
	router.SetRouter(app, router.WebAssets{BuildFS: buildFS, IndexPage: indexPage})
	if live != "" {
		// 只在显式 E2E 模式为测试用户构建分镜，视频替身只允许回环。
		require.NoError(t, db.FirstOrCreate(&model.DirectorEpisode{ID: 1, UserID: 7, ProjectID: 1, Title: "test"}).Error)
		require.NoError(t, db.FirstOrCreate(&model.DirectorStoryboard{ID: 1, UserID: 7, EpisodeID: 1, FirstFrameImage: fake.URL + "/frame.png", VideoPrompt: "test"}).Error)
		// 让第十位隔离用户拥有已过期批次，实际清算由钱包读取触发。
		if db.Model(&model.PointRecord{}).Where("user_id=?", 10).First(&model.PointRecord{}).RowsAffected == 0 {
			_, err := model.ApplyPoints(t.Context(), 10, 10, model.PointCommand{Action: "grant", Amount: 8, RequestKey: "expiry_fixture", ExpiresAt: time.Now().Unix() + 3600})
			require.NoError(t, err)
			require.NoError(t, db.Model(&model.PointBatch{}).Where("user_id=?", 10).Update("expires_at", 1).Error)
			require.NoError(t, db.Model(&model.PointRecord{}).Where("user_id=?", 10).Update("expires_at", 1).Error)
		}
		var injected atomic.Bool
		require.NoError(t, db.Callback().Create().Before("gorm:create").Register("fixture:once", func(tx *gorm.DB) {
			if record, ok := tx.Statement.Dest.(*model.PointRecord); ok && record.UserID == 9 && record.Action == "grant" && !injected.Swap(true) {
				tx.AddError(model.ErrDatabase)
			}
		}))
		service.StartOperations()
		service.StartBilling()
		srv := http.Server{Addr: "127.0.0.1:38762", Handler: app, ReadHeaderTimeout: 5 * time.Second}
		go func() {
			for range time.NewTicker(time.Second).C {
				if _, err := os.Stat(filepath.Join(dir, "stop")); err == nil {
					srv.Close()
					return
				}
			}
		}()
		require.ErrorIs(t, srv.ListenAndServe(), http.ErrServerClosed)
		return
	}
	request := func(method, path, body string, ck *http.Cookie, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Operation", "1")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if ck != nil {
			r.AddCookie(ck)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	path := "/api/operation/admin/overview"
	assert.Equal(t, 401, request("GET", path, "", nil, "").Code)
	for _, name := range []string{"admin", "ops", "member"} {
		w := request("POST", "/api/user/login", fmt.Sprintf(`{"username":"%s","password":"fixture-password"}`, name), nil, "")
		require.Contains(t, w.Body.String(), `"success":true`)
		ck := w.Result().Cookies()[0]
		res := request("GET", path, "", ck, "")
		if name == "member" {
			assert.Equal(t, 403, res.Code)
		} else {
			assert.Contains(t, res.Body.String(), `"success":true`)
		}
		point := "/api/operation/points/3/grant"
		body := `{"request_key":"test","amount":"10","confirm":true,"reason":"fixture"}`
		assert.Equal(t, 403, request("POST", point, body, ck, "https://outside.invalid").Code)
		grant := request("POST", point, body, ck, "")
		if name == "admin" {
			assert.Contains(t, grant.Body.String(), `"balance":"10"`)
		} else {
			assert.Equal(t, 403, grant.Code)
		}
		if name == "member" {
			for _, resource := range []string{"wallet", "ledger", "participations", "benefits"} {
				url := "/api/operation/user/" + resource
				assert.Equal(t, 403, request("GET", url+"?user=1", "", ck, "").Code)
				assert.Contains(t, request("GET", url, "", ck, "").Body.String(), `"success":true`, resource)
			}
			wallet := request("GET", "/api/operation/user/wallet", "", ck, "").Body.String()
			assert.Contains(t, wallet, `"Balance":"10"`)
			assert.Contains(t, wallet, `"Today":"10"`)
			rows := request("GET", "/api/operation/user/ledger?batches=1", "", ck, "").Body.String()
			assert.Contains(t, rows, `"Remaining":"10"`)
			assert.NotContains(t, rows, "RequestKey")
			assert.Contains(t, request("GET", "/api/operation/user/ledger?action=expire", "", ck, "").Body.String(), `"Total":0`)
		}
		if name == "ops" {
			require.NoError(t, db.Model(&model.User{}).Where("id=?", 2).Update("role", 1).Error)
			assert.Equal(t, 403, request("GET", path, "", ck, "").Code)
		}
	}
	require.NoError(t, db.Migrator().DropTable(&model.PointAccount{}))
	login := request("POST", "/api/user/login", `{"username":"member","password":"fixture-password"}`, nil, "")
	require.Contains(t, login.Body.String(), `"role":1`)
	ck := login.Result().Cookies()[0]
	assert.Equal(t, 503, request("GET", "/api/points", "", ck, "").Code)
	for _, route := range []string{"/api/user/self", "/api/director/project/list", "/api/director/videoGeneration/list", "/api/director/imageGeneration/list", "/api/director/settings", "/api/creative/models"} {
		assert.Contains(t, request("GET", route, "", ck, "").Body.String(), `"success":true`, route)
	}
	assert.Contains(t, request("GET", "/pg/source-assets", "", ck, "").Body.String(), `"assets":[]`)
	assert.Contains(t, request("POST", "/pg/images/generations", `{"model":"gpt-image-1","prompt":"fixture"}`, ck, "").Body.String(), "fixture-image")
	assert.Contains(t, request("POST", "/api/user/logout", "", ck, "").Body.String(), `"success":true`)
}
