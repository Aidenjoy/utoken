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
/**
 * Type definitions for usage logs
 */
import type { LogsScope } from '@/hooks/use-admin'

import type { UsageLog } from './data/schema'

// Re-exported so usage-logs modules can source the scope union from '../types'
// instead of reaching into the hooks layer directly.
export type { LogsScope }

// ============================================================================
// Log Category Types
// ============================================================================

/**
 * Log category for different log types
 */
export type LogCategory = 'common' | 'drawing' | 'task'

// ============================================================================
// Filter Types
// ============================================================================

/**
 * Common filters (shared across all log types)
 */
export interface CommonFilters {
  startTime?: Date
  endTime?: Date
  channel?: string
  // Agent scope only: comma-joined member user ids to narrow the query. The
  // server intersects this with the agent's allowed range (members + self).
  userIds?: string
}

/**
 * Common logs specific filters
 */
export interface CommonLogFilters extends CommonFilters {
  model?: string
  token?: string
  group?: string
  username?: string
  requestId?: string
  upstreamRequestId?: string
  taskId?: string
  // 接口状态筛选：'' / 'all' 全部，'success' 成功，'error' 失败
  status?: string
}

/**
 * Drawing logs specific filters
 */
export interface DrawingLogFilters extends CommonFilters {
  mjId?: string
}

/**
 * Task logs specific filters
 */
export interface TaskLogFilters extends CommonFilters {
  taskId?: string
  status?: string
  username?: string
}

/**
 * Union type for all log filters
 */
export type LogFilters = CommonLogFilters | DrawingLogFilters | TaskLogFilters

// ============================================================================
// Common Logs Additional Types
// ============================================================================

/**
 * Parsed data from the 'other' field in usage logs
 */
export interface ChannelAffinityInfo {
  rule_name?: string
  selected_group?: string
  key_source?: string
  key_path?: string
  key_key?: string
  key_hint?: string
  key_fp?: string
  using_group?: string
}

