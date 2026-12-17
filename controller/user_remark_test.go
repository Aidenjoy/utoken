package controller

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// setupUserRemarkFixture 提供独立 sqlite 库与用户管理路由，操作者角色通过
// 返回的指针切换（模拟 AdminAuth/RootAuth 写入的 role 上下文）。
func setupUserRemarkFixture(t *testing.T) (*gorm.DB, *gin.Engine, *int, *service.AuthIdentity) {
	t.Helper()
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldMainType, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
	oldSecret := common.SessionSecret
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "user_remark.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled = false
	common.BatchUpdateEnabled = false
	common.SessionSecret = "user-remark-test-secret"
	model.InitCol()
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.SetDatabaseTypes(oldMainType, oldLogType)
		common.SessionSecret = oldSecret
		_ = sqlDB.Close()
	})
	require.NoError(t, db.AutoMigrate(
		&model.User{}, &model.Organization{}, &model.OrgMember{}, &model.Agent{},
		&model.Coupon{}, &model.CouponPreConsumeRecord{}, &model.Log{}, &model.CasbinRule{}, &model.AuthzRole{},
		// The merged dashboard session table is read whenever an authenticated
		// management request records its audit row.
		&model.UserSession{}, &model.AuditLog{},
		// Step-up security proofs live in auth_flows, and issuing one reads the
		// operator's second-factor inventory.
		&model.AuthFlow{}, &model.TwoFA{}, &model.PasskeyCredential{},
	))
	wasMaster := common.IsMasterNode
	common.IsMasterNode = true
	t.Cleanup(func() { common.IsMasterNode = wasMaster })
	require.NoError(t, authz.Init(db))

	// Risky user-management writes demand a step-up proof, and a proof can only
	// be issued by and consumed against a real dashboard session. The identity
	// starts empty so the read-only cases keep their current plain operator
	// context; signIntoUserRemarkFixture fills it for the cases that need it.
	identity := &service.AuthIdentity{}
	opRole := common.RoleRootUser
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("id", 900)
		c.Set("username", "remark-operator")
		c.Set("role", opRole)
		c.Set("session_id", identity.SessionID)
		c.Set("auth_version", identity.UserAuthVersion)
		c.Set("session_version", identity.SessionVersion)
		c.Next()
	})
	router.GET("/users", GetAllUsers)
	router.GET("/users/search", SearchUsers)
	router.GET("/users/:id", GetUser)
	router.PUT("/users", UpdateUser)
	return db, router, &opRole, identity
}

// signIntoUserRemarkFixture creates the operator account and installs a
// dashboard session, returning the identity a step-up proof can be issued for.
func signIntoUserRemarkFixture(t *testing.T, db *gorm.DB, identity *service.AuthIdentity) {
	t.Helper()
	require.NoError(t, db.Create(&model.User{
		Id: 900, Username: "remark-operator", DisplayName: "remark-operator",
		Password: "operator-password-hash", Status: common.UserStatusEnabled,
		Role: common.RoleRootUser, Group: "default", AuthVersion: 1, AffCode: "remark-operator-aff",
	}).Error)
	require.NoError(t, model.PublishUserAuthCache(900))
	bundle, err := service.CreateLoginSession(900, "password", "127.0.0.1", "user-remark-test")
	require.NoError(t, err)
	parsed, err := service.ParseAccessToken(bundle.AccessToken)
	require.NoError(t, err)
	*identity = parsed
}

func seedRemarkTarget(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Create(&model.User{
		Id: 1, Username: "remark-target", DisplayName: "remark-target",
		Password: "password123", Status: common.UserStatusEnabled, Remark: "老客户-张三",
	}).Error)
}

func remarkTargetRemark(t *testing.T, db *gorm.DB) string {
	t.Helper()
	var user model.User
	require.NoError(t, db.First(&user, 1).Error)
	return user.Remark
}

// TestUserRemarkVisibleToAdmins 锁定备注的管理端可见性：用户列表、搜索与
// 详情三个接口向管理员和超级管理员下发 remark。
func TestUserRemarkVisibleToAdmins(t *testing.T) {
	db, router, opRole, _ := setupUserRemarkFixture(t)
	seedRemarkTarget(t, db)

	type userListData struct {
		Items []model.User `json:"items"`
	}
	type listResp struct {
		Success bool         `json:"success"`
		Data    userListData `json:"data"`
	}
	type detailResp struct {
		Success bool       `json:"success"`
		Data    model.User `json:"data"`
	}

	doGet := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		return w
	}

	for _, role := range []int{common.RoleRootUser, common.RoleAdminUser} {
		*opRole = role
		var list listResp
		require.NoError(t, common.Unmarshal(doGet("/users").Body.Bytes(), &list))
		require.True(t, list.Success)
		require.Len(t, list.Data.Items, 1)
		assert.Equal(t, "老客户-张三", list.Data.Items[0].Remark)

		var search listResp
		require.NoError(t, common.Unmarshal(doGet("/users/search?keyword=remark-target").Body.Bytes(), &search))
		require.True(t, search.Success)
		require.Len(t, search.Data.Items, 1)
		assert.Equal(t, "老客户-张三", search.Data.Items[0].Remark)

		var detail detailResp
		require.NoError(t, common.Unmarshal(doGet("/users/1").Body.Bytes(), &detail))
		require.True(t, detail.Success)
		assert.Equal(t, "老客户-张三", detail.Data.Remark)
	}
}

// TestUpdateUserRemarkByAdmins 锁定备注的写路径：管理员与超管都能通过
// 通用更新接口设置、修改和清空备注。
func TestUpdateUserRemarkByAdmins(t *testing.T) {
	db, router, opRole, _ := setupUserRemarkFixture(t)
	seedRemarkTarget(t, db)

	putUser := func(payload map[string]any) {
		t.Helper()
		body, err := common.Marshal(payload)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPut, "/users", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var resp struct {
			Success bool `json:"success"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &resp))
		require.True(t, resp.Success, w.Body.String())
	}

	*opRole = common.RoleAdminUser
	putUser(map[string]any{"id": 1, "username": "remark-target", "remark": "管理员改的备注"})
	assert.Equal(t, "管理员改的备注", remarkTargetRemark(t, db))

	*opRole = common.RoleRootUser
	putUser(map[string]any{"id": 1, "username": "remark-target", "remark": "新备注"})
	assert.Equal(t, "新备注", remarkTargetRemark(t, db))

	putUser(map[string]any{"id": 1, "username": "remark-target", "remark": ""})
	assert.Empty(t, remarkTargetRemark(t, db))
}

// TestGetSelfHidesRemark 锁定备注对本人不可见：/api/user/self 的响应
// 不得携带 remark 字段，即使库里已写了备注。
func TestGetSelfHidesRemark(t *testing.T) {
	db, _, _, _ := setupUserRemarkFixture(t)
	seedRemarkTarget(t, db)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("id", 1)
		c.Set("username", "remark-target")
		c.Set("role", common.RoleCommonUser)
		c.Next()
	})
	router.GET("/self", GetSelf)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/self", nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp struct {
		Success bool           `json:"success"`
		Data    map[string]any `json:"data"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &resp))
	require.True(t, resp.Success)
	_, hasRemark := resp.Data["remark"]
	assert.False(t, hasRemark, "self response must not expose admin remark")
}
