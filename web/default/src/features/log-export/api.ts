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

// 下载必须走带 New-Api-User 请求头的 axios：/api/log-export 整组挂 AdminAuth，
// window.open 直链只带 Cookie 会被鉴权拒绝（401 未提供 New-Api-User）。
// 磁盘路径由后端按任务行 TaskID 拼接，不接受客户端文件名。
export async function downloadLogExport(
  taskId: string,
  filename: string
): Promise<void> {
  const res = await api.get('/api/log-export/download', {
    params: { task_id: taskId },
    responseType: 'blob',
    disableDuplicate: true,
  })
  const blob = res.data as Blob
  // 业务失败（链接过期/文件已清理等）返回 200 + JSON，不能当作 CSV 落盘。
  if (blob.type.includes('application/json')) {
    const body = JSON.parse(await blob.text()) as { message?: string }
    throw new Error(body.message || '')
  }
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = filename
  document.body.appendChild(anchor)
  anchor.click()
  anchor.remove()
  URL.revokeObjectURL(url)
}