export interface LogOtherData {
  admin_info?: {
    subscription_base_quota?: number
    subscription_points_ratio?: number
    subscription_gross_profit_percent?: number
    is_multi_key?: boolean
    multi_key_index?: number
    use_channel?: number[]
    local_count_tokens?: boolean
    channel_affinity?: ChannelAffinityInfo
    // Top-up audit fields (type=1, admin only)
    payment_method?: string
    callback_payment_method?: string
    caller_ip?: string
    server_ip?: string
    version?: string
    node_name?: string
    // Operator identity for audit logs (type=3, admin only)
    admin_username?: string
    admin_id?: number | string
    admin_role?: number
    auth_method?: 'session' | 'access_token' | string
    // Quota saturation marker: set when a quota conversion clamped at the
    // int32 bound (overflow/underflow) or hit a NaN fallback while computing
    // this request's charge. Admin-only (nested under admin_info).
    quota_saturation?: {
      op: string
      kind: 'overflow' | 'underflow' | 'nan'
      original: number
      clamped: number
    }
    // Token-rate scaling record (seedance video tasks): the upstream usage
    // tokens before the user's token rate was applied plus the rate itself,
    // written at task settlement so super admins can reconcile
    // "original tokens -> rate -> billed tokens". Admin-only (admin_info).
    token_rate_scale?: {
      rate: number
      original_completion_tokens: number
      original_total_tokens: number
    }
    // 渠道成本快照：计费时写入，查看时不重算。Admin-only (admin_info)。
    // upstream_paid_quota = 渠道实收 = 渠道应收 − 优惠余额抵扣；退款冲销行为负值。
    // upstream_discount = 快照因子（未优惠窗口内 1，窗口外渠道进货折扣）。
    // channel_receivable_quota = 渠道应收（tokens × 官方价 × 快照因子）。
    // channel_credit_deducted = 本行余额抵扣（仅非 0 时写入，退款为负）。
    // channel_full_price = 请求落在未优惠时间窗口内（仅 true 时写入）。
    // upstream_offpeak = 分时计价模型按空闲时段半价计（仅 true 时写入）。
    // 未配置折扣的模型/历史行缺失这些键，前端显示「—」。
    upstream_paid_quota?: number
    upstream_discount?: number
    upstream_official_quota?: number
    channel_receivable_quota?: number
    channel_credit_deducted?: number
    channel_full_price?: boolean
    upstream_offpeak?: boolean
  }
  // Language-independent operation descriptor (audit/login logs).
  // Frontend renders localized content from action + params via i18n templates.
  op?: {
    action?: string
    params?: Record<string, string | number | boolean | string[]>
  }
  // Operation audit details written by the admin-audit fallback in authHelper (type=3, admin only)
  audit_info?: {
    method?: string
    route?: string
    path?: string
    status?: number
    success?: boolean
    params?: Record<string, string>
  }
  // Login audit fields (type=7); visible to the log owner
  login_method?: string
  user_agent?: string
  request_path?: string
  // 拼接完成的最终上游地址（凭据 query 已脱敏），详情弹窗「传入参数」展示。
  request_url?: string
  request_conversion?: string[]
  ws?: boolean
  audio?: boolean
  audio_input?: number
  audio_output?: number
  text_input?: number
  text_output?: number
  cache_tokens?: number
  cache_creation_tokens?: number
  cache_creation_tokens_5m?: number
  cache_creation_tokens_1h?: number
  claude?: boolean
  model_ratio?: number
  completion_ratio?: number
  model_price?: number
  group_ratio?: number
  user_group_ratio?: number
  cache_ratio?: number
  cache_creation_ratio?: number
  cache_creation_ratio_5m?: number
  cache_creation_ratio_1h?: number
  is_model_mapped?: boolean
  upstream_model_name?: string
  audio_ratio?: number
  audio_completion_ratio?: number
  frt?: number
  // Tiered (expression-based) billing fields, set by backend when
  // billing_mode === 'tiered_expr'. expr_b64 is the base64-encoded billing
  // expression and matched_tier is the label of the tier that fired.
  billing_mode?: string
  expr_b64?: string
  matched_tier?: string
  reasoning_effort?: string
  image?: boolean
  image_ratio?: number
  image_output?: number
  web_search?: boolean
  web_search_call_count?: number
  web_search_price?: number
  file_search?: boolean
  file_search_call_count?: number
  file_search_price?: number
  audio_input_seperate_price?: boolean
  audio_input_token_count?: number
  audio_input_price?: number
  image_generation_call?: boolean
  image_generation_call_price?: number
  is_system_prompt_overwritten?: boolean
  po?: string[]
  billing_source?: string
  coupon_id?: number
  group?: string
  // Organization pool billing (see model/log.go RecordConsumeLogParams)
  org_id?: number
  org_name?: string
  // Response cache replay: quota is 0 and cache_saved_quota is what the
  // upstream call would have cost.
  cache_hit?: boolean
  cache_saved_quota?: number
  stream_status?: {
    status?: string
    end_reason?: string
    error_count?: number
    end_error?: string
    errors?: string[]
  }
  // Violation fee fields
  violation_fee?: boolean
  violation_fee_code?: string
  violation_fee_marker?: string
  fee_quota?: number
  // Per-user model discount: `discount` is the ratio in (0, 1] applied to the
  // wallet charge and `original_quota` the pre-discount quota. Both are only
  // written when a discount actually applied, so legacy rows carry neither and
  // render as "original price = cost, 100%".
  discount?: number
  original_quota?: number
  // Reject / intercept reason (admin)
  reject_reason?: string
  // Task-related fields (for refund logs, type=6)
  is_task?: boolean
  task_id?: string
  reason?: string
  // 上游返回的视频计费秒数（wan 按秒计费 / seedance），写在 other 顶层而非
  // admin_info：用户看自己日志也需可见；历史行缺失时秒数列显示 '-'。
  video_seconds?: number
  // happywan 上游拆分返回的输入/输出视频时长（秒）：秒数列按「输入 / 输出」展示，
  // 不再只显示总时长；其它模型与历史行缺失。
  video_input_seconds?: number
  video_output_seconds?: number
  // 差额结算行携带：提交时预扣的额度与按上游真实用量重算后的实际额度，
  // 详情里展示「预扣 + 差额 = 实际」，避免同一任务两条日志被误读为重复扣费。
  pre_consumed_quota?: number
  actual_quota?: number
  // API 审计日志（type=8/9）的响应 HTTP 状态码。新行同步落 http_status 真列，
  // 此处保留供历史行（真列为 0）展示回落。
  http_status?: number
  // Subscription billing fields
  subscription_plan_id?: string
  subscription_plan_title?: string
  subscription_id?: string
  subscription_pre_consumed?: number
  subscription_post_delta?: number
  subscription_consumed?: number
  subscription_remain?: number
  subscription_total?: number
}

/**
 * Log statistics data
 */
export interface LogStatistics {
  subscription_quota: number
  quota: number
  coupon_quota?: number
  /** Wallet consumption imputed to admin-granted test quota (test-first). */
  test_quota?: number
  rpm: number
  tpm: number
}

// ============================================================================
// Drawing Logs (MjProxy) Types
// ============================================================================

export interface MidjourneyLog {
  id: number
  user_id: number
  channel_id: number
  code: number
  mj_id: string
  action: string // IMAGINE, UPSCALE, VARIATION, etc. (backend field name)
  submit_time: number // milliseconds
  finish_time?: number // milliseconds
  start_time?: number // milliseconds
  fail_reason?: string
  progress: string
  prompt: string
  prompt_en?: string
  description?: string
  buttons?: string
  properties?: string
  image_url?: string
  status: string // NOT_START, SUBMITTED, IN_PROGRESS, SUCCESS, FAILURE, MODAL
  other?: string
  created_at?: number
  updated_at?: number
}

