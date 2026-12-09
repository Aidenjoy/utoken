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
import type { SystemTask } from '@/features/system-settings/types'

// 渠道进货折扣：模型名 → (0,1] ratio，精确匹配。平台机密，仅管理员读写。
export type UpstreamDiscountMap = Record<string, number>

export interface UpstreamDiscountsData {
  channel_id: number
  channel_name: string
  models: string[]
  discounts: UpstreamDiscountMap
}

export interface GetUpstreamDiscountsResponse {
  success: boolean
  message?: string
  data?: UpstreamDiscountsData
}

export interface SaveUpstreamDiscountsResponse {
  success: boolean
  message?: string
}

// 列表状态标签：仅返回已配置渠道的 id 集合，不携带折扣值（平台机密）。
// trial_channel_ids 额外标注显式「测试渠道」（折扣全 0，上游 0 成本）。
export interface UpstreamDiscountsStatusResponse {
  success: boolean
  message?: string
  data?: {
    configured_channel_ids: number[]
    trial_channel_ids?: number[]
  }
}

// ============================================================================
// 渠道优惠（统一优惠记录）：未优惠时间窗口 + 可选优惠金额（余额抵扣）
// ============================================================================

// 原始记录 append-only；生效值 = 原始值叠加调整链最新值（后端解析）。
export interface ChannelDiscountRecord {
  id: number
  channel_id: number
  start_at: number
  end_at: number
  amount_quota: number
  note: string
  // 迁移来源：retro=手工补录 / trial=测试计划；''=手工新建。
  legacy_type: string
  legacy_id: number
  operator_id: number
  operator_name: string
  created_at: number
}

export type ChannelDiscountWindowStatus =
  | 'none'
  | 'pending'
  | 'active'
  | 'ended'

export interface ChannelDiscountView extends ChannelDiscountRecord {
  effective_start_at: number
  effective_end_at: number
  effective_amount_quota: number
  effective_note: string
  // deleted = 调整链最新一条是删除墓碑：档案留痕，不再生效。
  deleted: boolean
  status: ChannelDiscountWindowStatus
  adjustments: UpstreamAdjustmentRecord[]
}

// 渠道余额实时状态：remaining = max(0, total − 累计应收)，余额不过期。
export interface ChannelCreditStatus {
  channel_id: number
  total_quota: number
  receivable_total: number
  credit_used_total: number
  remaining_quota: number
}

export interface ChannelDiscountsData {
  channel_id: number
  channel_name: string
  records: ChannelDiscountView[]
  credit: ChannelCreditStatus
}

export interface GetChannelDiscountsResponse {
  success: boolean
  message?: string
  data?: ChannelDiscountsData
}

export interface GetChannelCreditStatusResponse {
  success: boolean
  message?: string
  data?: ChannelCreditStatus
}

export interface ChannelDiscountCreateInput {
  channel_id: number
  start_at: number
  end_at: number
  // 站点展示币种金额（元），后端按当前汇率换算 quota；省略 = 无金额。
  amount?: number
  note?: string
}

export interface ChannelDiscountAdjustInput {
  record_id: number
  reason: string
  // 指针叠加语义：缺失字段 = 未修改。
  start_at?: number
  end_at?: number
  amount?: number
  note?: string
}

export interface ChannelDiscountDeleteInput {
  record_id: number
  reason: string
}

export interface ChannelDiscountMutationResponse {
  success: boolean
  message?: string
}

// ============================================================================
// 渠道重算（异步后台任务）：累计始终从渠道第一条日志起，时间范围只限制写回
// ============================================================================

export interface ChannelRecalcPayload {
  channel_id: number
  start_at: number
  end_at: number
  control: string
  created_by?: string
}

export interface ChannelRecalcSkippedRow {
  log_id: number
  request_id?: string
  task_id?: string
  model_name?: string
  reason: string
}

export type ChannelRecalcPhase =
  | 'running'
  | 'paused'
  | 'cancelled'
  | 'incomplete'
  | 'completed'

