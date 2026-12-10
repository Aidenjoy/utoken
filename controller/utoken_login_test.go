package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// TestMain 为登录认证测试搭建独立的内存数据库，只迁移身份相关表。
func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		panic("failed to open test db: " + err.Error())
	}
	model.DB = db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled = false
	model.InitCol()
	sqlDB, err := db.DB()
	if err != nil {
		panic("failed to get sql db: " + err.Error())
	}
	sqlDB.SetMaxOpenConns(1)
	if err = db.AutoMigrate(&model.User{}, &model.UtokenBinding{}); err != nil {
		panic("failed to migrate: " + err.Error())
	}
	os.Exit(m.Run())
}

// ---------- 测试替身 ----------

type fakeUpstreamUser struct {
	ID         int64
	Password   string
	Status     int
	Require2FA bool
}

// fakeUpstream 模拟原中转站的 POST /api/user/login。
type fakeUpstream struct {
	*httptest.Server
	mu       sync.Mutex
	users    map[string]fakeUpstreamUser
	calls    int
	lastBody map[string]string
}

func newFakeUpstream(t *testing.T, users map[string]fakeUpstreamUser) *fakeUpstream {
	t.Helper()
	f := &fakeUpstream{users: users}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/user/login" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.calls++
		f.lastBody = body
		f.mu.Unlock()

		user, ok := f.users[body["username"]]
		if !ok || user.Password != body["password"] {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":false,"message":"用户名或密码错误"}`))
			return
		}
		data := map[string]any{
			"id":           user.ID,
			"username":     body["username"],
			"display_name": body["username"],
			"role":         1,
			"status":       user.Status,
			"group":        "default",
		}
		if user.Require2FA {
			data["require_2fa"] = true
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "message": "", "data": data})
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeUpstream) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type loginResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Data    struct {
		Id          int    `json:"id"`
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Role        int    `json:"role"`
		Status      int    `json:"status"`
	} `json:"data"`
}

func newAuthEngine() *gin.Engine {
	r := gin.New()
	store := cookie.NewStore([]byte("creative-login-test-secret"))
	r.Use(sessions.Sessions("session", store))
	r.POST("/api/user/login", Login)
	r.POST("/api/user/register", Register)
	r.POST("/api/user/logout", Logout)
	// 直接读取会话，用于验证登录后的本地用户身份。
	r.GET("/api/test/whoami", func(c *gin.Context) {
		id, _ := sessions.Default(c).Get("id").(int)
		c.JSON(http.StatusOK, gin.H{"id": id})
	})
	return r
}

func resetAuthState(t *testing.T) {
	t.Helper()
	if err := model.DB.Exec("DELETE FROM utoken_bindings").Error; err != nil {
		t.Fatalf("清空绑定表失败: %v", err)
	}
	if err := model.DB.Exec("DELETE FROM users").Error; err != nil {
		t.Fatalf("清空用户表失败: %v", err)
	}
	common.UtokenBaseURL = ""
	common.UtokenLoginTimeout = 5 * time.Second
}

func doLogin(t *testing.T, r *gin.Engine, username, password string) (*httptest.ResponseRecorder, loginResponse) {
	t.Helper()
	body, err := json.Marshal(map[string]string{"username": username, "password": password})
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/user/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var parsed loginResponse
	if err = json.Unmarshal(w.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("解析登录响应失败: %v (body=%s)", err, w.Body.String())
	}
	return w, parsed
}

