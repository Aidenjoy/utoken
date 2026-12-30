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
import type { QueryClient } from '@tanstack/react-query'
import {
  createRootRouteWithContext,
  notFound,
  Outlet,
  redirect,
  useRouterState,
} from '@tanstack/react-router'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'

import { NavigationProgress } from '@/components/navigation-progress'
import { Toaster } from '@/components/ui/sonner'
import { ThemeCustomizationProvider } from '@/context/theme-customization-provider'
import { RootError } from '@/features/errors/auto-reload-error'
import { NotFoundError } from '@/features/errors/not-found-error'
import { getSetupStatus } from '@/features/setup/api'
import { useSystemConfig } from '@/hooks/use-system-config'
import { toIntlLocale } from '@/i18n/languages'
import { CREATIVE_HOME, isCreativePage } from '@/lib/app-mode'
import { applySystemTitle, isPlavoMarketingRoute } from '@/lib/dom-utils'

/** 站内导航和语言切换同步更新文档信息，中文官网保留独立标题。 */
function RootComponent() {
  const { systemName } = useSystemConfig({ autoLoad: true })
  const { i18n } = useTranslation()
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const language = isPlavoMarketingRoute(pathname)
    ? 'zh-CN'
    : (toIntlLocale(i18n.resolvedLanguage) ?? 'zh-CN')

  useEffect(() => {
    document.documentElement.lang = language
    // 路由状态可能先于浏览器地址栏更新，直接使用本次导航的路径。
    applySystemTitle(systemName, pathname)
  }, [language, pathname, systemName])

  return (
    <ThemeCustomizationProvider>
      <NavigationProgress />
      <Outlet />
      <Toaster closeButton duration={5000} position='top-center' richColors />
    </ThemeCustomizationProvider>
  )
}

// 独立部署首次访问重新核验初始化状态，不复用旧站点的成功标记。
const SETUP_CHECKED_KEY = 'setup_status_checked'

function getSetupStatusFromCache(): boolean {
  try {
    if (typeof window !== 'undefined') {
      return window.localStorage.getItem(SETUP_CHECKED_KEY) === 'local'
    }
  } catch {
    /* empty */
  }
  return false
}

function setSetupStatusCache(value: boolean): void {
  try {
    if (typeof window !== 'undefined') {
      if (value) {
        window.localStorage.setItem(SETUP_CHECKED_KEY, 'local')
      } else {
        window.localStorage.removeItem(SETUP_CHECKED_KEY)
      }
    }
  } catch {
    /* empty */
  }
}

// 内存中的标记，避免同一会话中重复检查
let setupStatusChecked = getSetupStatusFromCache()

export const Route = createRootRouteWithContext<{
  queryClient: QueryClient
}>()({
  // 应用初始化与路由解析前统一校验会话与初始化状态
  beforeLoad: async ({ location }) => {
    const pathname = location.pathname.replace(/\/$/, '') || '/'

    // 全新部署尚未创建管理员账号时，直接进入初始化向导
    if (!setupStatusChecked && !pathname.startsWith('/setup')) {
      const status = await getSetupStatus().catch((error) => {
        if (import.meta.env.DEV) {
          // eslint-disable-next-line no-console
          console.warn('[root.beforeLoad] setup status check failed', error)
        }
        return null
      })

      if (status?.success && status.data) {
        if (!status.data.status) throw redirect({ to: '/setup' })
        setupStatusChecked = true
        setSetupStatusCache(true)
      }
    }

    if (pathname === '/') return
    if (pathname === '/index.html') {
      throw redirect({ to: '/', search: true, replace: true })
    }
    // 桌面开发模式可能直达前端服务，保持与 Go 入口相同的受限会话落点。
    if (pathname === '/wallet') {
      const history = new URLSearchParams(location.searchStr).get(
        'show_history'
      )
      const returning = history === 'true' || history === '1'
      throw redirect({
        to: '/rewards',
        search: returning ? { tab: 'ledger', from: 'wallet' } : {},
        replace: true,
      })
    }
    if (pathname === '/dashboard') {
      throw redirect({
        to: '/rewards',
        search: { tab: 'ledger' },
        replace: true,
      })
    }
    if (pathname === '/console') {
      throw redirect({ to: CREATIVE_HOME, search: true, replace: true })
    }
    if (!isCreativePage(pathname)) throw notFound()
  },
  component: RootComponent,
  notFoundComponent: NotFoundError,
  // 资源加载失败提供原页重试，其余运行时崩溃保留单次自动恢复。
  errorComponent: RootError,
})