export interface ChannelRecalcState {
  phase: ChannelRecalcPhase
  channel_id?: number
  // last_id = 游标 cursor；source_max_id = 发起时刻 cutoff（进度基准）。
  last_id: number
  source_max_id: number
  total?: number
  processed: number
  updated: number
  tasks_updated: number
  stats_updated: number
  receivable_cum: number
  deducted_cum: number
  skipped: ChannelRecalcSkippedRow[]
  skipped_total: number
  progress: number
  last_error: string
  created_by?: string
  started_at: number
  finished_at?: number
}

export interface ChannelRecalcResult {
  phase: ChannelRecalcPhase
  has_more: boolean
  channel_id?: number
  last_id: number
  total?: number
  processed: number
  updated: number
  tasks_updated: number
  stats_updated: number
  receivable_cum: number
  deducted_cum: number
  skipped: ChannelRecalcSkippedRow[]
  skipped_total: number
  last_error: string
  created_by?: string
  started_at?: number
  finished_at?: number
}

export type ChannelRecalcTask = SystemTask<
  ChannelRecalcPayload,
  ChannelRecalcState,
  ChannelRecalcResult
>

export interface ChannelRecalcStartInput {
  channel_id: number
  start_at: number
  end_at: number
  restart: boolean
}

export interface ChannelRecalcControlInput {
  task_id: string
  action: 'pause' | 'cancel' | 'resume'
}

export interface ChannelRecalcTaskResponse {
  success: boolean
  message?: string
  data?: ChannelRecalcTask
}

export interface ChannelRecalcJobsResponse {
  success: boolean
  message?: string
  data?: ChannelRecalcTask[]
}

// ============================================================================
// 历史档案（只读）：旧测试计划 / 转正记录 / 上游返利，数据保留不再变更
// ============================================================================

export type UpstreamTrialEndCondition = 'manual' | 'expire' | 'quota'

export interface UpstreamTrialPlan {
  id: number
  channel_id: number
  model_name: string
  end_condition: UpstreamTrialEndCondition
  expire_at: number
  quota_limit: number
  graduate_discount: number
  status: 'active' | 'graduated'
  quota_used: number
  graduated_at: number
  created_at: number
  updated_at: number
}

export interface UpstreamGraduationRecord {
  id: number
  channel_id: number
  model_name: string
  plan_id: number
  // retro = 手工补录（已转商渠道补录历史优惠），其余为自动/手动转正。
  trigger: UpstreamTrialEndCondition | 'retro'
  quota_used: number
  discount_before: number
  discount_after: number
  credit_quota: number
  effective_at: number
  credit_end_at: number
  operator_id: number
  operator_name: string
  created_at: number
  // 生效值 = 原始值叠加调整链最新值（后端解析）。
  effective_discount_after: number
  effective_quota_used: number
  effective_credit_quota: number
  effective_effective_at: number
  effective_credit_end_at: number
  // deleted = 调整链最新一条是删除墓碑：档案留痕，不再生效。
  deleted: boolean
  adjustments: UpstreamAdjustmentRecord[]
}

export interface UpstreamAdjustmentRecord {
  id: number
  channel_id: number
  target_type: 'graduation' | 'rebate' | 'channel_discount'
  target_id: number
  old_value: string
  new_value: string
  reason: string
  operator_id: number
  operator_name: string
  created_at: number
}

export interface UpstreamRebate {
  id: number
  channel_id: number
  reason: string
  operator_id: number
  operator_name: string
  created_at: number
  // 生效窗口（原始记录叠加调整链最新值，后端解析）。
  amount_quota: number
  start_at: number
  end_at: number
  adjustments: UpstreamAdjustmentRecord[]
}

export interface UpstreamTrialData {
  channel_id: number
  channel_name: string
  models: string[]
  plans: UpstreamTrialPlan[]
  graduations: UpstreamGraduationRecord[]
  rebates: UpstreamRebate[]
}

export interface GetUpstreamTrialDataResponse {
  success: boolean
  message?: string
  data?: UpstreamTrialData
}
