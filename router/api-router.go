package router

import (
	"net/http"

	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/service/authz"

	// Import oauth package to register providers via init()
	_ "github.com/QuantumNous/new-api/oauth"

	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
)

// userReadPermissions 用户列表/搜索/单查的共享读授权：用户管理、费率、
// 用户账单、代理商四页共用；运营工作台只读用户菜单（operations_users）
// 仅加入读列表，写接口仍由 MenuUsers 独占。
var userReadPermissions = []authz.Permission{
	authz.MenuUsers,
	authz.MenuTokenRates,
	authz.MenuUserBilling,
	authz.MenuAgents,
	authz.MenuOperationsUsers,
}

func SetApiRouter(router *gin.Engine) {
	apiRouter := router.Group("/api")
	apiRouter.Use(middleware.RouteTag("api"))
	apiRouter.Use(gzip.Gzip(gzip.DefaultCompression))
	apiRouter.Use(middleware.AccessTokenAudit())
	apiRouter.Use(middleware.BodyStorageCleanup()) // 清理请求体存储
	apiRouter.Use(middleware.GlobalAPIRateLimit())
	anonymousRequestBodyLimit := middleware.AnonymousRequestBodyLimit()
	{
		apiRouter.GET("/setup", controller.GetSetup)
		apiRouter.POST("/setup", anonymousRequestBodyLimit, controller.PostSetup)
		apiRouter.GET("/status", controller.GetStatus)
		apiRouter.GET("/uptime/status", controller.GetUptimeKumaStatus)
		apiRouter.GET("/models", middleware.UserAuth(), controller.DashboardListModels)
		apiRouter.GET("/status/test", middleware.AdminAuth(), middleware.RequirePermission(authz.MenuSystemInfo), controller.TestStatus)
		apiRouter.GET("/notice", controller.GetNotice)
		apiRouter.GET("/user-agreement", controller.GetUserAgreement)
		apiRouter.GET("/privacy-policy", controller.GetPrivacyPolicy)
		apiRouter.GET("/about", controller.GetAbout)
		//apiRouter.GET("/midjourney", controller.GetMidjourney)
		apiRouter.GET("/home_page_content", controller.GetHomePageContent)
		publicReadCORS := middleware.PublicReadCORS()
		apiRouter.GET("/pricing", middleware.DisableCache(), publicReadCORS, middleware.HeaderNavModuleAuth("pricing"), controller.GetPricing)
		apiRouter.OPTIONS("/pricing", publicReadCORS, func(c *gin.Context) {
			c.Status(http.StatusNoContent)
		})
		perfMetricsRoute := apiRouter.Group("/perf-metrics")
		perfMetricsRoute.Use(middleware.DisableCache(), middleware.HeaderNavModulePublicOrUserAuth("pricing"))
		{
			perfMetricsRoute.GET("/summary", controller.GetPerfMetricsSummary)
			perfMetricsRoute.GET("", controller.GetPerfMetrics)
		}
		apiRouter.GET("/rankings", middleware.HeaderNavModuleAuth("rankings"), controller.GetRankings)
		apiRouter.GET("/verification", middleware.DisableCache(), middleware.EmailVerificationRateLimit(), middleware.TurnstileCheck(), controller.SendEmailVerification)
		apiRouter.GET("/phone_verification", middleware.DisableCache(), middleware.CriticalRateLimit(), middleware.TurnstileCheck(), controller.SendPhoneVerification)
		apiRouter.GET("/reset_password", middleware.DisableCache(), middleware.CriticalRateLimit(), middleware.EmailVerificationRateLimit(), middleware.TurnstileCheck(), controller.SendPasswordResetEmail)
		apiRouter.POST("/user/reset", middleware.DisableCache(), middleware.CriticalRateLimit(), anonymousRequestBodyLimit, controller.ResetPassword)
		// OAuth routes - specific routes must come before :provider wildcard
		apiRouter.POST("/oauth/state", middleware.CriticalRateLimit(), middleware.DisableCache(), middleware.TryUserAuth(), anonymousRequestBodyLimit, controller.GenerateOAuthCode)
		apiRouter.POST("/oauth/email/bind/start", middleware.UserAuth(), middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("account-security"), middleware.EmailVerificationRateLimit(), middleware.DisableCache(), controller.EmailBindStart)
		apiRouter.POST("/oauth/email/bind/resend", middleware.UserAuth(), middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("account-security"), middleware.EmailVerificationRateLimit(), middleware.DisableCache(), controller.EmailBindResend)
		apiRouter.POST("/oauth/email/bind", middleware.UserAuth(), middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("account-security"), middleware.DisableCache(), controller.EmailBind)
		// WeChat uses its existing authorization-code service.
		apiRouter.GET("/oauth/wechat", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.WeChatAuth)
		apiRouter.POST("/oauth/wechat/bind", middleware.UserAuth(), middleware.CriticalRateLimit(), controller.WeChatBind)
		apiRouter.GET("/oauth/telegram/login", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.TelegramLegacyAuth)
		apiRouter.POST("/oauth/telegram/bind/start", middleware.UserAuth(), middleware.CriticalRateLimit(), middleware.DisableCache(), controller.TelegramLegacyAuth)
		apiRouter.GET("/oauth/telegram/bind/:flow_token", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.TelegramLegacyAuth)
		// Standard OAuth providers (GitHub, Discord, OIDC, LinuxDO, Telegram) - unified route
		apiRouter.GET("/oauth/:provider", middleware.CriticalRateLimit(), middleware.DisableCache(), middleware.TryUserAuth(), controller.HandleOAuth)
		apiRouter.GET("/ratio_config", middleware.CriticalRateLimit(), controller.GetRatioConfig)

		apiRouter.GET("/desktop/usage-logs", middleware.DesktopBalanceAuth(), controller.ConversationAuth, controller.DesktopUsageLogs)

		history := apiRouter.Group("/conversations", middleware.DesktopBalanceAuth(), controller.ConversationAuth)
		history.GET("", controller.ListConversationHistory)
		history.GET("/:id/messages", controller.GetConversationHistory)
		history.PATCH("/:id", controller.SaveConversationHistory)

		desktopAuth := apiRouter.Group("/desktop-auth")
		desktopAuth.GET("/authorize", controller.DesktopAuthorize)
		desktopAuth.POST("/authorize", middleware.CriticalRateLimit(), anonymousRequestBodyLimit, controller.DesktopAuthorizeDecision)
		desktopAuth.POST("/switch-account", middleware.CriticalRateLimit(), anonymousRequestBodyLimit, controller.DesktopSwitchAccount)
		desktopAuth.POST("/token", middleware.CriticalRateLimit(), anonymousRequestBodyLimit, controller.DesktopExchange)
		desktopAuth.GET("/me", controller.DesktopProfile)
		desktopAuth.GET("/balance", middleware.DesktopBalanceAuth(), controller.DesktopBalance)
		desktopAuth.POST("/session", middleware.CriticalRateLimit(), controller.DesktopCreateDashboardSession)
		desktopAuth.POST("/revoke", middleware.CriticalRateLimit(), controller.DesktopRevoke)
		desktopAuth.POST("/ark/action", middleware.DesktopBalanceAuth(), controller.ConversationAuth, controller.DesktopArkAssetRequest(), controller.RelayArkAssetAction)
		desktopPayment := desktopAuth.Group("", controller.DesktopPaymentAuth)
		desktopPayment.GET("/topup/info", controller.GetTopUpInfo)
		desktopPayment.POST("/pay", middleware.CriticalRateLimit(), anonymousRequestBodyLimit, controller.DesktopRequestEpay)
		desktopPayment.GET("/topup", controller.GetUserTopUps)
		desktopPayment.GET("/topup/:trade_no", controller.DesktopTopUpStatus)
		apiRouter.POST("/yuncontrol/cloud-key", middleware.CriticalRateLimit(), anonymousRequestBodyLimit, controller.YuncontrolCloudKey)

		apiRouter.POST("/stripe/webhook", anonymousRequestBodyLimit, controller.StripeWebhook)
		apiRouter.POST("/creem/webhook", anonymousRequestBodyLimit, controller.CreemWebhook)
		apiRouter.POST("/waffo/webhook", anonymousRequestBodyLimit, controller.WaffoWebhook)
		// :env separates test vs prod URLs so the operator can register each
		// in Pancake's matching webhook slot; handler enforces env match.
		apiRouter.POST("/waffo-pancake/webhook/:env", anonymousRequestBodyLimit, controller.WaffoPancakeWebhook)

		// Universal secure verification routes
		apiRouter.GET("/verify/methods", middleware.UserAuth(), middleware.DisableCache(), controller.GetVerificationMethods)
		apiRouter.POST("/verify", middleware.UserAuth(), middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("security-verification"), middleware.DisableCache(), controller.UniversalVerify)

		userRoute := apiRouter.Group("/user")
		{
			userRoute.POST("/auth/refresh", middleware.SessionCookieOriginGuard(), middleware.CriticalRateLimit(), middleware.DisableCache(), controller.RefreshAuth)
			userRoute.POST("/auth/logout", middleware.SessionCookieOriginGuard(), middleware.CriticalRateLimit(), middleware.DisableCache(), controller.AuthLogout)
			userRoute.POST("/register", middleware.CriticalRateLimit(), anonymousRequestBodyLimit, middleware.TurnstileCheck(), controller.Register)
			userRoute.GET("/login/encryption-key", middleware.DisableCache(), controller.GetPasswordEncryptionKey)
			userRoute.POST("/login", middleware.CriticalRateLimit(), middleware.DisableCache(), anonymousRequestBodyLimit, middleware.TurnstileCheck(), controller.Login)
			userRoute.POST("/login/2fa", middleware.CriticalRateLimit(), middleware.DisableCache(), anonymousRequestBodyLimit, controller.Verify2FALogin)
			userRoute.POST("/login/verify", middleware.CriticalRateLimit(), middleware.DisableCache(), anonymousRequestBodyLimit, controller.VerifyLogin)
			userRoute.POST("/login/passkey/begin", middleware.CriticalRateLimit(), middleware.DisableCache(), anonymousRequestBodyLimit, controller.LoginPasskeyBegin)
			userRoute.POST("/login/passkey/finish", middleware.CriticalRateLimit(), middleware.DisableCache(), anonymousRequestBodyLimit, controller.LoginPasskeyFinish)
			userRoute.POST("/passkey/login/begin", middleware.CriticalRateLimit(), middleware.DisableCache(), anonymousRequestBodyLimit, controller.PasskeyLoginBegin)
			userRoute.POST("/passkey/login/finish", middleware.CriticalRateLimit(), middleware.DisableCache(), anonymousRequestBodyLimit, controller.PasskeyLoginFinish)
			//userRoute.POST("/tokenlog", middleware.CriticalRateLimit(), controller.TokenLog)
			userRoute.POST("/epay/notify", anonymousRequestBodyLimit, controller.EpayNotify)
			userRoute.GET("/epay/notify", controller.EpayNotify)
			userRoute.GET("/groups", controller.GetUserGroups)

			selfRoute := userRoute.Group("/")
			selfRoute.Use(middleware.DisableCache(), middleware.UserAuth())
			{
				selfRoute.GET("/sessions", middleware.DisableCache(), controller.GetLoginSessions)
				selfRoute.DELETE("/sessions/:sid", middleware.DisableCache(), controller.DeleteLoginSession)
				selfRoute.POST("/sessions/revoke-others", middleware.DisableCache(), controller.RevokeOtherLoginSessions)
				selfRoute.GET("/self/groups", controller.GetUserGroups)
				selfRoute.GET("/self", controller.GetSelf)
				selfRoute.GET("/self/wallet_summary", controller.GetSelfWalletSummary)
				selfRoute.GET("/models", controller.GetUserModels)
				selfRoute.PUT("/self", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.UpdateSelf)
				selfRoute.DELETE("/self", middleware.DisableCache(), controller.DeleteSelf)
				accessTokenRoute := selfRoute.Group("/access_tokens")
				accessTokenRoute.Use(middleware.DisableCache())
				{
					accessTokenRoute.GET("", controller.ListAccessTokens)
					accessTokenRoute.GET("/catalog", controller.GetAccessTokenCatalog)
					accessTokenRoute.GET("/scopes", controller.GetAccessTokenScopes)
					accessTokenRoute.POST("", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("access-token"), controller.CreateAccessToken)
					accessTokenRoute.PATCH("/:id", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("access-token"), controller.UpdateAccessToken)
					accessTokenRoute.DELETE("/:id", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("access-token"), controller.DeleteAccessToken)
					accessTokenRoute.DELETE("/legacy", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("access-token"), controller.RevokeLegacyAccessToken)
				}
				selfRoute.GET("/passkey", controller.PasskeyStatus)
				selfRoute.POST("/passkey/register/begin", middleware.UserCriticalRateLimit("security-verification"), middleware.DisableCache(), controller.PasskeyRegisterBegin)
				selfRoute.POST("/passkey/register/finish", middleware.UserCriticalRateLimit("security-verification"), middleware.DisableCache(), controller.PasskeyRegisterFinish)
				selfRoute.POST("/passkey/verify/begin", middleware.UserCriticalRateLimit("security-verification"), middleware.DisableCache(), controller.PasskeyVerifyBegin)
				selfRoute.POST("/passkey/verify/finish", middleware.UserCriticalRateLimit("security-verification"), middleware.DisableCache(), controller.PasskeyVerifyFinish)
				selfRoute.DELETE("/passkey", middleware.DisableCache(), controller.PasskeyDelete)
				selfRoute.GET("/aff", controller.GetAffCode)
				selfRoute.GET("/topup/info", controller.GetTopUpInfo)
				selfRoute.GET("/topup/self", controller.GetUserTopUps)
				selfRoute.POST("/topup", middleware.CriticalRateLimit(), controller.TopUp)
				selfRoute.POST("/pay", middleware.CriticalRateLimit(), controller.RequestEpay)
				selfRoute.POST("/amount", controller.RequestAmount)
				selfRoute.POST("/stripe/pay", middleware.CriticalRateLimit(), controller.RequestStripePay)
				selfRoute.POST("/stripe/amount", controller.RequestStripeAmount)
				selfRoute.POST("/creem/pay", middleware.CriticalRateLimit(), controller.RequestCreemPay)
				selfRoute.POST("/waffo/amount", controller.RequestWaffoAmount)
				selfRoute.POST("/waffo/pay", middleware.CriticalRateLimit(), controller.RequestWaffoPay)
				selfRoute.POST("/waffo-pancake/amount", controller.RequestWaffoPancakeAmount)
				selfRoute.POST("/waffo-pancake/pay", middleware.CriticalRateLimit(), controller.RequestWaffoPancakePay)
				selfRoute.POST("/aff_transfer", middleware.UserCriticalRateLimit("aff-transfer"), controller.TransferAffQuota)
				selfRoute.PUT("/setting", controller.UpdateUserSetting)

				// 2FA routes
				selfRoute.GET("/2fa/status", controller.Get2FAStatus)
				selfRoute.POST("/2fa/setup", middleware.UserCriticalRateLimit("security-verification"), middleware.DisableCache(), controller.Setup2FA)
				selfRoute.POST("/2fa/enable", middleware.UserCriticalRateLimit("security-verification"), middleware.DisableCache(), controller.Enable2FA)
				selfRoute.POST("/2fa/disable", middleware.DisableCache(), controller.Disable2FA)
				selfRoute.POST("/2fa/backup_codes", middleware.DisableCache(), controller.RegenerateBackupCodes)

				// Check-in routes
				selfRoute.GET("/checkin", controller.GetCheckinStatus)
				selfRoute.POST("/checkin", middleware.TurnstileCheck(), controller.DoCheckin)

				// Custom OAuth bindings
				selfRoute.GET("/oauth/bindings", controller.GetUserOAuthBindings)
				selfRoute.DELETE("/oauth/bindings/:provider_id", controller.UnbindCustomOAuth)
			}

			// 用户菜单与费率管理、用户账单共用的接口按任一菜单授权放行；其余接口仅归属用户菜单。
			adminRoute := userRoute.Group("/")
			adminRoute.Use(middleware.AdminAuth())
			{
				adminRoute.PUT("/:id/token_rate",
					middleware.RequireAnyPermission(authz.MenuUsers, authz.MenuTokenRates),
					controller.UpdateUserTokenRate,
				)
				adminRoute.GET("/topup",
					middleware.RequireAnyPermission(authz.MenuUsers, authz.MenuUserBilling),
					controller.GetAllTopUps,
				)
				adminRoute.POST("/topup/complete",
					middleware.RequireAnyPermission(authz.MenuUsers, authz.MenuUserBilling),
					controller.AdminCompleteTopUp,
				)

				userAdminRoute := adminRoute.Group("/", middleware.RequirePermission(authz.MenuUsers))
				userAdminRoute.PUT("/", controller.UpdateUser)
				// 按模型折扣：影响实际扣费，仅限管理员（运营 role=5 不可配）。
				userAdminRoute.GET("/:id/model_discounts", controller.GetUserModelDiscounts)
				userAdminRoute.PUT("/:id/model_discounts", controller.UpdateUserModelDiscounts)
				userAdminRoute.GET("/:id/oauth/bindings", controller.GetUserOAuthBindingsByAdmin)
				userAdminRoute.DELETE("/:id/oauth/bindings/:provider_id", controller.UnbindCustomOAuthByAdmin)
				userAdminRoute.DELETE("/:id/bindings/:binding_type", controller.AdminClearUserBinding)
				userAdminRoute.PUT("/:id/email", controller.AdminBindUserEmail)
				// 绑定/解绑代理商：等价于用该代理商邀请码注册，受授权模型白名单约束。
				userAdminRoute.PUT("/:id/agent", controller.AdminBindUserAgent)
				userAdminRoute.DELETE("/:id/reset_passkey", controller.AdminResetPasskey)

				// Admin 2FA routes
				userAdminRoute.GET("/2fa/stats", controller.Admin2FAStats)
				userAdminRoute.DELETE("/:id/2fa", controller.AdminDisable2FA)
			}

			// 运营仍由 UserManagerAuth 约束；管理员的只读选择器同时服务用户、费率、账单与代理商页面。
			userManagerRoute := userRoute.Group("/")
			userManagerRoute.Use(middleware.UserManagerAuth())
			{
				userReadPermission := middleware.RequireAnyPermission(userReadPermissions...)
				userManagerRoute.GET("/", userReadPermission, controller.GetAllUsers)
				userManagerRoute.GET("/search", userReadPermission, controller.SearchUsers)
				userManagerRoute.GET("/:id", userReadPermission, controller.GetUser)
				userManagerRoute.POST("/", middleware.RequirePermission(authz.MenuUsers), controller.CreateUser)
				userManagerRoute.POST("/manage", middleware.RequirePermission(authz.MenuUsers), controller.ManageUser)
				userManagerRoute.DELETE("/:id", middleware.RequirePermission(authz.MenuUsers), controller.DeleteUser)
			}
		}

		// 代理商（Reseller）邀请引流：管理员管理代理商（授权模型 + 折扣下限）与邀请码，
		// 代理商自建邀请码并在授权下限之上为自己的成员单独设置按模型折扣。
		// /agent/admin/* 与 /agent/profile、/agent/codes 为不同静态段，路由树无冲突。
		agentAdminRoute := apiRouter.Group("/agent/admin")
		agentAdminRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.MenuAgents))
		{
			agentAdminRoute.GET("/agents", controller.AdminListAgents)
			agentAdminRoute.POST("/agents", controller.AdminCreateAgent)
			agentAdminRoute.PUT("/agents/:id", controller.AdminUpdateAgent)
			agentAdminRoute.DELETE("/agents/:id", controller.AdminDeleteAgent)
			// 授权模型下拉的候选：全平台启用模型全集，见 AdminListServableModels。
			agentAdminRoute.GET("/models", controller.AdminListServableModels)
			agentAdminRoute.GET("/codes", controller.AdminListInviteCodes)
			agentAdminRoute.POST("/codes", controller.AdminCreateInviteCode)
			agentAdminRoute.PUT("/codes/:id", controller.AdminUpdateInviteCode)
		}

		agentSelfRoute := apiRouter.Group("/agent")
		agentSelfRoute.Use(middleware.UserAuth(), middleware.AgentAuth())
		{
			agentSelfRoute.GET("/profile", controller.GetAgentProfile)
			agentSelfRoute.GET("/codes", controller.ListAgentInviteCodes)
			agentSelfRoute.POST("/codes", controller.CreateAgentInviteCode)
			agentSelfRoute.PUT("/codes/:id", controller.UpdateAgentInviteCode)
			agentSelfRoute.GET("/members", controller.ListAgentMembers)
			// 成员折扣只读写「授权范围内」的部分，下限由服务端 Agent 记录决定。
			agentSelfRoute.GET("/members/:id/model_discounts", controller.GetAgentMemberModelDiscounts)
			agentSelfRoute.PUT("/members/:id/model_discounts", controller.UpdateAgentMemberModelDiscounts)
			// 个人成员新建/踢出：代理商只能新建账号，没有认领既有用户的入口（见 CreateAgentMember）。
			agentSelfRoute.POST("/members", middleware.CriticalRateLimit(), controller.CreateAgentMember)
			// 快捷建企业+建成员（with-enterprise 用静态段，POST 树 /members 下无通配符冲突）。
			agentSelfRoute.POST("/members/with-enterprise", middleware.CriticalRateLimit(), controller.CreateAgentEnterpriseWithMember)
			agentSelfRoute.DELETE("/members/:id", controller.KickAgentMember)
			// 我的企业：发展企业客户、企业折扣（下限内）与成员管理（与超管代管同等能力）。
			agentSelfRoute.GET("/enterprises", controller.ListAgentOrganizations)
			agentSelfRoute.POST("/enterprises", controller.CreateAgentOrganization)
			agentSelfRoute.PUT("/enterprises/:id", controller.UpdateAgentOrganization)
			agentSelfRoute.PATCH("/enterprises/:id/status", controller.UpdateAgentOrganizationStatus)
			agentSelfRoute.DELETE("/enterprises/:id", controller.DeleteAgentOrganization)
			agentSelfRoute.GET("/enterprises/:id/model_discounts", controller.GetAgentOrganizationModelDiscounts)
			agentSelfRoute.PUT("/enterprises/:id/model_discounts", controller.UpdateAgentOrganizationModelDiscounts)
			agentSelfRoute.GET("/enterprises/:id/members", middleware.SearchRateLimit(), controller.ListAgentOrganizationMembers)
			// 只新建账号（create 用静态段，:memberId 只出现在 PUT/DELETE 树，避免同方法树下静态段与通配符冲突）。
			agentSelfRoute.POST("/enterprises/:id/members/create", middleware.CriticalRateLimit(), controller.CreateAgentOrganizationMember)
			agentSelfRoute.PUT("/enterprises/:id/members/:memberId", controller.UpdateAgentOrganizationMember)
			agentSelfRoute.DELETE("/enterprises/:id/members/:memberId", controller.RemoveAgentOrganizationMember)
			agentSelfRoute.GET("/recharge", controller.ListAgentRecharge)
			// 范围化的使用日志 / 任务日志 / 绘图日志 / 账单中心：均限定在「成员 ∪ 自己」，
			// 客户端 user_ids 只在此集合内取子集，交集为空即返回空结果（见 controller/agent_self.go）。
			agentSelfRoute.GET("/logs", controller.GetAgentLogs)
			agentSelfRoute.GET("/logs/stat", controller.GetAgentLogsStat)
			agentSelfRoute.GET("/tasks", controller.GetAgentTasks)
			agentSelfRoute.GET("/mj", controller.GetAgentMidjourney)
			agentSelfRoute.GET("/member-options", controller.GetAgentMemberOptions)
			agentSelfRoute.GET("/billing/recharge", controller.GetAgentBillingRecharge)
			agentSelfRoute.GET("/billing/recharge/export", controller.ExportAgentBillingRecharge)
			agentSelfRoute.GET("/billing/consumption", controller.GetAgentBillingConsumption)
			agentSelfRoute.GET("/billing/consumption/export", controller.ExportAgentBillingConsumption)
		}

		// Subscription billing (plans, purchase, admin management)
		subscriptionRoute := apiRouter.Group("/subscription")
		subscriptionRoute.Use(middleware.UserAuth())
		{
			subscriptionRoute.GET("/plans", controller.GetSubscriptionPlans)
			subscriptionRoute.GET("/self", controller.GetSubscriptionSelf)
			subscriptionRoute.PUT("/self/preference", controller.UpdateSubscriptionPreference)
			subscriptionRoute.POST("/balance/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestBalancePay)
			subscriptionRoute.POST("/epay/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestEpay)
			subscriptionRoute.POST("/stripe/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestStripePay)
			subscriptionRoute.POST("/creem/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestCreemPay)
			subscriptionRoute.POST("/waffo-pancake/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestWaffoPancakePay)
		}
		// 订阅账单独立页面：与订阅管理分开授权（menu/subscription_billing）。
		apiRouter.GET("/subscription/admin/billing", middleware.AdminAuth(), middleware.RequirePermission(authz.MenuSubscriptionBilling), controller.GetSubscriptionBilling)
		subscriptionAdminRoute := apiRouter.Group("/subscription/admin")
		subscriptionAdminRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.MenuSubscriptions))
		{
			subscriptionAdminRoute.GET("/plans", controller.AdminListSubscriptionPlans)
			subscriptionAdminRoute.POST("/plans", controller.AdminCreateSubscriptionPlan)
			subscriptionAdminRoute.PUT("/plans/:id", controller.AdminUpdateSubscriptionPlan)
			subscriptionAdminRoute.PATCH("/plans/:id", controller.AdminUpdateSubscriptionPlanStatus)
			subscriptionAdminRoute.POST("/bind", controller.AdminBindSubscription)
			subscriptionAdminRoute.POST("/plans/:id/subscriptions/reset", controller.AdminResetPlanSubscriptions)

			// User subscription management (admin)
			subscriptionAdminRoute.GET("/users/:id/subscriptions", controller.AdminListUserSubscriptions)
			subscriptionAdminRoute.POST("/users/:id/subscriptions", controller.AdminCreateUserSubscription)
			subscriptionAdminRoute.POST("/users/:id/subscriptions/reset", controller.AdminResetUserSubscriptionsByPlan)
			subscriptionAdminRoute.POST("/user_subscriptions/:id/invalidate", controller.AdminInvalidateUserSubscription)
			subscriptionAdminRoute.DELETE("/user_subscriptions/:id", controller.AdminDeleteUserSubscription)
		}

		// Coupon (admin-granted vouchers): self view + admin management
		couponRoute := apiRouter.Group("/coupon")
		couponRoute.GET("/self", middleware.UserAuth(), controller.GetCouponSelf)
		couponAdminRoute := apiRouter.Group("/coupon/admin")
		couponAdminRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.MenuCoupons))
		{
			couponAdminRoute.GET("/coupons", controller.AdminListCoupons)
			couponAdminRoute.POST("/coupons", controller.AdminCreateCoupons)
			couponAdminRoute.POST("/coupons/:id/revoke", controller.AdminRevokeCoupon)
			couponAdminRoute.GET("/coupons/:id/records", controller.AdminListCouponRecords)
		}

		// Discount templates: reusable per-model discount presets applied to users
		discountTemplateRoute := apiRouter.Group("/discount_template")
		discountTemplateRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.MenuDiscountTemplates))
		{
			discountTemplateRoute.GET("/", controller.AdminListDiscountTemplates)
			discountTemplateRoute.GET("/all", controller.AdminListAllDiscountTemplates)
			discountTemplateRoute.POST("/", controller.AdminCreateDiscountTemplate)
			discountTemplateRoute.PUT("/:id", controller.AdminUpdateDiscountTemplate)
			discountTemplateRoute.DELETE("/:id", controller.AdminDeleteDiscountTemplate)
			discountTemplateRoute.GET("/:id/users", controller.AdminListDiscountTemplateUsers)
			// 批量写用户折扣属计费操作，额外要求「用户」菜单权限（与单用户折扣写同权限）。
			discountTemplateUsersRoute := discountTemplateRoute.Group("/", middleware.RequirePermission(authz.MenuUsers))
			{
				discountTemplateUsersRoute.POST("/:id/users", controller.AdminAssignDiscountTemplateUsers)
				discountTemplateUsersRoute.POST("/:id/users/remove", controller.AdminRemoveDiscountTemplateUsers)
			}
		}

		// Subscription payment callbacks (no auth)
		apiRouter.POST("/subscription/epay/notify", anonymousRequestBodyLimit, controller.SubscriptionEpayNotify)
		apiRouter.GET("/subscription/epay/notify", controller.SubscriptionEpayNotify)
		apiRouter.GET("/subscription/epay/return", controller.SubscriptionEpayReturn)
		apiRouter.POST("/subscription/epay/return", anonymousRequestBodyLimit, controller.SubscriptionEpayReturn)
		// 素材同步管理（管理员）：跨用户将源素材同步到指定/全部渠道
		assetAdminRoute := apiRouter.Group("/asset")
		assetAdminRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.MenuAssetSync))
		{
			assetAdminRoute.POST("/sync", controller.AdminSyncSourceAsset)
			assetAdminRoute.GET("/sync/status", controller.GetSourceAssetSyncStatus)
			// 按渠道跨用户迁移素材：源渠道 -> 目标渠道
			assetAdminRoute.GET("/channels", controller.GetAssetProviders)
			assetAdminRoute.GET("/channel/:channelId/assets", controller.AdminListChannelAssets)
			assetAdminRoute.POST("/channel-sync", controller.AdminSyncChannelAssets)
			assetAdminRoute.DELETE("/channel/:channelId/assets/:id", controller.AdminDeleteChannelAsset)
		}

		optionRoute := apiRouter.Group("/option")
		optionRoute.Use(middleware.RootAuth())
		{
			// 上游新增的专用配置端点，沿用上游 RootAuth 守卫；
			// 通用读写与计费/模型类键仍走下方按设置子菜单授权的分组。
			optionRoute.GET("/request_policy", controller.GetRequestPolicy)
			optionRoute.PATCH("/request_policy", controller.UpdateRequestPolicy)
			optionRoute.PUT("/passkey/domains", controller.UpdatePasskeyDomains)
			optionRoute.GET("/model_pricing", controller.GetModelPricingConfig)
			optionRoute.GET("/model_pricing/issues", controller.GetModelPricingIssues)
			optionRoute.PATCH("/model_pricing", controller.UpdateModelPricingConfig)
			optionRoute.POST("/model_pricing/convert", controller.PreviewModelPricingConversion)
			optionRoute.POST("/model_pricing/preview", controller.PreviewModelPricing)
		}

		billingOptionRoute := apiRouter.Group("/option")
		billingOptionRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.SettingsBilling))
		{
			billingOptionRoute.POST("/payment_compliance", controller.ConfirmPaymentCompliance)
			billingOptionRoute.POST("/rest_model_ratio", controller.ResetModelRatio)
			billingOptionRoute.GET("/waffo-pancake/catalog", controller.ListWaffoPancakeCatalog)
			billingOptionRoute.POST("/waffo-pancake/pair", controller.CreateWaffoPancakePair)
			billingOptionRoute.POST("/waffo-pancake/save", controller.SaveWaffoPancake)
			billingOptionRoute.POST("/waffo-pancake/subscription-product", controller.CreateWaffoPancakeSubscriptionProduct)
			billingOptionRoute.GET("/waffo-pancake/subscription-product-options", controller.ListWaffoPancakeSubscriptionProductOptions)
		}

		modelsOptionRoute := apiRouter.Group("/option")
		modelsOptionRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.SettingsModels))
		{
			modelsOptionRoute.GET("/channel_affinity_cache", controller.GetChannelAffinityCacheStats)
			modelsOptionRoute.DELETE("/channel_affinity_cache", controller.ClearChannelAffinityCache)
		}

		// 语言模型上下文窗口/最大输出 token 配置，供 /v1/modelsinfo 对外读取。
		modelInfoRoute := apiRouter.Group("/model_info")
		modelInfoRoute.Use(middleware.AdminAuth(), middleware.RequireAnyPermission(authz.MenuModelInfo, authz.SettingsModels))
		{
			modelInfoRoute.GET("", controller.GetModelInfoSettings)
			modelInfoRoute.PUT("", controller.UpdateModelInfoSettings)
		}

		// 通用配置读写要求至少一个系统设置子菜单授权（或网站折扣独立菜单权限），
		// controller 再按键归属过滤，确保未授权子菜单的配置既读不到也改不了；
		// 未归属键始终仅超管可读写。
		settingsOptionRoute := apiRouter.Group("/option")
		settingsOptionRoute.Use(middleware.AdminAuth(), middleware.RequireAnyPermission(append(authz.AllSettingsPermissions(), authz.MenuSiteDiscount)...))
		{
			settingsOptionRoute.GET("/", controller.GetOptions)
			settingsOptionRoute.PUT("/", controller.UpdateOption)
		}

		// 自定义 OAuth 提供商属于「系统设置-认证」子菜单。
		customOAuthRoute := apiRouter.Group("/custom-oauth-provider")
		customOAuthRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.SettingsAuth))
		{
			customOAuthRoute.POST("/discovery", controller.FetchCustomOAuthDiscovery)
			customOAuthRoute.GET("/", controller.GetCustomOAuthProviders)
			customOAuthRoute.GET("/:id", controller.GetCustomOAuthProvider)
			customOAuthRoute.POST("/", controller.CreateCustomOAuthProvider)
			customOAuthRoute.PUT("/:id", controller.UpdateCustomOAuthProvider)
			customOAuthRoute.DELETE("/:id", controller.DeleteCustomOAuthProvider)
		}
		performanceRoute := apiRouter.Group("/performance")
		performanceRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.SettingsOperations))
		{
			performanceRoute.GET("/stats", controller.GetPerformanceStats)
			performanceRoute.DELETE("/disk_cache", controller.ClearDiskCache)
			performanceRoute.POST("/reset_stats", controller.ResetPerformanceStats)
			performanceRoute.POST("/gc", controller.ForceGC)
			performanceRoute.GET("/logs", controller.GetLogFiles)
			performanceRoute.DELETE("/logs", controller.CleanupLogFiles)
		}
		ratioSyncRoute := apiRouter.Group("/ratio_sync")
		ratioSyncRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.SettingsBilling))
		{
			ratioSyncRoute.GET("/channels", controller.GetSyncableChannels)
			ratioSyncRoute.POST("/fetch", controller.FetchUpstreamRatios)
		}
		taskPluginRoute := apiRouter.Group("/plugin/task")
		taskPluginRoute.Use(middleware.RootAuth())
		{
			taskPluginRoute.GET("", controller.ListTaskPlugins)
			taskPluginRoute.POST("", controller.UploadTaskPlugin)
			taskPluginRoute.PUT("", controller.UploadTaskPlugin)
			taskPluginRoute.GET("/runtime/status", controller.GetTaskPluginRuntime)
			taskPluginRoute.GET("/marketplace/sources", controller.GetTaskPluginMarketplaceSources)
			taskPluginRoute.PUT("/marketplace/sources", controller.UpdateTaskPluginMarketplaceSources)
			taskPluginRoute.GET("/:key", controller.GetTaskPlugin)
			taskPluginRoute.GET("/:key/icon", controller.GetTaskPluginIcon)
			taskPluginRoute.GET("/:key/versions", controller.GetTaskPluginVersions)
			taskPluginRoute.POST("/:key/activate", controller.ActivateTaskPlugin)
			taskPluginRoute.POST("/:key/status", controller.SetTaskPluginStatus)
			taskPluginRoute.POST("/:key/dryrun", controller.DryRunTaskPlugin)
			taskPluginRoute.DELETE("/:key/versions/:version", controller.DeleteTaskPluginVersion)
		}
		handlePermissionRoute(apiRouter.Group("", middleware.AdminAuth()), http.MethodGet, "/task_plugin_options", authz.TaskPluginBind, controller.GetTaskPluginOptions)
		// Channel editors read the instances to bind them; changing them is
		// plugin management, as installing a plugin is.
		handlePermissionRoute(apiRouter.Group("", middleware.AdminAuth()), http.MethodGet, "/request_plugin/instances", authz.TaskPluginBind, controller.GetRequestPluginInstances)
		requestPluginRoute := apiRouter.Group("/request_plugin")
		requestPluginRoute.Use(middleware.RootAuth())
		{
			requestPluginRoute.PUT("/instances", controller.UpdateRequestPluginInstances)
			requestPluginRoute.POST("/dry_run", controller.DryRunRequestPlugins)
		}
		registerChannelRoutes(apiRouter)
		registerAuthzRoutes(apiRouter)
		registerOrgRoutes(apiRouter)
		registerPromptRoutes(apiRouter)
		registerDirectorRoutes(apiRouter)
		registerCanvasRoutes(apiRouter)
		tokenRoute := apiRouter.Group("/token")
		tokenRoute.Use(middleware.UserAuth())
		tokenRoute.Use(middleware.TokenOperationAudit())
		{
			tokenRoute.GET("/", controller.GetAllTokens)
			tokenRoute.GET("/search", middleware.SearchRateLimit(), controller.SearchTokens)
			tokenRoute.GET("/video-options", controller.GetVideoKeyOptions)
			// 渠道候选暴露路由结构，仅超管「按渠道」创建视频 Key 时可用。
			tokenRoute.GET("/video-channels", middleware.AdminAuth(), controller.GetVideoKeyChannels)
			tokenRoute.GET("/auto-groups", controller.GetTokenAutoGroups)
			tokenRoute.GET("/:id", controller.GetToken)
			tokenRoute.POST("/:id/key", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.GetTokenKey)
			tokenRoute.POST("/:id/access-key", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.GetTokenAccessKey)
			tokenRoute.POST("/:id/access-key/reset", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.ResetTokenAccessKey)
			tokenRoute.POST("/", controller.AddToken)
			tokenRoute.PUT("/", controller.UpdateToken)
			tokenRoute.DELETE("/:id", controller.DeleteToken)
			tokenRoute.POST("/batch", controller.DeleteTokenBatch)
			tokenRoute.POST("/batch/keys", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.GetTokenKeysBatch)
		}

		usageRoute := apiRouter.Group("/usage")
		usageRoute.Use(middleware.CORS(), middleware.CriticalRateLimit())
		{
			tokenUsageRoute := usageRoute.Group("/token")
			tokenUsageRoute.Use(middleware.TokenAuthReadOnly())
			{
				tokenUsageRoute.GET("/", controller.GetTokenUsage)
			}
		}

		redemptionRoute := apiRouter.Group("/redemption")
		redemptionRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.MenuRedemption))
		{
			redemptionRoute.GET("/", controller.GetAllRedemptions)
			redemptionRoute.GET("/search", controller.SearchRedemptions)
			redemptionRoute.GET("/:id", controller.GetRedemption)
			redemptionRoute.POST("/", controller.AddRedemption)
			redemptionRoute.POST("/batch", controller.DeleteRedemptionBatch)
			redemptionRoute.PUT("/", controller.UpdateRedemption)
			redemptionRoute.DELETE("/invalid", controller.DeleteInvalidRedemption)
			redemptionRoute.DELETE("/:id", controller.DeleteRedemption)
		}
		handlePermissionRoute(apiRouter.Group("", middleware.DisableCache(), middleware.AdminAuth()), http.MethodGet, "/audit", authz.AuditRead, controller.GetAuditLogs)
		apiRouter.GET("/audit/self", middleware.DisableCache(), middleware.UserAuth(), controller.GetAuditLogs)
		logRoute := apiRouter.Group("/log")
		// 前端列表请求 /api/log 不带尾斜杠：log-export 同前缀路由拆分路由树节点后，
		// 根级 /:mode/mj 通配的回溯会吞掉 gin 的尾斜杠重定向，必须显式注册无斜杠路径。
		logRoute.GET("", middleware.AdminAuth(), middleware.RequirePermission(authz.MenuUsageLogs), controller.GetAllLogs)
		logRoute.GET("/", middleware.AdminAuth(), middleware.RequirePermission(authz.MenuUsageLogs), controller.GetAllLogs)
		logRoute.GET("/stat", middleware.AdminAuth(), middleware.RequirePermission(authz.MenuUsageLogs), controller.GetLogsStat)
		logRoute.GET("/self/stat", middleware.UserAuth(), controller.GetLogsSelfStat)
		logRoute.GET("/channel_affinity_usage_cache", middleware.AdminAuth(), middleware.RequirePermission(authz.SettingsModels), controller.GetChannelAffinityUsageCacheStats)
		logRoute.GET("/search", middleware.AdminAuth(), middleware.RequirePermission(authz.MenuUsageLogs), controller.SearchAllLogs)
		logRoute.GET("/self", middleware.UserAuth(), controller.GetUserLogs)
		logRoute.GET("/export", middleware.AdminAuth(), controller.ExportAllLogs)
		logRoute.GET("/self/export", middleware.UserAuth(), controller.ExportUserLogs)
		logRoute.GET("/self/search", middleware.UserAuth(), middleware.SearchRateLimit(), controller.SearchUserLogs)
		// 使用日志详情的请求/返回体快照（按需拉取，不进列表 payload），可见范围在 controller 内强制。
		logRoute.GET("/bodies", middleware.UserAuth(), controller.GetLogBodies)

		billingRoute := apiRouter.Group("/billing")
		billingRoute.Use(middleware.AdminAuth())
		billingRoute.GET("/subscription", middleware.RequirePermission(authz.MenuUserBilling), controller.GetSubscriptionBilling)
		{
			userBillingRoute := billingRoute.Group("/", middleware.RequirePermission(authz.MenuUserBilling))
			userBillingRoute.GET("/recharge", controller.GetBillingRecharge)
			userBillingRoute.GET("/recharge/export", controller.ExportBillingRecharge)
			userBillingRoute.POST("/recharge/mark", controller.MarkBillingRecharge)
			userBillingRoute.GET("/consumption", controller.GetBillingConsumption)
			userBillingRoute.GET("/consumption/export", controller.ExportBillingConsumption)

			// 渠道账单中心：上游对账（真实 tokens + 可选费率卡估算成本）。
			channelBillingRoute := billingRoute.Group("/channel", middleware.RequirePermission(authz.MenuChannelBilling))
			channelBillingRoute.GET("/models", controller.GetChannelBillingModels)
			channelBillingRoute.GET("/records", controller.GetChannelBilling)
			channelBillingRoute.GET("/records/export", controller.ExportChannelBilling)
			channelBillingRoute.GET("/details", controller.GetChannelBillingDetail)
			channelBillingRoute.GET("/details/export", controller.ExportChannelBillingDetail)
			channelBillingRoute.GET("/prices", controller.GetChannelUpstreamPrices)
			channelBillingRoute.POST("/prices", controller.SaveChannelUpstreamPrices)
			// 上游测试期额度：状态/充值/对账（盘点）。
			channelBillingRoute.GET("/upstream_billing", controller.GetChannelUpstreamBilling)
			channelBillingRoute.POST("/upstream_billing/recharge", controller.CreateChannelUpstreamRecharge)
			channelBillingRoute.GET("/upstream_billing/recharges", controller.GetChannelUpstreamRecharges)
			channelBillingRoute.POST("/upstream_billing/reconcile", controller.ReconcileChannelUpstreamBilling)
			channelBillingRoute.GET("/upstream_billing/reconciliations", controller.GetChannelUpstreamReconciliations)
		}

		// 上游进货折扣：按渠道×模型配置进货价比例，计费快照上游支付金额。
		upstreamDiscountRoute := apiRouter.Group("/upstream-discounts")
		upstreamDiscountRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.MenuUpstreamDiscounts))
		{
			upstreamDiscountRoute.GET("/", controller.GetChannelUpstreamDiscounts)
			upstreamDiscountRoute.GET("/status", controller.GetUpstreamDiscountsStatus)
			upstreamDiscountRoute.POST("/", controller.SaveChannelUpstreamDiscounts)
			// 忙闲分时计价的节假日日历（放假/调休补班），与折扣同菜单权限。
			upstreamDiscountRoute.GET("/holidays", controller.GetUpstreamHolidays)
			upstreamDiscountRoute.GET("/holidays/import", controller.ImportUpstreamHolidays)
			upstreamDiscountRoute.POST("/holidays", controller.SaveUpstreamHolidays)
		}

		// 渠道优惠（统一优惠记录）：未优惠时间窗口 + 优惠金额余额抵扣，
		// append-only 调整链审计；异步重算从渠道第一条日志按序重建口径。
		channelDiscountRoute := apiRouter.Group("/channel-discounts")
		channelDiscountRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.MenuUpstreamDiscounts))
		{
			channelDiscountRoute.GET("/", controller.GetChannelDiscounts)
			channelDiscountRoute.GET("/credit-status", controller.GetChannelDiscountCreditStatus)
			channelDiscountRoute.POST("/", controller.CreateChannelDiscount)
			channelDiscountRoute.POST("/adjust", controller.AdjustChannelDiscount)
			channelDiscountRoute.POST("/delete", controller.DeleteChannelDiscount)
			channelDiscountRoute.POST("/recalculate", controller.StartChannelDiscountRecalc)
			channelDiscountRoute.GET("/recalculate/jobs", controller.ListChannelDiscountRecalcJobs)
			channelDiscountRoute.POST("/recalculate/control", controller.ControlChannelDiscountRecalc)
		}

		// 日志异步导出：使用日志/任务日志按筛选生成 CSV，导出任务抽屉
		// 排队/进度/下载（24h 有效）/重试/删除。权限跟随对应日志菜单。
		logExportRoute := apiRouter.Group("/log-export")
		logExportRoute.Use(middleware.AdminAuth(), middleware.RequireAnyPermission(authz.MenuUsageLogs, authz.MenuTaskLogs, authz.MenuOperationsWorkbench))
		{
			logExportRoute.POST("/", controller.CreateLogExport)
			logExportRoute.GET("/", controller.ListLogExports)
			logExportRoute.GET("/download", controller.DownloadLogExport)
			logExportRoute.POST("/retry", controller.RetryLogExport)
			logExportRoute.POST("/cancel", controller.CancelLogExport)
			logExportRoute.POST("/delete", controller.DeleteLogExport)
		}

		// 运营工作台：站长看板（充值三分 / 消耗 / 上游成本 / 利润 / 企业维度 / 增长活动 / 下钻），仅管理员菜单权限。
		operationsRoute := apiRouter.Group("/operations")
		operationsRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.MenuOperationsWorkbench))
		{
			operationsRoute.GET("/workbench", controller.GetOperationsWorkbench)
			operationsRoute.GET("/workbench/breakdown", controller.GetOperationsWorkbenchBreakdown)
			operationsRoute.GET("/workbench/promotion", controller.GetOperationsWorkbenchPromotion)
			operationsRoute.GET("/workbench/detail", controller.GetOperationsWorkbenchDetail)
			// 渠道看板：用户实收 / 上游实付 / 利润（口径唯一出口 model/channel_dashboard.go）。
			operationsRoute.GET("/channel-dashboard/overview", controller.GetChannelDashboardOverview)
			operationsRoute.GET("/channel-dashboard/channels", controller.GetChannelDashboardChannels)
			operationsRoute.GET("/channel-dashboard/channel-detail", controller.GetChannelDashboardChannelDetail)
			operationsRoute.GET("/channel-dashboard/first-data", controller.GetChannelDashboardFirstData)
		}

		apiRouter.GET("/v2/releases/latest", publicReadCORS, controller.LatestReleaseFiles)
		apiRouter.GET("/v2/releases/lates", publicReadCORS, controller.LatestReleaseFiles)
		apiRouter.GET("/v2/releases/check", publicReadCORS, controller.CheckReleaseFile)
		releasePreflight := func(c *gin.Context) { c.Status(http.StatusNoContent) }
		apiRouter.OPTIONS("/v2/releases/latest", publicReadCORS, releasePreflight)
		apiRouter.OPTIONS("/v2/releases/lates", publicReadCORS, releasePreflight)
		apiRouter.OPTIONS("/v2/releases/check", publicReadCORS, releasePreflight)
		releaseFiles := apiRouter.Group("/v2/admin/releases", middleware.AdminAuth(), middleware.RequireAnyPermission(authz.MenuReleaseFiles, authz.SettingsOperations))
		releaseFiles.GET("", controller.ListReleaseFiles)
		releaseFiles.POST("", controller.SaveReleaseFile)
		releaseFiles.PUT("/:id", controller.SaveReleaseFile)
		releaseFiles.DELETE("/:id", controller.DeleteReleaseFile)

		systemTaskRoute := apiRouter.Group("/system-task")
		systemTaskRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.SettingsOperations))
		{
			systemTaskRoute.POST("/log-cleanup", controller.CreateLogCleanupSystemTask)
			systemTaskRoute.GET("/list", controller.ListSystemTasks)
			systemTaskRoute.DELETE("/history", controller.DeleteSystemTaskHistory)
			systemTaskRoute.GET("/current", controller.GetCurrentSystemTask)
			systemTaskRoute.GET("/:task_id", controller.GetSystemTask)
		}
		// 冷库配置 + 冷数据迁移（运营工作台）：整页授权，默认仅超管。
		coldStorageRoute := apiRouter.Group("/cold-storage")
		coldStorageRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.MenuColdStorage))
		{
			coldStorageRoute.GET("/config", controller.GetColdStorageConfig)
			coldStorageRoute.PUT("/config", controller.SaveColdStorageConfig)
			coldStorageRoute.POST("/config/test", controller.TestColdStorageConnection)
			coldStorageRoute.GET("/migration/status", controller.GetColdMigrationStatus)
			coldStorageRoute.POST("/migration/start", controller.StartColdMigration)
			coldStorageRoute.POST("/migration/control", controller.ControlColdMigration)
			coldStorageRoute.POST("/migration/purge", controller.StartColdMigrationPurge)
		}
		systemInfoRoute := apiRouter.Group("/system-info")
		systemInfoRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.MenuSystemInfo))
		{
			systemInfoRoute.GET("/instances", controller.ListSystemInstances)
			systemInfoRoute.GET("/sync", controller.GetNodeSync)
			systemInfoRoute.DELETE("/stale-instances", controller.DeleteStaleSystemInstances)
			systemInfoRoute.DELETE("/instances/:node_name", controller.DeleteStaleSystemInstance)
		}

		// 实验性 seedance 模型替换探针（见 controller/seedance_probe.go）：
		// 仅当 SEEDANCE_PROBE_ENABLED=true 且配了独立 Ark key 时才注册，Root 专属，
		// 不走 relay / 计费 / 任务表。删除该文件与这一块即可完全下线。
		if controller.SeedanceProbeEnabled() {
			seedanceProbeRoute := apiRouter.Group("/probe/seedance/contents/generations/tasks")
			seedanceProbeRoute.Use(middleware.RootAuth())
			{
				seedanceProbeRoute.POST("", controller.SeedanceProbeSubmit)
				seedanceProbeRoute.GET("/:id", controller.SeedanceProbeFetch)
			}
		}

		dataRoute := apiRouter.Group("/data")
		dataRoute.GET("/perf-metrics/summary", middleware.DisableCache(), middleware.AdminAuth(), controller.GetDashboardPerfMetricsSummary)
		dataRoute.GET("/", middleware.AdminAuth(), controller.GetAllQuotaDates)
		dataRoute.GET("/users", middleware.AdminAuth(), controller.GetQuotaDatesByUser)
		dataRoute.GET("/self", middleware.UserAuth(), controller.GetUserQuotaDates)
		dataRoute.GET("/flow", middleware.AdminAuth(), controller.GetAllFlowQuotaDates)
		dataRoute.GET("/flow/self", middleware.UserAuth(), controller.GetUserFlowQuotaDates)

		logRoute.Use(middleware.CORS(), middleware.CriticalRateLimit())
		{
			logRoute.GET("/token", middleware.TokenAuthReadOnly(), controller.GetLogByKey)
		}
		groupRoute := apiRouter.Group("/group")
		groupRoute.Use(middleware.AdminAuth(), middleware.RequireAnyPermission(
			authz.MenuUsers,
			authz.MenuSubscriptions,
			authz.SettingsBilling,
		))
		{
			groupRoute.GET("/", controller.GetGroups)
		}

		prefillGroupRoute := apiRouter.Group("/prefill_group")
		prefillGroupRoute.Use(middleware.AdminAuth(), middleware.RequireAnyPermission(
			authz.MenuChannels,
			authz.MenuModels,
		))
		{
			prefillGroupRoute.GET("/", controller.GetPrefillGroups)
			prefillGroupRoute.POST("/", controller.CreatePrefillGroup)
			prefillGroupRoute.PUT("/", controller.UpdatePrefillGroup)
			prefillGroupRoute.DELETE("/:id", controller.DeletePrefillGroup)
		}

		mjRoute := apiRouter.Group("/mj")
		mjRoute.GET("/self", middleware.UserAuth(), controller.GetUserMidjourney)
		mjRoute.GET("/", middleware.AdminAuth(), middleware.RequirePermission(authz.MenuTaskLogs), controller.GetAllMidjourney)

		taskRoute := apiRouter.Group("/task")
		{
			taskRoute.GET("/self", middleware.UserAuth(), controller.GetUserTask)
			taskRoute.GET("", middleware.AdminAuth(), middleware.RequirePermission(authz.MenuTaskLogs), controller.GetAllTask)
			taskRoute.GET("/", middleware.AdminAuth(), middleware.RequirePermission(authz.MenuTaskLogs), controller.GetAllTask)
			taskRoute.GET("/:task_id/artifacts", middleware.UserAuth(), controller.GetDashboardTaskArtifacts)
			// 管理员手动补录：重新回源上游并结算单个任务（找回被超时清扫丢弃的结果）。
			taskRoute.POST("/:task_id/refetch", middleware.AdminAuth(), middleware.RequirePermission(authz.MenuTaskLogs), controller.AdminRefetchTask)
		}

		vendorRoute := apiRouter.Group("/vendors")
		vendorRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.MenuModels))
		{
			vendorRoute.POST("/operations/preview", controller.PreviewVendorOperation)
			vendorRoute.POST("/operations", controller.ApplyVendorOperation)
			vendorRoute.GET("/", controller.GetAllVendors)
			vendorRoute.GET("/search", controller.SearchVendors)
			vendorRoute.GET("/:id", controller.GetVendorMeta)
			vendorRoute.POST("/", controller.CreateVendorMeta)
			vendorRoute.PUT("/", controller.UpdateVendorMeta)
			vendorRoute.DELETE("/:id", controller.DeleteVendorMeta)
		}

		modelsRoute := apiRouter.Group("/models")
		modelsRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.MenuModels))
		{
			modelsRoute.GET("/sync_upstream/preview", controller.SyncUpstreamPreview)
			modelsRoute.POST("/sync_upstream", controller.SyncUpstreamModels)
			modelsRoute.POST("/delete", controller.BatchDeleteModelMeta)
			modelsRoute.GET("/missing", controller.GetMissingModels)
			modelsRoute.GET("/square_usage", controller.GetModelSquareUsage)
			modelsRoute.GET("/", controller.GetAllModelsMeta)
			modelsRoute.GET("/search", controller.SearchModelsMeta)
			modelsRoute.GET("/:id", controller.GetModelMeta)
			modelsRoute.POST("/", controller.CreateModelMeta)
			modelsRoute.PUT("/", controller.UpdateModelMeta)
			modelsRoute.DELETE("/:id", controller.DeleteModelMeta)
		}

		// 部署设置同时供模型菜单与「系统设置-模型与路由」使用，其余部署接口归属模型菜单。
		deploymentsRoute := apiRouter.Group("/deployments")
		deploymentsRoute.Use(middleware.AdminAuth())
		{
			deploymentSettingsPermission := middleware.RequireAnyPermission(authz.MenuModels, authz.SettingsModels)
			deploymentsRoute.GET("/settings", deploymentSettingsPermission, controller.GetModelDeploymentSettings)
			deploymentsRoute.POST("/settings/test-connection", deploymentSettingsPermission, controller.TestIoNetConnection)

			modelDeploymentsRoute := deploymentsRoute.Group("/", middleware.RequirePermission(authz.MenuModels))
			modelDeploymentsRoute.GET("/", controller.GetAllDeployments)
			modelDeploymentsRoute.GET("/search", controller.SearchDeployments)
			modelDeploymentsRoute.POST("/test-connection", controller.TestIoNetConnection)
			modelDeploymentsRoute.GET("/hardware-types", controller.GetHardwareTypes)
			modelDeploymentsRoute.GET("/locations", controller.GetLocations)
			modelDeploymentsRoute.GET("/available-replicas", controller.GetAvailableReplicas)
			modelDeploymentsRoute.POST("/price-estimation", controller.GetPriceEstimation)
			modelDeploymentsRoute.GET("/check-name", controller.CheckClusterNameAvailability)
			modelDeploymentsRoute.POST("/", controller.CreateDeployment)

			modelDeploymentsRoute.GET("/:id", controller.GetDeployment)
			modelDeploymentsRoute.GET("/:id/logs", controller.GetDeploymentLogs)
			modelDeploymentsRoute.GET("/:id/containers", controller.ListDeploymentContainers)
			modelDeploymentsRoute.GET("/:id/containers/:container_id", controller.GetContainerDetails)
			modelDeploymentsRoute.PUT("/:id", controller.UpdateDeployment)
			modelDeploymentsRoute.PUT("/:id/name", controller.UpdateDeploymentName)
			modelDeploymentsRoute.POST("/:id/extend", controller.ExtendDeployment)
			modelDeploymentsRoute.DELETE("/:id", controller.DeleteDeployment)
		}
	}
}
