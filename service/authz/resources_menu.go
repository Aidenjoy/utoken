package authz

// 菜单页面级权限：每个 action 对应管理员左侧菜单（或系统设置子菜单）的一项。
// 语义为「整页授权」——勾选后该菜单页面及其全部增删改查接口均可用；
// 未勾选则菜单隐藏、页面 403、后端接口一律拒绝。不再细分到按钮级。
const (
	ResourceMenu     = "menu"
	ResourceSettings = "settings"
)

// 管理员主菜单 action，声明顺序与左侧菜单顺序一致（Catalog 按注册顺序输出）。
const (
	ActionMenuChannels            = "channels"
	ActionMenuAssetSync           = "asset_sync"
	ActionMenuModels              = "models"
	ActionMenuUsers               = "users"
	ActionMenuOrganizations       = "organizations"
	ActionMenuTokenRates          = "token_rates"
	ActionMenuAgents              = "agents"
	ActionMenuUserBilling         = "user_billing"
	ActionMenuUsageLogs           = "usage_logs"
	ActionMenuTaskLogs            = "task_logs"
	ActionMenuChannelBilling      = "channel_billing"
	ActionMenuSubscriptionBilling = "subscription_billing"
	ActionMenuUpstreamDiscounts   = "upstream_discounts"
	ActionMenuCostCalculator      = "cost_calculator"
	ActionMenuOperationsWorkbench = "operations_workbench"
	ActionMenuOperationsUsers     = "operations_users"
	ActionMenuRedemption          = "redemption"
	ActionMenuSubscriptions       = "subscriptions"
	ActionMenuCoupons             = "coupons"
	ActionMenuDiscountTemplates   = "discount_templates"
	ActionMenuSiteDiscount        = "site_discount"
	ActionMenuModelInfo           = "model_info"
	ActionMenuReleaseFiles        = "release_files"
	ActionMenuColdStorage         = "cold_storage"
	ActionMenuSystemInfo          = "system_info"
)

// 系统设置子菜单 action，声明顺序与系统设置侧栏顺序一致。
const (
	ActionSettingsSite       = "site"
	ActionSettingsAuth       = "auth"
	ActionSettingsBilling    = "billing"
	ActionSettingsModels     = "models"
	ActionSettingsSecurity   = "security"
	ActionSettingsContent    = "content"
	ActionSettingsOperations = "operations"
)

var (
	MenuChannels            = Permission{Resource: ResourceMenu, Action: ActionMenuChannels}
	MenuAssetSync           = Permission{Resource: ResourceMenu, Action: ActionMenuAssetSync}
	MenuModels              = Permission{Resource: ResourceMenu, Action: ActionMenuModels}
	MenuUsers               = Permission{Resource: ResourceMenu, Action: ActionMenuUsers}
	MenuOrganizations       = Permission{Resource: ResourceMenu, Action: ActionMenuOrganizations}
	MenuTokenRates          = Permission{Resource: ResourceMenu, Action: ActionMenuTokenRates}
	MenuAgents              = Permission{Resource: ResourceMenu, Action: ActionMenuAgents}
	MenuUserBilling         = Permission{Resource: ResourceMenu, Action: ActionMenuUserBilling}
	MenuUsageLogs           = Permission{Resource: ResourceMenu, Action: ActionMenuUsageLogs}
	MenuTaskLogs            = Permission{Resource: ResourceMenu, Action: ActionMenuTaskLogs}
	MenuChannelBilling      = Permission{Resource: ResourceMenu, Action: ActionMenuChannelBilling}
	MenuSubscriptionBilling = Permission{Resource: ResourceMenu, Action: ActionMenuSubscriptionBilling}
	MenuUpstreamDiscounts   = Permission{Resource: ResourceMenu, Action: ActionMenuUpstreamDiscounts}
	MenuCostCalculator      = Permission{Resource: ResourceMenu, Action: ActionMenuCostCalculator}
	MenuOperationsWorkbench = Permission{Resource: ResourceMenu, Action: ActionMenuOperationsWorkbench}
	MenuOperationsUsers     = Permission{Resource: ResourceMenu, Action: ActionMenuOperationsUsers}
	MenuRedemption          = Permission{Resource: ResourceMenu, Action: ActionMenuRedemption}
	MenuSubscriptions       = Permission{Resource: ResourceMenu, Action: ActionMenuSubscriptions}
	MenuCoupons             = Permission{Resource: ResourceMenu, Action: ActionMenuCoupons}
	MenuDiscountTemplates   = Permission{Resource: ResourceMenu, Action: ActionMenuDiscountTemplates}
	MenuSiteDiscount        = Permission{Resource: ResourceMenu, Action: ActionMenuSiteDiscount}
	MenuModelInfo           = Permission{Resource: ResourceMenu, Action: ActionMenuModelInfo}
	MenuReleaseFiles        = Permission{Resource: ResourceMenu, Action: ActionMenuReleaseFiles}
	MenuColdStorage         = Permission{Resource: ResourceMenu, Action: ActionMenuColdStorage}
	MenuSystemInfo          = Permission{Resource: ResourceMenu, Action: ActionMenuSystemInfo}

	SettingsSite       = Permission{Resource: ResourceSettings, Action: ActionSettingsSite}
	SettingsAuth       = Permission{Resource: ResourceSettings, Action: ActionSettingsAuth}
	SettingsBilling    = Permission{Resource: ResourceSettings, Action: ActionSettingsBilling}
	SettingsModels     = Permission{Resource: ResourceSettings, Action: ActionSettingsModels}
	SettingsSecurity   = Permission{Resource: ResourceSettings, Action: ActionSettingsSecurity}
	SettingsContent    = Permission{Resource: ResourceSettings, Action: ActionSettingsContent}
	SettingsOperations = Permission{Resource: ResourceSettings, Action: ActionSettingsOperations}
)

