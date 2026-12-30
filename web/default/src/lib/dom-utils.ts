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
import { t } from 'i18next'

export function isPlavoMarketingRoute(pathname: string): boolean {
  const normalized = pathname.replace(/\/+$/, '') || '/'
  return normalized === '/' || normalized === '/workflow'
}

// 缓存、后台刷新与站内跳转共用页面标题，避免慢响应覆盖当前页名称。
export function applySystemTitle(
  name: string,
  pathname = window.location.pathname
) {
  const path = pathname.replace(/\/+$/, '') || '/'
  if (isPlavoMarketingRoute(path)) return
  const titles: Record<string, string> = {
    '/sign-in': t('Sign in'),
    '/sign-up': t('Sign up'),
    '/about': t('Open source licenses'),
    '/user-agreement': t('User Agreement'),
    '/privacy-policy': t('Privacy Policy'),
  }
  const brand = !name || name.toLowerCase() === 'plavo' ? 'PLAVO' : name
  const title = titles[path] ? `${titles[path]} · ${brand}` : brand
  document.title = title
  document.querySelector('meta[name="title"]')?.setAttribute('content', title)
}

export function applyFaviconToDom(url: string) {
  if (typeof document === 'undefined' || !url) return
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
