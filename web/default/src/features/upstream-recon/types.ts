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

// 上游对账（运营工作台）：与后端 dto/upstream_recon.go 对齐的类型。
// 金额均为平台展示货币（后端已按 upstream_paid_quota / QuotaPerUnit × 汇率换算）。

export interface UpstreamReconApiResponse<T> {
  success: boolean
  message: string
  data?: T
}

export interface UpstreamReconChannelOption {
  id: number
  name: string
}

export interface UpstreamReconSummary {
  channel_id: number
  channel_name: string
  start: number
  end: number
  time_tolerance_minutes: number
  cost_tolerance: number
  currency_rate: number
  quota_per_unit: number
  upload_rows: number
  invalid_rows: number
  local_rows: number
  local_no_rid_rows: number
  matched_rows: number
  ok_rows: number
  anomaly_rows: number
  local_only_rows: number
  issue_counts: Record<string, number>
  upstream_cost_total: number
  local_cost_total: number
  cost_diff_total: number
  no_local_cost_rows: number
}

export interface UpstreamReconSide {
  time: number
  model: string
  input_tokens: number
  output_tokens: number
  cache_hit_tokens: number
  cache_creation_tokens: number
  cost: number
  cost_known: boolean
  paid_quota?: number
}

export interface UpstreamReconDetail {
  request_id: string
  source: 'upstream' | 'local'
  status: 'ok' | 'anomaly'
  issues?: string[]
  note?: string
  upstream?: UpstreamReconSide
  local?: UpstreamReconSide
  cost_diff: number
  cost_diff_known: boolean
  time_diff_seconds: number
  time_diff_known: boolean
}

export interface UpstreamReconFileIssue {
  row: number
  reason: string
}

export interface UpstreamReconResult {
  summary: UpstreamReconSummary
  details: UpstreamReconDetail[]
  details_truncated: boolean
  file_issues: UpstreamReconFileIssue[]
  file_issues_truncated: boolean
}

/** 对账请求参数（run 与 export 共用，export 会带同一份文件重新对账）。 */
export interface UpstreamReconRunParams {
  channelId: number
  start: number
  end: number
  timeToleranceMinutes?: number
  costTolerance?: number
}
