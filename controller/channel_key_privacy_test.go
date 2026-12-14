package controller

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// setupChannelKeyPrivacyFixture 提供独立 sqlite 库与渠道管理路由，操作者角色
// 通过返回的指针切换（模拟 AdminAuth/RootAuth 写入的 role 上下文）。
func setupChannelKeyPrivacyFixture(t *testing.T) (*gorm.DB, *gin.Engine, *int) {
	t.Helper()
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldMainType, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "channel_key.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled = false
	common.BatchUpdateEnabled = false
	common.MemoryCacheEnabled = false
	model.InitCol()
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.SetDatabaseTypes(oldMainType, oldLogType)
		_ = sqlDB.Close()
	})
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Ability{}, &model.Log{}, &model.User{}))

	opRole := common.RoleRootUser
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("id", 900)
		c.Set("role", opRole)
		c.Next()
	})
	router.GET("/channel/:id", GetChannel)
	router.POST("/channel/:id/key", GetChannelKey)
	router.PUT("/channel", UpdateChannel)
	router.GET("/channel/search", SearchChannels)
	router.POST("/channel/multi_key/manage", ManageMultiKeys)
	return db, router, &opRole
}

func seedKeyPrivacyChannel(t *testing.T, db *gorm.DB, key string, info model.ChannelInfo) {
	t.Helper()
	require.NoError(t, db.Create(&model.Channel{
		Id:          1,
		Type:        1,
		Status:      common.ChannelStatusEnabled,
		Name:        "upstream",
		Key:         key,
		Models:      "gpt-4o",
		Group:       "default",
		Tag:         common.GetPointer("tag-a"),
		ChannelInfo: info,
	}).Error)
}

func storedChannelKey(t *testing.T, db *gorm.DB) string {
	t.Helper()
	var channel model.Channel
	require.NoError(t, db.First(&channel, 1).Error)
	return channel.Key
}

func doKeyPrivacyRequest(t *testing.T, router *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	return w
}

type keyPrivacyChannelResp struct {
	Success bool          `json:"success"`
	Data    model.Channel `json:"data"`
}

// TestGetChannelKeyVisibilityByRole 锁定渠道详情契约：完整密钥仅超级管理员
// 可见，普通管理员拿到的 key 恒为空。
func TestGetChannelKeyVisibilityByRole(t *testing.T) {
	db, router, opRole := setupChannelKeyPrivacyFixture(t)
	seedKeyPrivacyChannel(t, db, "sk-upstream-secret", model.ChannelInfo{})

	*opRole = common.RoleAdminUser
	var adminResp keyPrivacyChannelResp
	require.NoError(t, common.Unmarshal(doKeyPrivacyRequest(t, router, http.MethodGet, "/channel/1", "").Body.Bytes(), &adminResp))
	require.True(t, adminResp.Success)
	assert.Empty(t, adminResp.Data.Key)
	assert.Equal(t, "upstream", adminResp.Data.Name)

	*opRole = common.RoleRootUser
	var rootResp keyPrivacyChannelResp
	require.NoError(t, common.Unmarshal(doKeyPrivacyRequest(t, router, http.MethodGet, "/channel/1", "").Body.Bytes(), &rootResp))
	require.True(t, rootResp.Success)
	assert.Equal(t, "sk-upstream-secret", rootResp.Data.Key)
}

// TestGetChannelKeyRejectsNonRoot 锁定专用密钥查看接口仅超级管理员可用。
func TestGetChannelKeyRejectsNonRoot(t *testing.T) {
	db, router, opRole := setupChannelKeyPrivacyFixture(t)
	seedKeyPrivacyChannel(t, db, "sk-upstream-secret", model.ChannelInfo{})

	type keyResp struct {
		Success bool `json:"success"`
		Data    struct {
			Key string `json:"key"`
		} `json:"data"`
	}

	*opRole = common.RoleAdminUser
	var adminResp keyResp
	require.NoError(t, common.Unmarshal(doKeyPrivacyRequest(t, router, http.MethodPost, "/channel/1/key", "").Body.Bytes(), &adminResp))
	assert.False(t, adminResp.Success)
	assert.Empty(t, adminResp.Data.Key)

	*opRole = common.RoleRootUser
	var rootResp keyResp
	require.NoError(t, common.Unmarshal(doKeyPrivacyRequest(t, router, http.MethodPost, "/channel/1/key", "").Body.Bytes(), &rootResp))
	require.True(t, rootResp.Success)
	assert.Equal(t, "sk-upstream-secret", rootResp.Data.Key)
}

// TestUpdateChannelKeyWriteRootOnly 锁定密钥回写契约：普通管理员带非空 key
// 的更新被拒绝且库中密钥不变；不带 key 的其它字段编辑不受影响。
func TestUpdateChannelKeyWriteRootOnly(t *testing.T) {
	db, router, opRole := setupChannelKeyPrivacyFixture(t)
	seedKeyPrivacyChannel(t, db, "sk-upstream-secret", model.ChannelInfo{})
	originalKey := storedChannelKey(t, db)

	type updateResp struct {
		Success bool `json:"success"`
	}

	*opRole = common.RoleAdminUser
	var rejected updateResp
	require.NoError(t, common.Unmarshal(doKeyPrivacyRequest(t, router, http.MethodPut, "/channel", `{"id":1,"key":"sk-attacker"}`).Body.Bytes(), &rejected))
	assert.False(t, rejected.Success)
	assert.Equal(t, originalKey, storedChannelKey(t, db))

	var edited updateResp
	require.NoError(t, common.Unmarshal(doKeyPrivacyRequest(t, router, http.MethodPut, "/channel", `{"id":1,"name":"renamed"}`).Body.Bytes(), &edited))
	require.True(t, edited.Success)
	assert.Equal(t, originalKey, storedChannelKey(t, db))
	var channel model.Channel
	require.NoError(t, db.First(&channel, 1).Error)
	assert.Equal(t, "renamed", channel.Name)

	*opRole = common.RoleRootUser
	var rootUpdate updateResp
	require.NoError(t, common.Unmarshal(doKeyPrivacyRequest(t, router, http.MethodPut, "/channel", `{"id":1,"key":"sk-rotated"}`).Body.Bytes(), &rootUpdate))
	require.True(t, rootUpdate.Success)
	assert.Equal(t, "sk-rotated", storedChannelKey(t, db))
}

