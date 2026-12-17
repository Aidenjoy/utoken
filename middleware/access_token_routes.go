package middleware

import (
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
)

type accessTokenRuleKind int

const (
	// accessTokenRuleScope requires the token to carry scope.
	accessTokenRuleScope accessTokenRuleKind = iota + 1
	// accessTokenRuleAny accepts every valid scoped token; the handler applies
	// its own checks.
	accessTokenRuleAny
	// accessTokenRuleSession rejects every access token, legacy ones included.
	accessTokenRuleSession
)

type accessTokenRouteRule struct {
	kind  accessTokenRuleKind
	scope string
}

var (
	accessTokenAnyRule     = accessTokenRouteRule{kind: accessTokenRuleAny}
	accessTokenSessionRule = accessTokenRouteRule{kind: accessTokenRuleSession}
)

func accessTokenScopeRule(scope string) accessTokenRouteRule {
	return accessTokenRouteRule{kind: accessTokenRuleScope, scope: scope}
}

// accessTokenRouteRules declares the token rule of every dashboard route that
// is not guarded by RequirePermission, keyed by method and gin full path.
// Casbin-guarded routes declare themselves through
// DeclareAccessTokenPermissionRoute when they are registered.
var accessTokenRouteRules = map[string]accessTokenRouteRule{
	// router/api-router.go: top level
	"GET /api/models":                     accessTokenScopeRule("profile:read"),
	"GET /api/status/test":                accessTokenScopeRule("log:read"),
	"GET /api/pricing":                    accessTokenAnyRule,
	"GET /api/perf-metrics/summary":       accessTokenAnyRule,
	"GET /api/perf-metrics":               accessTokenAnyRule,
	"GET /api/rankings":                   accessTokenAnyRule,
	"POST /api/oauth/state":               accessTokenSessionRule,
	"POST /api/oauth/email/bind/start":    accessTokenScopeRule("account_security:write"),
	"POST /api/oauth/email/bind/resend":   accessTokenScopeRule("account_security:write"),
	"POST /api/oauth/email/bind":          accessTokenScopeRule("account_security:write"),
	"POST /api/oauth/wechat/bind":         accessTokenScopeRule("account_security:write"),
	"POST /api/oauth/telegram/bind/start": accessTokenSessionRule,
	"GET /api/oauth/:provider":            accessTokenSessionRule,
	"GET /api/verify/methods":             accessTokenAnyRule,
	"POST /api/verify":                    accessTokenAnyRule,

	// router/api-router.go: /api/user (self)
	"GET /api/user/sessions":                       accessTokenSessionRule,
	"DELETE /api/user/sessions/:sid":               accessTokenSessionRule,
	"POST /api/user/sessions/revoke-others":        accessTokenSessionRule,
	"GET /api/user/self/groups":                    accessTokenScopeRule("profile:read"),
	"GET /api/user/self":                           accessTokenScopeRule("profile:read"),
	"GET /api/user/models":                         accessTokenScopeRule("profile:read"),
	"PUT /api/user/self":                           accessTokenScopeRule("profile:write"),
	"DELETE /api/user/self":                        accessTokenScopeRule("account_security:write"),
	"GET /api/user/access_tokens":                  accessTokenSessionRule,
	"GET /api/user/access_tokens/catalog":          accessTokenSessionRule,
	"GET /api/user/access_tokens/scopes":           accessTokenSessionRule,
	"POST /api/user/access_tokens":                 accessTokenSessionRule,
	"PATCH /api/user/access_tokens/:id":            accessTokenSessionRule,
	"DELETE /api/user/access_tokens/:id":           accessTokenSessionRule,
	"DELETE /api/user/access_tokens/legacy":        accessTokenSessionRule,
	"GET /api/user/passkey":                        accessTokenScopeRule("account_security:read"),
	"POST /api/user/passkey/register/begin":        accessTokenScopeRule("account_security:write"),
	"POST /api/user/passkey/register/finish":       accessTokenScopeRule("account_security:write"),
	"POST /api/user/passkey/verify/begin":          accessTokenAnyRule,
	"POST /api/user/passkey/verify/finish":         accessTokenAnyRule,
	"DELETE /api/user/passkey":                     accessTokenScopeRule("account_security:write"),
	"GET /api/user/aff":                            accessTokenScopeRule("wallet:read"),
	"GET /api/user/topup/info":                     accessTokenScopeRule("wallet:read"),
	"GET /api/user/topup/self":                     accessTokenScopeRule("wallet:read"),
	"POST /api/user/topup":                         accessTokenScopeRule("wallet:write"),
	"POST /api/user/pay":                           accessTokenScopeRule("wallet:write"),
	"POST /api/user/amount":                        accessTokenScopeRule("wallet:read"),
	"POST /api/user/stripe/pay":                    accessTokenScopeRule("wallet:write"),
	"POST /api/user/stripe/amount":                 accessTokenScopeRule("wallet:read"),
	"POST /api/user/creem/pay":                     accessTokenScopeRule("wallet:write"),
	"POST /api/user/waffo/amount":                  accessTokenScopeRule("wallet:read"),
	"POST /api/user/waffo/pay":                     accessTokenScopeRule("wallet:write"),
	"POST /api/user/waffo-pancake/amount":          accessTokenScopeRule("wallet:read"),
	"POST /api/user/waffo-pancake/pay":             accessTokenScopeRule("wallet:write"),
	"POST /api/user/aff_transfer":                  accessTokenScopeRule("wallet:write"),
	"PUT /api/user/setting":                        accessTokenScopeRule("profile:write"),
	"GET /api/user/2fa/status":                     accessTokenScopeRule("account_security:read"),
	"POST /api/user/2fa/setup":                     accessTokenScopeRule("account_security:write"),
	"POST /api/user/2fa/enable":                    accessTokenScopeRule("account_security:write"),
	"POST /api/user/2fa/disable":                   accessTokenScopeRule("account_security:write"),
	"POST /api/user/2fa/backup_codes":              accessTokenScopeRule("account_security:write"),
	"GET /api/user/checkin":                        accessTokenScopeRule("wallet:read"),
	"POST /api/user/checkin":                       accessTokenScopeRule("wallet:write"),
	"GET /api/user/oauth/bindings":                 accessTokenScopeRule("account_security:read"),
	"DELETE /api/user/oauth/bindings/:provider_id": accessTokenScopeRule("account_security:write"),

	// router/api-router.go: /api/user (admin)
	"GET /api/user/":                                   accessTokenScopeRule("user:read"),
	"GET /api/user/topup":                              accessTokenScopeRule("billing:read"),
	"POST /api/user/topup/complete":                    accessTokenScopeRule("billing:write"),
	"GET /api/user/search":                             accessTokenScopeRule("user:read"),
	"GET /api/user/:id/oauth/bindings":                 accessTokenScopeRule("user:read"),
	"DELETE /api/user/:id/oauth/bindings/:provider_id": accessTokenScopeRule("user:write"),
	"DELETE /api/user/:id/bindings/:binding_type":      accessTokenScopeRule("user:write"),
	"GET /api/user/:id":                                accessTokenScopeRule("user:read"),
	"POST /api/user/":                                  accessTokenScopeRule("user:write"),
	"POST /api/user/manage":                            accessTokenScopeRule("user:write"),
	"PUT /api/user/":                                   accessTokenScopeRule("user:write"),
	"DELETE /api/user/:id":                             accessTokenScopeRule("user:write"),
	"DELETE /api/user/:id/reset_passkey":               accessTokenScopeRule("user:write"),
	"GET /api/user/2fa/stats":                          accessTokenScopeRule("user:read"),
	"DELETE /api/user/:id/2fa":                         accessTokenScopeRule("user:write"),

	// router/api-router.go: /api/subscription
	"GET /api/subscription/plans":                                    accessTokenScopeRule("wallet:read"),
	"GET /api/subscription/self":                                     accessTokenScopeRule("wallet:read"),
	"PUT /api/subscription/self/preference":                          accessTokenScopeRule("wallet:write"),
	"POST /api/subscription/balance/pay":                             accessTokenScopeRule("wallet:write"),
	"POST /api/subscription/epay/pay":                                accessTokenScopeRule("wallet:write"),
	"POST /api/subscription/stripe/pay":                              accessTokenScopeRule("wallet:write"),
	"POST /api/subscription/creem/pay":                               accessTokenScopeRule("wallet:write"),
	"POST /api/subscription/waffo-pancake/pay":                       accessTokenScopeRule("wallet:write"),
	"GET /api/subscription/admin/plans":                              accessTokenScopeRule("billing:read"),
	"POST /api/subscription/admin/plans":                             accessTokenScopeRule("billing:write"),
	"PUT /api/subscription/admin/plans/:id":                          accessTokenScopeRule("billing:write"),
	"PATCH /api/subscription/admin/plans/:id":                        accessTokenScopeRule("billing:write"),
	"POST /api/subscription/admin/bind":                              accessTokenScopeRule("billing:write"),
	"POST /api/subscription/admin/plans/:id/subscriptions/reset":     accessTokenScopeRule("billing:write"),
	"GET /api/subscription/admin/users/:id/subscriptions":            accessTokenScopeRule("billing:read"),
	"POST /api/subscription/admin/users/:id/subscriptions":           accessTokenScopeRule("billing:write"),
	"POST /api/subscription/admin/users/:id/subscriptions/reset":     accessTokenScopeRule("billing:write"),
	"POST /api/subscription/admin/user_subscriptions/:id/invalidate": accessTokenScopeRule("billing:write"),
	"DELETE /api/subscription/admin/user_subscriptions/:id":          accessTokenScopeRule("billing:write"),

	// router/api-router.go: /api/option
	"GET /api/option/":                                           accessTokenScopeRule("option:read"),
	"GET /api/option/request_policy":                             accessTokenScopeRule("option:read"),
	"PATCH /api/option/request_policy":                           accessTokenScopeRule("option:write"),
	"PUT /api/option/":                                           accessTokenScopeRule("option:write"),
	"PUT /api/option/passkey/domains":                            accessTokenScopeRule("option:write"),
	"GET /api/option/model_pricing":                              accessTokenScopeRule("option:read"),
	"GET /api/option/model_pricing/issues":                       accessTokenScopeRule("option:read"),
	"PATCH /api/option/model_pricing":                            accessTokenScopeRule("option:write"),
	"POST /api/option/model_pricing/convert":                     accessTokenScopeRule("option:read"),
	"POST /api/option/model_pricing/preview":                     accessTokenScopeRule("option:read"),
	"POST /api/option/payment_compliance":                        accessTokenSessionRule,
	"GET /api/option/channel_affinity_cache":                     accessTokenScopeRule("option:read"),
	"DELETE /api/option/channel_affinity_cache":                  accessTokenScopeRule("option:write"),
	"POST /api/option/rest_model_ratio":                          accessTokenScopeRule("option:write"),
	"GET /api/option/waffo-pancake/catalog":                      accessTokenScopeRule("option:read"),
	"POST /api/option/waffo-pancake/pair":                        accessTokenScopeRule("option:write"),
	"POST /api/option/waffo-pancake/save":                        accessTokenScopeRule("option:write"),
	"POST /api/option/waffo-pancake/subscription-product":        accessTokenScopeRule("option:write"),
	"GET /api/option/waffo-pancake/subscription-product-options": accessTokenScopeRule("option:read"),

	// router/api-router.go: /api/custom-oauth-provider, /api/ratio_sync
	"POST /api/custom-oauth-provider/discovery": accessTokenScopeRule("option:write"),
	"GET /api/custom-oauth-provider/":           accessTokenScopeRule("option:read"),
	"GET /api/custom-oauth-provider/:id":        accessTokenScopeRule("option:read"),
	"POST /api/custom-oauth-provider/":          accessTokenScopeRule("option:write"),
	"PUT /api/custom-oauth-provider/:id":        accessTokenScopeRule("option:write"),
	"DELETE /api/custom-oauth-provider/:id":     accessTokenScopeRule("option:write"),
	"GET /api/ratio_sync/channels":              accessTokenScopeRule("option:read"),
	"POST /api/ratio_sync/fetch":                accessTokenScopeRule("option:write"),

	// router/api-router.go: /api/performance, /api/system-task, /api/system-info
	"GET /api/performance/stats":                   accessTokenScopeRule("ops:read"),
	"DELETE /api/performance/disk_cache":           accessTokenScopeRule("ops:write"),
	"POST /api/performance/reset_stats":            accessTokenScopeRule("ops:write"),
	"POST /api/performance/gc":                     accessTokenScopeRule("ops:write"),
	"GET /api/performance/logs":                    accessTokenScopeRule("ops:read"),
	"DELETE /api/performance/logs":                 accessTokenScopeRule("ops:write"),
	"POST /api/system-task/log-cleanup":            accessTokenScopeRule("ops:write"),
	"GET /api/system-task/list":                    accessTokenScopeRule("ops:read"),
	"DELETE /api/system-task/history":              accessTokenScopeRule("ops:write"),
	"GET /api/system-task/current":                 accessTokenScopeRule("ops:read"),
	"GET /api/system-task/:task_id":                accessTokenScopeRule("ops:read"),
	"GET /api/system-info/instances":               accessTokenScopeRule("ops:read"),
	"GET /api/system-info/sync":                    accessTokenScopeRule("ops:read"),
	"DELETE /api/system-info/stale-instances":      accessTokenScopeRule("ops:write"),
	"DELETE /api/system-info/instances/:node_name": accessTokenScopeRule("ops:write"),

	// router/api-router.go: /api/plugin/task
	"GET /api/plugin/task":                           accessTokenScopeRule("plugin:read"),
	"POST /api/plugin/task":                          accessTokenScopeRule("plugin:write"),
	"PUT /api/plugin/task":                           accessTokenScopeRule("plugin:write"),
	"GET /api/plugin/task/runtime/status":            accessTokenScopeRule("plugin:read"),
	"GET /api/plugin/task/marketplace/sources":       accessTokenScopeRule("plugin:read"),
	"PUT /api/plugin/task/marketplace/sources":       accessTokenScopeRule("plugin:write"),
	"GET /api/plugin/task/:key":                      accessTokenScopeRule("plugin:read"),
	"GET /api/plugin/task/:key/icon":                 accessTokenScopeRule("plugin:read"),
	"GET /api/plugin/task/:key/versions":             accessTokenScopeRule("plugin:read"),
	"POST /api/plugin/task/:key/activate":            accessTokenScopeRule("plugin:write"),
	"POST /api/plugin/task/:key/status":              accessTokenScopeRule("plugin:write"),
	"POST /api/plugin/task/:key/dryrun":              accessTokenScopeRule("plugin:write"),
	"DELETE /api/plugin/task/:key/versions/:version": accessTokenScopeRule("plugin:write"),
	// router/api-router.go: /api/request_plugin
	"PUT /api/request_plugin/instances": accessTokenScopeRule("plugin:write"),
	"POST /api/request_plugin/dry_run":  accessTokenScopeRule("plugin:write"),

	// router/channel-router.go: the key route is RootAuth, not Casbin-guarded.
	"POST /api/channel/:id/key": accessTokenScopeRule(service.AccessTokenScopeOf(authz.ChannelSecretView)),

	// router/authz-router.go
	"GET /api/authz/catalog": accessTokenScopeRule("user:read"),

	// router/api-router.go: /api/token
	"GET /api/token/":            accessTokenScopeRule("api_key:read"),
	"GET /api/token/search":      accessTokenScopeRule("api_key:read"),
	"GET /api/token/auto-groups": accessTokenScopeRule("api_key:read"),
	"GET /api/token/:id":         accessTokenScopeRule("api_key:read"),
	"POST /api/token/:id/key":    accessTokenScopeRule("api_key:reveal"),
	"POST /api/token/":           accessTokenScopeRule("api_key:write"),
	"PUT /api/token/":            accessTokenScopeRule("api_key:write"),
	"DELETE /api/token/:id":      accessTokenScopeRule("api_key:write"),
	"POST /api/token/batch":      accessTokenScopeRule("api_key:write"),
	"POST /api/token/batch/keys": accessTokenScopeRule("api_key:reveal"),

	// router/api-router.go: /api/redemption
	"GET /api/redemption/":           accessTokenScopeRule("redemption:read"),
	"GET /api/redemption/search":     accessTokenScopeRule("redemption:read"),
	"GET /api/redemption/:id":        accessTokenScopeRule("redemption:read"),
	"POST /api/redemption/":          accessTokenScopeRule("redemption:write"),
	"POST /api/redemption/batch":     accessTokenScopeRule("redemption:write"),
	"PUT /api/redemption/":           accessTokenScopeRule("redemption:write"),
	"DELETE /api/redemption/invalid": accessTokenScopeRule("redemption:write"),
	"DELETE /api/redemption/:id":     accessTokenScopeRule("redemption:write"),

	// router/api-router.go: /api/audit, /api/log, /api/data
	"GET /api/audit/self":                       accessTokenScopeRule("usage:read"),
	"GET /api/log/":                             accessTokenScopeRule("log:read"),
	"GET /api/log/stat":                         accessTokenScopeRule("log:read"),
	"GET /api/log/self/stat":                    accessTokenScopeRule("usage:read"),
	"GET /api/log/channel_affinity_usage_cache": accessTokenScopeRule("log:read"),
	"GET /api/log/search":                       accessTokenScopeRule("log:read"),
	"GET /api/log/self":                         accessTokenScopeRule("usage:read"),
	"GET /api/log/self/search":                  accessTokenScopeRule("usage:read"),
	"GET /api/log/export":                       accessTokenScopeRule("log:read"),
	"GET /api/log/self/export":                  accessTokenScopeRule("usage:read"),
	"GET /api/data/":                            accessTokenScopeRule("log:read"),
	"GET /api/data/perf-metrics/summary":        accessTokenScopeRule("log:read"),
	"GET /api/data/users":                       accessTokenScopeRule("log:read"),
	"GET /api/data/self":                        accessTokenScopeRule("usage:read"),
	"GET /api/data/flow":                        accessTokenScopeRule("log:read"),
	"GET /api/data/flow/self":                   accessTokenScopeRule("usage:read"),

	// router/api-router.go: /api/group, /api/prefill_group
	"GET /api/group/":               accessTokenScopeRule("group:read"),
	"GET /api/prefill_group/":       accessTokenScopeRule("group:read"),
	"POST /api/prefill_group/":      accessTokenScopeRule("group:write"),
	"PUT /api/prefill_group/":       accessTokenScopeRule("group:write"),
	"DELETE /api/prefill_group/:id": accessTokenScopeRule("group:write"),

	// router/api-router.go: /api/mj, /api/task
	"GET /api/mj/self":                 accessTokenScopeRule("usage:read"),
	"GET /api/mj/":                     accessTokenScopeRule("log:read"),
	"GET /api/task/self":               accessTokenScopeRule("usage:read"),
	"GET /api/task":                    accessTokenScopeRule("log:read"),
	"GET /api/task/:task_id/artifacts": accessTokenScopeRule("usage:read"),

	// router/api-router.go: /api/vendors, /api/models (admin)
	"POST /api/vendors/operations/preview":  accessTokenScopeRule("model:read"),
	"POST /api/vendors/operations":          accessTokenScopeRule("model:write"),
	"GET /api/vendors/":                     accessTokenScopeRule("model:read"),
	"GET /api/vendors/search":               accessTokenScopeRule("model:read"),
	"GET /api/vendors/:id":                  accessTokenScopeRule("model:read"),
	"POST /api/vendors/":                    accessTokenScopeRule("model:write"),
	"PUT /api/vendors/":                     accessTokenScopeRule("model:write"),
	"DELETE /api/vendors/:id":               accessTokenScopeRule("model:write"),
	"GET /api/models/sync_upstream/preview": accessTokenScopeRule("model:read"),
	"POST /api/models/sync_upstream":        accessTokenScopeRule("model:write"),
	"POST /api/models/delete":               accessTokenScopeRule("model:write"),
	"GET /api/models/missing":               accessTokenScopeRule("model:read"),
	"GET /api/models/square_usage":          accessTokenScopeRule("log:read"),
	"GET /api/models/":                      accessTokenScopeRule("model:read"),
	"GET /api/models/search":                accessTokenScopeRule("model:read"),
	"GET /api/models/:id":                   accessTokenScopeRule("model:read"),
	"POST /api/models/":                     accessTokenScopeRule("model:write"),
	"PUT /api/models/":                      accessTokenScopeRule("model:write"),
	"DELETE /api/models/:id":                accessTokenScopeRule("model:write"),

	// router/api-router.go: /api/deployments
	"GET /api/deployments/settings":                     accessTokenScopeRule("deployment:read"),
	"POST /api/deployments/settings/test-connection":    accessTokenScopeRule("deployment:write"),
	"GET /api/deployments/":                             accessTokenScopeRule("deployment:read"),
	"GET /api/deployments/search":                       accessTokenScopeRule("deployment:read"),
	"POST /api/deployments/test-connection":             accessTokenScopeRule("deployment:write"),
	"GET /api/deployments/hardware-types":               accessTokenScopeRule("deployment:read"),
	"GET /api/deployments/locations":                    accessTokenScopeRule("deployment:read"),
	"GET /api/deployments/available-replicas":           accessTokenScopeRule("deployment:read"),
	"POST /api/deployments/price-estimation":            accessTokenScopeRule("deployment:read"),
	"GET /api/deployments/check-name":                   accessTokenScopeRule("deployment:read"),
	"POST /api/deployments/":                            accessTokenScopeRule("deployment:write"),
	"GET /api/deployments/:id":                          accessTokenScopeRule("deployment:read"),
	"GET /api/deployments/:id/logs":                     accessTokenScopeRule("deployment:read"),
	"GET /api/deployments/:id/containers":               accessTokenScopeRule("deployment:read"),
	"GET /api/deployments/:id/containers/:container_id": accessTokenScopeRule("deployment:read"),
	"PUT /api/deployments/:id":                          accessTokenScopeRule("deployment:write"),
	"PUT /api/deployments/:id/name":                     accessTokenScopeRule("deployment:write"),
	"POST /api/deployments/:id/extend":                  accessTokenScopeRule("deployment:write"),
	"DELETE /api/deployments/:id":                       accessTokenScopeRule("deployment:write"),

	// router/relay-router.go
	"POST /pg/chat/completions": accessTokenSessionRule,

	// The fork's own dashboard surfaces. Each entry states the credential the
	// route actually accepts after the merge:
	//
	//   * a route the fork guards with one Casbin permission declares that
	//     permission as its scope, which is the same rule upstream derives from
	//     handlePermissionRoute. The fork applies these through a group-level
	//     RequirePermission, so nothing declares them at registration time.
	//   * a route guarded only by a role, by several acceptable permissions, or
	//     by an ownership check inside the handler declares "any": the token has
	//     to be valid, and the guard already in place decides.
	//   * a route authenticated by something other than a dashboard credential
	//     (desktop bearer, Ark signature, API key) or a playground surface that
	//     refuses delegated tokens declares "session", matching the rule upstream
	//     picked for POST /pg/chat/completions.
	// router/api-router.go: /api/user additions on top of the upstream set
	"PUT /api/user/:id/agent":           accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUsers)),
	"PUT /api/user/:id/email":           accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUsers)),
	"GET /api/user/:id/model_discounts": accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUsers)),
	"PUT /api/user/:id/model_discounts": accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUsers)),
	"PUT /api/user/:id/token_rate":      accessTokenAnyRule,
	"GET /api/user/self/wallet_summary": accessTokenScopeRule("wallet:read"),
	// router/api-router.go: /api/token additions on top of the upstream set
	"POST /api/token/:id/access-key":       accessTokenScopeRule("api_key:reveal"),
	"POST /api/token/:id/access-key/reset": accessTokenScopeRule("api_key:write"),
	"GET /api/token/video-channels":        accessTokenScopeRule("api_key:read"),
	"GET /api/token/video-options":         accessTokenScopeRule("api_key:read"),
	// router/api-router.go: /api/log additions on top of the upstream set
	"GET /api/log":        accessTokenScopeRule("log:read"),
	"GET /api/log/bodies": accessTokenScopeRule("usage:read"),
	// router/api-router.go: /api/task additions on top of the upstream set
	"GET /api/task/":                  accessTokenScopeRule("log:read"),
	"POST /api/task/:task_id/refetch": accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuTaskLogs)),
	// router/api-router.go: subscription billing page
	"GET /api/subscription/admin/billing": accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuSubscriptionBilling)),
	// router/api-router.go: /api/billing (user and channel billing centre)
	"GET /api/billing/channel/details":                          accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannelBilling)),
	"GET /api/billing/channel/details/export":                   accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannelBilling)),
	"GET /api/billing/channel/models":                           accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannelBilling)),
	"GET /api/billing/channel/prices":                           accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannelBilling)),
	"POST /api/billing/channel/prices":                          accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannelBilling)),
	"GET /api/billing/channel/records":                          accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannelBilling)),
	"GET /api/billing/channel/records/export":                   accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannelBilling)),
	"GET /api/billing/channel/upstream_billing":                 accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannelBilling)),
	"POST /api/billing/channel/upstream_billing/recharge":       accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannelBilling)),
	"GET /api/billing/channel/upstream_billing/recharges":       accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannelBilling)),
	"POST /api/billing/channel/upstream_billing/reconcile":      accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannelBilling)),
	"GET /api/billing/channel/upstream_billing/reconciliations": accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannelBilling)),
	"GET /api/billing/consumption":                              accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUserBilling)),
	"GET /api/billing/consumption/export":                       accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUserBilling)),
	"GET /api/billing/recharge":                                 accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUserBilling)),
	"GET /api/billing/recharge/export":                          accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUserBilling)),
	"POST /api/billing/recharge/mark":                           accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUserBilling)),
	"GET /api/billing/subscription":                             accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUserBilling)),
	// router/channel-router.go: the fork guards the whole page with menu/channels
	"GET /api/channel":                               accessTokenAnyRule,
	"POST /api/channel":                              accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"PUT /api/channel":                               accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/":                              accessTokenAnyRule,
	"POST /api/channel/":                             accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"PUT /api/channel/":                              accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"DELETE /api/channel/:id":                        accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/:id":                           accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/:id/codex/refresh":            accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/:id/codex/usage":               accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/:id/codex/usage/reset":        accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/:id/codex/usage/reset-credits": accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/:id/plugin_credentials":        accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/:id/plugin_login":             accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/:id/plugin_login/continue":    accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/:id/sglang/status":             accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/:id/status":                   accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/:id/vllm/status":               accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/batch":                        accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/batch/tag":                    accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/bound_tokens":                  accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/copy/:id":                     accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/default_base_urls":             accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"DELETE /api/channel/disabled":                   accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/fetch_models":                 accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/fetch_models/:id":              accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/fix":                          accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/models":                        accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/models_enabled":                accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/multi_key/manage":             accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"DELETE /api/channel/ollama/delete":              accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/ollama/pull":                  accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/ollama/pull/stream":           accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/ollama/version/:id":            accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/ops":                           accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/plugin_login/callback":        accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/priority/order":                accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/priority/reorder":             accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/rebind_tokens":                accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/search":                        accessTokenAnyRule,
	"POST /api/channel/status/batch":                 accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"PUT /api/channel/tag":                           accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/tag/disabled":                 accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/tag/enabled":                  accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/tag/models":                    accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/test":                          accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/test/:id":                      accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/update_balance":                accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/update_balance/:id":            accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"GET /api/channel/update_balance/task/:task_id":  accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/upstream_updates/apply":       accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/upstream_updates/apply_all":   accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/upstream_updates/detect":      accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	"POST /api/channel/upstream_updates/detect_all":  accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuChannels)),
	// router/api-router.go: /api/channel-discounts
	"GET /api/channel-discounts/":                     accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUpstreamDiscounts)),
	"POST /api/channel-discounts/":                    accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUpstreamDiscounts)),
	"POST /api/channel-discounts/adjust":              accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUpstreamDiscounts)),
	"GET /api/channel-discounts/credit-status":        accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUpstreamDiscounts)),
	"POST /api/channel-discounts/delete":              accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUpstreamDiscounts)),
	"POST /api/channel-discounts/recalculate":         accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUpstreamDiscounts)),
	"POST /api/channel-discounts/recalculate/control": accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUpstreamDiscounts)),
	"GET /api/channel-discounts/recalculate/jobs":     accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUpstreamDiscounts)),
	// router/api-router.go: /api/upstream-discounts
	"GET /api/upstream-discounts/":                accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUpstreamDiscounts)),
	"POST /api/upstream-discounts/":               accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUpstreamDiscounts)),
	"GET /api/upstream-discounts/holidays":        accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUpstreamDiscounts)),
	"POST /api/upstream-discounts/holidays":       accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUpstreamDiscounts)),
	"GET /api/upstream-discounts/holidays/import": accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUpstreamDiscounts)),
	"GET /api/upstream-discounts/status":          accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUpstreamDiscounts)),
	// router/api-router.go: /api/coupon
	"GET /api/coupon/admin/coupons":             accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuCoupons)),
	"POST /api/coupon/admin/coupons":            accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuCoupons)),
	"GET /api/coupon/admin/coupons/:id/records": accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuCoupons)),
	"POST /api/coupon/admin/coupons/:id/revoke": accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuCoupons)),
	"GET /api/coupon/self":                      accessTokenAnyRule,
	// router/api-router.go: /api/discount_template
	"GET /api/discount_template/":                  accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuDiscountTemplates)),
	"POST /api/discount_template/":                 accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuDiscountTemplates)),
	"DELETE /api/discount_template/:id":            accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuDiscountTemplates)),
	"PUT /api/discount_template/:id":               accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuDiscountTemplates)),
	"GET /api/discount_template/:id/users":         accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuDiscountTemplates)),
	"POST /api/discount_template/:id/users":        accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUsers)),
	"POST /api/discount_template/:id/users/remove": accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuUsers)),
	"GET /api/discount_template/all":               accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuDiscountTemplates)),
	// router/api-router.go: /api/asset (source asset sync)
	"POST /api/asset/channel-sync":                    accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuAssetSync)),
	"GET /api/asset/channel/:channelId/assets":        accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuAssetSync)),
	"DELETE /api/asset/channel/:channelId/assets/:id": accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuAssetSync)),
	"GET /api/asset/channels":                         accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuAssetSync)),
	"POST /api/asset/sync":                            accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuAssetSync)),
	"GET /api/asset/sync/status":                      accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuAssetSync)),
	// router/api-router.go: /api/model_info
	"GET /api/model_info": accessTokenAnyRule,
	"PUT /api/model_info": accessTokenAnyRule,
	// router/api-router.go: /api/operations (operations workbench)
	"GET /api/operations/channel-dashboard/channel-detail": accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuOperationsWorkbench)),
	"GET /api/operations/channel-dashboard/channels":       accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuOperationsWorkbench)),
	"GET /api/operations/channel-dashboard/first-data":     accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuOperationsWorkbench)),
	"GET /api/operations/channel-dashboard/overview":       accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuOperationsWorkbench)),
	"GET /api/operations/workbench":                        accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuOperationsWorkbench)),
	"GET /api/operations/workbench/breakdown":              accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuOperationsWorkbench)),
	"GET /api/operations/workbench/detail":                 accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuOperationsWorkbench)),
	"GET /api/operations/workbench/promotion":              accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuOperationsWorkbench)),
	// router/api-router.go: /api/cold-storage
	"GET /api/cold-storage/config":             accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuColdStorage)),
	"PUT /api/cold-storage/config":             accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuColdStorage)),
	"POST /api/cold-storage/config/test":       accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuColdStorage)),
	"POST /api/cold-storage/migration/control": accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuColdStorage)),
	"POST /api/cold-storage/migration/purge":   accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuColdStorage)),
	"POST /api/cold-storage/migration/start":   accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuColdStorage)),
	"GET /api/cold-storage/migration/status":   accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuColdStorage)),
	// router/api-router.go: /api/log-export
	"GET /api/log-export/":         accessTokenAnyRule,
	"POST /api/log-export/":        accessTokenAnyRule,
	"POST /api/log-export/cancel":  accessTokenAnyRule,
	"POST /api/log-export/delete":  accessTokenAnyRule,
	"GET /api/log-export/download": accessTokenAnyRule,
	"POST /api/log-export/retry":   accessTokenAnyRule,
	// router/api-router.go: reseller (agent) administration and self-service
	"GET /api/agent/admin/agents":                         accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuAgents)),
	"POST /api/agent/admin/agents":                        accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuAgents)),
	"DELETE /api/agent/admin/agents/:id":                  accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuAgents)),
	"PUT /api/agent/admin/agents/:id":                     accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuAgents)),
	"GET /api/agent/admin/codes":                          accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuAgents)),
	"POST /api/agent/admin/codes":                         accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuAgents)),
	"PUT /api/agent/admin/codes/:id":                      accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuAgents)),
	"GET /api/agent/admin/models":                         accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuAgents)),
	"GET /api/agent/billing/consumption":                  accessTokenAnyRule,
	"GET /api/agent/billing/consumption/export":           accessTokenAnyRule,
	"GET /api/agent/billing/recharge":                     accessTokenAnyRule,
	"GET /api/agent/billing/recharge/export":              accessTokenAnyRule,
	"GET /api/agent/codes":                                accessTokenAnyRule,
	"POST /api/agent/codes":                               accessTokenAnyRule,
	"PUT /api/agent/codes/:id":                            accessTokenAnyRule,
	"GET /api/agent/enterprises":                          accessTokenAnyRule,
	"POST /api/agent/enterprises":                         accessTokenAnyRule,
	"DELETE /api/agent/enterprises/:id":                   accessTokenAnyRule,
	"PUT /api/agent/enterprises/:id":                      accessTokenAnyRule,
	"GET /api/agent/enterprises/:id/members":              accessTokenAnyRule,
	"DELETE /api/agent/enterprises/:id/members/:memberId": accessTokenAnyRule,
	"PUT /api/agent/enterprises/:id/members/:memberId":    accessTokenAnyRule,
	"POST /api/agent/enterprises/:id/members/create":      accessTokenAnyRule,
	"GET /api/agent/enterprises/:id/model_discounts":      accessTokenAnyRule,
	"PUT /api/agent/enterprises/:id/model_discounts":      accessTokenAnyRule,
	"PATCH /api/agent/enterprises/:id/status":             accessTokenAnyRule,
	"GET /api/agent/logs":                                 accessTokenAnyRule,
	"GET /api/agent/logs/stat":                            accessTokenAnyRule,
	"GET /api/agent/member-options":                       accessTokenAnyRule,
	"GET /api/agent/members":                              accessTokenAnyRule,
	"POST /api/agent/members":                             accessTokenAnyRule,
	"DELETE /api/agent/members/:id":                       accessTokenAnyRule,
	"GET /api/agent/members/:id/model_discounts":          accessTokenAnyRule,
	"PUT /api/agent/members/:id/model_discounts":          accessTokenAnyRule,
	"POST /api/agent/members/with-enterprise":             accessTokenAnyRule,
	"GET /api/agent/mj":                                   accessTokenAnyRule,
	"GET /api/agent/profile":                              accessTokenAnyRule,
	"GET /api/agent/recharge":                             accessTokenAnyRule,
	"GET /api/agent/tasks":                                accessTokenAnyRule,
	// router/org-router.go: /api/org (enterprise dashboard)
	"GET /api/org/":                          accessTokenAnyRule,
	"PUT /api/org/":                          accessTokenAnyRule,
	"GET /api/org/admin/":                    accessTokenAnyRule,
	"POST /api/org/admin/":                   accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuOrganizations)),
	"DELETE /api/org/admin/:id":              accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuOrganizations)),
	"GET /api/org/admin/:id":                 accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuOrganizations)),
	"PUT /api/org/admin/:id":                 accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuOrganizations)),
	"GET /api/org/admin/:id/members":         accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuOrganizations)),
	"PUT /api/org/admin/:id/model_discounts": accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuOrganizations)),
	"POST /api/org/admin/:id/quota":          accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuOrganizations)),
	"PATCH /api/org/admin/:id/status":        accessTokenScopeRule(service.AccessTokenScopeOf(authz.MenuOrganizations)),
	"PUT /api/org/admin/:id/token_rate":      accessTokenAnyRule,
	"GET /api/org/logs":                      accessTokenAnyRule,
	"GET /api/org/members":                   accessTokenAnyRule,
	"DELETE /api/org/members/:id":            accessTokenAnyRule,
	"PUT /api/org/members/:id":               accessTokenAnyRule,
	"POST /api/org/members/create":           accessTokenAnyRule,
	"POST /api/org/members/invite":           accessTokenAnyRule,
	"GET /api/org/summary":                   accessTokenAnyRule,
	"GET /api/org/tokens":                    accessTokenAnyRule,
	"GET /api/org/usage":                     accessTokenAnyRule,
	"POST /api/org/wallet/transfer":          accessTokenAnyRule,
	// router/director-router.go: /api/director (AI director workspace)
	"DELETE /api/director/asset":                  accessTokenAnyRule,
	"POST /api/director/asset":                    accessTokenAnyRule,
	"PUT /api/director/asset":                     accessTokenAnyRule,
	"DELETE /api/director/asset/category":         accessTokenAnyRule,
	"POST /api/director/asset/category":           accessTokenAnyRule,
	"PUT /api/director/asset/category":            accessTokenAnyRule,
	"GET /api/director/asset/category/list":       accessTokenAnyRule,
	"GET /api/director/asset/entity/list":         accessTokenAnyRule,
	"GET /api/director/asset/list":                accessTokenAnyRule,
	"POST /api/director/asset/sync":               accessTokenAnyRule,
	"POST /api/director/asset/upload":             accessTokenAnyRule,
	"DELETE /api/director/character":              accessTokenAnyRule,
	"GET /api/director/character":                 accessTokenAnyRule,
	"POST /api/director/character":                accessTokenAnyRule,
	"PUT /api/director/character":                 accessTokenAnyRule,
	"POST /api/director/character/image":          accessTokenAnyRule,
	"GET /api/director/character/list":            accessTokenAnyRule,
	"POST /api/director/character/prompt":         accessTokenAnyRule,
	"GET /api/director/edit/project":              accessTokenAnyRule,
	"PUT /api/director/edit/project":              accessTokenAnyRule,
	"POST /api/director/edit/render":              accessTokenAnyRule,
	"GET /api/director/edit/renderProgress":       accessTokenAnyRule,
	"POST /api/director/edit/subtitleCorrect":     accessTokenAnyRule,
	"DELETE /api/director/episode":                accessTokenAnyRule,
	"GET /api/director/episode":                   accessTokenAnyRule,
	"POST /api/director/episode":                  accessTokenAnyRule,
	"PUT /api/director/episode":                   accessTokenAnyRule,
	"POST /api/director/episode/character":        accessTokenAnyRule,
	"POST /api/director/episode/extract":          accessTokenAnyRule,
	"GET /api/director/episode/list":              accessTokenAnyRule,
	"GET /api/director/episode/pipeline":          accessTokenAnyRule,
	"POST /api/director/episode/prompts":          accessTokenAnyRule,
	"POST /api/director/episode/rewrite":          accessTokenAnyRule,
	"POST /api/director/episode/scene":            accessTokenAnyRule,
	"POST /api/director/episode/splitStoryboards": accessTokenAnyRule,
	"GET /api/director/imageGeneration":           accessTokenAnyRule,
	"GET /api/director/imageGeneration/list":      accessTokenAnyRule,
	"DELETE /api/director/project":                accessTokenAnyRule,
	"GET /api/director/project":                   accessTokenAnyRule,
	"POST /api/director/project":                  accessTokenAnyRule,
	"PUT /api/director/project":                   accessTokenAnyRule,
	"GET /api/director/project/list":              accessTokenAnyRule,
	"DELETE /api/director/prop":                   accessTokenAnyRule,
	"GET /api/director/prop":                      accessTokenAnyRule,
	"POST /api/director/prop":                     accessTokenAnyRule,
	"PUT /api/director/prop":                      accessTokenAnyRule,
	"POST /api/director/prop/image":               accessTokenAnyRule,
	"GET /api/director/prop/list":                 accessTokenAnyRule,
	"POST /api/director/prop/prompt":              accessTokenAnyRule,
	"DELETE /api/director/scene":                  accessTokenAnyRule,
	"GET /api/director/scene":                     accessTokenAnyRule,
	"POST /api/director/scene":                    accessTokenAnyRule,
	"PUT /api/director/scene":                     accessTokenAnyRule,
	"POST /api/director/scene/image":              accessTokenAnyRule,
	"GET /api/director/scene/list":                accessTokenAnyRule,
	"POST /api/director/scene/prompt":             accessTokenAnyRule,
	"GET /api/director/settings":                  accessTokenAnyRule,
	"PUT /api/director/settings":                  accessTokenAnyRule,
	"DELETE /api/director/storyboard":             accessTokenAnyRule,
	"GET /api/director/storyboard":                accessTokenAnyRule,
	"POST /api/director/storyboard":               accessTokenAnyRule,
	"PUT /api/director/storyboard":                accessTokenAnyRule,
	"POST /api/director/storyboard/image":         accessTokenAnyRule,
	"GET /api/director/storyboard/list":           accessTokenAnyRule,
	"POST /api/director/storyboard/prompt":        accessTokenAnyRule,
	"POST /api/director/storyboard/video":         accessTokenAnyRule,
	"POST /api/director/storyboard/videoPrompt":   accessTokenAnyRule,
	"POST /api/director/upload":                   accessTokenAnyRule,
	"GET /api/director/videoGeneration":           accessTokenAnyRule,
	"GET /api/director/videoGeneration/list":      accessTokenAnyRule,
	// router/canvas-router.go: /api/canvas (smart canvas)
	"POST /api/canvas/agent/draft":         accessTokenAnyRule,
	"POST /api/canvas/generate":            accessTokenAnyRule,
	"GET /api/canvas/generation":           accessTokenAnyRule,
	"POST /api/canvas/generation/cancel":   accessTokenAnyRule,
	"GET /api/canvas/generation/list":      accessTokenAnyRule,
	"DELETE /api/canvas/project":           accessTokenAnyRule,
	"GET /api/canvas/project":              accessTokenAnyRule,
	"POST /api/canvas/project":             accessTokenAnyRule,
	"PUT /api/canvas/project":              accessTokenAnyRule,
	"POST /api/canvas/project/duplicate":   accessTokenAnyRule,
	"GET /api/canvas/project/list":         accessTokenAnyRule,
	"DELETE /api/canvas/project/permanent": accessTokenAnyRule,
	"GET /api/canvas/project/recycle":      accessTokenAnyRule,
	"POST /api/canvas/project/restore":     accessTokenAnyRule,
	"POST /api/canvas/prompt/optimize":     accessTokenAnyRule,
	"POST /api/canvas/script/split":        accessTokenAnyRule,
	"POST /api/canvas/upload":              accessTokenAnyRule,
	// router/prompt-router.go: /api/prompt (prompt templates)
	"GET /api/prompt/":          accessTokenAnyRule,
	"POST /api/prompt/":         accessTokenAnyRule,
	"DELETE /api/prompt/:id":    accessTokenAnyRule,
	"GET /api/prompt/:id":       accessTokenAnyRule,
	"PUT /api/prompt/:id":       accessTokenAnyRule,
	"POST /api/prompt/:id/copy": accessTokenAnyRule,
	"POST /api/prompt/:id/use":  accessTokenAnyRule,
	"GET /api/prompt/tags":      accessTokenAnyRule,
	// router/canvas-router.go: locally fallen-back upload files
	"GET /api/local-file/:name": accessTokenAnyRule,
	// router/api-router.go: pricing page preflight
	"OPTIONS /api/pricing": accessTokenAnyRule,
	// router/api-router.go: anonymous SMS code endpoint
	"GET /api/phone_verification": accessTokenAnyRule,
	// router/api-router.go: anonymous cloud-key exchange
	"POST /api/yuncontrol/cloud-key": accessTokenAnyRule,
	// router/api-router.go: playground history, desktop credential only
	"GET /api/conversations":              accessTokenSessionRule,
	"PATCH /api/conversations/:id":        accessTokenSessionRule,
	"GET /api/conversations/:id/messages": accessTokenSessionRule,
	// router/api-router.go: /api/desktop, desktop credential only
	"GET /api/desktop/usage-logs": accessTokenSessionRule,
	// router/api-router.go: /api/desktop-auth, desktop credential only
	"POST /api/desktop-auth/ark/action":     accessTokenSessionRule,
	"GET /api/desktop-auth/authorize":       accessTokenSessionRule,
	"POST /api/desktop-auth/authorize":      accessTokenSessionRule,
	"GET /api/desktop-auth/balance":         accessTokenSessionRule,
	"GET /api/desktop-auth/me":              accessTokenSessionRule,
	"POST /api/desktop-auth/pay":            accessTokenSessionRule,
	"POST /api/desktop-auth/revoke":         accessTokenSessionRule,
	"POST /api/desktop-auth/session":        accessTokenSessionRule,
	"POST /api/desktop-auth/switch-account": accessTokenSessionRule,
	"POST /api/desktop-auth/token":          accessTokenSessionRule,
	"GET /api/desktop-auth/topup":           accessTokenSessionRule,
	"GET /api/desktop-auth/topup/:trade_no": accessTokenSessionRule,
	"GET /api/desktop-auth/topup/info":      accessTokenSessionRule,
	// router/video-router.go: vendor-native relay protocol, API key credential
	"POST /api/v1/services/aigc/video-generation/video-synthesis": accessTokenSessionRule,
	"GET /api/v1/tasks/:task_id":                                  accessTokenSessionRule,
	// router/api-router.go: release feed and release management
	"GET /api/v2/admin/releases":        accessTokenAnyRule,
	"POST /api/v2/admin/releases":       accessTokenAnyRule,
	"DELETE /api/v2/admin/releases/:id": accessTokenAnyRule,
	"PUT /api/v2/admin/releases/:id":    accessTokenAnyRule,
	"GET /api/v2/releases/check":        accessTokenAnyRule,
	"OPTIONS /api/v2/releases/check":    accessTokenAnyRule,
	"GET /api/v2/releases/lates":        accessTokenAnyRule,
	"OPTIONS /api/v2/releases/lates":    accessTokenAnyRule,
	"GET /api/v2/releases/latest":       accessTokenAnyRule,
	"OPTIONS /api/v2/releases/latest":   accessTokenAnyRule,
	// router/video-router.go: Ark-native relay protocol, API key credential
	"GET /api/v3/contents/generations/tasks":             accessTokenSessionRule,
	"POST /api/v3/contents/generations/tasks":            accessTokenSessionRule,
	"DELETE /api/v3/contents/generations/tasks/:task_id": accessTokenSessionRule,
	"GET /api/v3/contents/generations/tasks/:task_id":    accessTokenSessionRule,
	// router/relay-router.go: /pg/images (playground generation)
	"POST /pg/images/generations": accessTokenSessionRule,
	// router/relay-router.go: /pg/video (playground video tasks)
	"POST /pg/video/generations":                 accessTokenSessionRule,
	"GET /pg/video/generations/:task_id":         accessTokenSessionRule,
	"POST /pg/video/generations/:task_id/cancel": accessTokenSessionRule,
	// router/relay-router.go: /pg/files (playground upload)
	"POST /pg/files/upload": accessTokenSessionRule,
	// router/relay-router.go: /pg/assets (playground asset library)
	"GET /pg/assets":           accessTokenSessionRule,
	"DELETE /pg/assets/:id":    accessTokenSessionRule,
	"GET /pg/assets/:id":       accessTokenSessionRule,
	"GET /pg/assets/providers": accessTokenSessionRule,
	"POST /pg/assets/upload":   accessTokenSessionRule,
	// router/relay-router.go: /pg/source-assets (playground source library)
	"GET /pg/source-assets":             accessTokenSessionRule,
	"DELETE /pg/source-assets/:id":      accessTokenSessionRule,
	"GET /pg/source-assets/:id":         accessTokenSessionRule,
	"POST /pg/source-assets/ensure":     accessTokenSessionRule,
	"POST /pg/source-assets/sync":       accessTokenSessionRule,
	"GET /pg/source-assets/sync/status": accessTokenSessionRule,
	"POST /pg/source-assets/upload":     accessTokenSessionRule,
	// router/relay-router.go: /pg/channels (playground channel picker)
	"GET /pg/channels": accessTokenSessionRule,
}

