package authz

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func newAuthzTestDB(t *testing.T) *gorm.DB {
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
	return db
}

func TestInitSeedsBuiltInRolesAndPoliciesOnce(t *testing.T) {
	db := newAuthzTestDB(t)

	require.NoError(t, Init(db))
	require.NoError(t, Init(db))

	var count int64
	require.NoError(t, db.Model(&model.CasbinRule{}).
		Where("ptype = ? AND v0 = ?", "p", RoleSubject(BuiltInRoleAdmin)).
		Count(&count).Error)
	assert.Equal(t, int64(len(PermissionsForRole(BuiltInRoleAdmin))), count)

	var roles []model.AuthzRole
	require.NoError(t, db.Order("sort asc").Find(&roles).Error)
	require.Len(t, roles, 2)
	assert.Equal(t, BuiltInRoleRoot, roles[0].Key)
	assert.Equal(t, BuiltInRoleAdmin, roles[1].Key)

	assert.True(t, Can(1, common.RoleRootUser, MenuSystemInfo))
	assert.True(t, Can(1, common.RoleRootUser, SettingsSite))
	assert.True(t, Can(2, common.RoleAdminUser, MenuChannels))
	assert.True(t, Can(2, common.RoleAdminUser, MenuSubscriptions))
	assert.False(t, Can(2, common.RoleAdminUser, MenuSystemInfo))
	// 网站折扣/模型信息/文件管理独立菜单权限默认不授予管理员，需超管逐项授权。
	assert.False(t, Can(2, common.RoleAdminUser, MenuSiteDiscount))
	assert.False(t, Can(2, common.RoleAdminUser, MenuModelInfo))
	assert.False(t, Can(2, common.RoleAdminUser, MenuReleaseFiles))
	assert.False(t, Can(2, common.RoleAdminUser, MenuColdStorage))
	assert.False(t, Can(2, common.RoleAdminUser, MenuOperationsUsers))
	for _, permission := range AllSettingsPermissions() {
		assert.False(t, Can(2, common.RoleAdminUser, permission))
	}
	assert.False(t, Can(3, common.RoleCommonUser, MenuChannels))
}

func TestCatalogMatchesAdministratorMenuOrder(t *testing.T) {
	// 目录还注册了 channel/audit/task_plugin 等细粒度 resource，供服务端鉴权与
	// 访问令牌 scope 使用；控制台权限编辑器只展示菜单与系统设置两组。
	catalog := Catalog()
	var menuResource, settingsResource *ResourceDefinition
	for i := range catalog {
		switch catalog[i].Resource {
		case ResourceMenu:
			menuResource = &catalog[i]
		case ResourceSettings:
			settingsResource = &catalog[i]
		}
	}
	require.NotNil(t, menuResource)
	require.NotNil(t, settingsResource)

	menuActions := make([]string, 0, len(menuResource.Actions))
	for _, action := range menuResource.Actions {
		menuActions = append(menuActions, action.Action)
	}
	assert.Equal(t, []string{
		ActionMenuChannels,
		ActionMenuAssetSync,
		ActionMenuModels,
		ActionMenuUsers,
		ActionMenuOrganizations,
		ActionMenuTokenRates,
		ActionMenuAgents,
		ActionMenuUserBilling,
		ActionMenuUsageLogs,
		ActionMenuTaskLogs,
		ActionMenuChannelBilling,
		ActionMenuSubscriptionBilling,
		ActionMenuUpstreamDiscounts,
		ActionMenuCostCalculator,
		ActionMenuOperationsWorkbench,
		ActionMenuOperationsUsers,
		ActionMenuRedemption,
		ActionMenuSubscriptions,
		ActionMenuCoupons,
		ActionMenuDiscountTemplates,
		ActionMenuSiteDiscount,
		ActionMenuModelInfo,
		ActionMenuReleaseFiles,
		ActionMenuColdStorage,
		ActionMenuSystemInfo,
	}, menuActions)

	settingsActions := make([]string, 0, len(settingsResource.Actions))
	for _, action := range settingsResource.Actions {
		settingsActions = append(settingsActions, action.Action)
	}
	assert.Equal(t, []string{
		ActionSettingsSite,
		ActionSettingsAuth,
		ActionSettingsBilling,
		ActionSettingsModels,
		ActionSettingsSecurity,
		ActionSettingsContent,
		ActionSettingsOperations,
	}, settingsActions)
}