func whoami(t *testing.T, r *gin.Engine, cookies []*http.Cookie) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/test/whoami", nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var parsed struct {
		Id int `json:"id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("解析会话响应失败: %v", err)
	}
	return parsed.Id
}

func countRows(t *testing.T, table string) int64 {
	t.Helper()
	var count int64
	if err := model.DB.Table(table).Count(&count).Error; err != nil {
		t.Fatalf("统计 %s 失败: %v", table, err)
	}
	return count
}

func createLegacyUser(t *testing.T, username, password string) *model.User {
	t.Helper()
	hashed, err := common.Password2Hash(password)
	if err != nil {
		t.Fatalf("生成密码哈希失败: %v", err)
	}
	user := &model.User{
		Username:    username,
		Password:    hashed,
		DisplayName: username,
		Role:        common.RoleCommonUser,
		Status:      common.UserStatusEnabled,
	}
	if err = model.DB.Create(user).Error; err != nil {
		t.Fatalf("创建历史用户失败: %v", err)
	}
	return user
}

// ---------- 登录成功 ----------

func TestLoginSuccessCreatesLocalUserAndBinding(t *testing.T) {
	resetAuthState(t)
	upstream := newFakeUpstream(t, map[string]fakeUpstreamUser{
		"alice": {ID: 42, Password: "correct-password", Status: common.UserStatusEnabled},
	})
	common.UtokenBaseURL = upstream.URL
	r := newAuthEngine()

	w, resp := doLogin(t, r, "alice", "correct-password")
	if !resp.Success {
		t.Fatalf("登录应当成功，实际失败: %s", resp.Message)
	}
	if resp.Data.Id <= 0 {
		t.Fatalf("登录响应缺少本地用户 ID: %+v", resp.Data)
	}
	if resp.Data.Username != "utoken_42" {
		t.Fatalf("本地用户名应按原站用户 ID 派生，实际为 %q", resp.Data.Username)
	}
	if whoami(t, r, w.Result().Cookies()) != resp.Data.Id {
		t.Fatal("会话未指向该本地用户")
	}

	binding, err := model.GetUtokenBindingByUtokenUserID(42)
	if err != nil {
		t.Fatalf("应建立原站用户绑定: %v", err)
	}
	if binding.LocalUserID != resp.Data.Id {
		t.Fatalf("绑定指向的本地用户不一致: %+v", binding)
	}
	if upstream.callCount() != 1 {
		t.Fatalf("应只调用原站一次，实际 %d 次", upstream.callCount())
	}
}

// ---------- 登录失败：不得回退本地密码 ----------

func TestLoginFailureDoesNotFallbackToLocalPassword(t *testing.T) {
	resetAuthState(t)
	// 本地存在一个带口令哈希的历史账号，但原站并不认可该账号密码。
	legacy := createLegacyUser(t, "legacy", "legacy-local-password")
	upstream := newFakeUpstream(t, map[string]fakeUpstreamUser{
		"alice": {ID: 42, Password: "correct-password", Status: common.UserStatusEnabled},
	})
	common.UtokenBaseURL = upstream.URL
	r := newAuthEngine()

	w, resp := doLogin(t, r, "legacy", "legacy-local-password")
	if resp.Success {
		t.Fatal("原站校验失败时不得登录成功（禁止回退本地密码认证）")
	}
	if whoami(t, r, w.Result().Cookies()) != 0 {
		t.Fatal("登录失败不得建立会话")
	}
	if upstream.callCount() != 1 {
		t.Fatalf("必须把账号密码提交给原站校验，实际调用 %d 次", upstream.callCount())
	}
	if countRows(t, "utoken_bindings") != 0 {
		t.Fatal("登录失败不得建立绑定")
	}
	// 历史账号不得被改动
	stored, err := model.GetUserById(legacy.Id, false)
	if err != nil {
		t.Fatalf("读取历史用户失败: %v", err)
	}
	if stored.Username != "legacy" || !common.ValidatePasswordAndHash("legacy-local-password", stored.Password) {
		t.Fatal("历史本地账号被意外修改")
	}
}

// ---------- 账号状态 ----------

func TestLoginRejectsDisabledUpstreamAccount(t *testing.T) {
	resetAuthState(t)
	upstream := newFakeUpstream(t, map[string]fakeUpstreamUser{
		"banned": {ID: 7, Password: "pw", Status: 2},
	})
	common.UtokenBaseURL = upstream.URL
	r := newAuthEngine()

	w, resp := doLogin(t, r, "banned", "pw")
	if resp.Success {
		t.Fatal("原站账号被禁用时不得登录成功")
	}
	if whoami(t, r, w.Result().Cookies()) != 0 {
		t.Fatal("被禁用账号不得建立会话")
	}
	if countRows(t, "users") != 0 || countRows(t, "utoken_bindings") != 0 {
		t.Fatal("被禁用的原站账号不得在本地落库")
	}
}

func TestLoginRejectsDisabledLocalAccount(t *testing.T) {
	resetAuthState(t)
	upstream := newFakeUpstream(t, map[string]fakeUpstreamUser{
		"alice": {ID: 42, Password: "pw", Status: common.UserStatusEnabled},
	})
	common.UtokenBaseURL = upstream.URL
	r := newAuthEngine()

	if _, resp := doLogin(t, r, "alice", "pw"); !resp.Success {
		t.Fatalf("首次登录应成功: %s", resp.Message)
	}
	user, err := model.GetUserByUtokenUserID(42)
	if err != nil {
		t.Fatalf("读取本地用户失败: %v", err)
	}
	if err = model.DB.Model(&model.User{}).Where("id = ?", user.Id).Update("status", 2).Error; err != nil {
		t.Fatalf("禁用本地账号失败: %v", err)
	}

	w, resp := doLogin(t, r, "alice", "pw")
	if resp.Success {
		t.Fatal("本地账号被禁用时不得登录成功")
	}
	if whoami(t, r, w.Result().Cookies()) != 0 {
		t.Fatal("被禁用本地账号不得建立会话")
	}
}

// ---------- 重复登录 ----------

func TestRepeatedLoginResolvesSameLocalUser(t *testing.T) {
	resetAuthState(t)
	upstream := newFakeUpstream(t, map[string]fakeUpstreamUser{
		"alice": {ID: 42, Password: "pw", Status: common.UserStatusEnabled},
	})
	common.UtokenBaseURL = upstream.URL
	r := newAuthEngine()

	_, first := doLogin(t, r, "alice", "pw")
	if !first.Success {
		t.Fatalf("首次登录应成功: %s", first.Message)
	}
	for i := 0; i < 3; i++ {
		_, again := doLogin(t, r, "alice", "pw")
		if !again.Success {
			t.Fatalf("第 %d 次重复登录应成功: %s", i+2, again.Message)
		}
		if again.Data.Id != first.Data.Id {
			t.Fatalf("重复登录必须关联同一本地用户: %d != %d", again.Data.Id, first.Data.Id)
		}
	}
	if countRows(t, "users") != 1 {
		t.Fatalf("重复登录不得新建用户，实际 %d 个", countRows(t, "users"))
	}
	if countRows(t, "utoken_bindings") != 1 {
		t.Fatalf("重复登录不得重复绑定，实际 %d 条", countRows(t, "utoken_bindings"))
	}
}

// ---------- 禁止仅凭用户名绑定历史账号 ----------

func TestLoginNeverBindsByUsername(t *testing.T) {
	resetAuthState(t)
	// 本地已有同名历史账号并带有创作数据归属。
	legacy := createLegacyUser(t, "alice", "legacy-local-password")
	upstream := newFakeUpstream(t, map[string]fakeUpstreamUser{
		"alice": {ID: 42, Password: "upstream-password", Status: common.UserStatusEnabled},
	})
	common.UtokenBaseURL = upstream.URL
	r := newAuthEngine()

	_, resp := doLogin(t, r, "alice", "upstream-password")
	if !resp.Success {
		t.Fatalf("登录应成功: %s", resp.Message)
	}
	if resp.Data.Id == legacy.Id {
		t.Fatal("严禁仅凭用户名把原站账号绑定到本地历史账号")
	}
	if resp.Data.Username == "alice" {
		t.Fatal("新身份不得复用既有用户名")
	}
	binding, err := model.GetUtokenBindingByUtokenUserID(42)
	if err != nil {
		t.Fatalf("应建立绑定: %v", err)
	}
	if binding.LocalUserID == legacy.Id {
		t.Fatal("绑定不得指向历史账号")
	}
	// 历史账号归属不变
	stored, err := model.GetUserById(legacy.Id, false)
	if err != nil {
		t.Fatalf("读取历史用户失败: %v", err)
	}
	if stored.Username != "alice" {
		t.Fatal("历史账号被改动")
	}
	if _, err = model.GetUtokenBindingByLocalUserID(legacy.Id); err == nil {
		t.Fatal("历史账号不应被自动绑定")
	}
}

// ---------- 用户数据隔离 ----------

func TestLoginKeepsUsersIsolated(t *testing.T) {
	resetAuthState(t)
	upstream := newFakeUpstream(t, map[string]fakeUpstreamUser{
		"alice": {ID: 42, Password: "alice-pw", Status: common.UserStatusEnabled},
		"bob":   {ID: 43, Password: "bob-pw", Status: common.UserStatusEnabled},
	})
	common.UtokenBaseURL = upstream.URL
	r := newAuthEngine()

	aliceRec, alice := doLogin(t, r, "alice", "alice-pw")
	bobRec, bob := doLogin(t, r, "bob", "bob-pw")
	if !alice.Success || !bob.Success {
		t.Fatalf("两个账号都应登录成功: %s / %s", alice.Message, bob.Message)
	}
	if alice.Data.Id == bob.Data.Id {
		t.Fatal("不同原站账号必须映射到不同本地用户")
	}
	if whoami(t, r, aliceRec.Result().Cookies()) != alice.Data.Id {
		t.Fatal("alice 会话指向了错误的本地用户")
	}
	if whoami(t, r, bobRec.Result().Cookies()) != bob.Data.Id {
		t.Fatal("bob 会话指向了错误的本地用户")
	}
	aliceBinding, err := model.GetUtokenBindingByUtokenUserID(42)
	if err != nil {
		t.Fatalf("读取 alice 绑定失败: %v", err)
	}
	bobBinding, err := model.GetUtokenBindingByUtokenUserID(43)
	if err != nil {
		t.Fatalf("读取 bob 绑定失败: %v", err)
	}
	if aliceBinding.LocalUserID == bobBinding.LocalUserID {
		t.Fatal("两个原站账号绑定到了同一本地用户")
	}
	if countRows(t, "users") != 2 || countRows(t, "utoken_bindings") != 2 {
		t.Fatal("应恰好存在两个本地用户与两条绑定")
	}
}

// ---------- 原站不可用 ----------

func TestLoginFailsWhenUpstreamUnavailable(t *testing.T) {
	resetAuthState(t)
	// 先启动一个原站再立刻关闭，确保端口不可达。
	closed := newFakeUpstream(t, map[string]fakeUpstreamUser{})
	url := closed.URL
	closed.Close()
	common.UtokenBaseURL = url
	r := newAuthEngine()

	w, resp := doLogin(t, r, "alice", "pw")
	if resp.Success {
		t.Fatal("原站不可用时不得登录成功")
	}
	if !strings.Contains(resp.Message, "不可用") {
		t.Fatalf("应明确提示原站不可用，实际: %s", resp.Message)
	}
	if whoami(t, r, w.Result().Cookies()) != 0 {
		t.Fatal("原站不可用时不得建立会话")
	}
	if countRows(t, "users") != 0 || countRows(t, "utoken_bindings") != 0 {
		t.Fatal("原站不可用时不得在本地落库")
	}
}

func TestLoginFailsWhenUtokenBaseURLNotConfigured(t *testing.T) {
	resetAuthState(t)
	common.UtokenBaseURL = ""
	r := newAuthEngine()

	w, resp := doLogin(t, r, "alice", "pw")
	if resp.Success {
		t.Fatal("未配置 UTOKEN_BASE_URL 时不得登录成功")
	}
	if !strings.Contains(resp.Message, "UTOKEN_BASE_URL") {
		t.Fatalf("应提示缺少配置，实际: %s", resp.Message)
	}
	if whoami(t, r, w.Result().Cookies()) != 0 {
		t.Fatal("不得建立会话")
	}
}

// ---------- 两步验证不得被误判为成功 ----------

func TestLoginRejectsPendingTwoFactor(t *testing.T) {
	resetAuthState(t)
	upstream := newFakeUpstream(t, map[string]fakeUpstreamUser{
		"alice": {ID: 42, Password: "pw", Status: common.UserStatusEnabled, Require2FA: true},
	})
	common.UtokenBaseURL = upstream.URL
	r := newAuthEngine()

	w, resp := doLogin(t, r, "alice", "pw")
	if resp.Success {
		t.Fatal("原站返回待两步验证时不得视为登录成功")
	}
	if whoami(t, r, w.Result().Cookies()) != 0 {
		t.Fatal("不得建立会话")
	}
	if countRows(t, "users") != 0 {
		t.Fatal("不得在本地落库")
	}
}

// ---------- 不得把账号密码转发给重定向目标 ----------

func TestLoginDoesNotFollowRedirect(t *testing.T) {
	resetAuthState(t)
	var redirectedHits int
	var mu sync.Mutex
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		redirectedHits++
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(evil.Close)

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL+"/api/user/login", http.StatusFound)
	}))
	t.Cleanup(redirector.Close)

	common.UtokenBaseURL = redirector.URL
	r := newAuthEngine()

	_, resp := doLogin(t, r, "alice", "pw")
	if resp.Success {
		t.Fatal("原站重定向不得被当作登录成功")
	}
	mu.Lock()
	hits := redirectedHits
	mu.Unlock()
	if hits != 0 {
		t.Fatalf("账号密码不得被转发到重定向目标，实际命中 %d 次", hits)
	}
}

// ---------- 本地注册永久关闭 ----------

func TestRegisterIsDisabled(t *testing.T) {
	resetAuthState(t)
	r := newAuthEngine()

	body, _ := json.Marshal(map[string]string{"username": "newuser", "password": "password123"})
	req := httptest.NewRequest(http.MethodPost, "/api/user/register", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	var resp loginResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析注册响应失败: %v", err)
	}
	if resp.Success {
		t.Fatal("本地注册必须被拒绝")
	}
	if countRows(t, "users") != 0 {
		t.Fatal("注册请求不得创建任何本地账号")
	}
}

// ---------- 不保存原站密码 ----------

func TestLoginDoesNotStoreUpstreamPassword(t *testing.T) {
	resetAuthState(t)
	const upstreamPassword = "upstream-super-secret"
	upstream := newFakeUpstream(t, map[string]fakeUpstreamUser{
		"alice": {ID: 42, Password: upstreamPassword, Status: common.UserStatusEnabled},
	})
	common.UtokenBaseURL = upstream.URL
	r := newAuthEngine()

	if _, resp := doLogin(t, r, "alice", upstreamPassword); !resp.Success {
		t.Fatalf("登录应成功: %s", resp.Message)
	}
	user, err := model.GetUserByUtokenUserID(42)
	if err != nil {
		t.Fatalf("读取本地用户失败: %v", err)
	}
	if strings.Contains(user.Password, upstreamPassword) {
		t.Fatal("本地不得保存原站密码明文")
	}
	if common.ValidatePasswordAndHash(upstreamPassword, user.Password) {
		t.Fatal("本地不得保存原站密码的哈希")
	}
}
