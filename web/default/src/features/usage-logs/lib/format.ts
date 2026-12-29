/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import type { StatusBadgeProps } from '@/components/status-badge'
import {
  QUOTA_ADJUST_MARK_OFFLINE_RECHARGE,
  QUOTA_ADJUST_MARK_OFFLINE_REFUND,
} from '@/features/billing/types'
import {
  BILLING_PRICING_VARS,
  normalizeTierLabel,
  parseTiersFromExpr,
  type ParsedTier,
} from '@/features/pricing/lib/billing-expr'

import type { UsageLog } from '../data/schema'
import type { LogOtherData, TaskLog } from '../types'

export { normalizeTierLabel }

const PARAM_OVERRIDE_ACTION_MAP: Record<string, string> = {
  set: 'Set',
  delete: 'Delete',
  copy: 'Copy',
  move: 'Move',
  append: 'Append',
  prepend: 'Prepend',
  trim_prefix: 'Trim Prefix',
  trim_suffix: 'Trim Suffix',
  ensure_prefix: 'Ensure Prefix',
  ensure_suffix: 'Ensure Suffix',
  trim_space: 'Trim Space',
  to_lower: 'To Lower',
  to_upper: 'To Upper',
  replace: 'Replace',
  regex_replace: 'Regex Replace',
  set_header: 'Set Header',
  delete_header: 'Delete Header',
  copy_header: 'Copy Header',
  move_header: 'Move Header',
  pass_headers: 'Pass Headers',
  sync_fields: 'Sync Fields',
  return_error: 'Return Error',
}

/**
 * Get localized label for a param override action
 */
export function getParamOverrideActionLabel(
  action: string,
  t: (key: string) => string
): string {
  const key = PARAM_OVERRIDE_ACTION_MAP[action.toLowerCase()]
  return key ? t(key) : action
}

/**
 * Parse a param override audit line into action and content
 */
export function parseAuditLine(
  line: string
): { action: string; content: string } | null {
  if (typeof line !== 'string') return null
  const firstSpace = line.indexOf(' ')
  if (firstSpace <= 0) return { action: line, content: line }
  return {
    action: line.slice(0, firstSpace),
    content: line.slice(firstSpace + 1),
  }
}

/**
 * Check if the log is a violation fee log
 */
export function isViolationFeeLog(other: LogOtherData | null): boolean {
  if (!other) return false
  return (
    other.violation_fee === true ||
    Boolean(other.violation_fee_code) ||
    Boolean(other.violation_fee_marker)
  )
}

/**
 * Parse the 'other' field from JSON string to object
 */
export function parseLogOther(other: string): LogOtherData | null {
  if (!other) return null
  try {
    return JSON.parse(other) as LogOtherData
  } catch (error) {
    // eslint-disable-next-line no-console
    console.error('Failed to parse log other field:', error)
    return null
  }
}

/**
 * Get time color based on duration (in seconds)
 */
export function getTimeColor(
  seconds: number
): 'success' | 'warning' | 'danger' {
  if (seconds < 10) return 'success'
  if (seconds < 30) return 'warning'
  return 'danger'
}

/**
 * Get first-response-token color based on latency (in seconds)
 */
export function getFirstResponseTimeColor(
  seconds: number
): 'success' | 'warning' | 'danger' {
  if (seconds < 5) return 'success'
  if (seconds < 10) return 'warning'
  return 'danger'
}

/**
 * Get throughput color based on generated tokens per second
 */
export function getThroughputColor(
  tokensPerSecond: number
): 'success' | 'warning' | 'danger' {
  if (tokensPerSecond >= 30) return 'success'
  if (tokensPerSecond >= 15) return 'warning'
  return 'danger'
}

/**
 * Get response color using throughput only when enough output tokens exist.
 */
export function getResponseTimeColor(
  seconds: number,
  completionTokens: number
): 'success' | 'warning' | 'danger' {
  if (completionTokens < 100 || seconds <= 0) return getTimeColor(seconds)
  return getThroughputColor(completionTokens / seconds)
}

/**
 * Format model name with mapping indicator
 */
export function formatModelName(log: UsageLog): {
  name: string
  isMapped: boolean
  actualModel?: string
} {
  const other = parseLogOther(log.other)
  const isMapped = !!(
    other?.is_model_mapped &&
    other?.upstream_model_name &&
    other.upstream_model_name !== ''
  )

  return {
    name: log.model_name,
    isMapped,
    actualModel: isMapped ? other.upstream_model_name : undefined,
  }
}

