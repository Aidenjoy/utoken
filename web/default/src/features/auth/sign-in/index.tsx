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
import { useSearch } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { AttributionNotice } from '@/features/legal'
import { useOperation } from '@/features/operation/lib/api'
import { useStatus } from '@/hooks/use-status'

import { AccountForm, type AccountPolicy } from '../Account'
import { AuthLayout } from '../auth-layout'
import { TermsFooter } from '../components/terms-footer'
import { UserAuthForm } from './components/user-auth-form'

export function SignIn() {
  const { t } = useTranslation()
  const { redirect } = useSearch({ from: '/(auth)/sign-in' })
  const { status } = useStatus()
  const [upgradeNotice] = useState(() => {
    try {
      return sessionStorage.getItem('yh-session-upgrade') === '1'
    } catch {
      return false
    }
  })
  useEffect(() => {
    if (upgradeNotice) sessionStorage.removeItem('yh-session-upgrade')
  }, [upgradeNotice])

  const { data: p } = useOperation<AccountPolicy>('/api/account/config', 0)
  const [choice, change] = useState<'legacy' | 'login' | 'register' | 'reset'>(
    'legacy'
  )
  const mode = choice === 'legacy' && p?.Legacy === false ? 'login' : choice
  return (
    <AuthLayout>
      <div className='w-full space-y-8'>
        <div className='space-y-2'>
          <h2 className='text-center text-2xl font-semibold tracking-tight sm:text-left'>
            {t('Sign in')}
          </h2>
          {upgradeNotice && (
            <p role='status' className='text-muted-foreground text-sm'>
              {t('Account security has been upgraded. Please sign in again.')}
            </p>
          )}
        </div>
        {p?.Local && (
          <div className='flex flex-wrap gap-2'>
            {p.Legacy && (
              <Button
                variant={mode === 'legacy' ? 'default' : 'outline'}
                onClick={() => change('legacy')}
              >
                {t('Original login')}
              </Button>
            )}
            <Button
              variant={mode === 'login' ? 'default' : 'outline'}
              onClick={() => change('login')}
            >
              {t('Local login')}
            </Button>
            {p.Register && p.MailReady && (
              <Button
                variant={mode === 'register' ? 'default' : 'outline'}
                onClick={() => change('register')}
              >
                {t('Email registration')}
              </Button>
            )}
            {p.MailReady && (
              <Button variant='link' onClick={() => change('reset')}>
                {t('Forgot password?')}
              </Button>
            )}
          </div>
        )}
        {mode === 'legacy' ? (
          <UserAuthForm redirectTo={redirect} />
        ) : (
          p && (
            <AccountForm
              key={mode}
              mode={mode}
              policy={p}
              redirectTo={redirect}
            />
          )
        )}
        <TermsFooter
          variant='sign-in'
          status={status}
          className='text-center'
        />

        <AttributionNotice className='text-center' />
      </div>
    </AuthLayout>
  )
}
