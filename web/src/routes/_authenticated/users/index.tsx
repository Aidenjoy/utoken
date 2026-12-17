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

import { Users } from '@/features/users'
import {
  ADMIN_MENU_ACTIONS,
  hasPermission,
  ADMIN_PERMISSION_RESOURCES,
} from '@/lib/admin-permissions'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

const usersSearchSchema = z.object({
  page: z.number().optional().catch(1),
  pageSize: z.number().optional().catch(undefined),
  filter: z.string().optional().catch(''),
  status: z
    .array(z.enum(['-1', '1', '2', '3']))
    .optional()
    .catch([]),
  role: z
    .array(z.enum(['1', '5', '10', '100']))
    .optional()
    .catch([]),
  group: z.array(z.string()).optional().catch([]),
})

export const Route = createFileRoute('/_authenticated/users/')({
  beforeLoad: () => {
    const { auth } = useAuthStore.getState()

    const user = auth.user
    // 运营工作台只读用户菜单与管理员用户菜单同页：任一授权即可进入，
    // 操作能力另由页面按 USERS 授权判定（只读入口写死无操作）。
    const adminDenied =
      user &&
      user.role >= ROLE.ADMIN &&
      !hasPermission(
        user,
        ADMIN_PERMISSION_RESOURCES.MENU,
        ADMIN_MENU_ACTIONS.USERS
      ) &&
      !hasPermission(
        user,
        ADMIN_PERMISSION_RESOURCES.MENU,
        ADMIN_MENU_ACTIONS.OPERATIONS_USERS
      )
    if (!user || user.role < ROLE.USER_MANAGER || adminDenied) {
      throw redirect({
        to: '/403',
      })
    }
  },
  validateSearch: usersSearchSchema,
  component: Users,
})
