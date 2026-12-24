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
import { Download, Sparkles } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { AppleIcon, WindowsIcon } from '../download/platform-icon'
import {
  DOWNLOAD_TARGETS,
  type DownloadEntry,
  type DownloadTargetKey,
} from '../download/platforms'
import { DOWNLOAD_SECTION, INSTALL_TIPS } from './content'

import './long-page.css'

type DownloadSectionProps = {
  /** /downloads.json 解析结果，按平台键索引 */
  byKey: Partial<Record<DownloadTargetKey, DownloadEntry>>
  /** 配置是否读取结束 */
  isSettled: boolean
  /** 访客系统识别结果 */
  detected: DownloadTargetKey | null
}

/** PLAVO 自包含桌面客户端下载区（完全独立于 long-page.css / .yh-*） */
export function DownloadSection(props: DownloadSectionProps) {
  const { t } = useTranslation()
  const { byKey, isSettled, detected } = props

  return (
    <section id='downloads' className='plavo-dl'>
      <div className='plavo-container'>
        <div className='plavo-dl__head'>
          <h2 className='plavo-dl__title'>
            <span className='plavo-dl__slash' aria-hidden='true' />
            {t(DOWNLOAD_SECTION.title, { name: 'PLAVO' })}
            <span className='plavo-dl__slash' aria-hidden='true' />
          </h2>
          <p className='plavo-dl__sub'>{t(DOWNLOAD_SECTION.subtitle)}</p>
        </div>

        <div className='plavo-dl__grid'>
          {DOWNLOAD_TARGETS.map((target) => {
            const entry = byKey[target.key]
            const available = Boolean(entry?.url)
            const recommended = detected === target.key && available
            const isWindows = target.key === 'windows-x64'
            const metaParts = [
              entry?.version ? `v${entry.version}` : '',
              entry?.size ?? '',
              entry?.updatedAt
                ? t('Updated {{date}}', { date: entry.updatedAt })
                : '',
            ].filter(Boolean)

            let metaText = `${t(target.format)} · ${t('Reading installer details')}`
            if (available) {
              metaText = metaParts.join(' · ')
            } else if (isSettled) {
              metaText = `${t(target.format)} · ${t('Not yet released')}`
            }

            return (
              <div
                key={target.key}
                className={
                  recommended
                    ? 'plavo-dl__card plavo-dl__card--recommended'
                    : 'plavo-dl__card'
                }
              >
                <div className='plavo-dl__card-head'>
                  <span className='plavo-dl__icon'>
                    {isWindows ? (
                      <WindowsIcon className='size-5' />
                    ) : (
                      <AppleIcon className='size-5' />
                    )}
                  </span>
                  <div className='min-w-0'>
                    <h3 className='plavo-dl__card-title'>{t(target.title)}</h3>
                    <p className='plavo-dl__card-sub'>{t(target.subtitle)}</p>
                  </div>
                </div>

                {recommended ? (
                  <span className='plavo-dl__badge'>
                    <Sparkles width={14} height={14} />
                    <span>{t('Recommended for you')}</span>
                  </span>
                ) : null}

                <p className='plavo-dl__meta'>{metaText}</p>

                <div className='plavo-dl__action'>
                  {available && entry?.url ? (
                    <a
                      href={entry.url}
                      download
                      rel='noopener noreferrer'
                      className={
                        recommended
                          ? 'plavo-dl__btn plavo-dl__btn--primary'
                          : 'plavo-dl__btn'
                      }
                    >
                      <Download width={16} height={16} />
                      <span>{t('Download now')}</span>
                    </a>
                  ) : (
                    <button
                      type='button'
                      disabled
                      className='plavo-dl__btn plavo-dl__btn--disabled'
                    >
                      <span>
                        {isSettled
                          ? t('Not yet released')
                          : t('Reading installer details')}
                      </span>
                    </button>
                  )}
                </div>
              </div>
            )
          })}
        </div>

        <div id='install-guide' className='plavo-dl__tips'>
          {INSTALL_TIPS.map((tip) => (
            <p key={tip}>{t(tip)}</p>
          ))}
        </div>
      </div>
    </section>
  )
}
