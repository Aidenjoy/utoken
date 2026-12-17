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
import { api } from '@/lib/http-client'
import { authRequestOptions, authResult } from '@/lib/secure-verification'
import { requireServerSuccess } from '@/lib/server-error-message'

export {
  applyAuthBundle,
  applyAuthRotation,
  bootstrapAuthentication,
  clearAuthenticatedClientState,
  clearAuthentication,
  getCommonHeaders,
  getFreshAuthHeaders,
  isAuthBundle,
  refreshAuthentication,
  resolveAuthentication,
  AuthRotationError,
} from '@/lib/auth-session'
export type { AuthTokenRotation, RefreshOutcome } from '@/lib/auth-session'
export { api }
export type { ApiRequestConfig } from '@/lib/http-client'

// ============================================================================
// User APIs
// ============================================================================

export async function getSelf() {
  const res = await api.get('/api/user/self', {
    // Avoid global 401 toast during guards/preloads
    skipErrorHandler: true,
    // 会话验证用于路由 beforeLoad 守卫：必须是有界请求。axios 实例默认无超时，
    // 一旦该请求挂起（网络 stalls / 反向代理空闲连接 / 后端慢），beforeLoad 的
    // await 永不 resolve，路由会一直停在 pending（顶部进度条无限走、页面不出结果），
    // 且去重 Map 会长期持有这个挂起的 promise。加超时让挂起快速失败，守卫既有的
    // “网络错误/超时放行”逻辑随即渲染页面，下次导航重验即可自愈，无需手动刷新。
    timeout: 10000,
  })
  return res.data
}

export async function getUserModels(group?: string): Promise<{
  success: boolean
  message?: string
  data?: string[]
}> {
  const res = group
    ? await api.get('/api/user/models', { params: { group } })
    : await api.get('/api/user/models')
  return res.data
}

export async function getUserGroups(): Promise<{
  success: boolean
  message?: string
  data?: Record<string, { desc: string; ratio: number | string }>
}> {
  const res = await api.get('/api/user/self/groups')
  return res.data
}

// ============================================================================
// System APIs
// ============================================================================

export async function getStatus() {
  const res = await api.get('/api/status')
  return requireServerSuccess(res.data)?.data as Record<string, unknown>
}

export async function getNotice(): Promise<{
  success: boolean
  message?: string
  data?: string
}> {
  // Drop the client's global `Cache-Control: no-store` for this public,
  // non-user-specific payload. `no-store` forbids the browser from keeping a
  // copy at all, so it would never hold an ETag to revalidate with and the
  // server could never answer 304. The server sends `no-cache`, so the browser
  // still revalidates on every request and an admin edit shows up immediately.
  const res = await api.get('/api/notice', {
    headers: { 'Cache-Control': null },
  })
  return res.data
}

// ============================================================================
// 2FA Management APIs
// ============================================================================

// Get 2FA status. Kept for the fork's secure-verification feature, which reads
// the raw `{ success, data: { enabled, locked } }` envelope.
export async function get2FAStatus() {
  const res = await api.get('/api/user/2fa/status')
  return res.data
}

// The security feature disables 2FA through the step-up proof flow: the server
// requires `X-Security-Proof` and rotates the session on success.
export function disable2FA(
  proofToken: string,
  signal: AbortSignal
): Promise<{ notification_warning?: boolean }>
// The fork's profile dialog still uses the legacy code-based flow.
export function disable2FA(
  code: string
): Promise<{ success: boolean; message?: string }>
export function disable2FA(
  proofOrCode: string,
  signal?: AbortSignal
): Promise<
  { notification_warning?: boolean } | { success: boolean; message?: string }
> {
  if (signal) {
    return authResult(
      api.post(
        '/api/user/2fa/disable',
        {},
        {
          ...authRequestOptions,
          headers: { 'X-Security-Proof': proofOrCode },
          acceptAuthRotation: true,
          singleUseAuthorization: true,
          signal,
        }
      )
    )
  }
  return api
    .post('/api/user/2fa/disable', { code: proofOrCode })
    .then((res) => res.data)
}

// Proof-based regeneration for the security feature (see disable2FA above).
export function regenerate2FABackupCodes(
  proofToken: string,
  signal: AbortSignal
): Promise<{ backup_codes: string[]; notification_warning?: boolean }>
// Legacy code-based regeneration for the fork's profile dialog.
export function regenerate2FABackupCodes(
  code: string
): Promise<{
  success: boolean
  message?: string
  data?: { backup_codes?: string[] }
}>
export function regenerate2FABackupCodes(
  proofOrCode: string,
  signal?: AbortSignal
): Promise<
  | { backup_codes: string[]; notification_warning?: boolean }
  | { success: boolean; message?: string; data?: { backup_codes?: string[] } }
> {
  if (signal) {
    return authResult(
      api.post(
        '/api/user/2fa/backup_codes',
        {},
        {
          ...authRequestOptions,
          headers: { 'X-Security-Proof': proofOrCode },
          acceptAuthRotation: true,
          singleUseAuthorization: true,
          signal,
        }
      )
    )
  }
  return api
    .post('/api/user/2fa/backup_codes', { code: proofOrCode })
    .then((res) => res.data)
}