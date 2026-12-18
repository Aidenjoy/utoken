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
import { type MouseEvent, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { CREATIVE_HOME } from '@/lib/app-mode'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { NAV_LINKS } from './content'
import { ArrowRightIcon } from './icons'
import { hasSection, scrollToSection } from './navigation'

/** 监听页面滚动，高亮当前所在区块。 */
function useActiveSection(): string {
  const [activeId, setActiveId] = useState(NAV_LINKS[0].id)

  useEffect(() => {
    if (typeof IntersectionObserver === 'undefined') return
    const sections = NAV_LINKS.map((link) =>
      document.querySelector<HTMLElement>(`#${link.id}`)
    ).filter((node): node is HTMLElement => Boolean(node))

    const observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.isIntersecting) setActiveId(entry.target.id)
        }
      },
      { rootMargin: '-32% 0px -58% 0px', threshold: 0 }
    )
    sections.forEach((section) => observer.observe(section))

    const handleScroll = () => {
      if (window.scrollY < 140) setActiveId(NAV_LINKS[0].id)
    }
    window.addEventListener('scroll', handleScroll, { passive: true })
    return () => {
      observer.disconnect()
      window.removeEventListener('scroll', handleScroll)
    }
  }, [])

  return activeId
}

/** 吸顶导航：品牌标 + 区块锚点 + 工作台入口，移动端折叠为菜单。 */
export function SiteHeader() {
  const { t } = useTranslation()
  const { logo, systemName } = useSystemConfigStore((s) => s.config)
  const activeId = useActiveSection()
  const [scrolled, setScrolled] = useState(false)
  const [menuOpen, setMenuOpen] = useState(false)

  useEffect(() => {
    const handleScroll = () => setScrolled(window.scrollY > 8)
    handleScroll()
    window.addEventListener('scroll', handleScroll, { passive: true })
    return () => window.removeEventListener('scroll', handleScroll)
  }, [])

  const handleNavClick = (id: string) => (event: MouseEvent) => {
    if (!hasSection(id)) return
    event.preventDefault()
    scrollToSection(id)
    setMenuOpen(false)
  }

  return (
    <header className={scrolled ? 'yh-header is-scrolled' : 'yh-header'}>
      <div className='yh-container yh-header__inner'>
        <a
          href='#top'
          className='yh-brand'
          onClick={handleNavClick('top')}
          aria-label={t('{{name}} home', { name: systemName })}
        >
          <img
            src={logo}
            alt={systemName}
            width={236}
            height={86}
            className='yh-brand__logo'
          />
          <span className='yh-brand__divider' aria-hidden='true' />
          <span className='yh-brand__name'>{systemName}</span>
        </a>

        <nav className='yh-nav' aria-label={t('Site navigation')}>
          {NAV_LINKS.map((link) => (
            <a
              key={link.id}
              href={`#${link.id}`}
              onClick={handleNavClick(link.id)}
              className={
                activeId === link.id ? 'yh-nav__link is-active' : 'yh-nav__link'
              }
              aria-current={activeId === link.id ? 'true' : undefined}
            >
              {link.id === 'top' ? systemName : t(link.label)}
            </a>
          ))}
        </nav>

        <div className='yh-header__actions'>
          <Link
            to={CREATIVE_HOME}
            className='yh-btn yh-btn--primary yh-btn--pill'
          >
            {t('Enter workspace')}
            <ArrowRightIcon />
          </Link>
          <button
            type='button'
            className='yh-menu-btn'
            aria-label={menuOpen ? t('Collapse menu') : t('Expand menu')}
            aria-expanded={menuOpen}
            onClick={() => setMenuOpen((open) => !open)}
          >
            <svg
              viewBox='0 0 24 24'
              width='20'
              height='20'
              fill='none'
              stroke='currentColor'
              strokeWidth='2'
              strokeLinecap='round'
              aria-hidden='true'
            >
              {menuOpen ? (
                <path d='M6 6l12 12M18 6 6 18' />
              ) : (
                <path d='M4 7h16M4 12h16M4 17h16' />
              )}
            </svg>
          </button>
        </div>
      </div>

      <div className={menuOpen ? 'yh-menu is-open' : 'yh-menu'}>
        {NAV_LINKS.map((link) => (
          <a
            key={link.id}
            href={`#${link.id}`}
            onClick={handleNavClick(link.id)}
            className={
              activeId === link.id ? 'yh-menu__link is-active' : 'yh-menu__link'
            }
          >
            {link.id === 'top' ? systemName : t(link.label)}
            <ArrowRightIcon className='size-4 opacity-50' />
          </a>
        ))}
      </div>
    </header>
  )
}
