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
        'border-red-500/20 bg-red-500/10 text-red-600 dark:text-red-400 rounded-full border px-1.5 py-px text-[10px] leading-none font-semibold whitespace-nowrap',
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
  className?: string
}

/** E-commerce style sale row: struck list price followed by the red sale price
 * on one baseline, so the discounted price stays the last value users read.
 * The discount badge lives next to the model name, not on individual price rows. */
export function DiscountedPrice(props: DiscountedPriceProps) {
  if (props.ratio >= 1) return props.original
  return (
    <span
      className={cn(
        'inline-flex items-baseline gap-1 whitespace-nowrap',
        props.className
      )}
    >
      <s className='text-muted-foreground/60 text-[0.85em] font-normal tabular-nums'>
        {props.original}
      </s>
      <span className='font-semibold text-red-600 tabular-nums dark:text-red-400'>
        {props.discounted}
      </span>
    </span>
  )
}
