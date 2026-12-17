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
import { api, getFreshAuthHeaders, type ApiRequestConfig } from '@/lib/api'
import { createServerError } from '@/lib/server-error-message'

import type { UsageLog } from './data/schema'
import { buildQueryParams } from './lib/query-params'
import { parseTaskArtifactsResponse } from './lib/task-artifacts'
import type {
  GetLogsParams,
  GetLogsResponse,
  GetLogStatsParams,
  GetLogStatsResponse,
  GetLogBodiesResponse,
  GetMidjourneyLogsParams,
  GetTaskLogsParams,
  LogsScope,
  TaskArtifactsResponse,
  TaskLog,
  UserInfo,
} from './types'

// ============================================================================
// Generic API Helpers
// ============================================================================

function buildApiPath(endpoint: string, isAdmin: boolean): string {
  return isAdmin ? endpoint : `${endpoint}/self`
}

// Path-based fetchers: the agent endpoints live under /api/agent/* rather than
// the admin/self pair, so they resolve their own full path.
async function fetchLogsFromPath<T>(
  path: string,
  params: T
): Promise<GetLogsResponse> {
  const paramRecord = params as unknown as Record<string, unknown>
  const queryParams = buildQueryParams({
    p: paramRecord.p || 1,
    page_size: paramRecord.page_size || 20,
    ...params,
  })
  const res = await api.get(`${path}?${queryParams}`)
  return res.data
}

async function fetchStatsFromPath<T>(
  path: string,
  params: T
): Promise<GetLogStatsResponse> {
  const queryParams = buildQueryParams(
    params as unknown as Record<string, unknown>
  )
  const res = await api.get(`${path}?${queryParams}`)
  return res.data
}

async function fetchLogs<T>(
  endpoint: string,
  params: T,
  isAdmin: boolean
): Promise<GetLogsResponse> {
  return fetchLogsFromPath(buildApiPath(endpoint, isAdmin), params)
}

async function fetchLogStats<T>(
  endpoint: string,
  params: T,
  isAdmin: boolean
): Promise<GetLogStatsResponse> {
  return fetchStatsFromPath(`${buildApiPath(endpoint, isAdmin)}/stat`, params)
}

// ============================================================================
// Common Log APIs
// ============================================================================

export const getAllLogs = (params: GetLogsParams = {}) =>
  fetchLogs('/api/log', params, true)

export const getUserLogs = (
  params: Omit<GetLogsParams, 'username' | 'channel'> = {}
) => fetchLogs('/api/log', params, false)

export const getLogStats = (params: GetLogStatsParams = {}) =>
  fetchLogStats('/api/log', params, true)

export const getUserLogStats = (
  params: Omit<GetLogStatsParams, 'username' | 'channel'> = {}
) => fetchLogStats('/api/log', params, false)

// Agent-scoped: the server restricts results to the agent's members (+ self)
// and returns the reduced (self-equivalent) field set. `user_ids` narrows
// further within that range; the server intersects it and drops foreign ids.
export const getAgentLogs = (params: GetLogsParams = {}) =>
  fetchLogsFromPath('/api/agent/logs', params)

export const getAgentLogStats = (params: GetLogStatsParams = {}) =>
  fetchStatsFromPath('/api/agent/logs/stat', params)

/**
 * Stream the logs matching params, newest first. The server sends one JSON
 * log per line and ends with an API response object; a stream that ends
 * without a successful one is a failed export. Resolves with the log count.
 *
 * 导出只有「全量（管理端）」与「本人」两条后端路由，代理商视角沿用本人导出
 * 路径，可见范围由服务端强制。
 */