func TestInitOnSlaveOnlyLoadsPolicies(t *testing.T) {
	wasMaster := common.IsMasterNode
	common.IsMasterNode = false
	t.Cleanup(func() {
		common.IsMasterNode = wasMaster
	})
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.CasbinRule{}, &model.AuthzRole{}))

	require.NoError(t, Init(db))

	var roleCount int64
	require.NoError(t, db.Model(&model.AuthzRole{}).Count(&roleCount).Error)
	assert.Zero(t, roleCount)
	var policyCount int64
	require.NoError(t, db.Model(&model.CasbinRule{}).Count(&policyCount).Error)
	assert.Zero(t, policyCount)
	assert.False(t, Can(2, common.RoleAdminUser, MenuChannels))
}

func TestLegacyScopedPoliciesDoNotExpandPermissions(t *testing.T) {
	for _, master := range []bool{true, false} {
		name := "master"
		if !master {
			name = "slave"
		}
		t.Run(name, func(t *testing.T) {
			db := newAuthzTestDB(t)
			common.IsMasterNode = master
			// 用菜单权限承载旧式带 scope 的策略：本分支的 migrateLegacyPolicies 会
			// 清空旧渠道细粒度策略，菜单策略则原样保留，正好验证「保留但不放权」。
			rules := []model.CasbinRule{
				{Ptype: "p", V0: "role:vendor", V1: ResourceMenu, V2: ActionMenuChannels, V3: "allow", V4: "own"},
				{Ptype: "p", V0: UserSubject(42), V1: ResourceMenu, V2: ActionMenuChannels, V3: "allow", V4: "own"},
				{Ptype: "p", V0: UserSubject(43), V1: ResourceMenu, V2: ActionMenuUsageLogs, V3: "allow", V4: "all"},
				{Ptype: "p", V0: UserSubject(44), V1: ResourceMenu, V2: ActionMenuSystemInfo, V3: "deny", V4: "all"},
				{Ptype: "p", V0: UserSubject(45), V1: ResourceMenu, V2: ActionMenuChannels},
				{Ptype: "p", V0: UserSubject(46), V1: ResourceMenu, V2: ActionMenuChannels, V3: "allow", V4: "unknown-scope"},
				{Ptype: "p", V0: UserSubject(47), V1: ResourceMenu, V2: ActionMenuChannels, V3: "allow", V5: "own"},
				{Ptype: "p", V0: UserSubject(48), V1: ResourceMenu, V2: ActionMenuChannels, V3: "allow", V4: "own"},
				{Ptype: "p", V0: UserSubject(48), V1: ResourceMenu, V2: ActionMenuChannels, V3: "allow", V4: "all"},
				{Ptype: "p", V0: RoleSubject(BuiltInRoleAdmin), V1: ResourceMenu, V2: ActionMenuUsers, V3: "allow", V4: "own"},
				{Ptype: "p", V0: UserSubject(50), V1: ResourceMenu, V2: ActionMenuUsageLogs, V3: "allow"},
				{Ptype: "g", V0: UserSubject(99), V1: RoleSubject(BuiltInRoleAdmin)},
			}
			require.NoError(t, db.Create(&rules).Error)
			ids := make([]uint, len(rules))
			for i := range rules {
				ids[i] = rules[i].Id
			}
			for range 2 {
				require.NoError(t, Init(db))
				require.NoError(t, ReloadPolicy())
				assert.False(t, Can(42, common.RoleAdminUser, MenuChannels), "own must not fall back to the admin allow baseline")
				assert.True(t, Can(43, common.RoleAdminUser, MenuUsageLogs))
				assert.False(t, Can(44, common.RoleAdminUser, MenuSystemInfo))
				assert.True(t, Can(45, common.RoleAdminUser, MenuChannels))
				for _, userID := range []int{46, 47, 48} {
					assert.False(t, Can(userID, common.RoleAdminUser, MenuChannels))
				}
				assert.False(t, Can(51, common.RoleAdminUser, MenuUsers), "reseed must not erase a scoped role restriction")
				assert.True(t, Can(50, common.RoleAdminUser, MenuUsageLogs))
				assert.False(t, Can(99, common.RoleCommonUser, MenuChannels))
				var stored []model.CasbinRule
				require.NoError(t, db.Where("id IN ?", ids).Order("id").Find(&stored).Error)
				assert.Equal(t, rules, stored, "legacy rows must remain available for administrator review")
			}
		})
	}
}

