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

import { PlatformCard } from '../download/platform-card'
import {
  DOWNLOAD_TARGETS,
  type DownloadEntry,
  type DownloadTargetKey,
} from '../download/platforms'
import { DOWNLOAD_SECTION, INSTALL_TIPS } from './content'
import { Reveal } from './reveal'

type DownloadSectionProps = {
  /** /downloads.json 解析结果，按平台键索引 */
  byKey: Partial<Record<DownloadTargetKey, DownloadEntry>>
  /** 配置是否读取结束 */
  isSettled: boolean
  /** 访客系统识别结果 */
  detected: DownloadTargetKey | null
}

/** 客户端下载区：三平台卡片 + 安装提示。 */
export function DownloadSection(props: DownloadSectionProps) {
  const { t } = useTranslation()
  const { systemName } = useSystemConfigStore((s) => s.config)
  const { byKey, isSettled, detected } = props

  return (
    <section id='downloads' className='yh-download'>
      <div className='yh-container'>
        <Reveal className='yh-download__head'>
          <h2 className='yh-download__title'>
            <span className='yh-download__slash' aria-hidden='true' />
            {t(DOWNLOAD_SECTION.title, { name: systemName })}
            <span className='yh-download__slash' aria-hidden='true' />
          </h2>
          <p className='yh-download__sub'>{t(DOWNLOAD_SECTION.subtitle)}</p>
        </Reveal>

        <div className='yh-download__grid'>
          {DOWNLOAD_TARGETS.map((target, index) => (
            <Reveal key={target.key} delay={index * 90}>
              <PlatformCard
                target={target}
                entry={byKey[target.key]}
                recommended={detected === target.key}
                isSettled={isSettled}
              />
            </Reveal>
          ))}
        </div>

        <Reveal delay={120}>
          <div id='install-guide' className='yh-tips'>
            {INSTALL_TIPS.map((tip) => (
              <p key={tip}>{t(tip)}</p>
            ))}
          </div>
        </Reveal>
      </div>
    </section>
  )
}