// TestSearchChannelsKeyProbeRootOnly 锁定搜索契约：按完整密钥精确搜索仅超级
// 管理员可用，普通管理员无法用搜索接口探测密钥（含标签模式）。
func TestSearchChannelsKeyProbeRootOnly(t *testing.T) {
	db, router, opRole := setupChannelKeyPrivacyFixture(t)
	seedKeyPrivacyChannel(t, db, "sk-upstream-secret", model.ChannelInfo{})

	type searchResp struct {
		Success bool `json:"success"`
		Data    struct {
			Total int `json:"total"`
		} `json:"data"`
	}

	for _, path := range []string{
		"/channel/search?keyword=sk-upstream-secret",
		"/channel/search?keyword=sk-upstream-secret&tag_mode=true",
	} {
		*opRole = common.RoleAdminUser
		var adminResp searchResp
		require.NoError(t, common.Unmarshal(doKeyPrivacyRequest(t, router, http.MethodGet, path, "").Body.Bytes(), &adminResp))
		require.True(t, adminResp.Success)
		assert.Zero(t, adminResp.Data.Total, path)

		*opRole = common.RoleRootUser
		var rootResp searchResp
		require.NoError(t, common.Unmarshal(doKeyPrivacyRequest(t, router, http.MethodGet, path, "").Body.Bytes(), &rootResp))
		require.True(t, rootResp.Success)
		assert.Equal(t, 1, rootResp.Data.Total, path)
	}
}

// TestManageMultiKeysRootOnlyContentWrites 锁定多密钥管理契约：删除密钥（改写
// 密钥内容）仅超级管理员可操作，密钥片段预览仅超级管理员可见；启停仅变更状态，
// 普通管理员保留。
func TestManageMultiKeysRootOnlyContentWrites(t *testing.T) {
	db, router, opRole := setupChannelKeyPrivacyFixture(t)
	seedKeyPrivacyChannel(t, db, "sk-upstream-secret\nsk-upstream-second", model.ChannelInfo{IsMultiKey: true, MultiKeySize: 2})
	originalKey := storedChannelKey(t, db)

	type multiKeyResp struct {
		Success bool                 `json:"success"`
		Data    MultiKeyStatusResponse `json:"data"`
	}

	*opRole = common.RoleAdminUser
	var adminStatus multiKeyResp
	require.NoError(t, common.Unmarshal(doKeyPrivacyRequest(t, router, http.MethodPost, "/channel/multi_key/manage", `{"channel_id":1,"action":"get_key_status"}`).Body.Bytes(), &adminStatus))
	require.True(t, adminStatus.Success)
	require.Len(t, adminStatus.Data.Keys, 2)
	for _, key := range adminStatus.Data.Keys {
		assert.Empty(t, key.KeyPreview)
	}

	*opRole = common.RoleRootUser
	var rootStatus multiKeyResp
	require.NoError(t, common.Unmarshal(doKeyPrivacyRequest(t, router, http.MethodPost, "/channel/multi_key/manage", `{"channel_id":1,"action":"get_key_status"}`).Body.Bytes(), &rootStatus))
	require.True(t, rootStatus.Success)
	require.Len(t, rootStatus.Data.Keys, 2)
	for _, key := range rootStatus.Data.Keys {
		assert.NotEmpty(t, key.KeyPreview)
	}

	*opRole = common.RoleAdminUser
	for _, body := range []string{
		`{"channel_id":1,"action":"delete_key","key_index":0}`,
		`{"channel_id":1,"action":"delete_disabled_keys"}`,
	} {
		var rejected struct {
			Success bool `json:"success"`
		}
		require.NoError(t, common.Unmarshal(doKeyPrivacyRequest(t, router, http.MethodPost, "/channel/multi_key/manage", body).Body.Bytes(), &rejected))
		assert.False(t, rejected.Success, body)
		assert.Equal(t, originalKey, storedChannelKey(t, db))
	}

	var disabled struct {
		Success bool `json:"success"`
	}
	require.NoError(t, common.Unmarshal(doKeyPrivacyRequest(t, router, http.MethodPost, "/channel/multi_key/manage", `{"channel_id":1,"action":"disable_key","key_index":0}`).Body.Bytes(), &disabled))
	require.True(t, disabled.Success)
	assert.Equal(t, originalKey, storedChannelKey(t, db))
	var channel model.Channel
	require.NoError(t, db.First(&channel, 1).Error)
	assert.Equal(t, 2, channel.ChannelInfo.MultiKeyStatusList[0])

	*opRole = common.RoleRootUser
	var rootDelete struct {
		Success bool `json:"success"`
	}
	require.NoError(t, common.Unmarshal(doKeyPrivacyRequest(t, router, http.MethodPost, "/channel/multi_key/manage", `{"channel_id":1,"action":"delete_key","key_index":0}`).Body.Bytes(), &rootDelete))
	require.True(t, rootDelete.Success)
	assert.Equal(t, "sk-upstream-second", storedChannelKey(t, db))
	require.NoError(t, db.First(&channel, 1).Error)
	assert.Equal(t, 1, channel.ChannelInfo.MultiKeySize)
}