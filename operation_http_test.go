package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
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

// TestOperationHTTP 使用独立 SQLite 和回环登录替身，复用正式路由与 Cookie。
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
	require.NoError(t, model.InitSegments())
	require.NoError(t, model.InitReach())
	require.NoError(t, model.InitCommunity())
	require.NoError(t, model.InitMarket())
	require.NoError(t, model.InitContests())
	require.NoError(t, model.InitAccounts())
	require.NoError(t, model.InitClientAuth())
	require.NoError(t, model.InitCommerce())
	common.PasswordLoginEnabled = true
	common.TurnstileCheckEnabled = false
	common.RedisEnabled = false
	require.NoError(t, i18n.Init())
	for i, name := range []string{"admin", "ops", "member", "second", "third", "fourth", "fifth", "sixth", "seventh", "eighth"} {
		u, e := model.ResolveLocalUserForUtoken(int64(100+i), name, name)
		require.NoError(t, e)
		if i == 0 && u.Role != 100 {
			require.NoError(t, model.BootstrapOperationRoot(u.Id, 100))
		}
		if i == 1 {
			require.NoError(t, db.Model(u).Update("role", 5).Error)
		}
	}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/user/login":
			var body struct{ Username, Password string }
			if common.DecodeJson(r.Body, &body) != nil || body.Password != "fixture" {
				w.WriteHeader(401)
				return
			}
			for i, name := range []string{"admin", "ops", "member", "second", "third", "fourth", "fifth", "sixth", "seventh", "eighth"} {
				if body.Username == name {
					fmt.Fprintf(w, `{"success":true,"data":{"id":%d,"username":"%s","role":100,"status":1}}`, 100+i, name)
					return
				}
			}
		case "/api/token/search":
			fmt.Fprintf(w, `{"success":true,"data":{"items":[{"id":42,"user_id":%s,"name":"Yun Creative"}]}}`, r.Header.Get("New-Api-User"))
			return
		case "/api/token/42/key":
			fmt.Fprint(w, `{"success":true,"data":{"key":"test-model-only"}}`)
			return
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
	common.UtokenBaseURL = fake.URL
	common.CreativeModelBaseURL = fake.URL
	common.CryptoSecret = "fixture"
	t.Setenv("CREATIVE_MODEL_ALLOWED_HOSTS", "127.0.0.1")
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
		require.NoError(t, model.UpsertDirectorModelSettings(7, &model.DirectorModelSettings{VideoModel: "mock-video"}))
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
		if os.Getenv("YH_COMMUNITY_E2E") != "" && os.Getenv("YH_RESTART") == "" {
			// 固定、互不相同的本人作品，原始提示词与私有引用不得出现在社区响应中。
			for i, uid := range []int{3, 4, 3, 4, 3, 4} {
				img := image.NewRGBA(image.Rect(0, 0, 4, 4))
				img.SetRGBA(0, 0, color.RGBA{R: uint8(20 * i), G: 150, A: 255})
				var buf bytes.Buffer
				require.NoError(t, png.Encode(&buf, img))
				at := time.Now().Unix() - int64(i+1)
				require.NoError(t, db.Create(&model.DirectorImageGeneration{UserID: uid, CreatedAt: at, CompletedAt: &at, Model: "mock", Prompt: "PRIVATE-FIXTURE", ReferenceImages: "PRIVATE-REFERENCE", ImageURL: "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), Status: model.DirectorGenStatusSuccess}).Error)
			}
		}
		if os.Getenv("YH_CANVAS_E2E") != "" && os.Getenv("YH_RESTART") == "" {
			_, err := model.ApplyPoints(t.Context(), 3, 3, model.PointCommand{Action: "grant", Amount: 1500, RequestKey: "canvas_fixture"})
			require.NoError(t, err)
		}
		if os.Getenv("YH_COMMUNITY_E2E") != "" || os.Getenv("YH_CANVAS_E2E") != "" || os.Getenv("YH_BILLING_E2E") != "" || os.Getenv("YH_GROWTH_E2E") != "" || os.Getenv("YH_SHOP_E2E") != "" {
			platformFixture(t)
		}
		service.StartBilling()
		service.StartMarket()
		if os.Getenv("YH_SHOP_E2E") != "" {
			// 仅向临时目录写入旧版签名会话，浏览器走真实鉴权和重新登录提示。
			req := httptest.NewRequest("GET", "/api/user/self", nil)
			legacy, err := store.New(req, "session")
			require.NoError(t, err)
			legacy.Values["id"] = 3
			writer := httptest.NewRecorder()
			require.NoError(t, store.Save(req, writer, legacy))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "legacy-cookie"), []byte(writer.Result().Cookies()[0].Value), 0600))
			shopFixture(t, app)
		}
		// 仅在第八阶段回环验收重启时模拟已持久化的完成事实。无渠道调用、收款或权益写入。
		if os.Getenv("YH_REACH_E2E") != "" && os.Getenv("YH_RESTART") != "" {
			completed := time.Now().Unix()
			for i, kind := range []string{"recharge", "recharge", "member"} {
				order := model.PaymentOrder{PointAudit: model.PointAudit{ID: int64(i + 1), CreateBy: "fixture", UpdateBy: "fixture"}, UserID: 3, RequestKey: fmt.Sprintf("conversion-%d", i), Trade: fmt.Sprintf("fixture-%d", i), Kind: kind, Channel: "offline_fixture", Amount: 1, Status: "done", PaidAt: completed}
				require.NoError(t, db.Create(&order).Error)
				require.NoError(t, db.Create(&model.DirectorImageGeneration{UserID: 3, Status: model.DirectorGenStatusSuccess, ImageURL: "/fixture.png", CompletedAt: &completed}).Error)
			}
		}
		service.StartCommerce()
		service.StartOperations()
		service.StartNotifications()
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
	// 常规程序即使收到构造的付款通知也不能打开测试渠道。
	assert.Equal(t, 403, request("POST", "/api/shop/notify", `{"Status":"paid"}`, nil, "").Code)
	assert.Contains(t, request("GET", "/api/account/config", "", nil, "").Body.String(), `"Register":false`)
	path := "/api/operation/admin/overview"
	assert.Equal(t, 401, request("GET", path, "", nil, "").Code)
	for _, name := range []string{"admin", "ops", "member"} {
		w := request("POST", "/api/user/login", fmt.Sprintf(`{"username":"%s","password":"fixture"}`, name), nil, "")
		require.Contains(t, w.Body.String(), `"success":true`)
		ck := w.Result().Cookies()[0]
		res := request("GET", path, "", ck, "")
		assert.Contains(t, request("GET", "/api/shop/settings", "", ck, "").Body.String(), `"Sandbox":false`)
		assert.Equal(t, 403, request("POST", "/api/shop/buy", "{}", ck, "https://outside.invalid").Code)
		if name != "admin" {
			for _, action := range []string{"policy", "approve", "retry", "grant", "on", "revoke"} {
				assert.Equal(t, 403, request("POST", "/api/operation/shop/"+action, "{}", ck, "").Code)
			}
		}
		if name == "member" {
			assert.Equal(t, 403, request("POST", "/api/operation/shop/save", "{}", ck, "").Code)
			assert.Equal(t, 403, request("GET", "/api/operation/accounts", "", ck, "").Code)
		}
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
	login := request("POST", "/api/user/login", `{"username":"member","password":"fixture"}`, nil, "")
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
