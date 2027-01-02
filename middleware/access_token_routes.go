package middleware

import (
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/badhope/astra/service"
	"github.com/badhope/astra/service/authz"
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
	"GET /api/models":                   accessTokenScopeRule("profile:read"),
	"GET /api/status/test":              accessTokenScopeRule("log:read"),
	"GET /api/pricing":                  accessTokenAnyRule,
	"GET /api/perf-metrics/summary":     accessTokenAnyRule,
	"GET /api/perf-metrics":             accessTokenAnyRule,
	"GET /api/rankings":                 accessTokenAnyRule,
	"POST /api/oauth/state":             accessTokenSessionRule,
	"POST /api/oauth/email/bind/start":  accessTokenScopeRule("account_security:write"),
	"POST /api/oauth/email/bind/resend": accessTokenScopeRule("account_security:write"),
	"POST /api/oauth/email/bind":        accessTokenScopeRule("account_security:write"),
	"POST /api/oauth/wechat/bind":       accessTokenScopeRule("account_security:write"),
	"GET /api/oauth/:provider":          accessTokenSessionRule,
	"GET /api/verify/methods":           accessTokenAnyRule,
	"POST /api/verify":                  accessTokenAnyRule,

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
	"POST /api/user/:id/merge":                         accessTokenScopeRule("user:write"),
	"DELETE /api/user/:id/reset_passkey":               accessTokenScopeRule("user:write"),
	"GET /api/user/2fa/stats":                          accessTokenScopeRule("user:read"),
	"DELETE /api/user/:id/2fa":                         accessTokenScopeRule("user:write"),

	// router/api-router.go: /api/organizations (multi-organization RBAC)
	"GET /api/organizations":                         accessTokenScopeRule("profile:read"),
	"POST /api/organizations":                        accessTokenScopeRule("profile:write"),
	"GET /api/organizations/:id":                     accessTokenScopeRule("profile:read"),
	"PATCH /api/organizations/:id":                   accessTokenScopeRule("profile:write"),
	"DELETE /api/organizations/:id":                  accessTokenScopeRule("profile:write"),
	"GET /api/organizations/:id/members":             accessTokenScopeRule("profile:read"),
	"POST /api/organizations/:id/members":            accessTokenScopeRule("profile:write"),
	"PATCH /api/organizations/:id/members/:user_id":  accessTokenScopeRule("profile:write"),
	"DELETE /api/organizations/:id/members/:user_id": accessTokenScopeRule("profile:write"),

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
	"GET /api/option/saml/test":                                  accessTokenScopeRule("option:read"),
	"PUT /api/option/passkey/domains":                            accessTokenScopeRule("option:write"),
	"GET /api/option/model_pricing":                              accessTokenScopeRule("option:read"),
	"GET /api/option/model_pricing/issues":                       accessTokenScopeRule("option:read"),
	"PATCH /api/option/model_pricing":                            accessTokenScopeRule("option:write"),
	"POST /api/option/model_pricing/convert":                     accessTokenScopeRule("option:read"),
	"POST /api/option/model_pricing/preview":                     accessTokenScopeRule("option:read"),
	"POST /api/option/payment_compliance":                        accessTokenSessionRule,
	"GET /api/option/channel_affinity_cache":                     accessTokenScopeRule("option:read"),
	"GET /api/option/channel_cooldown":                           accessTokenScopeRule("option:read"),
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
	"POST /api/channel/:id/key":        accessTokenScopeRule(service.AccessTokenScopeOf(authz.ChannelSecretView)),
	"POST /api/channel/:id/keys/probe": accessTokenScopeRule(service.AccessTokenScopeOf(authz.ChannelSecretView)),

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
	"GET /api/log/self":                         accessTokenScopeRule("usage:read"),
	"GET /api/log/export":                       accessTokenScopeRule("log:read"),
	"GET /api/log/usage-events":                 accessTokenScopeRule("log:read"),
	"GET /api/log/usage-reconcile":              accessTokenScopeRule("log:read"),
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
	"POST /pg/chat/completions":   accessTokenSessionRule,
	"POST /pg/images/generations": accessTokenSessionRule,

	// router/api-router.go: /api/data/insights 与 /api/astra 用户/管理路由
	"GET /api/data/insights":  accessTokenScopeRule("log:read"),
	"GET /api/astra/insights": accessTokenScopeRule("log:read"),

	// /api/astra 用户个人数据与 Agent（会话级，个人访问令牌不直接操作）
	"GET /api/astra/memory":                                    accessTokenSessionRule,
	"POST /api/astra/memory":                                   accessTokenSessionRule,
	"DELETE /api/astra/memory/:id":                             accessTokenSessionRule,
	"POST /api/astra/share":                                    accessTokenSessionRule,
	"GET /api/astra/conversations":                             accessTokenSessionRule,
	"PUT /api/astra/conversations/:id":                         accessTokenSessionRule,
	"DELETE /api/astra/conversations/:id":                      accessTokenSessionRule,
	"POST /api/astra/conversations-import":                     accessTokenSessionRule,
	"GET /api/astra/tickets":                                   accessTokenSessionRule,
	"POST /api/astra/tickets":                                  accessTokenSessionRule,
	"GET /api/astra/tickets/:id":                               accessTokenSessionRule,
	"POST /api/astra/tickets/:id/reply":                        accessTokenSessionRule,
	"POST /api/astra/agent/preview":                            accessTokenSessionRule,
	"GET /api/astra/agent/tasks":                               accessTokenSessionRule,
	"POST /api/astra/agent/tasks":                              accessTokenSessionRule,
	"GET /api/astra/agent/tasks/:id":                           accessTokenSessionRule,
	"GET /api/astra/agent/tasks/:id/stream":                    accessTokenSessionRule,
	"GET /api/astra/agent/tasks/:id/trace":                     accessTokenSessionRule,
	"GET /api/astra/agent/tasks/:id/trace/export":              accessTokenSessionRule,
	"GET /api/astra/agent/tasks/:id/blackboard":                accessTokenSessionRule,
	"POST /api/astra/agent/tasks/:id/resume":                   accessTokenSessionRule,
	"POST /api/astra/agent/tasks/:id/retry":                    accessTokenSessionRule,
	"POST /api/astra/agent/tasks/:id/stop":                     accessTokenSessionRule,
	"POST /api/astra/agent/tasks/:id/approval":                 accessTokenSessionRule,
	"POST /api/astra/agent/tasks/:id/trust-hooks":              accessTokenSessionRule,
	"GET /api/astra/agent/projects/:id/specs":                  accessTokenSessionRule,
	"POST /api/astra/agent/projects/:id/specs":                 accessTokenSessionRule,
	"POST /api/astra/agent/projects/:id/specs/from-task":       accessTokenSessionRule,
	"GET /api/astra/agent/specs/:id/tasks":                     accessTokenSessionRule,
	"PUT /api/astra/agent/specs/:id":                           accessTokenSessionRule,
	"POST /api/astra/agent/specs/:id/approve":                  accessTokenSessionRule,
	"DELETE /api/astra/agent/specs/:id":                        accessTokenSessionRule,
	"GET /api/astra/agent/inbound-channels":                    accessTokenSessionRule,
	"POST /api/astra/agent/inbound-channels":                   accessTokenSessionRule,
	"PUT /api/astra/agent/inbound-channels/:id":                accessTokenSessionRule,
	"POST /api/astra/agent/inbound-channels/:id/rotate-token":  accessTokenSessionRule,
	"DELETE /api/astra/agent/inbound-channels/:id":             accessTokenSessionRule,
	"POST /api/astra/agent/inbound/:token":                     accessTokenSessionRule,
	"GET /api/astra/agent/tasks/:id/comments":                  accessTokenSessionRule,
	"POST /api/astra/agent/tasks/:id/comments":                 accessTokenSessionRule,
	"DELETE /api/astra/agent/tasks/:id/comments/:commentId":    accessTokenSessionRule,
	"GET /api/astra/agent/push/config":                         accessTokenSessionRule,
	"GET /api/astra/agent/push/subscriptions":                  accessTokenSessionRule,
	"POST /api/astra/agent/push/subscriptions":                 accessTokenSessionRule,
	"DELETE /api/astra/agent/push/subscriptions":               accessTokenSessionRule,
	"POST /api/astra/agent/push/test":                          accessTokenSessionRule,
	"GET /api/astra/agent/marketplace":                         accessTokenSessionRule,
	"POST /api/astra/agent/marketplace/skills/:id/install":     accessTokenSessionRule,
	"POST /api/astra/agent/marketplace/skills/publish":         accessTokenSessionRule,
	"DELETE /api/astra/agent/marketplace/community-skills/:id": accessTokenSessionRule,
	"GET /api/astra/agent/skills":                              accessTokenSessionRule,
	"POST /api/astra/agent/skills":                             accessTokenSessionRule,
	"DELETE /api/astra/agent/skills/:id":                       accessTokenSessionRule,
	"GET /api/astra/agent/prompts":                             accessTokenSessionRule,
	"POST /api/astra/agent/prompts":                            accessTokenSessionRule,
	"PUT /api/astra/agent/prompts/:id":                         accessTokenSessionRule,
	"DELETE /api/astra/agent/prompts/:id":                      accessTokenSessionRule,
	"GET /api/astra/agent/tasks/:id/artifacts/:name":           accessTokenSessionRule,
	"GET /api/astra/agent/tasks/:id/artifacts/:name/versions":  accessTokenSessionRule,
	"GET /api/astra/agent/tasks/:id/artifacts/:name/diff":      accessTokenSessionRule,
	"POST /api/astra/agent/tasks/:id/artifacts/:name/restore":  accessTokenSessionRule,
	"GET /api/astra/agent/tasks/:id/checkpoints":               accessTokenSessionRule,
	"GET /api/astra/agent/tasks/:id/checkpoints/:cid/diff":     accessTokenSessionRule,
	"POST /api/astra/agent/tasks/:id/checkpoints/:cid/restore": accessTokenSessionRule,

	// /api/astra/admin/finance（RootAuth）
	"GET /api/astra/admin/finance/overview":                   accessTokenScopeRule("billing:read"),
	"PATCH /api/astra/admin/finance/upstreams/:id":            accessTokenScopeRule("billing:write"),
	"POST /api/astra/admin/finance/upstreams/:id/txns":        accessTokenScopeRule("billing:write"),
	"PATCH /api/astra/admin/finance/channel-costs/:channelId": accessTokenScopeRule("billing:write"),
	"POST /api/astra/admin/finance/channel-costs/refresh":     accessTokenScopeRule("billing:write"),
	"POST /api/astra/admin/finance/guardrail/preview":         accessTokenScopeRule("billing:write"),
	"POST /api/astra/admin/finance/guardrail/apply":           accessTokenScopeRule("billing:write"),
	"PUT /api/astra/admin/finance/guardrail/config":           accessTokenScopeRule("billing:write"),
	"GET /api/astra/admin/finance/risk/overview":              accessTokenScopeRule("billing:read"),
	"POST /api/astra/admin/finance/risk/blocks":               accessTokenScopeRule("billing:write"),
	"DELETE /api/astra/admin/finance/risk/blocks/:id":         accessTokenScopeRule("billing:write"),

	// /api/astra/admin/tickets（AdminAuth）
	"GET /api/astra/admin/tickets":            accessTokenScopeRule("ops:read"),
	"GET /api/astra/admin/tickets/:id":        accessTokenScopeRule("ops:read"),
	"POST /api/astra/admin/tickets/:id/reply": accessTokenScopeRule("ops:write"),
	"PATCH /api/astra/admin/tickets/:id":      accessTokenScopeRule("ops:write"),

	// /api/astra/admin/pricing（RootAuth）
	"GET /api/astra/admin/pricing":           accessTokenScopeRule("billing:read"),
	"POST /api/astra/admin/pricing/apply":    accessTokenScopeRule("billing:write"),
	"GET /api/astra/admin/pricing/backups":   accessTokenScopeRule("billing:read"),
	"POST /api/astra/admin/pricing/rollback": accessTokenScopeRule("billing:write"),

	// /api/astra/admin/agent（RootAuth）
	"GET /api/astra/admin/agent/mcp/servers":              accessTokenScopeRule("option:read"),
	"POST /api/astra/admin/agent/mcp/servers":             accessTokenScopeRule("option:write"),
	"DELETE /api/astra/admin/agent/mcp/servers/:name":     accessTokenScopeRule("option:write"),
	"POST /api/astra/admin/agent/mcp/servers/:name/test":  accessTokenScopeRule("option:write"),
	"POST /api/astra/admin/agent/mcp/reload":              accessTokenScopeRule("option:write"),
	"GET /api/astra/admin/agent/mcp/:server/oauth/status": accessTokenScopeRule("option:read"),
	"POST /api/astra/admin/agent/mcp/:server/oauth/start": accessTokenScopeRule("option:write"),
	"GET /api/astra/admin/agent/notify-channels":          accessTokenScopeRule("option:read"),
	"POST /api/astra/admin/agent/notify-channels":         accessTokenScopeRule("option:write"),
	"DELETE /api/astra/admin/agent/notify-channels/:id":   accessTokenScopeRule("option:write"),
	"POST /api/astra/admin/agent/notify-channels/test":    accessTokenScopeRule("option:write"),

	// Astra dashboard / Agent / 管理接口：模型调用访问令牌不可直接调用
	"DELETE /api/astra/admin/agent/user-limits/:id":                  accessTokenScopeRule("option:write"),
	"DELETE /api/astra/agent/ci-tokens/:id":                          accessTokenSessionRule,
	"DELETE /api/astra/agent/git-hooks/:id":                          accessTokenSessionRule,
	"DELETE /api/astra/agent/projects/:id":                           accessTokenSessionRule,
	"DELETE /api/astra/agent/provider":                               accessTokenSessionRule,
	"DELETE /api/astra/agent/schedules/:id":                          accessTokenSessionRule,
	"DELETE /api/astra/agent/teams/:id":                              accessTokenSessionRule,
	"DELETE /api/astra/agent/teams/:id/members/:memberId":            accessTokenSessionRule,
	"DELETE /api/astra/agent/webhooks/:id":                           accessTokenSessionRule,
	"DELETE /api/astra/notifications/:id":                            accessTokenSessionRule,
	"GET /api/model-probe":                                           accessTokenAnyRule,
	"GET /api/astra/admin/agent/resources":                           accessTokenScopeRule("option:read"),
	"GET /api/astra/admin/agent/user-limits":                         accessTokenScopeRule("option:read"),
	"GET /api/astra/admin/channel-chain":                             accessTokenScopeRule("ops:read"),
	"GET /api/astra/admin/gongyi/accounts":                           accessTokenScopeRule("option:read"),
	"GET /api/astra/agent/ci-tokens":                                 accessTokenSessionRule,
	"GET /api/astra/agent/ci/reviews/:id":                            accessTokenSessionRule,
	"GET /api/astra/agent/ci/tasks":                                  accessTokenSessionRule,
	"GET /api/astra/agent/ci/tasks/:id":                              accessTokenSessionRule,
	"GET /api/astra/agent/cli/download":                              accessTokenSessionRule,
	"GET /api/astra/agent/cli/info":                                  accessTokenSessionRule,
	"GET /api/astra/agent/git-events":                                accessTokenSessionRule,
	"GET /api/astra/agent/git-hooks":                                 accessTokenSessionRule,
	"GET /api/astra/agent/git-hooks/meta":                            accessTokenSessionRule,
	"POST /api/astra/agent/github-app/installations":                 accessTokenSessionRule,
	"POST /api/astra/agent/github-app/repositories":                  accessTokenSessionRule,
	"POST /api/astra/agent/git-hooks/:id/verify":                     accessTokenSessionRule,
	"GET /api/astra/agent/projects":                                  accessTokenSessionRule,
	"GET /api/astra/agent/projects/:id":                              accessTokenSessionRule,
	"GET /api/astra/agent/projects/:id/branches":                     accessTokenSessionRule,
	"GET /api/astra/agent/projects/:id/tasks":                        accessTokenSessionRule,
	"GET /api/astra/agent/provider":                                  accessTokenSessionRule,
	"GET /api/astra/agent/queue/stats":                               accessTokenSessionRule,
	"GET /api/astra/agent/queue/workers":                             accessTokenSessionRule,
	"GET /api/astra/agent/quota":                                     accessTokenSessionRule,
	"GET /api/astra/agent/reviews":                                   accessTokenSessionRule,
	"GET /api/astra/agent/reviews/:id":                               accessTokenSessionRule,
	"GET /api/astra/agent/schedule-runs":                             accessTokenSessionRule,
	"GET /api/astra/agent/schedules":                                 accessTokenSessionRule,
	"GET /api/astra/agent/teams":                                     accessTokenSessionRule,
	"GET /api/astra/agent/teams/:id":                                 accessTokenSessionRule,
	"GET /api/astra/agent/teams/:id/audit":                           accessTokenSessionRule,
	"GET /api/astra/agent/teams/:id/audit/export":                    accessTokenSessionRule,
	"GET /api/astra/agent/teams/:id/cost-center":                     accessTokenSessionRule,
	"GET /api/astra/agent/teams/:id/cost/export":                     accessTokenSessionRule,
	"GET /api/astra/agent/teams/:id/members":                         accessTokenSessionRule,
	"GET /api/astra/agent/teams/:id/usage":                           accessTokenSessionRule,
	"GET /api/astra/agent/webhook-deliveries":                        accessTokenSessionRule,
	"GET /api/astra/agent/webhooks":                                  accessTokenSessionRule,
	"GET /api/astra/notifications":                                   accessTokenSessionRule,
	"GET /api/astra/notifications/unread-count":                      accessTokenSessionRule,
	"POST /api/astra/admin/gongyi/accounts/refresh":                  accessTokenScopeRule("option:write"),
	"POST /api/astra/agent/ci-tokens":                                accessTokenSessionRule,
	"POST /api/astra/agent/ci-tokens/:id/rotate":                     accessTokenSessionRule,
	"POST /api/astra/agent/ci/reviews":                               accessTokenSessionRule,
	"POST /api/astra/agent/ci/tasks":                                 accessTokenSessionRule,
	"POST /api/astra/agent/ci/tasks/:id/stop":                        accessTokenSessionRule,
	"POST /api/astra/agent/git-hooks":                                accessTokenSessionRule,
	"POST /api/astra/agent/git-hooks/:id/rotate-secret":              accessTokenSessionRule,
	"POST /api/astra/agent/git/webhook/:id":                          accessTokenSessionRule,
	"GET /api/astra/agent/mcp/health":                                accessTokenSessionRule,
	"POST /api/astra/agent/mcp/health/check":                         accessTokenSessionRule,
	"GET /api/astra/agent/backup/litestream":                         accessTokenSessionRule,
	"GET /api/astra/agent/tasks/:id/runtime-snapshots":               accessTokenSessionRule,
	"POST /api/astra/agent/tasks/:id/runtime-snapshots":              accessTokenSessionRule,
	"POST /api/astra/agent/tasks/:id/runtime-snapshots/:sid/restore": accessTokenSessionRule,
	"POST /api/astra/agent/mcp":                                      accessTokenSessionRule,
	"GET /api/astra/agent/.well-known/agent-card.json":               accessTokenAnyRule,
	"POST /api/astra/agent/a2a":                                      accessTokenSessionRule,
	"POST /api/astra/agent/projects":                                 accessTokenSessionRule,
	"POST /api/astra/agent/provider/chat":                            accessTokenSessionRule,
	"POST /api/astra/agent/provider/model":                           accessTokenSessionRule,
	"POST /api/astra/agent/queue/alerts/evaluate":                    accessTokenSessionRule,
	"POST /api/astra/agent/reviews":                                  accessTokenSessionRule,
	"POST /api/astra/agent/reviews/:id/fix":                          accessTokenSessionRule,
	"POST /api/astra/agent/reviews/:id/fix/push":                     accessTokenSessionRule,
	"POST /api/astra/agent/schedules":                                accessTokenSessionRule,
	"POST /api/astra/agent/schedules/:id/run":                        accessTokenSessionRule,
	"POST /api/astra/agent/tasks/:id/answer":                         accessTokenSessionRule,
	"POST /api/astra/agent/tasks/:id/discard-branch":                 accessTokenSessionRule,
	"POST /api/astra/agent/tasks/:id/followup":                       accessTokenSessionRule,
	"POST /api/astra/agent/tasks/:id/merge":                          accessTokenSessionRule,
	"POST /api/astra/agent/tasks/:id/create-pr":                      accessTokenSessionRule,
	"POST /api/astra/agent/tasks/:id/resolve-conflict":               accessTokenSessionRule,
	"POST /api/astra/agent/tasks/:id/steer":                          accessTokenSessionRule,
	"POST /api/astra/agent/teams":                                    accessTokenSessionRule,
	"POST /api/astra/agent/teams/:id/members":                        accessTokenSessionRule,
	"POST /api/astra/agent/teams/:id/transfer-owner":                 accessTokenSessionRule,
	"POST /api/astra/agent/webhooks":                                 accessTokenSessionRule,
	"POST /api/astra/agent/webhooks/:id/rotate-secret":               accessTokenSessionRule,
	"POST /api/astra/agent/webhooks/:id/test":                        accessTokenSessionRule,
	"POST /api/astra/notifications/:id/read":                         accessTokenSessionRule,
	"POST /api/astra/notifications/read-all":                         accessTokenSessionRule,
	"PUT /api/astra/admin/agent/resources":                           accessTokenScopeRule("option:write"),
	"PUT /api/astra/admin/agent/user-limits/:id":                     accessTokenScopeRule("option:write"),
	"PUT /api/astra/agent/ci-tokens/:id":                             accessTokenSessionRule,
	"PUT /api/astra/agent/git-hooks/:id":                             accessTokenSessionRule,
	"PUT /api/astra/agent/projects/:id/memory":                       accessTokenSessionRule,
	"PUT /api/astra/agent/provider":                                  accessTokenSessionRule,
	"PUT /api/astra/agent/schedules/:id":                             accessTokenSessionRule,
	"PUT /api/astra/agent/teams/:id":                                 accessTokenSessionRule,
	"PUT /api/astra/agent/teams/:id/members/:memberId":               accessTokenSessionRule,
	"PUT /api/astra/agent/webhooks/:id":                              accessTokenSessionRule,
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
