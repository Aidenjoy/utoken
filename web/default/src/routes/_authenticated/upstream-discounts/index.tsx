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
import z from 'zod'

import { UpstreamDiscounts } from '@/features/upstream-discounts'
import {
  ADMIN_MENU_ACTIONS,
  hasAdminMenuPermission,
} from '@/lib/admin-permissions'
import { useAuthStore } from '@/stores/auth-store'

const upstreamDiscountsSearchSchema = z.object({
  page: z.number().optional().catch(1),
  pageSize: z.number().optional().catch(20),
  filter: z.string().optional().catch(''),
})

export const Route = createFileRoute('/_authenticated/upstream-discounts/')({
  beforeLoad: () => {
    const { auth } = useAuthStore.getState()
    // 进货折扣是平台机密：仅管理员，代理商恒不可见。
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
  validateSearch: upstreamDiscountsSearchSchema,
  component: UpstreamDiscounts,
})
