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
import { Link, useRouterState } from '@tanstack/react-router'
import { ArrowRight, Menu, Sparkles, X } from 'lucide-react'
import { type ReactNode, useEffect, useState } from 'react'

import { CREATIVE_HOME } from '@/lib/app-mode'
import { useAuthStore } from '@/stores/auth-store'

import '../../plavo-site.css'

const SITE_NAV = [
  { label: '首页', to: '/' as const },
  { label: '画布工作流', to: '/workflow' as const },
]

const SITE_TITLES: Record<string, string> = {
  '/': 'PLAVO | 专业 AI 视频与无限画布工作流创作平台',
  '/workflow': '无限画布与节点式工作流 - PLAVO',
}

export function PlavoSiteLayout({ children }: { children: ReactNode }) {
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const user = useAuthStore((s) => s.auth.user)
  const [scrolled, setScrolled] = useState(false)
  const [menuOpen, setMenuOpen] = useState(false)

  const startTarget = user ? CREATIVE_HOME : '/sign-in'
  const memberTarget = user ? '/rewards' : '/sign-in'

  useEffect(() => {
    const normalized = pathname.replace(/\/+$/, '') || '/'
    const targetTitle = SITE_TITLES[normalized] ?? SITE_TITLES['/']
    document.title = targetTitle
    const metaTitle = document.querySelector('meta[name="title"]')
    if (metaTitle) {
      metaTitle.setAttribute('content', targetTitle)
    }
    const metaTheme = document.querySelector('meta[name="theme-color"]')
    if (metaTheme) {
      metaTheme.setAttribute('content', '#070D1F')
    }
    return () => {
      if (metaTheme) {
        metaTheme.setAttribute(
          'content',
          document.documentElement.classList.contains('dark')
            ? '#222326'
            : '#ffffff'
        )
      }
    }
  }, [pathname])

  useEffect(() => {
    const onScroll = () => setScrolled(window.scrollY > 12)
    onScroll()
    window.addEventListener('scroll', onScroll, { passive: true })
    return () => window.removeEventListener('scroll', onScroll)
  }, [])

  return (
    <div className='plavo-site'>
      <header
        className={scrolled ? 'plavo-header is-scrolled' : 'plavo-header'}
      >
        <div className='plavo-container plavo-header__inner'>
          <Link
            to='/'
            className='plavo-brand'
            onClick={() => setMenuOpen(false)}
          >
            <img
              src='/plavo-logo.svg'
              alt='PLAVO'
              className='plavo-brand__icon'
            />
            <span className='plavo-brand__wordmark'>PLAVO</span>
          </Link>

          <nav className='plavo-nav' aria-label='主导航'>
            {SITE_NAV.map((item) => {
              const active = pathname === item.to
              return (
                <Link
                  key={item.to}
                  to={item.to}
                  className={
                    active ? 'plavo-nav__link is-active' : 'plavo-nav__link'
                  }
                >
                  {item.label}
                </Link>
              )
            })}
            <a href='/#download' className='plavo-nav__link'>
              客户端下载
            </a>
          </nav>

          <div className='plavo-header__actions'>
            <Link
              to={memberTarget}
              className='plavo-btn plavo-btn--glass plavo-btn--sm plavo-header__member'
            >
              <Sparkles className='size-3.5 text-[#00D2FF]' />
              开通会员
            </Link>
            <Link
              to={startTarget}
              className='plavo-btn plavo-btn--primary plavo-btn--sm'
            >
              开始创作
              <ArrowRight className='size-3.5' />
            </Link>
            <button
              type='button'
              className='plavo-menu-btn'
              aria-label={menuOpen ? '收起菜单' : '展开菜单'}
              aria-expanded={menuOpen}
              onClick={() => setMenuOpen((v) => !v)}
            >
              {menuOpen ? (
                <X className='size-5' />
              ) : (
                <Menu className='size-5' />
              )}
            </button>
          </div>
        </div>

        {menuOpen ? (
          <div className='plavo-mobile-drawer'>
            {SITE_NAV.map((item) => {
              const active = pathname === item.to
              return (
                <Link
                  key={item.to}
                  to={item.to}
                  onClick={() => setMenuOpen(false)}
                  className={
                    active
                      ? 'plavo-mobile-drawer__link is-active'
                      : 'plavo-mobile-drawer__link'
                  }
                >
                  <span>{item.label}</span>
                  <ArrowRight className='size-4 opacity-60' />
                </Link>
              )
            })}
            <a
              href='/#download'
              onClick={() => setMenuOpen(false)}
              className='plavo-mobile-drawer__link'
            >
              <span>客户端下载</span>
              <ArrowRight className='size-4 opacity-60' />
            </a>
            <Link
              to={memberTarget}
              onClick={() => setMenuOpen(false)}
              className='plavo-mobile-drawer__link'
            >
              <span>开通会员</span>
              <Sparkles className='size-4 text-[#00D2FF]' />
            </Link>
          </div>
        ) : null}
      </header>

      <main>{children}</main>

      <footer className='plavo-footer'>
        <div className='plavo-container plavo-footer__inner'>
          <div className='flex items-center gap-3'>
            <img
              src='/plavo-logo.svg'
              alt='PLAVO'
              className='size-6'
              draggable={false}
            />
            <span className='font-semibold tracking-wider text-white'>
              PLAVO
            </span>
            <span className='text-xs text-slate-500'>
              © {new Date().getFullYear()} PLAVO AI Video Studio
            </span>
          </div>
          <div className='plavo-footer__links'>
            <Link to='/workflow'>画布工作流</Link>
            <a href='/#download'>客户端下载</a>
            <Link to='/about'>关于我们</Link>
            <Link to='/user-agreement'>用户协议</Link>
            <Link to='/privacy-policy'>隐私政策</Link>
          </div>
        </div>
      </footer>
    </div>
  )
}
