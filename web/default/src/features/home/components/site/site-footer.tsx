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

import { BRAND, COPYRIGHT } from './content'
import { scrollToSection } from './navigation'

/** 页脚：品牌 + 常用链接 + 版权。链接只指向既有页面或页面内锚点。 */
export function SiteFooter() {
  return (
    <footer className='yh-footer'>
      <div className='yh-container'>
        <div className='yh-footer__row'>
          <div className='yh-footer__brand'>
            <img
              src={BRAND.logo}
              alt='友药柜 Cabinets'
              width={236}
              height={86}
            />
            <span>
              {BRAND.name} · {BRAND.tagline}
            </span>
          </div>

          <nav className='yh-footer__links' aria-label='页脚导航'>
            <a
              href='#install-guide'
              onClick={(event) => {
                event.preventDefault()
                scrollToSection('install-guide')
              }}
            >
              使用指南
            </a>
            <Link to='/user-agreement'>用户协议</Link>
            <Link to='/privacy-policy'>隐私政策</Link>
          </nav>
        </div>

        <p className='yh-footer__legal'>{COPYRIGHT}</p>
      </div>
    </footer>
  )
}
