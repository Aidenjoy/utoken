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
import axios, { type AxiosRequestConfig } from 'axios'
import { t } from 'i18next'
import { toast } from 'sonner'

import { useAuthStore } from '@/stores/auth-store'
import { useUnifiedAssets } from '@/stores/system-config-store'

declare module 'axios' {
  export interface AxiosRequestConfig {
    skipBusinessError?: boolean
    skipErrorHandler?: boolean
    disableDuplicate?: boolean
  }
}

export type ApiRequestConfig = AxiosRequestConfig

// ============================================================================
// Axios Instance Configuration
// ============================================================================

// Base URL: empty string for same-origin API requests
const baseURL = ''

// Create axios instance with default config
export const api = axios.create({
  baseURL,
  withCredentials: true, // Include cookies in cross-origin requests
  headers: {
    'Cache-Control': 'no-store', // Prevent caching
  },
})

// ============================================================================
// Request Deduplication
// ============================================================================

// Deduplicate concurrent GET requests to the same URL
// Prevents multiple identical requests from being sent simultaneously
const inFlightGet = new Map<string, Promise<unknown>>()
const originalGet = api.get.bind(api)

api.get = ((url: string, config: ApiRequestConfig = {}) => {
  // 会话守卫和个人页会复用同一请求，两边都必须有等待上限。
  if (url === '/api/user/self') {
    config = { timeout: 10_000, ...config }
  }
  const disableDuplicate = config.disableDuplicate
  // Independent abort signals must never share a transport promise.
  // React Query already coalesces observers of the same query key.
  if (disableDuplicate || config.signal || config.cancelToken) {
    return originalGet(url, config)
  }

  const params = config.params ? JSON.stringify(config.params) : '{}'
  const key = `${getUserId() ?? ''}:${url}?${params}`

  // Return existing in-flight request if available
  const pending = inFlightGet.get(key)
  if (pending) return pending

  // Create new request and clean up after completion
  const req = originalGet(url, config).finally(() => inFlightGet.delete(key))
  inFlightGet.set(key, req)
  return req
}) as typeof api.get

// ============================================================================
// Response Interceptor
// ============================================================================

// Handle business logic errors and HTTP errors globally
api.interceptors.response.use(
  (response) => {
    const skipBusiness = response.config.skipBusinessError

    // Unified business response format: { success, message, data }
    if (
      !skipBusiness &&
      response &&
      response.data &&
      typeof response.data.success === 'boolean'
    ) {
      if (!response.data.success) {
        // Show error toast for business failures
        const msg = response.data.message || t('Request failed')
        toast.error(msg)
      }
    }
    return response
  },
  (error) => {
    if (axios.isCancel(error)) return Promise.reject(error)
    const skip = error?.config?.skipErrorHandler
    const status = error?.response?.status

    if (status === 401) {
      try {
        useAuthStore.getState().auth.reset()
      } catch {
        /* empty */
      }

      if (!skip) {
        toast.error(t('Session expired!'))
      }
    } else if (!skip) {
      // Other errors: show error message from response or default
      const msg =
        error?.response?.data?.message || error?.message || t('Request failed')
      toast.error(msg)
    }
    return Promise.reject(error)
  }
)

// ============================================================================
// Common Headers Utility
// ============================================================================

/**
 * Get user ID from localStorage
 */
function getUserId(): string | null {
  try {
    if (typeof window !== 'undefined') {
      return window.localStorage.getItem('uid')
    }
  } catch {
    /* empty */
  }
  return null
}

// ============================================================================
// Request Interceptor
// ============================================================================

// 创作提交自动携带幂等键；平台身份由会话 Cookie 承担，不附加任何中转站请求头
const creativeSubmission =
  /^\/api\/director\/((character|scene|prop|storyboard)\/image|storyboard\/video|edit\/render)$/

api.interceptors.request.use((config) => {
  if (
    config.method === 'post' &&
    creativeSubmission.test(config.url ?? '') &&
    !config.headers.has('Idempotency-Key') &&
    typeof globalThis.crypto?.randomUUID === 'function'
  ) {
    config.headers.set('Idempotency-Key', crypto.randomUUID())
  }
  return config
})

// ============================================================================
// Common API Functions
// ============================================================================

// ----------------------------------------------------------------------------
// User APIs
// ----------------------------------------------------------------------------

// Get current user info
export async function getSelf() {
  const res = await api.get('/api/user/self', {
    // Avoid global 401 toast during guards/preloads
    skipErrorHandler: true,
  })
  return res.data
}

// ----------------------------------------------------------------------------
// System APIs
// ----------------------------------------------------------------------------

// Get system status
export async function getStatus() {
  let unified = false
  try {
    const res = await api.get('/api/status')
    unified = res.data?.success === true && res.data.data?.unified_assets === true
    return res.data?.data as Record<string, unknown>
  } finally {
    useUnifiedAssets.setState(unified)
  }
}
