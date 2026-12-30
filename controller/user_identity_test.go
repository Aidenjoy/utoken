package controller

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// setupUserIdentityFixture 提供独立 sqlite 库与身份打标路由，操作者角色通过返回的指针切换
// （模拟 AdminAuth 写入的 role 上下文）。
func setupUserIdentityFixture(t *testing.T) (*gorm.DB, *gin.Engine, *int) {
	t.Helper()
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldMainType, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "user_identity.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled = false
	common.BatchUpdateEnabled = false
	model.InitCol()
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.SetDatabaseTypes(oldMainType, oldLogType)
		_ = sqlDB.Close()
	})
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Log{}))
	require.NoError(t, i18n.Init())

	opRole := common.RoleRootUser
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("id", 900)
		c.Set("username", "identity-operator")
		c.Set("role", opRole)
		c.Next()
	})
	router.PUT("/users/identity_tag", UpdateUsersIdentityTag)
	return db, router, &opRole
}

func putIdentityTag(t *testing.T, router *gin.Engine, userIds []int, tag string) bool {
	t.Helper()
	body, err := common.Marshal(map[string]interface{}{
		"user_ids":     userIds,
		"identity_tag": tag,
	})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPut, "/users/identity_tag", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	require.Equal(t, http.StatusOK, recorder.Code)

	var resp struct {
		Success bool `json:"success"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &resp))
	return resp.Success
}

func identityTagsById(t *testing.T, db *gorm.DB, userIds []int) map[int]string {
	t.Helper()
	var users []model.User
	require.NoError(t, db.Unscoped().Where("id IN ?", userIds).Find(&users).Error)
	tags := make(map[int]string, len(users))
	for _, user := range users {
		tags[user.Id] = user.IdentityTag
	}
	return tags
}

// 软删除账号的测试额度同样计入资金看板（GetAllUserWalletPools 走 Unscoped），
// 因此打标必须能覆盖已删用户：否则离职员工的额度会永远落在「未分类」，成本口径就废了。
func TestUpdateUsersIdentityTagCoversSoftDeletedUsers(t *testing.T) {
	db, router, _ := setupUserIdentityFixture(t)
	require.NoError(t, db.Create(&model.User{
		Id: 9031, Username: "identity-alive", AffCode: "identity-alive",
	}).Error)
	gone := &model.User{Id: 9032, Username: "identity-gone", AffCode: "identity-gone"}
	require.NoError(t, db.Create(gone).Error)
	require.NoError(t, db.Delete(gone).Error)

	assert.True(t, putIdentityTag(t, router, []int{9031, 9032}, model.IdentityTagEmployee))
	assert.Equal(t, map[int]string{
		9031: model.IdentityTagEmployee,
		9032: model.IdentityTagEmployee,
	}, identityTagsById(t, db, []int{9031, 9032}))

	// 空串取消分类，同样必须落到软删除行。
	assert.True(t, putIdentityTag(t, router, []int{9032}, ""))
	assert.Equal(t, map[int]string{
		9031: model.IdentityTagEmployee,
		9032: "",
	}, identityTagsById(t, db, []int{9031, 9032}))
}

// 写入必须整批校验：未登记标签、任一用户不存在、空批次一律拒绝且不落库；
// 操作者只能给角色低于自己的用户打标。
func TestUpdateUsersIdentityTagRejectsInvalidRequests(t *testing.T) {
	db, router, opRole := setupUserIdentityFixture(t)
	require.NoError(t, db.Create(&model.User{
		Id: 9033, Username: "identity-user", AffCode: "identity-user", Role: common.RoleCommonUser,
	}).Error)
	require.NoError(t, db.Create(&model.User{
		Id: 9034, Username: "identity-root", AffCode: "identity-root", Role: common.RoleRootUser,
	}).Error)

	assert.False(t, putIdentityTag(t, router, []int{9033}, "vip"), "未登记的标签")
	assert.False(t, putIdentityTag(t, router, []int{9033, 9999}, model.IdentityTagTester), "任一用户不存在则整批拒绝")
	assert.False(t, putIdentityTag(t, router, []int{}, model.IdentityTagTester), "空批次")
	assert.Equal(t, map[int]string{9033: "", 9034: ""}, identityTagsById(t, db, []int{9033, 9034}))

	*opRole = common.RoleAdminUser
	assert.False(t, putIdentityTag(t, router, []int{9034}, model.IdentityTagEmployee), "不能给更高角色打标")
	assert.True(t, putIdentityTag(t, router, []int{9033}, model.IdentityTagTester))
	assert.Equal(t, map[int]string{
		9033: model.IdentityTagTester,
		9034: "",
	}, identityTagsById(t, db, []int{9033, 9034}))
}
