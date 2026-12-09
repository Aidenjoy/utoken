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
import { api } from '@/lib/api'

import type {
  LogExportCreateInput,
  LogExportMutationResponse,
  LogExportTaskResponse,
  LogExportTasksResponse,
} from './types'

export async function createLogExport(
  input: LogExportCreateInput
): Promise<LogExportTaskResponse> {
  const res = await api.post('/api/log-export', input)
  return res.data
}

export async function listLogExports(
  limit = 50
): Promise<LogExportTasksResponse> {
  const res = await api.get('/api/log-export', { params: { limit } })
  return res.data
}

export async function retryLogExport(
  taskId: string
): Promise<LogExportTaskResponse> {
  const res = await api.post('/api/log-export/retry', { task_id: taskId })
  return res.data
}

export async function cancelLogExport(
  taskId: string
): Promise<LogExportTaskResponse> {
  const res = await api.post('/api/log-export/cancel', { task_id: taskId })
  return res.data
}

export async function deleteLogExport(
  taskId: string
): Promise<LogExportMutationResponse> {
  const res = await api.post('/api/log-export/delete', { task_id: taskId })
  return res.data
}

// 同源 Cookie 鉴权，直接链接下载（Content-Disposition 附件）；
// 磁盘路径由后端按任务行 TaskID 拼接，不接受客户端文件名。
export function logExportDownloadUrl(taskId: string): string {
  return `/api/log-export/download?task_id=${encodeURIComponent(taskId)}`
}
