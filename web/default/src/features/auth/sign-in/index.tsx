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
import { PasswordRecovery } from '../components/mail'
import { UserAuthForm } from './components/user-auth-form'

/** 使用本站账号登录，授权请求仍需用户单独确认。 */
export function SignIn() {
  const { t } = useTranslation()
  const { redirect, reset, forgot, email, token } = useSearch({
    from: '/(auth)/sign-in',
  })
  const { status } = useStatus()
  const authorizationPath = getDesktopAuthorizationPath(redirect)

  if (reset || forgot) {
    return (
      <PasswordRecovery
        key={String(reset) + token}
        email={email}
        token={token}
        redirect={redirect}
        reset={!!reset}
        register={canRegister(status)}
      />
    )
  }
  return (
    <AuthLayout authorizationPath={authorizationPath}>
      <h1 className='pl-auth__title'>
        {authorizationPath ? t('Sign in for desktop') : t('Sign in')}
      </h1>
      <p className='pl-auth__lead'>
        {authorizationPath
          ? t(
              'After signing in, confirm desktop access. This also switches the account in this browser.'
            )
          : t('Sign in to continue creating.')}
      </p>
      {canRegister(status) && (
        <p className='text-muted-foreground mb-5 text-start text-sm'>
          {t("Don't have an account?")}{' '}
          <Link
            to='/sign-up'
            search={{ redirect }}
            className='text-primary font-semibold underline underline-offset-4'
          >
            {t('Sign up')}
          </Link>
        </p>
      )}
      <UserAuthForm redirectTo={redirect} />
    </AuthLayout>
  )
}
