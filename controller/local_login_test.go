package controller

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
	if err = db.AutoMigrate(&model.User{}); err != nil {
		panic("failed to migrate: " + err.Error())
	}
	if err := i18n.Init(); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// TestLocalLogin 保留真实密码校验、用户隔离、重复登录、禁用和注册开关的原有 HTTP 约束。
func TestLocalLogin(t *testing.T) {
	oldSetup, oldLogin, oldRegister, oldPassword := constant.Setup, common.PasswordLoginEnabled, common.RegisterEnabled, common.PasswordRegisterEnabled
	t.Cleanup(func() {
		constant.Setup, common.PasswordLoginEnabled, common.RegisterEnabled, common.PasswordRegisterEnabled = oldSetup, oldLogin, oldRegister, oldPassword
	})
	constant.Setup, common.PasswordLoginEnabled, common.RegisterEnabled, common.PasswordRegisterEnabled = true, true, true, true
	r := gin.New()
	r.Use(sessions.Sessions("session", cookie.NewStore([]byte("creative-login-test-secret"))))
	r.POST("/login", Login)
	r.POST("/register", Register)
	r.GET("/self", middleware.UserAuth(), CreativeGetSelf)
	type response struct {
		Success bool
		Data    struct {
			ID, Role int
			Username string
		}
	}
	request := func(path, body string, cookie *http.Cookie) (*httptest.ResponseRecorder, response) {
		method := http.MethodPost
		if path == "/self" {
			method = http.MethodGet
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		var result response
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &result))
		return rec, result
	}
	const alice = `{"username":"Alice","password":"fixture-password"}`
	_, absent := request("/login", alice, nil)
	require.False(t, absent.Success)
	_, first := request("/register", alice, nil)
	require.True(t, first.Success)
	require.Positive(t, first.Data.ID)
	assert.Equal(t, common.RoleCommonUser, first.Data.Role)
	assert.Equal(t, "alice", first.Data.Username)
	rec, again := request("/login", alice, nil)
	require.True(t, again.Success)
	assert.Equal(t, first.Data.ID, again.Data.ID)
	require.NotEmpty(t, rec.Result().Cookies())
	session := rec.Result().Cookies()[0]
	_, other := request("/register", `{"username":"bob","password":"fixture-password"}`, nil)
	require.True(t, other.Success)
	assert.NotEqual(t, first.Data.ID, other.Data.ID)
	_, who := request("/self", "", session)
	assert.Equal(t, first.Data.ID, who.Data.ID)
	user, err := model.GetUserById(first.Data.ID, false)
	require.NoError(t, err)
	assert.NotContains(t, user.Password, "fixture-password")
	require.NoError(t, model.DB.Create(&model.User{Username: "legacy", Password: "!disabled"}).Error)
	for _, body := range []string{
		`{"username":"alice","password":"wrong-password"}`,
		`{"username":"alice","password":"fixture-password","provider":"utoken"}`,
		`{"username":"legacy","password":"fixture-password"}`,
	} {
		rec, rejected := request("/login", body, nil)
		assert.False(t, rejected.Success)
		assert.Empty(t, rec.Result().Cookies())
	}
	require.NoError(t, model.DB.Model(user).Update("status", 2).Error)
	_, disabled := request("/login", alice, nil)
	assert.False(t, disabled.Success)
	rec, _ = request("/self", "", session)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	common.RegisterEnabled = false
	_, blocked := request("/register", `{"username":"third","password":"fixture-password"}`, nil)
	assert.False(t, blocked.Success)
}
