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

import { authSearchSchema } from '@/features/auth/constants'
import { rememberInvite } from '@/features/auth/lib/storage'
import { SignUp } from '@/features/auth/sign-up'
import { postLoginPath } from '@/lib/app-mode'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute('/(auth)/sign-up')({
  component: SignUp,
  validateSearch: authSearchSchema,
  beforeLoad: async ({ search }) => {
    rememberInvite(search.invite)
    const { auth } = useAuthStore.getState()

    // 已登录用户直接进入当前模式的工作台。
    if (auth.user) {
      throw redirect({ to: postLoginPath(search.redirect) })
    }
  },
})
