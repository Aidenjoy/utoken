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
import { SignUpForm } from './components/sign-up-form'

/** 注册页沿用本次登录的回跳目标，支持返回尚未确认的桌面授权。 */
export function SignUp() {
  const { t } = useTranslation()
  const { redirect } = useSearch({ from: '/(auth)/sign-up' })
  const { status, loading } = useStatus()
  const enabled = canRegister(status)

  return (
    <AuthLayout authorizationPath={getDesktopAuthorizationPath(redirect)}>
      <h1 className='pl-auth__title'>{t('Create a local account')}</h1>
      <p className='pl-auth__lead'>
        {t('Already have an account?')}{' '}
        <Link
          to='/sign-in'
          search={{ redirect, provider: 'local' }}
          className='text-primary font-semibold underline-offset-4 hover:underline'
        >
          {t('Sign in')}
        </Link>
      </p>

      {enabled ? (
        <SignUpForm redirectTo={redirect} />
      ) : (
        <p className='text-muted-foreground text-sm' role='status'>
          {loading ? t('Loading...') : t('Registration is currently closed.')}
        </p>
      )}

      <Link
        to='/about'
        className='text-muted-foreground hover:text-primary mx-auto mt-6 block w-fit text-xs'
      >
        {t('Open source licenses')}
      </Link>
    </AuthLayout>
  )
}
