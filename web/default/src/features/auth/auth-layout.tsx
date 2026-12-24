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
import { Link } from '@tanstack/react-router'
import { ArrowLeft, Film } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import '@/styles/sign-in.css'

type AuthLayoutProps = {
  children: ReactNode
  authorizationPath?: string
}

/** 登录和注册共用官网分镜。桌面授权是独立的服务端页面，返回时必须完整导航。 */
export function AuthLayout({ children, authorizationPath }: AuthLayoutProps) {
  const { t } = useTranslation()

  return (
    <main className='pl-auth'>
      <link rel='stylesheet' href='/plavo-auth.css' precedence='default' />
      <header className='pl-auth__header'>
        <Link
          to='/'
          className='pl-auth__brand'
          aria-label={t('{{name}} home', { name: 'PLAVO' })}
        >
          <img src='/plavo-logo.svg' width={32} height={32} alt='' />
          PLAVO
        </Link>
        {authorizationPath ? (
          <a href={authorizationPath} className='pl-auth__back'>
            <ArrowLeft aria-hidden size={16} />
            {t('Back to authorization')}
          </a>
        ) : (
          <Link to='/' className='pl-auth__back'>
            <ArrowLeft aria-hidden size={16} />
            {t('Back to home')}
          </Link>
        )}
      </header>

      <aside className='pl-auth__film' aria-label={t('Storyboard')}>
        <p className='pl-auth__film-title'>{t('Beyond the Stars')}</p>
        {['01', '02', '03'].map((number) => {
          const shot = t('Shot {{number}} of {{count}}', {
            replace: { number, count: '03' },
          })
          return (
            <label className='pl-auth__shot' key={number}>
              <input
                type='radio'
                name='shot'
                defaultChecked={number === '01'}
                aria-label={shot}
              />
              <span className='pl-auth__frame' />
              <span className='pl-auth__thumbnail' />
              <span className='pl-auth__counter' aria-hidden>
                <Film size={15} />
                {shot}
              </span>
            </label>
          )
        })}
      </aside>
      <section className='pl-auth__panel'>
        <div className='pl-auth__content'>{children}</div>
      </section>
    </main>
  )
}