// ============================================================================
// Task Logs Types
// ============================================================================

export interface TaskProperties {
  input?: string
  upstream_model_name?: string
  origin_model_name?: string
  request_url?: string
}

export interface TaskLog {
  id: number
  user_id: number
  username?: string
  platform?: string // 管理视图可见；普通用户任务列表不暴露上游平台
  task_id: string
  action: string // MUSIC, LYRICS, GENERATE, TEXT_GENERATE, etc.
  channel_id: number
  channel_name?: string // 管理列表回填的渠道名称（展示用）
  channel_info?: string // 渠道信息描述（展示用）
  group?: string
  quota?: number
  submit_time: number // seconds
  start_time?: number // seconds
  finish_time?: number // seconds
  progress?: string
  progress_message_en?: string
  data?: unknown // upstream response data (JSON object/array or JSON string)
  request_data?: unknown // user-submitted request body snapshot (base64 redacted)
  fail_reason?: string
  status: string // NOT_START, SUBMITTED, IN_PROGRESS, SUCCESS, FAILURE, QUEUED, UNKNOWN
  result_url?: string // task result URL (video address, etc.)
  properties?: TaskProperties
  other?: string
  // 渠道成本快照（仅管理端 TaskDto；未配置折扣时后端省略，显示「—」）。
  // upstream_paid_quota = 渠道实收 = 应收 − 优惠余额抵扣。
  upstream_paid_quota?: number
  upstream_discount?: number
  upstream_receivable_quota?: number
  upstream_credit_deducted?: number
  billing_source?: string
  created_at?: number
  updated_at?: number
}

// ============================================================================
// Common Log Types
// ============================================================================

export interface GetLogsParams {
  p?: number
  page_size?: number
  type?: number
  username?: string
  token_name?: string
  model_name?: string
  start_timestamp?: number
  end_timestamp?: number
  channel?: number
  group?: string
  request_id?: string
  upstream_request_id?: string
  task_id?: string
  // 接口状态筛选：'' 全部，'success' 成功，'error' 失败（三个 scope 通用）
  status?: string
  // Agent scope: comma-joined member user ids (server-enforced intersection).
  user_ids?: string
}

export interface GetLogsResponse {
  success: boolean
  message?: string
  data?: {
    items: UsageLog[] | MidjourneyLog[] | TaskLog[]
    total: number
    page: number
    page_size: number
  }
}

export interface GetLogStatsParams {
  type?: number
  username?: string
  token_name?: string
  model_name?: string
  start_timestamp?: number
  end_timestamp?: number
  channel?: number
  group?: string
  request_id?: string
  upstream_request_id?: string
  // Agent scope: comma-joined member user ids (server-enforced intersection).
  user_ids?: string
}

export interface GetLogStatsResponse {
  success: boolean
  message?: string
  data?: LogStatistics
}

// ============================================================================
// Drawing Log Types
// ============================================================================

export interface GetMidjourneyLogsParams {
  p?: number
  page_size?: number
  channel_id?: string
  mj_id?: string
  start_timestamp?: number
  end_timestamp?: number
  // Agent scope: comma-joined member user ids (server-enforced intersection).
  user_ids?: string
}

// ============================================================================
// Task Log Types
// ============================================================================

export interface GetTaskLogsParams {
  p?: number
  page_size?: number
  channel_id?: string
  task_id?: string
  status?: string
  username?: string
  start_timestamp?: number
  end_timestamp?: number
  // Agent scope: comma-joined member user ids (server-enforced intersection).
  user_ids?: string
}

// ============================================================================
// Fetch Logs Configuration
// ============================================================================

/**
 * Configuration for fetching logs by category
 */
export interface FetchLogsConfig {
  logCategory: LogCategory
  scope: LogsScope
  page: number
  pageSize: number
  searchParams: Record<string, unknown>
  columnFilters: Array<{ id: string; value: unknown }>
}

// ============================================================================
// User Info Types
// ============================================================================

export interface UserInfo {
  id: number
  username: string
  display_name?: string
  quota: number
  used_quota: number
  coupon_quota_used?: number
  request_count: number
  group?: string
  aff_code?: string
  aff_count?: number
  aff_quota?: number
  remark?: string
}

// ============================================================================
// Log Bodies (request/response snapshot) Types
// ============================================================================

// 使用日志详情的「传入/传出参数」快照：按 request_id 独立拉取，不进列表 payload。
// 两侧均为原始字符串（base64 已脱敏、超限已截断），前端 pretty 打印后展示。
export interface LogBodiesData {
  request_data: string
  response_data: string
  // 无快照时的明确提示（英文源串，作 i18n key）：历史无快照、冷数据已迁移/清空/不可读。
  message?: string
}

export interface GetLogBodiesResponse {
  success: boolean
  message?: string
  data?: LogBodiesData
}
