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

/** 核心指标（额度单位 quota）。口径唯一出口在后端 model/channel_dashboard.go。 */
export interface ChannelDashboardMetrics {
  revenue_quota: number
  upstream_paid_quota: number
  profit: number
  request_count: number
  token_used: number
}

export type ChannelTrendGranularity = 'day' | 'week' | 'month'

/** 趋势点：bucket 为桶起点秒级时间戳（UTC 午夜/周一/月首）。 */
export interface ChannelDashboardTrendPoint extends ChannelDashboardMetrics {
  bucket: number
}

export interface ChannelDashboardOverview {
  current: ChannelDashboardMetrics
  previous: ChannelDashboardMetrics | null
  trend: ChannelDashboardTrendPoint[]
  granularity: ChannelTrendGranularity
  trend_truncated: boolean
  data_export_enabled: boolean
  start: number
  end: number
}

export interface ChannelDashboardChannelRow extends ChannelDashboardMetrics {
  channel_id: number
  channel_name: string
  channel_type: number
}

export interface ChannelDashboardChannels {
  rows: ChannelDashboardChannelRow[]
  total: number
  data_export_enabled: boolean
  start: number
  end: number
}

export interface ChannelDashboardModelRow extends ChannelDashboardMetrics {
  model_name: string
}

export interface ChannelDashboardUserRow extends ChannelDashboardMetrics {
  user_id: number
  username: string
}

export interface ChannelDashboardDailyRow extends ChannelDashboardMetrics {
  day: number
}

export interface ChannelDashboardChannelDetail {
  channel_id: number
  channel_name: string
  models: ChannelDashboardModelRow[]
  model_total: number
  users: ChannelDashboardUserRow[]
  user_total: number
  daily: ChannelDashboardDailyRow[]
  daily_total: number
  daily_truncated: boolean
  data_export_enabled: boolean
  start: number
  end: number
}

/** 渠道最早数据时刻（秒级时间戳）；0 表示无数据。不受看板时间筛选影响。 */
export interface ChannelDashboardFirstData {
  first_data_at: number
}

/** 时间范围（秒级时间戳），半开区间 [start, end)；0 表示该侧无界。 */
export interface ChannelRange {
  start: number
  end: number
}

export interface ChannelDashboardOverviewResponse {
  success: boolean
  message: string
  data?: ChannelDashboardOverview
}

export interface ChannelDashboardChannelsResponse {
  success: boolean
  message: string
  data?: ChannelDashboardChannels
}

export interface ChannelDashboardChannelDetailResponse {
  success: boolean
  message: string
  data?: ChannelDashboardChannelDetail
}

export interface ChannelDashboardFirstDataResponse {
  success: boolean
  message: string
  data?: ChannelDashboardFirstData
}
