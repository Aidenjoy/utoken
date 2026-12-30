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
  // 启用「分时计价」的模型集合：空闲时段应收因子再乘 0.5（只影响渠道侧）。
  offpeak_models: string[]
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
// 节假日日历（分时计价用）：年份 → 放假日期（全天空闲）+ 调休补班日期
// （周末但按工作日判定高峰）。日期格式 YYYY-MM-DD（北京时间）。
// ============================================================================

export interface UpstreamYearCalendar {
  holidays: string[]
  workdays: string[]
}

export type UpstreamHolidayCalendar = Record<string, UpstreamYearCalendar>

export interface GetUpstreamHolidaysResponse {
  success: boolean
  message?: string
  data?: {
    calendar: UpstreamHolidayCalendar
  }
}

export interface SaveUpstreamHolidaysInput {
  year: number
  holidays: string[]
  workdays: string[]
}

export interface SaveUpstreamHolidaysResponse {
  success: boolean
  message?: string
}

export interface UpstreamHolidayCnDay {
  name: string
  date: string
  isOffDay: boolean
}

export interface ImportUpstreamHolidaysResponse {
  success: boolean
  message?: string
  data?: {
    days: UpstreamHolidayCnDay[]
  }
}

// ============================================================================
// 渠道优惠（统一优惠记录）：两种互斥类型——未优惠时间（window）/
// 充值作废金额（amount，带符号：正=充值，负=作废/扣回）
// ============================================================================

export type ChannelDiscountKind = 'window' | 'amount'

// 原始记录 append-only；生效值 = 原始值叠加调整链最新值（后端解析）。
export interface ChannelDiscountRecord {
  id: number
  channel_id: number
  start_at: number
  end_at: number
  amount_quota: number
  note: string
  // 迁移来源：retro_*/trial_*/rebate_*（v2 拆分留痕），retro/trial 为
  // v1 兼容标记；''=手工新建。
  legacy_type: string
  legacy_id: number
  operator_id: number
  operator_name: string
  created_at: number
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

export type ChannelDiscountWindowStatus =
  | 'none'
  | 'pending'
  | 'active'
  | 'ended'

// 列表逐条平铺生效中的记录（删除墓碑不出现），不按渠道/模型/类型合并。
export interface ChannelDiscountView extends ChannelDiscountRecord {
  record_type: ChannelDiscountKind
  effective_start_at: number
  effective_end_at: number
  effective_amount_quota: number
  effective_note: string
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

export interface ChannelDiscountCreateInput {
  channel_id: number
  // 两个明确入口二选一：window=未优惠时间（起止成对），amount=金额（非 0 带符号）。
  record_type: ChannelDiscountKind
  start_at?: number
  end_at?: number
  // 站点展示币种金额（元），正=对方充值，负=对方作废/扣回；后端按汇率换算 quota。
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
// 上游充值记录：运营者给渠道充值的金额流水，仅作档案，不参与任何计费
// ============================================================================

export interface ChannelTopup {
  id: number
  channel_id: number
  amount_quota: number
  topped_up_at: number
  note: string
  operator_id: number
  operator_name: string
  created_at: number
  updated_at: number
}

export interface ChannelTopupsData {
  channel_id: number
  channel_name: string
  records: ChannelTopup[]
  total_quota: number
  count: number
}

export interface GetChannelTopupsResponse {
  success: boolean
  message?: string
  data?: ChannelTopupsData
}

export interface ChannelTopupSummary {
  channel_id: number
  total_quota: number
  count: number
}

export interface ChannelTopupSummaryResponse {
  success: boolean
  message?: string
  data?: ChannelTopupSummary[]
}

export interface ChannelTopupCreateInput {
  channel_id: number
  // 站点展示币种金额，最多两位小数；后端按当前汇率换算 quota。
  amount: number
  topped_up_at: number
  note?: string
}

export interface ChannelTopupUpdateInput {
  id: number
  amount: number
  topped_up_at: number
  note?: string
}

export interface ChannelTopupMutationResponse {
  success: boolean
  message?: string
}