func TestSetUserPermissionsStoresOnlyOverrides(t *testing.T) {
	db := newAuthzTestDB(t)
	require.NoError(t, Init(db))

	require.NoError(t, SetUserPermissions(42, PermissionsMap{
		ResourceMenu: {
			ActionMenuChannels: false,
			ActionMenuUsers:    true,
			"unknown":          true,
		},
		ResourceSettings: {
			ActionSettingsBilling: true,
			"unknown":             true,
		},
		"unknown": {
			ActionMenuChannels: true,
		},
	}))

	assert.False(t, Can(42, common.RoleAdminUser, MenuChannels))
	assert.True(t, Can(42, common.RoleAdminUser, MenuUsers))
	assert.True(t, Can(42, common.RoleAdminUser, SettingsBilling))
	assert.Equal(t, PermissionsMap{
		ResourceMenu: {
			ActionMenuChannels: false,
		},
		ResourceSettings: {
			ActionSettingsBilling: true,
		},
	}, ExplicitUserOverrides(42))

	var userPolicyCount int64
	require.NoError(t, db.Model(&model.CasbinRule{}).Where("v0 = ?", UserSubject(42)).Count(&userPolicyCount).Error)
	assert.Equal(t, int64(2), userPolicyCount)

	require.NoError(t, SetUserPermissions(42, PermissionsMap{
		ResourceMenu:     {ActionMenuChannels: true},
		ResourceSettings: {ActionSettingsBilling: false},
	}))
	assert.True(t, Can(42, common.RoleAdminUser, MenuChannels))
	assert.False(t, Can(42, common.RoleAdminUser, SettingsBilling))
	assert.Empty(t, ExplicitUserOverrides(42))
}

func TestClearUserAuthorizationRemovesOverrides(t *testing.T) {
	db := newAuthzTestDB(t)
	require.NoError(t, Init(db))

	require.NoError(t, SetUserPermissions(90, PermissionsMap{
		ResourceMenu:     {ActionMenuUsers: false},
		ResourceSettings: {ActionSettingsSite: true},
	}))
	assert.False(t, Can(90, common.RoleAdminUser, MenuUsers))
	assert.True(t, Can(90, common.RoleAdminUser, SettingsSite))

	require.NoError(t, ClearUserAuthorization(90))

	assert.Empty(t, ExplicitUserOverrides(90))
	assert.True(t, Can(90, common.RoleAdminUser, MenuUsers))
	assert.False(t, Can(90, common.RoleAdminUser, SettingsSite))
	assert.False(t, Can(90, common.RoleCommonUser, MenuUsers))
}

func TestSetUserPermissionsInTxDoesNotMutateEnforcerBeforeReload(t *testing.T) {
	db := newAuthzTestDB(t)
	require.NoError(t, Init(db))

	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		return SetUserPermissionsInTx(tx, 42, PermissionsMap{
			ResourceMenu:     {ActionMenuChannels: false},
			ResourceSettings: {ActionSettingsBilling: true},
		})
	}))

	assert.True(t, Can(42, common.RoleAdminUser, MenuChannels))
	assert.False(t, Can(42, common.RoleAdminUser, SettingsBilling))
	require.NoError(t, ReloadPolicy())
	assert.False(t, Can(42, common.RoleAdminUser, MenuChannels))
	assert.True(t, Can(42, common.RoleAdminUser, SettingsBilling))
}

