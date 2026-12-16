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
import { useQuery } from '@tanstack/react-query'
import { useState, type ReactElement, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import {
  isNoDiscountMap,
  isTrialDiscountMap,
} from '@/components/model-discount-rows'
import { StatusBadge } from '@/components/status-badge'
import {
  HoverCard,
  HoverCardContent,
  HoverCardTrigger,
} from '@/components/ui/hover-card'
import { toIntlLocale } from '@/i18n/languages'

import { getUpstreamDiscounts } from '../api'
import {
  formatUpstreamDiscountPercent,
  sortUpstreamDiscountEntries,
} from '../lib'

// 已配置渠道「折扣状态」徽章的悬停浮层：懒加载单渠道折扣配置（列表接口经
// MaskedJSON 掩码不携带折扣值），复用配置页的 query key，保存后的失效广播同样
// 刷新这里。300ms 悬停延迟避免划过即弹；浮层可进入（滚动查看长列表），移出后关闭。
// 配色与个人资料页折扣 Tooltip 一致（bg-foreground/text-background 深色底）。
export function UpstreamDiscountHoverCard({
  channelId,
  channelName,
  children,
}: {
  channelId: number
  channelName: string
  children: ReactElement
}) {
  const { t, i18n } = useTranslation()
  const [open, setOpen] = useState(false)
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)

  const { data, isLoading, isError } = useQuery({
    queryKey: ['upstream-discounts', channelId],
    queryFn: async () => {
      const result = await getUpstreamDiscounts(channelId)
      if (!result.success || !result.data) {
        throw new Error(result.message || t('Failed to load channel discounts'))
      }
      return result.data
    },
    enabled: open,
    staleTime: 30_000,
    retry: false,
  })

  const entries = data ? sortUpstreamDiscountEntries(data.discounts) : []
  const trial = data ? isTrialDiscountMap(data.discounts) : false
  const noDiscount = data ? isNoDiscountMap(data.discounts) : false
  const offpeakSet = new Set(data?.offpeak_models ?? [])

  let body: ReactNode
  if (isLoading) {
    body = <p className='text-background/70 text-xs'>{t('Loading')}</p>
  } else if (isError) {
    body = (
      <p className='text-destructive text-xs'>
        {t('Failed to load channel discounts')}
      </p>
    )
  } else if (entries.length === 0) {
    body = <p className='text-background/70 text-xs'>{t('Not Configured')}</p>
  } else {
    body = (
      <ul className='space-y-0.5'>
        {entries.map(([model, ratio]) => (
          <li key={model} className='flex items-center gap-2'>
            <span className='min-w-0 truncate font-mono text-xs'>{model}</span>
            {offpeakSet.has(model) && (
              <StatusBadge
                label={t('Time-of-use')}
                variant='info'
                size='sm'
                copyable={false}
                className='shrink-0'
              />
            )}
            <span className='text-background/70 ml-auto font-mono text-xs tabular-nums'>
              {formatUpstreamDiscountPercent(ratio, locale)}
            </span>
          </li>
        ))}
      </ul>
    )
  }

  return (
    <HoverCard open={open} onOpenChange={(next) => setOpen(next)}>
      <HoverCardTrigger delay={300} render={children} />
      <HoverCardContent
        side='bottom'
        align='start'
        className='bg-foreground text-background w-80 p-0'
      >
        <div className='border-background/20 flex items-center gap-2 border-b px-3 py-2'>
          <span className='min-w-0 truncate text-xs font-medium'>
            {channelName}
          </span>
          {trial && (
            <StatusBadge
              label={t('Test Channel')}
              variant='warning'
              size='sm'
              copyable={false}
            />
          )}
          {noDiscount && (
            <StatusBadge
              label={t('No Discount')}
              variant='neutral'
              size='sm'
              copyable={false}
            />
          )}
        </div>
        <div className='max-h-64 overflow-y-auto px-3 py-2'>{body}</div>
      </HoverCardContent>
    </HoverCard>
  )
}
