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
import { Outlet, useMatch } from '@tanstack/react-router'

import { AnimatedOutlet } from '@/components/page-transition'
import { SkipToMain } from '@/components/skip-to-main'
import { SidebarInset, SidebarProvider } from '@/components/ui/sidebar'
import { LayoutProvider } from '@/context/layout-provider'
import { SearchProvider } from '@/context/search-provider'
import { getCookie } from '@/lib/cookies'
import { cn } from '@/lib/utils'

import { AppHeader } from './app-header'
import { AppSidebar } from './app-sidebar'

type AuthenticatedLayoutProps = {
  children?: React.ReactNode
}

export function AuthenticatedLayout(props: AuthenticatedLayoutProps) {
  const operations = useMatch({
    from: '/_authenticated/operation',
    shouldThrow: false,
  })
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
