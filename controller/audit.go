package controller

import (
	"fmt"
	"os"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

// auditContentTemplates 将稳定的操作标识 action 映射为英文兜底模板，渲染后写入
// Log.Content（供导出等非本地化消费者使用）。占位符为 ${name}，由该
// action 的 params 填充。本地化展示文案在前端 i18n 模板中维护，本表是语言中立的
// 英文基线——调用方因此无需在每个埋点处手写句子（避免与 params 重复书写同一份值）。
var auditContentTemplates = map[string]string{
	"user.create":           "Created user ${username} (role ${role})",
	"user.update":           "Updated user ${username} (ID: ${id})",
	"user.delete":           "Deleted user ${username} (ID: ${id})",
	"user.manage":           "Performed ${action} on user ${username} (ID: ${id})",
	"user.quota_add":        "Increased user quota by ${quota}",
	"user.quota_subtract":   "Decreased user quota by ${quota}",
	"user.quota_override":   "Overrode user quota from ${from} to ${to}",
	"user.binding_clear":    "Cleared ${bindingType} binding for user ${username}",
	"user.identity_tag":     "Set identity tag ${identity_tag_label} for ${count} users (${user_ids})",
	"user.2fa_disable":      "Force-disabled two-factor authentication for the user",
	"user.passkey_register": "Registered a passkey",
	"user.passkey_delete":   "Deleted a passkey",
	"user.reset_passkey":    "Reset the user passkey",
	"option.update":         "Updated system setting ${key}",

	"channel.create":             "Created channel ${name} (type ${type}, count ${count})",
	"channel.update":             "Updated channel ${name} (ID: ${id})",
	"channel.delete":             "Deleted channel ${name} (ID: ${id})",
	"channel.delete_batch":       "Batch deleted ${count} channels",
	"channel.delete_disabled":    "Deleted all disabled channels (${count})",
	"channel.key_view":           "Viewed channel key ${name} (ID: ${id})",
	"channel.tag_disable":        "Disabled channels with tag ${tag}",
	"channel.tag_enable":         "Enabled channels with tag ${tag}",
	"channel.tag_edit":           "Edited channels with tag ${tag}",
	"channel.tag_batch_set":      "Batch set tag for ${count} channels",
	"channel.copy":               "Copied channel (source ID: ${sourceId}) to ${name} (new ID: ${id})",
	"channel.multi_key_manage":   "Multi-key management ${action} on channel (ID: ${id})",
	"channel.upstream_apply":     "Applied upstream model changes to channel (ID: ${id})",
	"channel.upstream_apply_all": "Applied upstream model changes to ${count} channels",

	"redemption.create": "Created ${count} redemption codes named ${name} (${quota} each)",

	"org.create":          "Created organization ${name} (ID: ${id}, group ${group}, quota ${quota}, owner ${owner})",
	"org.update":          "Updated organization ${name} (ID: ${id}, fields: ${fields})",
	"org.delete":          "Deleted organization ${name} (ID: ${id})",
	"org.quota_adjust":    "Adjusted organization ${name} quota by ${delta} (${before} -> ${after})",
	"org.status_update":   "Set organization ${name} status to ${status}",
	"org.cache_config":    "Updated organization ${name} response cache (enabled=${enabled}, ttl=${ttl})",
	"org.alert_config":    "Updated organization ${name} alert settings (threshold=${threshold}, daily=${daily}, notify=${notify})",
	"org.member.create":   "Created organization member ${username} in ${name} (role ${role}, sub-quota ${quota_limit})",
	"org.member.invite":   "Invited user ${username} into organization ${name} (role ${role}, sub-quota ${quota_limit})",
	"org.member.update":   "Updated organization member ${username} in ${name} (role ${role}, sub-quota ${quota_limit}, status ${status})",
	"org.member.remove":   "Removed member ${username} from organization ${name}",
	"org.wallet_transfer": "Transferred ${quota} from personal wallet into organization ${name} pool (balance ${after})",
	"org.agent_bind":      "Bound organization ${name} (ID: ${id}) to agent ${agent} (${action})",
	"org.agent_unbind":    "Unbound organization ${name} (ID: ${id}) from agent ${agent}",
	"org.pool_topup":      "Organization ${name} pool received online top-up of ${quota} (order ${trade_no})",
	"org.model_discounts": "Set organization ${name} (ID: ${id}) model discounts (${models} models)",
	"agent.member_invite": "Agent ${agent} invited user ${username} as a member",
	"agent.member_kick":   "Agent ${agent} removed member ${username}",

	"alert.org_quota_low":   "Organization ${name} quota dropped below warning threshold ${threshold}",
	"alert.org_daily_usage": "Organization ${name} daily usage exceeded ${threshold}",
	"alert.member_quota":    "Member ${username} organization sub-quota usage exceeded ${threshold}%",

	"subscription.plan_reset":      "Reset active subscriptions for plan ${plan_id}",
	"subscription.user_plan_reset": "Reset active plan ${plan_id} subscriptions for user ${target_user_id}",

	"coupon.create": "Created ${count} coupons (${amount} each) for users ${user_ids}",
	"coupon.revoke": "Revoked coupon ${id} (total ${amount_total}, used ${amount_used})",

	"discount_template.create": "Created discount template ${name} (ID: ${id}, ${models} models)",
	"discount_template.update": "Updated discount template ${name} (ID: ${id}, ${models} models)",
	"discount_template.delete": "Deleted discount template ${name} (ID: ${id})",

	"billing.adjust_mark": "Marked quota adjust record (log ${log_id}, ${quota}) as ${mark}",
	"billing.report_send": "Triggered monthly billing report email for ${month} (resend=${resend})",
}

// auditContentEN 按 action 模板渲染英文兜底文本；未登记的 action 退回 action 本身。
func auditContentEN(action string, params map[string]interface{}) string {
	tmpl, ok := auditContentTemplates[action]
	if !ok {
		return action
	}
	return os.Expand(tmpl, func(key string) string {
		if v, ok := params[key]; ok {
			return fmt.Sprintf("%v", v)
		}
		return ""
	})
}

// auditOperatorInfo 从上下文构建操作者身份信息（管理员 id/用户名/角色）。
func auditOperatorInfo(c *gin.Context) map[string]interface{} {
	return map[string]interface{}{
		"admin_id":       c.GetInt("id"),
		"admin_username": c.GetString("username"),
		"admin_role":     c.GetInt("role"),
		"auth_method":    auditAuthMethod(c),
	}
}

func auditAuthMethod(c *gin.Context) string {
	if c.GetBool("use_access_token") {
		return "access_token"
	}
	return "session"
}

// markAuditLogged 标记当前请求已在 handler 内手动记录审计日志，
// 使鉴权链路中的审计兜底（finishAdminAudit）跳过兜底记录，避免重复。
func markAuditLogged(c *gin.Context) {
	common.SetContextKey(c, constant.ContextKeyAuditLogged, true)
}

// recordManageAudit 记录一条由操作者本人归属的管理/高危审计日志（资源类操作：
// 渠道 / 系统设置 / 兑换码等）。content 由 action+params 自动渲染。
func recordManageAudit(c *gin.Context, action string, params map[string]interface{}) {
	recordManageAuditFor(c, c.GetInt("id"), action, params)
}

// recordManageAuditFor 记录一条管理审计日志，日志归属于操作者；targetUserId
// 只表示被操作用户，用于在结构化参数中保留目标上下文。
func recordManageAuditFor(c *gin.Context, targetUserId int, action string, params map[string]interface{}) {
	if params == nil {
		params = map[string]interface{}{}
	}
	operatorUserId := c.GetInt("id")
	if _, ok := params["target_user_id"]; !ok && targetUserId > 0 && targetUserId != operatorUserId {
		params["target_user_id"] = targetUserId
	}
	model.RecordOperationAuditLog(operatorUserId, auditContentEN(action, params), c.ClientIP(), action, params, auditOperatorInfo(c), nil)
	markAuditLogged(c)
}

// recordUserSecurityAudit 记录普通用户自己的安全敏感操作（如 passkey 绑定/解绑）。
// 这类日志没有管理员操作者，不写 admin_info；同时不依赖 AdminAuth/RootAuth 的兜底。
func recordUserSecurityAudit(c *gin.Context, userId int, action string, params map[string]interface{}) {
	model.RecordOperationAuditLog(userId, auditContentEN(action, params), c.ClientIP(), action, params, nil, nil)
}