/**
 * Decode a base64-encoded billing expression. Safely returns an empty string
 * when the input is missing or malformed (e.g. legacy logs without expr_b64).
 */
export function decodeBillingExprB64(exprB64: string | undefined): string {
  if (!exprB64) return ''
  try {
    const binaryString =
      typeof window !== 'undefined'
        ? window.atob(exprB64)
        : Buffer.from(exprB64, 'base64').toString('binary')
    const bytes = new Uint8Array(binaryString.length)

    for (let i = 0; i < binaryString.length; i++) {
      bytes[i] = binaryString.charCodeAt(i)
    }

    if (typeof TextDecoder !== 'undefined') {
      return new TextDecoder().decode(bytes)
    }

    return decodeURIComponent(
      Array.prototype.map
        .call(bytes, (byte: number) => '%' + byte.toString(16).padStart(2, '0'))
        .join('')
    )
  } catch {
    return ''
  }
}

/**
 * Resolve which parsed tier corresponds to the matched_tier label in a log
 * entry. Missing or unknown labels do not fall back to another tier because
 * that would display guessed unit prices.
 */
export function resolveMatchedTier(
  tiers: ParsedTier[],
  matchedLabel: string | undefined
): ParsedTier | null {
  if (tiers.length === 0) return null
  if (!matchedLabel) return null
  const found = tiers.find((tier) => {
    const l1 = normalizeTierLabel(tier.label)
    const l2 = normalizeTierLabel(matchedLabel)
    return l1 === l2 && l1 !== ''
  })
  return found || null
}

/**
 * Tiered pricing summary derived from an `other` log payload using the
 * billing-expression library. Returns null when the entry is not a tiered
 * billing log or the expression failed to parse.
 */
export interface TieredBillingSummary {
  tiers: ParsedTier[]
  tier: ParsedTier
  priceEntries: Array<{ field: string; shortLabel: string; price: number }>
}

/**
 * Whether the request payload reports any cache-related token usage. Used to
 * suppress cache pricing rows from the tiered breakdown when the request did
 * not exercise the cache path.
 */
export function hasAnyCacheTokens(
  other: LogOtherData | null | undefined
): boolean {
  if (!other) return false
  return (
    (other.cache_tokens || 0) > 0 ||
    (other.cache_creation_tokens || 0) > 0 ||
    (other.cache_creation_tokens_5m || 0) > 0 ||
    (other.cache_creation_tokens_1h || 0) > 0
  )
}

export function getTieredBillingSummary(
  other: LogOtherData | null
): TieredBillingSummary | null {
  if (!other || other.billing_mode !== 'tiered_expr') return null
  const exprStr = decodeBillingExprB64(other.expr_b64)
  if (!exprStr) return null
  const tiers = parseTiersFromExpr(exprStr)
  const tier = resolveMatchedTier(tiers, other.matched_tier)
  if (!tier) return null

  const cacheTokensPresent = hasAnyCacheTokens(other)

  const priceEntries: TieredBillingSummary['priceEntries'] = []
  for (const v of BILLING_PRICING_VARS) {
    if (!v.field) continue
    if (v.group === 'cache' && !cacheTokensPresent) continue
    const raw = tier[v.field as keyof ParsedTier]
    const price = Number(raw)
    if (Number.isFinite(price) && price > 0) {
      priceEntries.push({
        field: v.field,
        shortLabel: v.shortLabel,
        price,
      })
    }
  }
  return { tiers, tier, priceEntries }
}

/**
 * Calculate duration and return formatted result with color variant
 * @param submitTime - Submit timestamp
 * @param finishTime - Finish timestamp
 * @param unit - Unit of the timestamps ('seconds' or 'milliseconds')
 */
export function formatDuration(
  submitTime?: number,
  finishTime?: number,
  unit: 'seconds' | 'milliseconds' = 'milliseconds'
): { durationSec: number; variant: StatusBadgeProps['variant'] } | null {
  if (!submitTime || !finishTime) return null

  const durationSec =
    unit === 'milliseconds'
      ? (finishTime - submitTime) / 1000
      : finishTime - submitTime

  return { durationSec, variant: durationSec > 60 ? 'red' : 'green' }
}

/**
 * Maps a language-independent audit/login operation `action` to an i18n
 * template string (the template itself is the i18n key, with {{placeholders}}).
 *
 * The backend stores only `action` + structured `params` in `other.op`; the UI
 * renders localized content at display time so audit/login logs are fully
 * translatable instead of being frozen to whatever language was written to DB.
 */
