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
import { useQueryClient } from '@tanstack/react-query'
import { Outlet, useMatch } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { AnimatedOutlet } from '@/components/page-transition'
import { SkipToMain } from '@/components/skip-to-main'
import { SidebarInset, SidebarProvider } from '@/components/ui/sidebar'
import { LayoutProvider } from '@/context/layout-provider'
import { SearchProvider } from '@/context/search-provider'
import { CREATIVE_HOME } from '@/lib/app-mode'
import { getCookie } from '@/lib/cookies'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

import { AppHeader } from './app-header'
import { AppSidebar } from './app-sidebar'

type AuthenticatedLayoutProps = {
  children?: React.ReactNode
}

/** 工作台跟随浏览器会话。其他标签页完成换号后，停止显示旧账号的页面和查询。 */
export function AuthenticatedLayout(props: AuthenticatedLayoutProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const userId = useAuthStore((s) => s.auth.user?.id)
  const [accountChanged, setAccountChanged] = useState(false)
  const operations = useMatch({
    from: '/_authenticated/operation',
    shouldThrow: false,
  })
  useEffect(() => {
    // 登录成功才写 uid。切换过程中清空缓存、同账号重新登录均不打断工作台。
    const onAccountChange = (event: StorageEvent) => {
      if (event.key !== 'uid' || !event.newValue || !userId) return
      if (event.newValue === String(userId)) return
      setAccountChanged(true)
      queryClient.clear()
    }
    window.addEventListener('storage', onAccountChange)
    return () => window.removeEventListener('storage', onAccountChange)
  }, [queryClient, userId])

  if (accountChanged) {
    return (
      <main className='flex min-h-svh flex-col items-center justify-center gap-6 bg-[#07080c] p-6 text-center text-[#f5f7fa]'>
        <img src='/plavo-logo.svg' alt='PLAVO' width={56} height={56} />
        <p
          role='status'
          className='max-w-md text-lg font-semibold text-balance'
        >
          {t(
            'The account in this browser has changed. Reopen the workspace to continue.'
          )}
        </p>
        <a
          className='rounded-xl bg-blue-600 px-8 py-3 font-medium text-white hover:bg-blue-500 focus-visible:outline-2 focus-visible:outline-offset-4'
          href={CREATIVE_HOME}
        >
          {t('Enter workspace')}
        </a>
      </main>
    )
  }
  const defaultOpen = getCookie('sidebar_state') !== 'false'
  return (
    <LayoutProvider>
      <SearchProvider>
        <SidebarProvider defaultOpen={defaultOpen} className='flex-col'>
          <SkipToMain />
          <AppHeader />
          {operations && !props.children ? (
            <Outlet />
          ) : (
            <WorkspaceLayout sidebar={<AppSidebar />}>
              {props.children ?? <AnimatedOutlet />}
            </WorkspaceLayout>
          )}
        </SidebarProvider>
      </SearchProvider>
    </LayoutProvider>
  )
}

/** 工作区共用顶栏、折叠状态及内容尺寸，运营侧栏由已通过权限校验的页面提供。 */
export function WorkspaceLayout(props: {
  sidebar: React.ReactNode
  children: React.ReactNode
}) {
  return (
    <div className='flex min-h-0 w-full flex-1'>
      {props.sidebar}
      <SidebarInset
        className={cn(
          '@container/content',
          'h-[calc(100svh-var(--app-header-height,0px))]',
          'min-h-0 min-w-0 overflow-hidden',
          'peer-data-[variant=inset]:h-[calc(100svh-var(--app-header-height,0px)-(var(--spacing)*4))]'
        )}
      >
        {props.children}
      </SidebarInset>
    </div>
  )
}
