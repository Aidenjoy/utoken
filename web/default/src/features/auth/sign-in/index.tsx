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
import { ArrowLeft } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { canRegister } from '@/features/auth/lib/validation'
import { HERO } from '@/features/home/components/site/content'
import { useStatus } from '@/hooks/use-status'
import { useSystemConfig } from '@/hooks/use-system-config'

import '@/features/home/components/site/long-page.css'
import '@/styles/sign-in.css'

import { TermsFooter } from '../components/terms-footer'
import { UserAuthForm } from './components/user-auth-form'

export function SignIn() {
  const { t } = useTranslation()
  const { redirect, provider } = useSearch({ from: '/(auth)/sign-in' })
  const { status } = useStatus()
  const { systemName, logo } = useSystemConfig()
  const local =
    provider === 'local' ||
    (status?.password_login === false && status.local_login_enabled === true)

  return (
    <main className='yh-site yh-sign-in'>
      <header className='absolute inset-x-0 top-0 z-10 flex items-center justify-between gap-5 px-5 py-4 sm:px-10 sm:py-7 lg:px-[4.2vw]'>
        <Link
          to='/'
          aria-label={t('{{name}} home', { name: systemName })}
          className='yh-brand max-w-[65%]'
        >
          <img
            src={logo}
            alt=''
            width={32}
            height={32}
            className='yh-brand__logo'
          />
          <span className='yh-brand__divider' aria-hidden />
          <span className='yh-brand__name'>{systemName}</span>
        </Link>
        <Link
          to='/'
          className='inline-flex min-h-10 shrink-0 items-center gap-2 rounded-md text-sm text-slate-100 transition-colors hover:text-orange-300 lg:text-slate-300'
        >
          <ArrowLeft aria-hidden className='size-4 rtl:rotate-180' />
          {t('Back to home')}
        </Link>
      </header>
      <div className='yh-sign-in__art'>
        <img
          alt=''
          src='/youhua/hero/sign-in-dusk.jpg'
          fetchPriority='high'
          width='1254'
          height='1254'
        />
        <div className='absolute inset-x-[8%] top-[19%] hidden lg:block'>
          <p className='text-[clamp(2.1rem,3.65vw,4.5rem)] leading-[1.23] font-extrabold text-balance'>
            {t(HERO.titleAccent)}{' '}
            <span className='yh-grad'>{t(HERO.titleGradient)}</span>
          </p>
          <p className='mt-4 text-[clamp(0.94rem,1.2vw,1.25rem)] font-medium tracking-wide text-slate-100'>
            {t(HERO.lead)}
          </p>
        </div>
      </div>

      <section className='yh-sign-in__main' aria-labelledby='sign-in-title'>
        <div className='mx-auto w-full max-w-[25rem]'>
          <h1
            id='sign-in-title'
            className='text-[1.75rem] leading-tight font-bold sm:text-[2.125rem]'
          >
            {t('Welcome back')}
          </h1>
          <p className='text-muted-foreground mt-2 text-[0.9375rem] leading-relaxed'>
            {t('Sign in to continue creating.')}
          </p>
          {/* 账号类型变更时重新挂载，避免将密码带到另一种登录方式。 */}
          <UserAuthForm
            key={local ? 'local' : 'upstream'}
            local={local}
            redirectTo={redirect}
            className='mt-6 sm:mt-8'
          />
          {canRegister(status) && (
            <p className='text-muted-foreground mt-6 text-center text-sm'>
              {t("Don't have an account?")}{' '}
              <Link
                to='/sign-up'
                search={{ redirect }}
                className='text-primary rounded-sm font-semibold underline-offset-4 hover:underline'
              >
                {t('Sign up')}
              </Link>
            </p>
          )}
          <TermsFooter
            variant='sign-in'
            status={status}
            className='mt-5 leading-relaxed'
          />
        </div>
      </section>
    </main>
  )
}