const AUDIT_TEMPLATES: Record<string, string> = {
  login: 'Logged in successfully via {{method}}',
  // User management
  'user.create': 'Created user {{username}} (role {{role}})',
  'user.update': 'Updated user {{username}} (ID: {{id}})',
  'user.delete': 'Deleted user {{username}} (ID: {{id}})',
  'user.manage': 'Performed {{action}} on user {{username}} (ID: {{id}})',
  'user.quota_add': 'Increased user quota by {{quota}}',
  'user.quota_subtract': 'Decreased user quota by {{quota}}',
  'user.quota_override': 'Overrode user quota from {{from}} to {{to}}',
  'user.binding_clear': 'Cleared {{bindingType}} binding for user {{username}}',
  'user.2fa_disable': 'Force-disabled two-factor authentication for the user',
  'user.passkey_register': 'Registered a passkey',
  'user.passkey_delete': 'Deleted a passkey',
  'user.topup_complete': 'Completed top-up order for the user',
  'user.reset_passkey': 'Reset the user passkey',
  'user.oauth_unbind': 'Removed an OAuth binding for the user',
  // System settings
  'option.update': 'Updated system setting {{key}}',
  'billing.report_send':
    'Triggered monthly billing report email for {{month}} (resend={{resend}})',
  'option.payment_compliance': 'Confirmed payment compliance',
  'option.reset_ratio': 'Reset model ratios',
  'option.clear_affinity_cache': 'Cleared channel affinity cache',
  // Custom OAuth
  'custom_oauth.create': 'Created a custom OAuth provider',
  'custom_oauth.update': 'Updated a custom OAuth provider',
  'custom_oauth.delete': 'Deleted a custom OAuth provider',
  // Performance / cache
  'performance.clear_disk_cache': 'Cleared disk cache',
  'performance.gc': 'Triggered garbage collection',
  'performance.clear_logs': 'Cleared log files',
  // Channel
  'channel.create': 'Created channel {{name}} (type {{type}}, count {{count}})',
  'channel.update': 'Updated channel {{name}} (ID: {{id}})',
  'channel.delete': 'Deleted channel {{name}} (ID: {{id}})',
  'channel.delete_batch': 'Batch deleted {{count}} channels',
  'channel.delete_disabled': 'Deleted all disabled channels ({{count}})',
  'channel.key_view': 'Viewed channel key {{name}} (ID: {{id}})',
  'channel.tag_disable': 'Disabled channels with tag {{tag}}',
  'channel.tag_enable': 'Enabled channels with tag {{tag}}',
  'channel.tag_edit': 'Edited channels with tag {{tag}}',
  'channel.tag_batch_set': 'Batch set tag for {{count}} channels',
  'channel.copy':
    'Copied channel (source ID: {{sourceId}}) to {{name}} (new ID: {{id}})',
  'channel.multi_key_manage':
    'Multi-key management {{action}} on channel (ID: {{id}})',
  'channel.upstream_apply':
    'Applied upstream model changes to channel (ID: {{id}})',
  'channel.upstream_apply_all':
    'Applied upstream model changes to {{count}} channels',
  // Upstream discounts: retro credit / graduation deletion / recalculation
  'upstream.retro_create': 'Recorded a retroactive upstream credit',
  'upstream.graduation_delete': 'Deleted a graduation record',
  'upstream.recalculate': 'Recalculated upstream cost snapshots',
  // Channel offers: create / adjust / delete / recalculation
  'channel_discount.create': 'Created a channel offer',
  'channel_discount.adjust': 'Adjusted a channel offer',
  'channel_discount.delete': 'Deleted a channel offer',
  'channel_discount.recalculate':
    'Recalculated channel receivable and received snapshots',
  'channel_discount.recalc_control': 'Controlled a channel recalculation job',
  // Log async export
  'log_export.create': 'Created a log export task',
  'log_export.retry': 'Retried a log export task',
  'log_export.cancel': 'Cancelled a log export task',
  'log_export.delete': 'Deleted a log export task',
  // Redemption codes
  'redemption.create':
    'Created {{count}} redemption codes named {{name}} ({{quota}} each)',
  'redemption.update': 'Updated a redemption code',
  'redemption.delete': 'Deleted a redemption code',
  'redemption.delete_invalid': 'Deleted invalid redemption codes',
  // Prefill groups
  'prefill_group.create': 'Created a prefill group',
  'prefill_group.update': 'Updated a prefill group',
  'prefill_group.delete': 'Deleted a prefill group',
  // Vendors
  'vendor.create': 'Created a vendor',
  'vendor.update': 'Updated a vendor',
  'vendor.delete': 'Deleted a vendor',
  // Model metadata
  'model.create': 'Created a model',
  'model.update': 'Updated a model',
  'model.delete': 'Deleted a model',
  'model.sync_upstream': 'Synced upstream models',
  // Deployments
  'deployment.create': 'Created a deployment',
  'deployment.update': 'Updated a deployment',
  'deployment.delete': 'Deleted a deployment',
  // Subscriptions
  'subscription.plan_create': 'Created a subscription plan',
  'subscription.plan_update': 'Updated a subscription plan',
  'subscription.bind': 'Bound a subscription',
  // Organizations (enterprise)
  'org.create':
    'Created organization {{name}} (ID: {{id}}, group {{group}}, quota {{quota}}, owner {{owner}})',
  'org.update':
    'Updated organization {{name}} (ID: {{id}}, fields: {{fields}})',
  'org.delete': 'Deleted organization {{name}} (ID: {{id}})',
  'org.quota_adjust':
    'Adjusted organization {{name}} quota by {{delta}} ({{before}} -> {{after}})',
  'org.status_update': 'Set organization {{name}} status to {{status}}',
  'org.cache_config':
    'Updated organization {{name}} response cache (enabled={{enabled}}, ttl={{ttl}})',
  'org.alert_config':
    'Updated organization {{name}} alert settings (threshold={{threshold}}, daily={{daily}}, notify={{notify}})',
  'org.member.create':
    'Created organization member {{username}} in {{name}} (role {{role}}, sub-quota {{quota_limit}})',
  'org.member.invite':
    'Invited user {{username}} into organization {{name}} (role {{role}}, sub-quota {{quota_limit}})',
  'org.member.update':
    'Updated organization member {{username}} in {{name}} (role {{role}}, sub-quota {{quota_limit}}, status {{status}})',
  'org.member.remove': 'Removed member {{username}} from organization {{name}}',
  'org.wallet_transfer':
    'Transferred {{quota}} from personal wallet into organization {{name}} pool (balance {{after}})',
  // Organization alerts
  'alert.org_quota_low':
    'Organization {{name}} quota dropped below warning threshold {{threshold}}',
  'alert.org_daily_usage':
    'Organization {{name}} daily usage exceeded {{threshold}}',
  'alert.member_quota':
    'Member {{username}} organization sub-quota usage exceeded {{threshold}}%',
  // Logs
  'log.clear': 'Cleared historical logs',
  // Generic middleware fallback
  generic: '{{method}} {{route}}',
}

