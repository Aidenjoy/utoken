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
import { cn } from '@/lib/utils'

import { AppleIcon, WindowsIcon } from './platform-icon'
import type { DownloadEntry, DownloadTarget } from './platforms'

type PlatformCardProps = {
  target: DownloadTarget
  entry?: DownloadEntry
  /** 是否为访客系统对应的推荐平台 */
  recommended: boolean
  /** 配置是否已读取结束，未结束时按钮显示「正在读取」 */
  isSettled: boolean
}

/**
 * 单个平台的下载卡片。
 *
 * 已配置链接：展示版本、体积、更新时间与下载按钮；
 * 未配置链接：整体弱化并置灰按钮为「暂未发布」，不渲染任何链接。
 */
export function PlatformCard(props: PlatformCardProps) {
  const { target, entry, recommended, isSettled } = props
  const available = Boolean(entry?.url)
  const isWindows = target.key === 'windows-x64'
  const meta = [
    entry?.version ? `v${entry.version}` : '',
    entry?.size ?? '',
    entry?.updatedAt ? `${entry.updatedAt} 更新` : '',
  ].filter(Boolean)

  return (
    <div
      className={cn(
        'bg-card flex h-full flex-col rounded-2xl border p-6 transition-colors',
        recommended
          ? 'border-[#EC662A]/50 shadow-[0_18px_40px_-32px_rgba(236,102,42,0.75)]'
          : 'border-border',
        !available && 'bg-muted/20'
      )}
    >
      <div className='flex items-start gap-3'>
        <span
          className={cn(
            'flex size-11 shrink-0 items-center justify-center rounded-xl',
            available
              ? 'bg-[#EC662A]/10 text-[#EC662A]'
              : 'bg-muted text-muted-foreground'
          )}
        >
          {isWindows ? (
            <WindowsIcon className='size-5' />
          ) : (
            <AppleIcon className='size-5' />
          )}
        </span>
        <div className='min-w-0 flex-1'>
          <div className='flex flex-wrap items-center gap-2'>
            <h3 className='text-[15px] font-semibold tracking-tight'>
              {target.title}
            </h3>
            {recommended && available && (
              <span className='rounded-full bg-[#EC662A]/10 px-2 py-0.5 text-[11px] font-medium text-[#EC662A]'>
                为你推荐
              </span>
            )}
          </div>
          <p className='text-muted-foreground mt-1 text-sm leading-snug'>
            {target.subtitle}
          </p>
        </div>
      </div>

      <p className='text-muted-foreground mt-4 flex-1 text-xs'>
        {available
          ? meta.join(' · ')
          : isSettled
            ? `${target.format} · 暂未发布`
            : `${target.format} · 正在读取`}
      </p>

      <div className='mt-5'>
        {available && entry?.url ? (
          <a
            href={entry.url}
            download
            rel='noopener noreferrer'
            className={cn(
              'inline-flex h-10 w-full items-center justify-center rounded-xl text-sm font-medium text-white transition-colors',
              recommended
                ? 'bg-[#EC662A] hover:bg-[#d95a22]'
                : 'bg-[#EC662A]/90 hover:bg-[#EC662A]'
            )}
          >
            立即下载
          </a>
        ) : (
          <button
            type='button'
            disabled
            className='bg-muted text-muted-foreground inline-flex h-10 w-full cursor-not-allowed items-center justify-center rounded-xl text-sm font-medium'
          >
            {isSettled ? '暂未发布' : '正在读取'}
          </button>
        )}
      </div>
    </div>
  )
}
