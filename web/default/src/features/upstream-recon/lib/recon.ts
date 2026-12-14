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
import type { UpstreamReconDetail, UpstreamReconRunParams } from '../types'

/** 异常类型代码 → i18n 英文键（与后端 dto 异常常量一一对应）。 */
export const RECON_ISSUE_KEYS: Record<string, string> = {
  upstream_only: 'Upstream Only',
  local_only: 'Local Only',
  token_mismatch: 'Token Mismatch',
  cost_mismatch: 'Cost Mismatch',
  time_mismatch: 'Time Mismatch',
  model_mismatch: 'Model Mismatch',
  no_local_cost: 'No Local Upstream Cost',
  duplicate_local: 'Duplicate Local Rows',
}

/** 异常筛选/展示的固定顺序。 */
export const RECON_ISSUE_ORDER = [
  'upstream_only',
  'local_only',
  'token_mismatch',
  'cost_mismatch',
  'time_mismatch',
  'model_mismatch',
  'no_local_cost',
  'duplicate_local',
] as const

export type ReconStatusFilter = 'all' | 'ok' | 'anomaly'

/** 明细筛选：状态 + 异常类型（'all' 表示不过滤）。 */
export function filterReconDetails(
  details: UpstreamReconDetail[],
  status: ReconStatusFilter,
  issue: string
): UpstreamReconDetail[] {
  return details.filter((detail) => {
    if (status !== 'all' && detail.status !== status) return false
    if (issue !== 'all' && !(detail.issues ?? []).includes(issue)) return false
    return true
  })
}

/** 时间差（上游−本地，秒）→ 带符号的紧凑文案，如 +2m1s / -30s / 0s。 */
export function formatReconTimeDiff(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds === 0) return '0s'
  const sign = seconds > 0 ? '+' : '-'
  const abs = Math.abs(Math.trunc(seconds))
  const minutes = Math.floor(abs / 60)
  const rest = abs % 60
  if (minutes === 0) return `${sign}${rest}s`
  if (rest === 0) return `${sign}${minutes}m`
  return `${sign}${minutes}m${rest}s`
}

/** run/export 共用的 multipart 表单：文件 + 渠道 + 时间范围 + 容差。 */
export function buildReconFormData(
  params: UpstreamReconRunParams,
  file: File
): FormData {
  const form = new FormData()
  form.append('channel_id', String(params.channelId))
  form.append('start', String(params.start))
  form.append('end', String(params.end))
  if (params.timeToleranceMinutes != null) {
    form.append('time_tolerance_minutes', String(params.timeToleranceMinutes))
  }
  if (params.costTolerance != null) {
    form.append('cost_tolerance', String(params.costTolerance))
  }
  form.append('file', file)
  return form
}
