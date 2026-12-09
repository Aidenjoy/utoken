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
import {
  ArrowLeftRight,
  Gauge,
  Minus,
  Percent,
  PiggyBank,
  TrendingDown,
  TrendingUp,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { StaggerContainer, StaggerItem } from '@/components/page-transition'
import {
  StatCard,
  type StatCardDetail,
} from '@/features/dashboard/components/ui/stat-card'
import { formatLogQuota, formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import {
  channelMarginDeltaPoints,
  channelPeriodDelta,
  channelProfitMargin,
  formatChannelDelta,
  formatChannelMarginDelta,
  formatChannelPercent,
} from '../lib/metrics'
import type { ChannelDashboardMetrics } from '../types'

interface ChannelStatCardsProps {
  current?: ChannelDashboardMetrics
  previous?: ChannelDashboardMetrics | null
  loading: boolean
}

interface DeltaChipProps {
  delta: number | null
  /** 利润率环比以百分点展示，追加单位文案。 */
  suffix?: string
  /** 成本类指标上涨为坏消息，配色反转。 */
  invert?: boolean
}

function DeltaChip(props: DeltaChipProps) {
  const { t } = useTranslation()
  if (props.delta === null) {
    return (
      <span className='text-muted-foreground/60 text-xs tabular-nums'>—</span>
    )
  }
  let Icon = Minus
  if (props.delta > 0) {
    Icon = TrendingUp
  } else if (props.delta < 0) {
    Icon = TrendingDown
  }
  const good = props.invert ? props.delta < 0 : props.delta > 0
  let toneClass = 'text-muted-foreground'
  if (props.delta !== 0) {
    toneClass = good ? 'text-teal-600 dark:text-teal-400' : 'text-rose-500'
  }
  let text = formatChannelDelta(props.delta)
  if (props.suffix != null) {
    text = `${formatChannelMarginDelta(props.delta)} ${props.suffix}`
  }
  return (
    <span
      className={cn(
        'flex items-center gap-0.5 text-xs font-medium tabular-nums',
        toneClass
      )}
      title={t('vs previous period')}
    >
      <Icon className='size-3' aria-hidden='true' />
      {text}
    </span>
  )
}

export function ChannelStatCards(props: ChannelStatCardsProps) {
  const { t } = useTranslation()
  const current = props.current
  const previous = props.previous ?? null
  const amount = (value?: number) => formatLogQuota(value ?? 0)
  const margin = channelProfitMargin(
    current?.profit ?? 0,
    current?.revenue_quota ?? 0
  )
  const previousMargin =
    previous === null
      ? null
      : channelProfitMargin(previous.profit, previous.revenue_quota)

  const cards: {
    key: string
    title: string
    value: string
    description: string
    icon: typeof PiggyBank
    tone: 'rose' | 'teal' | 'gray'
    delta: number | null
    deltaSuffix?: string
    deltaInvert?: boolean
    details?: StatCardDetail[]
  }[] = [
    {
      key: 'revenue',
      title: t('User Revenue'),
      value: amount(current?.revenue_quota),
      description: t(
        'Total quota billed to users from consume logs; refunds net out.'
      ),
      icon: PiggyBank,
      tone: 'teal',
      delta:
        previous === null
          ? null
          : channelPeriodDelta(
              current?.revenue_quota ?? 0,
              previous.revenue_quota
            ),
      details: [
        {
          label: t('Requests'),
          value: formatNumber(current?.request_count ?? 0),
        },
        {
          label: t('Tokens'),
          value: formatNumber(current?.token_used ?? 0),
        },
        {
          label: t('Previous period'),
          value: previous === null ? '—' : amount(previous.revenue_quota),
          tone: 'muted',
        },
      ],
    },
    {
      key: 'upstream',
      title: t('Channel Received'),
      value: amount(current?.upstream_paid_quota),
      description: t(
        'Recorded channel received snapshot (receivable minus credit deduction); trial channels and models without a purchase discount count as zero.'
      ),
      icon: ArrowLeftRight,
      tone: 'rose',
      delta:
        previous === null
          ? null
          : channelPeriodDelta(
              current?.upstream_paid_quota ?? 0,
              previous.upstream_paid_quota
            ),
      deltaInvert: true,
      details: [
        {
          label: t('Previous period'),
          value: previous === null ? '—' : amount(previous.upstream_paid_quota),
          tone: 'muted',
        },
      ],
    },
    {
      key: 'profit',
      title: t('Profit'),
      value: amount(current?.profit),
      description: t('User revenue minus channel received.'),
      icon: Gauge,
      tone: (current?.profit ?? 0) < 0 ? 'rose' : 'teal',
      delta:
        previous === null
          ? null
          : channelPeriodDelta(current?.profit ?? 0, previous.profit),
      details: [
        {
          label: t('Previous period'),
          value: previous === null ? '—' : amount(previous.profit),
          tone: 'muted',
        },
      ],
    },
    {
      key: 'margin',
      title: t('Profit Margin'),
      value: formatChannelPercent(margin),
      description: t('Profit divided by user revenue.'),
      icon: Percent,
      tone: margin !== null && margin < 0 ? 'rose' : 'gray',
      delta:
        previous === null
          ? null
          : channelMarginDeltaPoints(
              current?.profit ?? 0,
              current?.revenue_quota ?? 0,
              previous.profit,
              previous.revenue_quota
            ),
      deltaSuffix: t('pp'),
      details: [
        {
          label: t('Previous period'),
          value: formatChannelPercent(previousMargin),
          tone: 'muted',
        },
      ],
    },
  ]

  return (
    <div className='bg-card overflow-hidden rounded-2xl border shadow-xs'>
      <StaggerContainer className='grid gap-3 p-4 sm:p-5 md:grid-cols-2 xl:grid-cols-4'>
        {cards.map((card) => (
          <StaggerItem
            key={card.key}
            className='bg-background/60 rounded-xl border p-3'
          >
            <StatCard
              title={card.title}
              value={card.value}
              description={card.description}
              icon={card.icon}
              tone={card.tone}
              details={card.details}
              loading={props.loading}
              action={
                <DeltaChip
                  delta={card.delta}
                  suffix={card.deltaSuffix}
                  invert={card.deltaInvert}
                />
              }
            />
          </StaggerItem>
        ))}
      </StaggerContainer>
    </div>
  )
}
