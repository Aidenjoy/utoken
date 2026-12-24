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
import { z } from 'zod'

import { authSearchSchema } from '@/features/auth/constants'
import { getDesktopAuthorizationPath } from '@/features/auth/lib/desktop-authorization'
import { rememberInvite } from '@/features/auth/lib/storage'
import { SignIn } from '@/features/auth/sign-in'
import { postLoginPath } from '@/lib/app-mode'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute('/(auth)/sign-in')({
  component: SignIn,
  validateSearch: authSearchSchema.extend({
    provider: z.literal('local').optional(),
  }),
  beforeLoad: async ({ search }) => {
    rememberInvite(search.invite)
    const { auth } = useAuthStore.getState()

    // 桌面授权允许重新选择账号，不能被浏览器中缓存的旧身份直接送回工作台。
    if (auth.user && !getDesktopAuthorizationPath(search.redirect)) {
      throw redirect({ to: postLoginPath(search.redirect) })
    }
  },
})
