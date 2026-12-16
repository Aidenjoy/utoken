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

export type LogExportKind = 'usage' | 'task'

// 创建入参与后端 logExportCreateRequest 同名同义：筛选口径与日志列表
// 查询参数一致（usage 走 log_*，task 走 platform/action/channel_id）。
export interface LogExportCreateInput {
  kind: LogExportKind
  start_timestamp?: number
  end_timestamp?: number
  username?: string
  task_id?: string
  status?: string
  filename?: string
  log_type?: number
  model_name?: string
  token_name?: string
  channel?: number
  group?: string
  request_id?: string
  upstream_request_id?: string
  // 多值筛选（渠道看板计费导出）：限定计费行类型与多渠道范围。
  log_types?: number[]
  channel_ids?: number[]
  platform?: string
  action?: string
  channel_id?: string
}

export interface LogExportPayload {
  kind: string
  log_filter: Record<string, unknown>
  task_filter: Record<string, unknown>
  filename: string
  requested_by_name: string
  control: string
}

export interface LogExportState {
  phase: string
  processed: number
  last_id: number
  offset: number
  started_at: number
  last_error: string
}

// 完成结果：下载链接 24h 有效（expires_at 之后后端拒绝），文件由清理任务回收。
export interface LogExportResult {
  phase: string
  file: string
  filename: string
  size: number
  rows: number
  expires_at: number
}

export type LogExportTask = SystemTask<
  LogExportPayload,
  LogExportState,
  LogExportResult
>

export interface LogExportTaskResponse {
  success: boolean
  message?: string
  data?: LogExportTask
}

export interface LogExportTasksResponse {
  success: boolean
  message?: string
  data?: LogExportTask[]
}

export interface LogExportMutationResponse {
  success: boolean
  message?: string
}
