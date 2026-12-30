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

/** 优先使用错误携带的状态。Rspack 分包只提供资源地址，尝试从同源加载记录读取状态。 */
export function getHttpStatus(error: unknown): number | undefined {
  if (typeof error !== 'object' || error === null) return undefined
  const { response, status, request } = error as {
    response?: { status?: unknown }
    status?: unknown
    request?: unknown
  }
  if (typeof response?.status === 'number') return response.status
  if (typeof status === 'number' && status > 0) return status
  if (typeof request !== 'string') return undefined

  try {
    const url = new URL(request, window.location.href)
    if (url.origin !== window.location.origin) return undefined
    const entry = performance.getEntriesByName(url.href, 'resource').at(-1)
    if (
      entry &&
      'responseStatus' in entry &&
      typeof entry.responseStatus === 'number'
    ) {
      return entry.responseStatus || undefined
    }
  } catch {
    // 旧浏览器或资源记录不可用时，保留原有的单次恢复机制。
  }
  return undefined
}