func TestSetUserPermissionsInTxRollbackLeavesNoPolicy(t *testing.T) {
	db := newAuthzTestDB(t)
	require.NoError(t, Init(db))

	tx := db.Begin()
	require.NoError(t, tx.Error)
	require.NoError(t, SetUserPermissionsInTx(tx, 43, PermissionsMap{
		ResourceMenu: {ActionMenuChannels: false},
	}))
	require.NoError(t, tx.Rollback().Error)
	require.NoError(t, ReloadPolicy())

	assert.True(t, Can(43, common.RoleAdminUser, MenuChannels))
	var count int64
	require.NoError(t, db.Model(&model.CasbinRule{}).Where("v0 = ?", UserSubject(43)).Count(&count).Error)
	assert.Zero(t, count)
}

func TestAdapterAddPolicyIsIdempotent(t *testing.T) {
	db := newAuthzTestDB(t)
	adapter := newGormAdapter(db)
	rule := []string{UserSubject(55), ResourceMenu, ActionMenuChannels, EffectAllow}

	require.NoError(t, adapter.AddPolicy("p", "p", rule))
	require.NoError(t, adapter.AddPolicy("p", "p", rule))

	var count int64
	require.NoError(t, db.Model(&model.CasbinRule{}).Where(
		"ptype = ? AND v0 = ? AND v1 = ? AND v2 = ? AND v3 = ?",
		"p",
		UserSubject(55),
		ResourceMenu,
		ActionMenuChannels,
		EffectAllow,
	).Count(&count).Error)
	assert.Equal(t, int64(1), count)
}

func TestCapabilitiesUseCatalogShape(t *testing.T) {
	db := newAuthzTestDB(t)
	require.NoError(t, Init(db))

	capabilities := Capabilities(7, common.RoleAdminUser)

	assert.True(t, capabilities[ResourceMenu][ActionMenuChannels])
	assert.True(t, capabilities[ResourceMenu][ActionMenuSubscriptions])
	assert.False(t, capabilities[ResourceMenu][ActionMenuSystemInfo])
	assert.False(t, capabilities[ResourceSettings][ActionSettingsBilling])
	assert.True(t, capabilities[ResourceChannel][ActionRead])
	assert.True(t, capabilities[ResourceChannel][ActionOperate])
	assert.True(t, capabilities[ResourceChannel][ActionWrite])
	// 渠道菜单按「整页授权」默认授予管理员敏感写入，超管可按用户撤销。
	assert.True(t, capabilities[ResourceChannel][ActionSensitiveWrite])
	assert.False(t, capabilities[ResourceChannel][ActionSecretView])
	assert.False(t, capabilities[ResourceTaskPlugin][ActionBind])
	assert.False(t, capabilities[ResourceAudit][ActionRead])
}

func TestInitMigratesLegacyPolicies(t *testing.T) {
	db := newAuthzTestDB(t)
	legacyRules := []model.CasbinRule{
		{Ptype: "p", V0: UserSubject(42), V1: "channel", V2: "write", V3: EffectAllow},
		{Ptype: "p", V0: UserSubject(42), V1: "billing", V2: "model_pricing", V3: EffectAllow},
		{Ptype: "p", V0: UserSubject(43), V1: "billing", V2: "model_pricing", V3: EffectDeny},
	}
	require.NoError(t, db.Create(&legacyRules).Error)

	require.NoError(t, Init(db))

	// 迁移删除用户级旧渠道覆盖、把 billing/model_pricing 改写为 settings/billing；
	// 角色基线随后由 seedDefaultPolicies 重建（role:admin 的 channel
	// read/operate/write/sensitive_write 是新模型的合法授权，见
	// TestCapabilitiesUseCatalogShape），不算旧权限残留。这里只统计应被清除的旧规则：
	// 用户级 channel 覆盖与任何 billing 规则。
	var legacyCount int64
	require.NoError(t, db.Model(&model.CasbinRule{}).
		Where("ptype = ? AND ((v1 = ? AND v0 LIKE ?) OR v1 = ?)", "p", "channel", "user:%", "billing").
		Count(&legacyCount).Error)
	assert.Zero(t, legacyCount)
	assert.True(t, Can(42, common.RoleAdminUser, MenuChannels))
	assert.True(t, Can(42, common.RoleAdminUser, SettingsBilling))
	assert.False(t, Can(43, common.RoleAdminUser, SettingsBilling))

	var migrated []model.CasbinRule
	require.NoError(t, db.Where("ptype = ? AND v1 = ? AND v2 = ?", "p", ResourceSettings, ActionSettingsBilling).
		Order("v0 asc").Find(&migrated).Error)
	require.Len(t, migrated, 2)
	assert.Equal(t, UserSubject(42), migrated[0].V0)
	assert.Equal(t, EffectAllow, migrated[0].V3)
	assert.Equal(t, UserSubject(43), migrated[1].V0)
	assert.Equal(t, EffectDeny, migrated[1].V3)
}

