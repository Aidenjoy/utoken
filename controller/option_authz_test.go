package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestOptionSectionsForKey(t *testing.T) {
	tests := []struct {
		name     string
		key      string
		expected []authz.Permission
	}{
		{name: "exact billing key", key: "ModelRatio", expected: []authz.Permission{authz.SettingsBilling}},
		{name: "exact shared key", key: "ServerAddress", expected: []authz.Permission{authz.SettingsSite, authz.SettingsAuth}},
		{name: "site prefix", key: "theme.default", expected: []authz.Permission{authz.SettingsSite}},
		{name: "models prefix", key: "channel_affinity_setting.enabled", expected: []authz.Permission{authz.SettingsModels}},
		{name: "exact key beats namespace fallback", key: "general_setting.docs_link", expected: []authz.Permission{authz.SettingsBilling}},
		{name: "drain toggle belongs to models", key: "general_setting.stream_drain_on_client_gone_enabled", expected: []authz.Permission{authz.SettingsModels}},
		{name: "drain cap belongs to models", key: "general_setting.stream_drain_on_client_gone_max_seconds", expected: []authz.Permission{authz.SettingsModels}},
		{name: "site discount keys shared with dedicated menu", key: "billing_setting.public_discount", expected: []authz.Permission{authz.SettingsBilling, authz.MenuSiteDiscount}},
		{name: "public model discounts shared with dedicated menu", key: "billing_setting.public_model_discounts", expected: []authz.Permission{authz.SettingsBilling, authz.MenuSiteDiscount}},
		{name: "other billing namespace keys stay settings-only", key: "billing_setting.future_key", expected: []authz.Permission{authz.SettingsBilling}},
		{name: "billing report enabled belongs to billing settings", key: "billing_report_setting.enabled", expected: []authz.Permission{authz.SettingsBilling}},
		{name: "billing report recipients belongs to billing settings", key: "billing_report_setting.recipients", expected: []authz.Permission{authz.SettingsBilling}},
		{name: "billing report send day belongs to billing settings", key: "billing_report_setting.send_day", expected: []authz.Permission{authz.SettingsBilling}},
		{name: "billing report timezone belongs to billing settings", key: "billing_report_setting.timezone", expected: []authz.Permission{authz.SettingsBilling}},
		{name: "unknown key is root only", key: "FutureSecretSetting", expected: nil},
		{name: "unclassified general setting is root only", key: "general_setting.future", expected: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, optionSectionsForKey(tt.key))
		})
	}
}

func TestOptionKeyAllowedUsesGrantedSettingsSections(t *testing.T) {
	granted := map[string]bool{authz.ActionSettingsBilling: true}

	assert.True(t, optionKeyAllowed("ModelRatio", granted))
	assert.True(t, optionKeyAllowed("payment_setting.compliance_confirmed", granted))
	assert.True(t, optionKeyAllowed("billing_report_setting.recipients", granted))
	assert.True(t, optionKeyAllowed("billing_report_setting.enabled", granted))
	assert.False(t, optionKeyAllowed("SystemName", granted))
	assert.False(t, optionKeyAllowed("ServerAddress", granted))
	assert.False(t, optionKeyAllowed("FutureSecretSetting", granted))

	granted[authz.ActionSettingsAuth] = true
	assert.True(t, optionKeyAllowed("ServerAddress", granted))
}

func TestGetOptionsScopesNonRootToGrantedSettings(t *testing.T) {
	setupOptionAuthzTest(t)
	gin.SetMode(gin.TestMode)

	common.OptionMapRWMutex.Lock()
	original := common.OptionMap
	common.OptionMap = map[string]string{
		"ModelRatio":       "{}",
		"QuotaForNewUser":  "100",
		"SystemName":       "Example",
		"StripeApiSecret":  "sk_live_secret",
		"FutureRootOption": "root-only",
	}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap = original
		common.OptionMapRWMutex.Unlock()
	})

	require.NoError(t, authz.SetUserPermissions(42, authz.PermissionsMap{
		authz.ResourceSettings: {authz.ActionSettingsBilling: true},
	}))

	readKeys := func(userID int, role int) map[string]bool {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/option/", nil)
		ctx.Set("id", userID)
		ctx.Set("role", role)

		GetOptions(ctx)

		require.Equal(t, http.StatusOK, recorder.Code)
		var response struct {
			Success bool `json:"success"`
			Data    []struct {
				Key string `json:"key"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
		require.True(t, response.Success)
		keys := make(map[string]bool, len(response.Data))
		for _, option := range response.Data {
			keys[option.Key] = true
		}
		return keys
	}

	t.Run("billing admin sees only granted billing keys", func(t *testing.T) {
		keys := readKeys(42, common.RoleAdminUser)
		assert.True(t, keys["ModelRatio"])
		assert.True(t, keys["QuotaForNewUser"])
		assert.True(t, keys["CompletionRatioMeta"])
		assert.False(t, keys["SystemName"])
		assert.False(t, keys["FutureRootOption"])
		assert.False(t, keys["StripeApiSecret"])
	})

	t.Run("root sees all non-sensitive keys", func(t *testing.T) {
		keys := readKeys(1, common.RoleRootUser)
		assert.True(t, keys["ModelRatio"])
		assert.True(t, keys["QuotaForNewUser"])
		assert.True(t, keys["SystemName"])
		assert.True(t, keys["FutureRootOption"])
		assert.False(t, keys["StripeApiSecret"])
	})
}

func TestUpdateOptionRejectsNonRootOutsideGrantedSettings(t *testing.T) {
	setupOptionAuthzTest(t)
	gin.SetMode(gin.TestMode)
	require.NoError(t, authz.SetUserPermissions(42, authz.PermissionsMap{
		authz.ResourceSettings: {authz.ActionSettingsBilling: true},
	}))

	for _, key := range []string{"SystemName", "FutureRootOption"} {
		t.Run(key, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(
				http.MethodPut,
				"/api/option/",
				bytes.NewBufferString(`{"key":`+`"`+key+`"`+`,"value":"changed"}`),
			)
			ctx.Request.Header.Set("Content-Type", "application/json")
			ctx.Set("id", 42)
			ctx.Set("role", common.RoleAdminUser)

			UpdateOption(ctx)

			require.Equal(t, http.StatusOK, recorder.Code)
			var response struct {
				Success bool `json:"success"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			assert.False(t, response.Success)
		})
	}
}

