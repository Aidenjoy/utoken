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
import { Download, RefreshCw, Sparkles } from 'lucide-react'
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
  /** /api/downloads 实时解析结果，按平台键索引 */
  byKey: Partial<Record<DownloadTargetKey, DownloadEntry>>
  /** 是否正在拉取实时版本 */
  loading: boolean
  /** 接口请求失败信息 */
  error: string | null
  /** 触发强制刷新实时版本 */
  reload: () => void
  /** 访客系统识别结果 */
  detected: DownloadTargetKey | null
}

/** PLAVO 自包含桌面客户端下载区（完全独立于 long-page.css / .yh-*） */
export function DownloadSection(props: DownloadSectionProps) {
  const { t } = useTranslation()
  const { byKey, loading, error, reload, detected } = props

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

        {error && !loading ? (
          <div
            role='alert'
            className='mx-auto mb-6 flex max-w-2xl flex-wrap items-center justify-between gap-3 rounded-xl border border-white/10 bg-white/[0.04] px-4 py-3 text-sm text-zinc-300'
          >
            <span>暂时无法获取最新版本信息</span>
            <button
              type='button'
              onClick={reload}
              className='plavo-dl__btn plavo-dl__btn--primary !h-9 !w-auto !px-4 !text-xs'
            >
              <RefreshCw width={14} height={14} />
              <span>重新获取</span>
            </button>
          </div>
        ) : null}

        <div className='plavo-dl__grid'>
          {DOWNLOAD_TARGETS.map((target) => {
            const entry = error ? undefined : byKey[target.key]
            const available = !loading && !error && Boolean(entry?.url)
            const recommended = detected === target.key && available
            const isWindows = target.key === 'windows-x64'
            const metaParts = [
              entry?.version ? `v${entry.version}` : '',
              entry?.size ?? '',
              entry?.updatedAt
                ? t('Updated {{date}}', { date: entry.updatedAt })
                : '',
            ].filter(Boolean)

            let metaText = `${t(target.format)} · 暂未发布`
            if (available) {
              metaText = metaParts.join(' · ')
            } else if (error) {
              metaText = `${t(target.format)} · 暂不可用`
            }

            let disabledLabel = '暂未发布'
            if (loading) {
              disabledLabel = '获取版本中…'
            } else if (error) {
              disabledLabel = '暂不可用'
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

                {loading ? (
                  <div
                    className='plavo-dl__meta flex items-center'
                    aria-hidden='true'
                  >
                    <span className='inline-block h-4 w-40 animate-pulse rounded bg-white/10' />
                  </div>
                ) : (
                  <p className='plavo-dl__meta'>{metaText}</p>
                )}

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
                      <Download width={16} height={16} />
                      <span>{disabledLabel}</span>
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
