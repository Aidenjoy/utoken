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
import { ConfigDrawer } from '@/components/config-drawer'
import { LanguageSwitcher } from '@/components/language-switcher'
import { ProfileDropdown } from '@/components/profile-dropdown'
import { Search } from '@/components/search'
import { MessageLink } from '@/features/notifications'
import { WalletLink } from '@/features/rewards/WalletLink'

import { Header } from './header'
import { SystemBrand } from './system-brand'

/**
 * 创作平台顶栏：站点标识 + 搜索 + 语言 + 个人菜单。
 * 顶部导航、公告通知与客服弹窗均属于中转站能力，已彻底移除。
 */
type AppHeaderProps = {
  /**
   * Left content, overrides the default brand area if provided
   */
  leftContent?: React.ReactNode
  /**
   * Whether to show search box
   * @default true
   */
  showSearch?: boolean
  /**
   * Custom right content, overrides default right content if provided
   */
  rightContent?: React.ReactNode
  /**
   * Whether to show config drawer
   * @default false 主题默认深色，顶栏不再暴露主题设置入口
   */
  showConfigDrawer?: boolean
  /**
   * Whether to show profile dropdown
   * @default true
   */
  showProfileDropdown?: boolean
}

export function AppHeader({
  leftContent,
  showSearch = true,
  rightContent,
  showConfigDrawer = false,
  showProfileDropdown = true,
}: AppHeaderProps) {
  return (
    <Header>
      <div className='min-w-0 [&>a]:max-w-full [&>a>div]:shrink-0'>
        <SystemBrand variant='inline' />
      </div>

      {leftContent ? (
        <div className='ms-2 flex items-center'>{leftContent}</div>
      ) : null}

      {rightContent ?? (
        <div className='ms-auto flex items-center gap-2 sm:gap-3'>
          {showSearch && (
            <Search className='max-sm:w-8 max-sm:flex-none max-sm:px-0 max-sm:[&>span]:hidden' />
          )}
          <MessageLink />
          <WalletLink />
          <LanguageSwitcher />
          {showConfigDrawer && <ConfigDrawer />}
          {showProfileDropdown && <ProfileDropdown />}
        </div>
      )}
    </Header>
  )
}
