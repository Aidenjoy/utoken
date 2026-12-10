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
/**
 * 是否为官网公开静态页（友药柜画布下载页）。
 *
 * 该页面的站点名、标题与图标全部来自自身静态资源，
 * 不允许后台 `/api/status` 的配置覆盖，避免线上露出旧品牌。
 */
export function isPublicLandingPath(
  pathname: string = typeof window === 'undefined' ? '' : window.location.pathname
) {
  return pathname === '/' || pathname === '/index.html'
}

export function applyFaviconToDom(url: string) {
  if (typeof document === 'undefined' || !url) return
  if (isPublicLandingPath()) return
  try {
    const next = new URL(url, window.location.href).href
    const existing =
      document.querySelectorAll<HTMLLinkElement>('link[rel~="icon"]')
    if (existing.length === 1 && existing[0].href === next) return
    const link = document.createElement('link')
    link.rel = 'icon'
    link.href = url
    existing.forEach((l) => l.remove())
    document.head.appendChild(link)
  } catch {
    // Ignore malformed URLs
  }
}