// TestSiteDiscountMenuPermissionScopesOptionKeys 锁定网站折扣独立菜单权限的键边界：
// 仅放行两个公开折扣键，不随菜单授权放开整个计费分区（支付网关等仍归 SettingsBilling）；
// 新权限默认不授予管理员角色，老的计费设置授权继续放行这两个键。
func TestSiteDiscountMenuPermissionScopesOptionKeys(t *testing.T) {
	setupOptionAuthzTest(t)
	gin.SetMode(gin.TestMode)

	// 新菜单权限默认未授权：管理员基线不含 site_discount。
	assert.False(t, authz.Can(42, common.RoleAdminUser, authz.MenuSiteDiscount))

	menuOnly := map[string]bool{authz.ActionMenuSiteDiscount: true}
	assert.True(t, optionKeyAllowed("billing_setting.public_discount", menuOnly))
	assert.True(t, optionKeyAllowed("billing_setting.public_model_discounts", menuOnly))
	for _, key := range []string{
		"ModelRatio",
		"QuotaForNewUser",
		"payment_setting.compliance_confirmed",
		"billing_setting.future_key",
		"SystemName",
		"FutureRootOption",
	} {
		assert.False(t, optionKeyAllowed(key, menuOnly), key)
	}

	// 老授权兼容：仅持计费设置分区权限仍能读写公开折扣键。
	billingOnly := map[string]bool{authz.ActionSettingsBilling: true}
	assert.True(t, optionKeyAllowed("billing_setting.public_discount", billingOnly))
	assert.True(t, optionKeyAllowed("billing_setting.public_model_discounts", billingOnly))

	// 端到端读口径：仅授网站折扣菜单权限的管理员只读到两个公开折扣键。
	common.OptionMapRWMutex.Lock()
	original := common.OptionMap
	common.OptionMap = map[string]string{
		"billing_setting.public_discount":        "0.9",
		"billing_setting.public_model_discounts": "{}",
		"ModelRatio":                             "{}",
		"SystemName":                             "Example",
	}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap = original
		common.OptionMapRWMutex.Unlock()
	})

	require.NoError(t, authz.SetUserPermissions(42, authz.PermissionsMap{
		authz.ResourceMenu: {authz.ActionMenuSiteDiscount: true},
	}))

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/option/", nil)
	ctx.Set("id", 42)
	ctx.Set("role", common.RoleAdminUser)
	GetOptions(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)
	var response struct {
		Success bool `json:"success"`
		Data    []struct {
			Key string `json:"key"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success)
	keys := make(map[string]bool, len(response.Data))
	for _, option := range response.Data {
		keys[option.Key] = true
	}
	assert.True(t, keys["billing_setting.public_discount"])
	assert.True(t, keys["billing_setting.public_model_discounts"])
	assert.False(t, keys["ModelRatio"])
	assert.False(t, keys["SystemName"])
	assert.False(t, keys["CompletionRatioMeta"])

	// 写口径：同一授权下改计费定价键仍被拒绝（越权防护不因新菜单权限放宽）。
	recorder = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(
		http.MethodPut,
		"/api/option/",
		bytes.NewBufferString(`{"key":"ModelRatio","value":"changed"}`),
	)
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Set("id", 42)
	ctx.Set("role", common.RoleAdminUser)
	UpdateOption(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)
	var writeResponse struct {
		Success bool `json:"success"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &writeResponse))
	assert.False(t, writeResponse.Success)
}

func setupOptionAuthzTest(t *testing.T) {
	t.Helper()
	wasMaster := common.IsMasterNode
	common.IsMasterNode = true
	t.Cleanup(func() {
		common.IsMasterNode = wasMaster
	})
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.CasbinRule{}, &model.AuthzRole{}))
	require.NoError(t, authz.Init(db))
}