/**
 * Render the localized content of an audit/login log from its structured
 * `other.op` descriptor. Returns null when the log has no recognized action,
 * letting callers fall back to the raw `content` field.
 */
export function renderAuditContent(
  other: LogOtherData | null | undefined,
  t: (key: string, opts?: Record<string, unknown>) => string
): string | null {
  const op = other?.op
  if (!op?.action) return null
  const template = AUDIT_TEMPLATES[op.action]
  if (!template) return null
  const text = t(template, (op.params ?? {}) as Record<string, unknown>)
  if (!QUOTA_ADJUST_ACTIONS.has(op.action)) return text
  return `${text} · ${t(quotaFundingLabel(op.params?.mark))}`
}

/** User quota adjusts carry their funding nature, so the log line states it. */
const QUOTA_ADJUST_ACTIONS = new Set(['user.quota_add', 'user.quota_subtract'])

const QUOTA_FUNDING_LABELS: Record<string, string> = {
  '': 'Test Quota',
  [QUOTA_ADJUST_MARK_OFFLINE_RECHARGE]: 'Offline Recharge',
  [QUOTA_ADJUST_MARK_OFFLINE_REFUND]: 'Offline Refund',
}

/** Funding nature of a quota-adjust audit row; anything unrecognized is a test grant. */
export function quotaFundingLabel(mark: unknown): string {
  if (typeof mark !== 'string') return QUOTA_FUNDING_LABELS['']
  return QUOTA_FUNDING_LABELS[mark] ?? QUOTA_FUNDING_LABELS['']
}

