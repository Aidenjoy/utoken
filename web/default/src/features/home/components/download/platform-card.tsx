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
import type { CSSProperties } from 'react'
import { useTranslation } from 'react-i18next'

import { cn } from '@/lib/utils'

import { DownloadIcon, SparkIcon } from '../site/icons'
import { AppleIcon, WindowsIcon } from './platform-icon'
import type {
  DownloadEntry,
  DownloadTarget,
  DownloadTargetKey,
} from './platforms'

type PlatformCardProps = {
  target: DownloadTarget
  entry?: DownloadEntry
  /** 是否为访客系统对应的推荐平台 */
  recommended: boolean
  /** 配置是否已读取结束，未结束时按钮显示「正在读取」 */
  isSettled: boolean
}

/** 卡片底部光带颜色，与设计稿的平台配色对应。 */
const WAVE_COLORS: Record<DownloadTargetKey, string> = {
  'windows-x64': '72, 138, 235',
  'macos-arm64': '255, 138, 60',
  'macos-x64': '154, 123, 255',
}

/**
 * 单个平台的下载卡片。
 *
 * 已配置链接：展示版本、体积、更新时间与下载按钮；
 * 未配置链接：整体弱化并置灰按钮为「暂未发布」，不渲染任何链接。
 */
export function PlatformCard(props: PlatformCardProps) {
  const { t } = useTranslation()
  const { target, entry, recommended, isSettled } = props
  const available = Boolean(entry?.url)
  const isWindows = target.key === 'windows-x64'
  const meta = [
    entry?.version ? `v${entry.version}` : '',
    entry?.size ?? '',
    entry?.updatedAt ? t('Updated {{date}}', { date: entry.updatedAt }) : '',
  ].filter(Boolean)

  let metaText = `${t(target.format)} · ${t('Reading installer details')}`
  if (available) {
    metaText = meta.join(' · ')
  } else if (isSettled) {
    metaText = `${t(target.format)} · ${t('Not yet released')}`
  }

  return (
    <div
      className={cn(
        'yh-card',
        recommended && available && 'yh-card--recommended',
        !available && 'yh-card--unavailable'
      )}
      style={{ '--yh-wave': WAVE_COLORS[target.key] } as CSSProperties}
    >
      <div className='yh-card__head'>
        <span className='yh-card__icon'>
          {isWindows ? (
            <WindowsIcon className='size-5' />
          ) : (
            <AppleIcon className='size-5' />
          )}
        </span>
        <div className='min-w-0'>
          <h3 className='yh-card__title'>{t(target.title)}</h3>
          <p className='yh-card__sub'>{t(target.subtitle)}</p>
        </div>
      </div>

      {recommended && available && (
        <span className='yh-card__badge'>
          <SparkIcon />
          {t('Recommended for you')}
        </span>
      )}

      <p className='yh-card__meta'>{metaText}</p>

      <div className='yh-card__action'>
        {available && entry?.url ? (
          <a
            href={entry.url}
            download
            rel='noopener noreferrer'
            className='yh-card__btn'
          >
            <DownloadIcon />
            {t('Download now')}
          </a>
        ) : (
          <button
            type='button'
            disabled
            className='yh-card__btn yh-card__btn--disabled'
          >
            {isSettled ? t('Not yet released') : t('Reading installer details')}
          </button>
        )}
      </div>
    </div>
  )
}
