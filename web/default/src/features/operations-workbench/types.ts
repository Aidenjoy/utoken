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

export interface WorkbenchTotals {
  test_recharge: number
  cash_recharge: number
  online_recharge: number
  offline_recharge: number
  redemption_recharge: number
  offline_refund: number
  test_consume: number
  cash_consume: number
  coupon_consume: number
  subscription_consume: number
  wallet_consume: number
  org_pool_consume: number
  org_recharge: number
  total_revenue: number
  upstream_cost: number
  profit: number
  request_count: number
  org_request_count: number
  cache_saved_quota: number
  cache_hits: number
  active_users: number
  new_users: number
  paying_users: number
}

export interface WorkbenchUserRow {
  user_id: number
  username: string
  test_consume: number
  cash_consume: number
  coupon_consume: number
  subscription_consume: number
  wallet_consume: number
  org_pool_consume: number
  total_consume: number
  upstream_cost: number
  profit: number
  request_count: number
  org_request_count: number
}

export interface WorkbenchDailyPoint {
  day: number
  wallet_consume: number
  coupon_consume: number
  subscription_consume: number
  org_pool_consume: number
  upstream_cost: number
  profit: number
  request_count: number
}

export interface WorkbenchHourlyPoint {
  hour: number
  quota: number
  request_count: number
}

export interface WorkbenchGroupPoint {
  use_group: string
  quota: number
  request_count: number
}

export interface WorkbenchData {
  totals: WorkbenchTotals
  per_user: WorkbenchUserRow[]
  per_user_total: number
  daily: WorkbenchDailyPoint[]
  daily_truncated: boolean
  hourly: WorkbenchHourlyPoint[]
  group: WorkbenchGroupPoint[]
  data_export_enabled: boolean
  start: number
  end: number
}

/** 模型/渠道/企业维度通用行，按 dim 填充相关字段。 */
export interface WorkbenchBreakdownRow {
  dim: string
  key: string
  id: number
  wallet_consume: number
  org_pool_consume: number
  coupon_consume: number
  subscription_consume: number
  pool_recharge: number
  upstream_cost: number
  profit: number
  request_count: number
  token_used: number
  cache_hits: number
  cache_saved_quota: number
  active_members: number
}

export interface WorkbenchBreakdownData {
  dim: WorkbenchBreakdownDim
  rows: WorkbenchBreakdownRow[]
  total: number
  data_export_enabled: boolean
  start: number
  end: number
}

export interface WorkbenchSubscriptionSales {
  order_count: number
  paid_money: number
  balance_order_count: number
  balance_money: number
  online_order_count: number
  online_money: number
  active_subscriptions: number
}

export interface WorkbenchCouponStatusRow {
  status: string
  count: number
  amount_total: number
  amount_used: number
}

export interface WorkbenchCouponStats {
  by_status: WorkbenchCouponStatusRow[]
  issued_count: number
  issued_amount: number
}

export interface WorkbenchInviteStats {
  invited_registrations: number
  active_inviters: number
  invite_code_uses: number
}

export interface WorkbenchCheckinStats {
  count: number
  users: number
  quota_awarded: number
}

export interface WorkbenchPromotionData {
  subscription: WorkbenchSubscriptionSales
  coupons: WorkbenchCouponStats
  invites: WorkbenchInviteStats
  checkins: WorkbenchCheckinStats
  data_export_enabled: boolean
  start: number
  end: number
}

export interface WorkbenchDetailData {
  kind: WorkbenchDetailKind
  id: number
  name: string
  summary: WorkbenchBreakdownRow
  user_summary?: WorkbenchUserRow
  models?: WorkbenchBreakdownRow[]
  channels?: WorkbenchBreakdownRow[]
  members?: WorkbenchUserRow[]
  users?: WorkbenchUserRow[]
  daily?: WorkbenchDailyPoint[]
  data_export_enabled: boolean
  start: number
  end: number
}

export interface OperationsWorkbenchResponse {
  success: boolean
  message: string
  data?: WorkbenchData
}

export interface WorkbenchBreakdownResponse {
  success: boolean
  message: string
  data?: WorkbenchBreakdownData
}

export interface WorkbenchPromotionResponse {
  success: boolean
  message: string
  data?: WorkbenchPromotionData
}

export interface WorkbenchDetailResponse {
  success: boolean
  message: string
  data?: WorkbenchDetailData
}

/** 秒级时间戳；缺省表示全时段（后端 0 = 无界）。 */
export interface WorkbenchRange {
  start?: number
  end?: number
}

export type WorkbenchTab =
  | 'overview'
  | 'users'
  | 'orgs'
  | 'models'
  | 'channels'
  | 'promotion'

export type WorkbenchBreakdownDim = 'model' | 'channel' | 'org'

export type WorkbenchDetailKind = 'user' | 'org' | 'model'

/** 下钻目标：user/org 用数字 id，model 用模型名 key。 */
export interface WorkbenchDetailTarget {
  kind: WorkbenchDetailKind
  id: number
  key: string
  name: string
}
