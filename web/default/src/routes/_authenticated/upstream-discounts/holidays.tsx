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
import { createFileRoute, redirect } from '@tanstack/react-router'

import { UpstreamHolidaysPage } from '@/features/upstream-discounts/components/upstream-holidays-page'
import {
  ADMIN_MENU_ACTIONS,
  hasAdminMenuPermission,
} from '@/lib/admin-permissions'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute(
  '/_authenticated/upstream-discounts/holidays'
)({
  beforeLoad: () => {
    const { auth } = useAuthStore.getState()
    // 与渠道折扣页同菜单权限：后端节假日接口同挂 upstream_discounts 路由组。
    if (
      !hasAdminMenuPermission(
        auth.user,
        ADMIN_MENU_ACTIONS.UPSTREAM_DISCOUNTS
      ) ||
      auth.user?.is_agent === true
    ) {
      throw redirect({ to: '/403' })
    }
  },
  component: UpstreamHolidaysPage,
})
