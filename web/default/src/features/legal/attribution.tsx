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

/**
 * 原项目地址。NOTICE 依 AGPLv3 第 7(b) 条要求修改版在 UI 的
 * about / legal / footer / attribution 位置保留可见链接。
 */
export const ORIGINAL_PROJECT_URL = 'https://github.com/QuantumNous/new-api'

/**
 * NOTICE 要求的归属声明原文，不得改写或翻译。
 */
export const ATTRIBUTION_NOTICE =
  'Frontend design and development by New API contributors.'

type AttributionNoticeProps = {
  className?: string
  /** 是否显示「修改版本」说明与关于页链接 */
  detailed?: boolean
}

/**
 * 归属声明区块。用于法律声明页、关于页与设置页。
 *
 * 文案为法务要求保留的固定文本，因此不使用 i18n 翻译，避免被改写。
 */
export function AttributionNotice(props: AttributionNoticeProps) {
  return (
    <div
      className={cn(
        'text-muted-foreground space-y-1.5 text-xs leading-relaxed',
        props.className
      )}
    >
      <p>{ATTRIBUTION_NOTICE}</p>
      <p>
        Original project:{' '}
        <a
          href={ORIGINAL_PROJECT_URL}
          target='_blank'
          rel='noopener noreferrer'
          className='hover:text-primary underline underline-offset-4'
        >
          {ORIGINAL_PROJECT_URL}
        </a>
      </p>
      {props.detailed ? (
        <p>
          本软件是基于 New API 修改而来的<strong>修改版本</strong>，依据 GNU
          Affero General Public License v3.0 发布。完整声明见{' '}
          <a
            href='/about'
            className='hover:text-primary underline underline-offset-4'
          >
            关于与开源许可
          </a>
          。
        </p>
      ) : null}
    </div>
  )
}
