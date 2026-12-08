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
// 上游进货折扣：模型名 → (0,1] ratio，精确匹配。平台机密，仅管理员读写。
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
// 测试渠道转正 + 转正记录 + 调整记录 + 上游优惠/返利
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
  target_type: 'graduation' | 'rebate'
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

export interface UpstreamTrialMutationResponse {
  success: boolean
  message?: string
}

export interface SaveUpstreamTrialPlanInput {
  channel_id: number
  model_name: string
  end_condition: UpstreamTrialEndCondition
  expire_at: number
  quota_limit: number
  graduate_discount: number
}

export interface GraduationAdjustmentInput {
  record_id: number
  discount_after?: number
  quota_used?: number
  credit_quota?: number
  effective_at?: number
  credit_end_at?: number
  reason: string
}

export interface RetroGraduationInput {
  channel_id: number
  model_name: string
  credit_quota: number
  effective_at: number
  credit_end_at: number
  discount: number
}

export interface GraduationDeleteInput {
  record_id: number
  reason: string
}

export interface UpstreamRecalculateInput {
  channel_id: number
  start_at: number
  end_at: number
  after_id: number
}

export interface UpstreamRecalcResult {
  processed: number
  updated: number
  tasks_updated: number
  stats_updated: number
  has_more: boolean
  last_id: number
}

export interface UpstreamRecalculateResponse {
  success: boolean
  message?: string
  data?: UpstreamRecalcResult
}

export interface UpstreamRebateInput {
  channel_id: number
  record_id?: number
  amount_quota: number
  start_at: number
  end_at: number
  reason: string
}