// AllSettingsPermissions 返回系统设置全部子菜单权限，供「任一子菜单授权即可」的
// 场景（如 /api/option 读写入口）做任一命中判定。
func AllSettingsPermissions() []Permission {
	return []Permission{
		SettingsSite,
		SettingsAuth,
		SettingsBilling,
		SettingsModels,
		SettingsSecurity,
		SettingsContent,
		SettingsOperations,
	}
}

func init() {
	// 主菜单权限除系统信息外默认授予管理员角色，超管可按用户取消勾选。
	// 系统信息与系统设置各子菜单默认不授予（现状即超管专属），需超管逐项授权。
	RegisterResource(ResourceDefinition{
		Resource: ResourceMenu,
		LabelKey: "Admin Menus",
		Actions: []ActionDefinition{
			{
				Action:         ActionMenuChannels,
				LabelKey:       "Channels",
				DescriptionKey: "Open the Channels page and manage channels, keys, routing, testing, and balances.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         ActionMenuAssetSync,
				LabelKey:       "Asset Sync",
				DescriptionKey: "Open Asset Sync and synchronize assets across users and channels.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         ActionMenuModels,
				LabelKey:       "Models",
				DescriptionKey: "Open the Models page and manage model metadata, vendors, and deployments.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         ActionMenuUsers,
				LabelKey:       "Users",
				DescriptionKey: "Open the Users page and manage accounts, quotas, groups, discounts, and bindings.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         ActionMenuOrganizations,
				LabelKey:       "Organization Management",
				DescriptionKey: "Open Organization Management and manage enterprises, quotas, rates, and members.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         ActionMenuTokenRates,
				LabelKey:       "Token Rate Management",
				DescriptionKey: "Open Token Rate Management and adjust per-user and per-organization token rates.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         ActionMenuAgents,
				LabelKey:       "Agent Management",
				DescriptionKey: "Open Agent Management and manage agents, authorized models, and invite codes.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         ActionMenuUserBilling,
				LabelKey:       "User Billing",
				DescriptionKey: "Open User Billing and review recharge, consumption, and usage log records.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         ActionMenuUsageLogs,
				LabelKey:       "Usage Logs",
				DescriptionKey: "View all users' usage logs and statistics on the Usage Logs page.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         ActionMenuTaskLogs,
				LabelKey:       "Task Logs",
				DescriptionKey: "View all users' task and drawing logs on the Task Logs page.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         ActionMenuChannelBilling,
				LabelKey:       "Channel Billing",
				DescriptionKey: "Open Channel Billing and reconcile upstream usage, tokens, and costs.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         ActionMenuSubscriptionBilling,
				LabelKey:       "Subscription Bill",
				DescriptionKey: "Open Subscription Bill and review subscription points, usage, and purchase records.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action: ActionMenuUpstreamDiscounts,
				// 标签与侧栏菜单「Channel Discounts（渠道折扣）」同名，避免同一页面两处叫法不一致。
				LabelKey:       "Channel Discounts",
				DescriptionKey: "Open Channel Discounts and set per-channel, per-model purchase discounts used to snapshot upstream costs.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         ActionMenuCostCalculator,
				LabelKey:       "Cost Calculator",
				DescriptionKey: "Open the Cost Calculator and estimate language, image, and video model costs.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         ActionMenuOperationsWorkbench,
				LabelKey:       "Operations Dashboard",
				DescriptionKey: "Open the Operations Dashboard and review platform recharge, consumption, upstream cost, and profit.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				// 运营工作台「用户」只读入口：与管理员「用户」菜单同页但写操作
				// 仍由 MenuUsers 独占；默认不授予，需超管逐项勾选。
				Action:         ActionMenuOperationsUsers,
				LabelKey:       "Users",
				DescriptionKey: "View the user list read-only in the Operations Workbench; account management actions stay with the Users menu.",
			},
			{
				Action:         ActionMenuRedemption,
				LabelKey:       "Redemption Codes",
				DescriptionKey: "Open Redemption Codes and create, edit, or delete redemption codes.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         ActionMenuSubscriptions,
				LabelKey:       "Subscriptions",
				DescriptionKey: "Open Subscriptions and manage plans and user subscriptions.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         ActionMenuCoupons,
				LabelKey:       "Coupons",
				DescriptionKey: "Open Coupons and grant, revoke, and inspect user coupons.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				Action:         ActionMenuDiscountTemplates,
				LabelKey:       "Discount Templates",
				DescriptionKey: "Open Discount Templates and create, edit, or delete reusable per-model discount presets.",
				DefaultRoles:   []string{BuiltInRoleAdmin},
			},
			{
				// 网站折扣/模型信息/文件管理原沿用系统设置分区权限（SettingsBilling/
				// SettingsModels/SettingsOperations），此处补独立菜单权限供运营工作台
				// 逐项授权；默认不授予，老授权经路由「任一命中」继续有效。
				Action:         ActionMenuSiteDiscount,
				LabelKey:       "Site Discount",
				DescriptionKey: "Open the Site Discount page and manage public model discounts without granting the full Billing & Payment settings.",
			},
			{
				Action:         ActionMenuModelInfo,
				LabelKey:       "Model Info",
				DescriptionKey: "Open the Model Info page and manage per-model introduction info without granting the full Models & Routing settings.",
			},
			{
				Action:         ActionMenuReleaseFiles,
				LabelKey:       "Release files",
				DescriptionKey: "Open the Release files page and manage client release packages without granting the full Operations settings.",
			},
			{
				// 冷库配置与数据迁移涉及外接库凭据与本地数据删除，默认不授予
				// 管理员角色，仅超管可用，需超管逐项授权。
				Action:         ActionMenuColdStorage,
				LabelKey:       "Cold Storage Migration",
				DescriptionKey: "Open Cold Storage Migration to configure the external cold database, migrate archived log bodies, and optionally purge migrated local rows.",
			},
			{
				Action:         ActionMenuSystemInfo,
				LabelKey:       "System Info",
				DescriptionKey: "Open System Info and view or remove cluster instances.",
			},
		},
	})
	RegisterResource(ResourceDefinition{
		Resource: ResourceSettings,
		LabelKey: "System Settings",
		Actions: []ActionDefinition{
			{
				Action:         ActionSettingsSite,
				LabelKey:       "Site & Branding",
				DescriptionKey: "Open System Settings - Site & Branding and read or write its configuration.",
			},
			{
				Action:         ActionSettingsAuth,
				LabelKey:       "Authentication",
				DescriptionKey: "Open System Settings - Authentication and read or write its configuration.",
			},
			{
				Action:         ActionSettingsBilling,
				LabelKey:       "Billing & Payment",
				DescriptionKey: "Open System Settings - Billing & Payment (model pricing, group ratios, payment gateways) and the Site Discount page.",
			},
			{
				Action:         ActionSettingsModels,
				LabelKey:       "Models & Routing",
				DescriptionKey: "Open System Settings - Models & Routing and the Model Info page.",
			},
			{
				Action:         ActionSettingsSecurity,
				LabelKey:       "Security & Limits",
				DescriptionKey: "Open System Settings - Security & Limits and read or write its configuration.",
			},
			{
				Action:         ActionSettingsContent,
				LabelKey:       "Console Content",
				DescriptionKey: "Open System Settings - Console Content and read or write its configuration.",
			},
			{
				Action:         ActionSettingsOperations,
				LabelKey:       "Operations",
				DescriptionKey: "Open System Settings - Operations and the Release files page.",
			},
		},
	})
}
