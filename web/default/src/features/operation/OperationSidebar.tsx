import { Link } from '@tanstack/react-router'
import { ArrowLeft, LayoutDashboard, type LucideIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarRail,
  useSidebar,
} from '@/components/ui/sidebar'
import { useLayout } from '@/context/layout-provider'
import { CREATIVE_HOME } from '@/lib/app-mode'

export type OperationGroup = {
  Icon: LucideIcon
  label: string
  items: string[]
  system: boolean
}

// 只渲染当前角色获准访问的组。收起时保留图标提示，手机选中后关闭抽屉。
export function OperationSidebar(props: {
  groups: OperationGroup[]
  active: OperationGroup
  role: number
}) {
  const { t } = useTranslation()
  const { collapsible, variant } = useLayout()
  const { setOpenMobile } = useSidebar()
  return (
    <Sidebar collapsible={collapsible} variant={variant}>
      <SidebarHeader className='gap-0 px-4 py-5 group-data-[collapsible=icon]:hidden'>
        <div className='flex items-center gap-2 text-base font-semibold'>
          <LayoutDashboard aria-hidden className='size-4 shrink-0' />
          {t('Operations')}
        </div>
        <div className='text-muted-foreground mt-1 ps-6 text-xs'>
          {t(`Ops role${props.role}`)}
        </div>
      </SidebarHeader>
      <SidebarContent className='gap-3 group-data-[collapsible=icon]:pt-3'>
        {[false, true].map((system) => {
          const rows = props.groups.filter((g) => g.system === system)
          if (!rows.length) return null
          return (
            <SidebarGroup key={String(system)} className='py-0'>
              <SidebarGroupLabel className='text-muted-foreground'>
                {system ? t('System management') : t('Business operations')}
              </SidebarGroupLabel>
              <SidebarMenu className='gap-1'>
                {rows.map(({ Icon, label, items }) => {
                  const selected = label === props.active.label
                  return (
                    <SidebarMenuItem key={label}>
                      <SidebarMenuButton
                        tooltip={t(label)}
                        isActive={selected}
                        aria-current={selected ? 'page' : undefined}
                        aria-label={t(label)}
                        className='data-active:bg-primary data-active:text-primary-foreground h-auto min-h-11 gap-3 rounded-lg px-3 py-2 group-data-[collapsible=icon]:min-h-8 md:min-h-10'
                        render={
                          <Link
                            to='/operation'
                            search={
                              items[0] === 'overview' ? {} : { tab: items[0] }
                            }
                            onClick={() => setOpenMobile(false)}
                          />
                        }
                      >
                        <Icon aria-hidden />
                        <span className='wrap-anywhere whitespace-normal! group-data-[collapsible=icon]:hidden'>
                          {t(label)}
                        </span>
                      </SidebarMenuButton>
                    </SidebarMenuItem>
                  )
                })}
              </SidebarMenu>
            </SidebarGroup>
          )
        })}
      </SidebarContent>
      <SidebarFooter className='border-sidebar-border mt-3 border-t'>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton
              tooltip={t('Back to creation')}
              aria-label={t('Back to creation')}
              className='h-11 gap-3 md:h-10'
              render={
                <Link to={CREATIVE_HOME} onClick={() => setOpenMobile(false)} />
              }
            >
              <ArrowLeft aria-hidden />
              <span className='group-data-[collapsible=icon]:hidden'>
                {t('Back to creation')}
              </span>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  )
}