/** Resolve wallet, subscription and coupon charges, including legacy rows stored in quota. */
export function getLogCharges(log: UsageLog): {
  walletQuota: number
  subscriptionQuota: number
  couponQuota: number
} {
  // 资金性质读 funding_source 真列（写入时一次算定），历史未清洗行回落
  // other.billing_source；两者都判不出时按钱包口径展示金额。
  const source = getLogFundingSource(log)
  const subscription =
    (log.subscription_quota || 0) > 0 || source === 'subscription'
  const coupon = !subscription && source === 'coupon'
  return {
    walletQuota: subscription || coupon ? 0 : log.quota,
    subscriptionQuota: subscription
      ? log.subscription_quota || log.quota || 0
      : 0,
    couponQuota: coupon ? log.quota : 0,
  }
}

export { formatSubscriptionPoints } from '@/lib/format'

/** funding_source 真列取值（与后端 model/wallet_funding.go 保持一致）。 */
export type LogFundingSource =
  | 'coupon'
  | 'subscription'
  | 'organization'
  | 'test_quota'
  | 'balance'
  | 'mixed'
  | 'channel_test'

const FUNDING_SOURCE_LABEL_KEYS: Record<LogFundingSource, string> = {
  coupon: 'Coupon',
  subscription: 'Subscription',
  organization: 'Organization',
  test_quota: 'Test Quota',
  balance: 'Balance',
  mixed: 'Mixed',
  channel_test: 'Channel Test',
}

function toFundingSource(value: unknown): LogFundingSource | null {
  if (typeof value !== 'string') return null
  return FUNDING_SOURCE_LABEL_KEYS[value as LogFundingSource]
    ? (value as LogFundingSource)
    : null
}

/**
 * 本行资金来源：优先读 funding_source 真列（写入时一次算定），历史未清洗行
 * （真列为空）回落 other.billing_source 兜底；两者都判不出时返回 null，
 * 展示层显示 —，绝不在前端做累计优先推算。
 */
export function getLogFundingSource(log: UsageLog): LogFundingSource | null {
  const fromColumn = toFundingSource(log.funding_source)
  if (fromColumn) return fromColumn
  return toFundingSource(parseLogOther(log.other)?.billing_source)
}

/** 资金来源对应的 i18n key（配合 t() 使用）；未知/空来源返回 null。 */
export function fundingSourceLabelKey(source: unknown): string | null {
  const value = toFundingSource(source)
  return value ? FUNDING_SOURCE_LABEL_KEYS[value] : null
}

/** 资金来源筛选项（渠道账单/使用日志共用），顺序与后端枚举一致。 */
export const LOG_FUNDING_SOURCES: LogFundingSource[] = [
  'coupon',
  'subscription',
  'organization',
  'test_quota',
  'balance',
  'mixed',
  'channel_test',
]

/**
 * 管理员视角的毛利 = 用户实付（钱包+代金券）− 渠道实收快照
 * （upstream_paid_quota = 渠道应收 − 优惠余额抵扣）。
 * 返回 null 表示不可比/未记录（前端显示 —）：无快照、非消费行（退款冲销等）、
 * TaskSettle 差额行（避免与预扣行双计）、订阅行（积分单位不可比）。
 */
export function getUpstreamProfit(log: UsageLog): number | null {
  const other = parseLogOther(log.other)
  const paid = other?.admin_info?.upstream_paid_quota
  if (paid == null || !Number.isFinite(paid)) return null
  if (log.type !== 2 || log.task_settle) return null
  const { walletQuota, subscriptionQuota, couponQuota } = getLogCharges(log)
  if (subscriptionQuota > 0 || getLogFundingSource(log) === 'subscription') {
    return null
  }
  return walletQuota + couponQuota - paid
}

/** 任务毛利 = 任务费用 − 渠道实收快照；订阅任务/未记录快照返回 null。 */
export function getTaskUpstreamProfit(task: TaskLog): number | null {
  const paid = task.upstream_paid_quota
  if (paid == null || !Number.isFinite(paid)) return null
  if (task.billing_source === 'subscription') return null
  return (task.quota ?? 0) - paid
}

/**
 * 请求 ID 的中间省略展示：长 ID 保留前 8 位与后 6 位、中间以 … 代替，
 * 便于目测比对首尾；完整值由悬停提示展示，复制按钮始终复制完整 ID。
 * 不超过 16 位的短 ID 原样展示。
 */
export function formatRequestIdDisplay(requestId: string): string {
  if (requestId.length <= 16) return requestId
  return `${requestId.slice(0, 8)}…${requestId.slice(-6)}`
}
