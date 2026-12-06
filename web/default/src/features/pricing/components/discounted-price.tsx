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

import { cn } from '@/lib/utils'

import { discountBadgeParts } from '../lib/effective-discount'

export interface DiscountBadgeProps {
  ratio: number
  className?: string
}

export function DiscountBadge(props: DiscountBadgeProps) {
  const { t } = useTranslation()
  if (props.ratio >= 1) return null
  const parts = discountBadgeParts(props.ratio)
  return (
    <span
      className={cn(
        'bg-red-500/10 text-red-600 dark:text-red-400 rounded px-1 py-px text-[10px] leading-none font-semibold whitespace-nowrap',
        props.className
      )}
    >
      {t('{{percent}}% OFF', { percent: parts.percent, value: parts.value })}
    </span>
  )
}

export interface DiscountedPriceProps {
  ratio: number
  original: string
  discounted: string
  showBadge?: boolean
  className?: string
}

/** Struck-through original beside the red discounted price, badge above it. */
export function DiscountedPrice(props: DiscountedPriceProps) {
  if (props.ratio >= 1) return props.original
  return (
    <span className={cn('inline-flex items-center gap-1.5', props.className)}>
      <s className='text-muted-foreground/60 font-normal'>{props.original}</s>
      <span className='inline-flex flex-col items-start gap-0.5 leading-tight'>
        {props.showBadge !== false && <DiscountBadge ratio={props.ratio} />}
        <span className='text-red-600 dark:text-red-400'>
          {props.discounted}
        </span>
      </span>
    </span>
  )
}
