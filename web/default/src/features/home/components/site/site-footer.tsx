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
import { BRAND, LEGAL_NOTICE } from './content'

/** 页脚：品牌标识 + 备案与版权信息。 */
export function SiteFooter() {
  return (
    <footer className='yh-footer'>
      <div className='yh-container'>
        <div className='yh-footer__brand'>
          <img src={BRAND.logo} alt='友药柜 Cabinets' width={236} height={86} />
          <span>
            {BRAND.name} · {BRAND.tagline}
          </span>
        </div>

        <div className='yh-footer__legal'>
          {LEGAL_NOTICE.map((row) => (
            <p key={row.join('|')} className='yh-footer__legal-row'>
              {row.map((line) => (
                <span key={line}>{line}</span>
              ))}
            </p>
          ))}
        </div>
      </div>
    </footer>
  )
}