export async function exportLogs(
  params: GetLogsParams,
  isAdmin: boolean,
  options: { signal: AbortSignal; onLog: (log: UsageLog) => void }
): Promise<number> {
  const queryParams = buildQueryParams(
    params as unknown as Record<string, unknown>
  )
  const response = await fetch(
    `${buildApiPath('/api/log', isAdmin)}/export?${queryParams}`,
    {
      credentials: 'include',
      headers: await getFreshAuthHeaders(),
      signal: options.signal,
    }
  )
  if (!response.ok || !response.body) {
    const body: unknown = await response.json().catch(() => null)
    throw createServerError(body ?? { status: response.status })
  }

  const reader = response.body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''
  let result: { success?: unknown; data?: { count?: number } } | null = null
  for (;;) {
    const { done, value } = await reader.read()
    buffer += done ? decoder.decode() : decoder.decode(value, { stream: true })
    const lines = buffer.split('\n')
    buffer = done ? '' : (lines.pop() ?? '')
    for (const line of lines) {
      if (!line.trim()) continue
      let parsed
      try {
        parsed = JSON.parse(line)
      } catch {
        throw createServerError(null)
      }
      if (typeof parsed.success === 'boolean') result = parsed
      else options.onLog(parsed as UsageLog)
    }
    if (done) break
  }
  if (result?.success !== true) {
    throw createServerError(result)
  }
  return result.data?.count ?? 0
}

export async function getUserInfo(
  userId: number
): Promise<{ success: boolean; message?: string; data?: UserInfo }> {
  const res = await api.get(`/api/user/${userId}`)
  return res.data
}

// 使用日志详情：按 request_id 拉取请求/返回体快照（base64 已脱敏、超限已截断）。
// 仅超级管理员可见，权限在服务端强制；其他角色即使知道 request_id 也返回空。
export async function getLogBodies(
  requestId: string
): Promise<GetLogBodiesResponse> {
  const res = await api.get(
    `/api/log/bodies?request_id=${encodeURIComponent(requestId)}`
  )
  return res.data
}

// ============================================================================
// MjProxy (Drawing) Logs API
// ============================================================================

export const getAllMidjourneyLogs = (params: GetMidjourneyLogsParams) =>
  fetchLogs('/api/mj', params, true)

export const getUserMidjourneyLogs = (params: GetMidjourneyLogsParams) =>
  fetchLogs('/api/mj', params, false)

export const getAgentMidjourneyLogs = (params: GetMidjourneyLogsParams) =>
  fetchLogsFromPath('/api/agent/mj', params)

// ============================================================================
// Task Logs API
// ============================================================================

export const getAllTaskLogs = (params: GetTaskLogsParams) =>
  fetchLogs('/api/task', params, true)

export const getUserTaskLogs = (params: GetTaskLogsParams) =>
  fetchLogs('/api/task', params, false)

export const getAgentTaskLogs = (params: GetTaskLogsParams) =>
  fetchLogsFromPath('/api/agent/tasks', params)

// 使用日志关联任务的详情：列表接口支持 task_id 精确过滤，故按 task_id 拉取单个任务，
// 使使用日志详情与任务日志详情渲染同一份任务数据。可见范围随 scope 由服务端强制。
export async function getTaskById(
  scope: LogsScope,
  taskId: string
): Promise<TaskLog | null> {
  const params: GetTaskLogsParams = { task_id: taskId, p: 1, page_size: 1 }
  let res: GetLogsResponse
  if (scope === 'admin') {
    res = await getAllTaskLogs(params)
  } else if (scope === 'agent') {
    res = await getAgentTaskLogs(params)
  } else {
    res = await getUserTaskLogs(params)
  }
  const first = res.data?.items?.[0]
  return (first as TaskLog | undefined) ?? null
}

const taskArtifactRequestConfig = {
  skipBusinessError: true,
  skipErrorHandler: true,
} satisfies ApiRequestConfig

export async function getTaskArtifacts(taskId: string) {
  const response = await api.get<TaskArtifactsResponse>(
    `/api/task/${encodeURIComponent(taskId)}/artifacts`,
    taskArtifactRequestConfig
  )
  return parseTaskArtifactsResponse(response.data)
}

// 管理员手动补录：重新回源上游并结算单个任务（找回被超时清扫丢弃的结果）。
// data.result 为后端结算摘要码（settled_adjusted/settled_exact/refunded/
// already_settled/no_terminal/status_changed），供 UI 如实提示补录结果。
export interface TaskRefetchData {
  task?: unknown
  result?: string
}

export async function refetchTaskLog(taskId: string): Promise<{
  success: boolean
  message?: string
  data?: TaskRefetchData
}> {
  const res = await api.post(`/api/task/${encodeURIComponent(taskId)}/refetch`)
  return res.data
}