var (
	permissionRouteRulesMu sync.RWMutex
	permissionRouteRules   = map[string]accessTokenRouteRule{}
)

// DeclareAccessTokenPermissionRoute records that the Casbin permission guarding
// a route is also the token scope it requires. It runs while routes are
// registered and panics on conflicting declarations.
func DeclareAccessTokenPermissionRoute(method, fullPath string, permission authz.Permission) {
	key := method + " " + fullPath
	rule := accessTokenScopeRule(service.AccessTokenScopeOf(permission))
	if _, ok := accessTokenRouteRules[key]; ok {
		panic(fmt.Sprintf("access token route %s is declared twice", key))
	}
	permissionRouteRulesMu.Lock()
	defer permissionRouteRulesMu.Unlock()
	if existing, ok := permissionRouteRules[key]; ok && existing != rule {
		panic(fmt.Sprintf("access token route %s is declared with %s and %s", key, existing.scope, rule.scope))
	}
	permissionRouteRules[key] = rule
}

// AccessTokenRouteRule returns the rule for "METHOD /full/path".
func AccessTokenRouteRule(key string) (accessTokenRouteRule, bool) {
	if rule, ok := accessTokenRouteRules[key]; ok {
		return rule, true
	}
	permissionRouteRulesMu.RLock()
	defer permissionRouteRulesMu.RUnlock()
	rule, ok := permissionRouteRules[key]
	return rule, ok
}

// AccessTokenRouteRuleKeys lists every declared route key, sorted.
func AccessTokenRouteRuleKeys() []string {
	permissionRouteRulesMu.RLock()
	keys := slices.Collect(maps.Keys(permissionRouteRules))
	permissionRouteRulesMu.RUnlock()
	keys = slices.AppendSeq(keys, maps.Keys(accessTokenRouteRules))
	slices.Sort(keys)
	return keys
}

// Scope returns the token scope the rule requires, or "" for any/session rules.
func (rule accessTokenRouteRule) Scope() string {
	return rule.scope
}

// Kind names the rule category: "scope", "any" or "session".
func (rule accessTokenRouteRule) Kind() string {
	switch rule.kind {
	case accessTokenRuleScope:
		return "scope"
	case accessTokenRuleAny:
		return "any"
	case accessTokenRuleSession:
		return "session"
	}
	return ""
}