func TestInitMigratesSubscriptionBillingOverridesOnce(t *testing.T) {
	db := newAuthzTestDB(t)
	// 订阅账单独立成页面前与订阅管理共用权限：曾被撤销订阅管理的管理员
	// 不应因新权限默认授予管理员而重新看到账单页。
	require.NoError(t, db.Create(&model.CasbinRule{
		Ptype: "p", V0: UserSubject(42), V1: ResourceMenu, V2: ActionMenuSubscriptions, V3: EffectDeny,
	}).Error)

	require.NoError(t, Init(db))
	assert.False(t, Can(42, common.RoleAdminUser, MenuSubscriptions))
	assert.False(t, Can(42, common.RoleAdminUser, MenuSubscriptionBilling))
	assert.True(t, Can(43, common.RoleAdminUser, MenuSubscriptionBilling))

	// 超管重新勾选订阅账单后覆盖行与基线一致而被删除，
	// 重启不得把历史撤销再次复制回来。
	require.NoError(t, SetUserPermissions(42, PermissionsMap{
		ResourceMenu: {ActionMenuSubscriptions: false, ActionMenuSubscriptionBilling: true},
	}))
	require.NoError(t, Init(db))
	assert.False(t, Can(42, common.RoleAdminUser, MenuSubscriptions))
	assert.True(t, Can(42, common.RoleAdminUser, MenuSubscriptionBilling))
}

func TestTaskPluginBindIsRootOnlyUntilGranted(t *testing.T) {
	db := newAuthzTestDB(t)
	require.NoError(t, Init(db))

	var bindAction *ActionDefinition
	for _, resource := range Catalog() {
		if resource.Resource != ResourceTaskPlugin {
			continue
		}
		assert.Equal(t, "Task Plugin", resource.LabelKey)
		for i := range resource.Actions {
			if resource.Actions[i].Action == ActionBind {
				bindAction = &resource.Actions[i]
			}
		}
	}
	require.NotNil(t, bindAction)
	assert.Equal(t, "Bind task plugins", bindAction.LabelKey)
	assert.Equal(t, "List registered task plugins and bind them when creating or editing task plugin channels.", bindAction.DescriptionKey)
	assert.Empty(t, bindAction.DefaultRoles)

	assert.False(t, Can(2, common.RoleAdminUser, TaskPluginBind))
	assert.True(t, Can(1, common.RoleRootUser, TaskPluginBind))

	enforcer := currentEnforcer()
	require.NotNil(t, enforcer)
	_, err := enforcer.AddPolicy(RoleSubject(BuiltInRoleAdmin), ResourceTaskPlugin, ActionBind, EffectAllow)
	require.NoError(t, err)
	assert.True(t, Can(2, common.RoleAdminUser, TaskPluginBind))

	_, err = enforcer.RemovePolicy(RoleSubject(BuiltInRoleAdmin), ResourceTaskPlugin, ActionBind, EffectAllow)
	require.NoError(t, err)
	assert.False(t, Can(2, common.RoleAdminUser, TaskPluginBind))
}
