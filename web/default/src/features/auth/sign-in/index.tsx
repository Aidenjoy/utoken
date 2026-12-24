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
import { Link, useSearch } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { getDesktopAuthorizationPath } from '@/features/auth/lib/desktop-authorization'
import { canRegister } from '@/features/auth/lib/validation'
import { useStatus } from '@/hooks/use-status'

import { AuthLayout } from '../auth-layout'
import { UserAuthForm } from './components/user-auth-form'

/** 沿用原站与本地账号开关，桌面端登录成功后仍需用户单独确认授权。 */
export function SignIn() {
  const { t } = useTranslation()
  const { redirect, provider } = useSearch({ from: '/(auth)/sign-in' })
  const { status } = useStatus()
  const authorizationPath = getDesktopAuthorizationPath(redirect)
  const local =
    provider === 'local' ||
    (status?.password_login === false && status.local_login_enabled === true)

  return (
    <AuthLayout authorizationPath={authorizationPath}>
      <h1 className='pl-auth__title'>
        {authorizationPath ? t('Sign in for desktop') : t('Welcome back')}
      </h1>
      <p className='pl-auth__lead'>
        {authorizationPath
          ? t(
              'After signing in, confirm desktop access. This also switches the account in this browser.'
            )
          : t('Sign in to continue creating.')}
      </p>
      {/* 换账号类型后重新挂载，避免将密码带到另一种登录方式。 */}
      <UserAuthForm
        key={local ? 'local' : 'upstream'}
        local={local}
        redirectTo={redirect}
      />
      {canRegister(status) && (
        <p className='text-muted-foreground mt-6 text-center text-sm'>
          {t("Don't have an account?")}{' '}
          <Link
            to='/sign-up'
            search={{ redirect }}
            className='text-primary font-semibold underline-offset-4 hover:underline'
          >
            {t('Sign up')}
          </Link>
        </p>
      )}
    </AuthLayout>
  )
}
