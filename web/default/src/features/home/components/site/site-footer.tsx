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
import { useTranslation } from 'react-i18next'

import { useSystemConfigStore } from '@/stores/system-config-store'

/** 页脚：品牌标识 + 备案与版权信息。 */
export function SiteFooter() {
  const { t } = useTranslation()
  const { systemName, logo, companyName, footerHtml } = useSystemConfigStore(
    (s) => s.config
  )
  const company = companyName?.trim() || systemName
  return (
    <footer className='yh-footer'>
      <div className='yh-container'>
        <div className='yh-footer__brand'>
          <img src={logo} alt={systemName} width={236} height={86} />
          <span>
            {systemName} · {t('Multimodal AI canvas')}
          </span>
        </div>

        <div className='yh-footer__legal'>
          {company && (
            <span>
              {t('Copyright © {{year}} {{company}}. All rights reserved.', {
                year: new Date().getFullYear(),
                company,
              })}
            </span>
          )}
          {footerHtml && (
            <span className='whitespace-pre-line'>{footerHtml}</span>
          )}
        </div>
      </div>
    </footer>
  )
}
