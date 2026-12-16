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
  Activity,
  AlertCircle,
  FlaskConical,
  TicketPercent,
  WalletCards,
  type LucideIcon,
} from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { formatQuota, formatTimestampToDate } from '@/lib/format'
import { cn } from '@/lib/utils'

import { useWalletFundingSummary } from '../hooks/use-wallet-funding-summary'
import { fundingRemainingPercent } from '../lib/funding'
import type { UserWalletData, WalletFundingSummary } from '../types'

interface WalletStatsCardProps {
  user: UserWalletData | null
  loading?: boolean
}

interface FundingAccent {
  icon: string
  iconBox: string
  value: string
  bar: string
}

const RECHARGE_ACCENT: FundingAccent = {
  icon: 'text-success',
  iconBox: 'border-success/30 bg-success/10',
  value: 'text-success',
  bar: 'bg-success',
}

const TEST_ACCENT: FundingAccent = {
  icon: 'text-warning',
  iconBox: 'border-warning/30 bg-warning/10',
  value: 'text-warning',
  bar: 'bg-warning',
}

const COUPON_ACCENT: FundingAccent = {
  icon: 'text-chart-4',
  iconBox: 'border-chart-4/30 bg-chart-4/10',
  value: 'text-chart-4',
  bar: 'bg-chart-4',
}

interface FundingStat {
  label: string
  value: string
  hint?: string
  emphasized?: boolean
}

interface FundingRowProps {
  icon: LucideIcon
  title: string
  subtitle: string
  accent: FundingAccent
  stats: FundingStat[]
  granted: number
  remaining: number
  meterLabel: string
  extra?: ReactNode
}

function FundingRow(props: FundingRowProps) {
  const percent = fundingRemainingPercent(props.granted, props.remaining)
  return (
    <div className='px-3 py-3 sm:px-5 sm:py-4'>
      <div className='flex flex-col gap-3 lg:flex-row lg:items-center lg:gap-6'>
        <div className='flex min-w-0 flex-col gap-1.5 lg:w-64 lg:shrink-0'>
          <div className='flex min-w-0 items-center gap-2.5'>
            <span
              className={cn(
                'flex size-8 shrink-0 items-center justify-center rounded-lg border',
                props.accent.iconBox
              )}
            >
              <props.icon className={cn('size-4', props.accent.icon)} />
            </span>
            <div className='min-w-0 flex-1'>
              <div className='truncate text-sm font-semibold'>
                {props.title}
              </div>
              <div className='text-muted-foreground text-xs'>
                {props.subtitle}
              </div>
            </div>
          </div>
          {props.extra}
        </div>

        <div className='grid flex-1 grid-cols-2 gap-x-4 gap-y-3 sm:grid-cols-4'>
          {props.stats.map((stat) => (
            <div key={stat.label} className='min-w-0'>
              <div className='text-muted-foreground truncate text-xs font-medium tracking-wider uppercase'>
                {stat.label}
              </div>
              <div
                className={cn(
                  'mt-1 font-mono text-base font-bold tracking-tight break-all tabular-nums sm:text-xl',
                  stat.emphasized ? props.accent.value : 'text-foreground'
                )}
              >
                {stat.value}
              </div>
              {stat.hint ? (
                <div className='text-muted-foreground/70 mt-0.5 hidden text-xs md:block'>
                  {stat.hint}
                </div>
              ) : null}
            </div>
          ))}
        </div>
      </div>

      <div
        className='bg-muted mt-3 h-1.5 w-full overflow-hidden rounded-full'
        role='progressbar'
        aria-label={props.meterLabel}
        aria-valuenow={percent}
        aria-valuemin={0}
        aria-valuemax={100}
      >
        <div
          className={cn('h-full rounded-full transition-all', props.accent.bar)}
          style={{ width: `${percent}%` }}
        />
      </div>
    </div>
  )
}

function WalletStatsSkeleton() {
  return (
    <div className='divide-border/60 divide-y overflow-hidden rounded-lg border'>
      {['recharge', 'test', 'coupon'].map((row) => (
        <div key={row} className='px-3 py-3 sm:px-5 sm:py-4'>
          <div className='flex flex-col gap-3 lg:flex-row lg:items-center lg:gap-6'>
            <div className='flex items-center gap-2.5 lg:w-64'>
              <Skeleton className='size-8 rounded-lg' />
              <div className='space-y-1.5'>
                <Skeleton className='h-3.5 w-24' />
                <Skeleton className='h-3 w-32' />
              </div>
            </div>
            <div className='grid flex-1 grid-cols-2 gap-x-4 gap-y-3 sm:grid-cols-4'>
              {['granted', 'used', 'remaining', 'requests'].map((cell) => (
                <div key={cell} className='space-y-1.5'>
                  <Skeleton className='h-3 w-16' />
                  <Skeleton className='h-6 w-24' />
                </div>
              ))}
            </div>
          </div>
          <Skeleton className='mt-3 h-1.5 w-full rounded-full' />
        </div>
      ))}
    </div>
  )
}

function buildRows(
  summary: WalletFundingSummary,
  t: (key: string, options?: Record<string, unknown>) => string
): FundingRowProps[] {
  const requestsHint = t('Counted from consumption logs')
  const rows: FundingRowProps[] = [
    {
      icon: WalletCards,
      title: t('Recharged Balance'),
      subtitle: t('Online, offline and redemption code top-ups'),
      accent: RECHARGE_ACCENT,
      granted: summary.recharge.granted,
      remaining: summary.recharge.remaining,
      meterLabel: t('Recharged Balance'),
      stats: [
        {
          label: t('Total credited'),
          value: formatQuota(summary.recharge.granted),
          hint: t('Refunds of {{value}} deducted', {
            value: formatQuota(summary.recharge.refund_quota),
          }),
        },
        {
          label: t('Consumed'),
          value: formatQuota(summary.recharge.used),
          hint: t('Charged after trial quota runs out'),
        },
        {
          label: t('Remaining'),
          value: formatQuota(summary.recharge.remaining),
          emphasized: true,
        },
        {
          label: t('Requests'),
          value: summary.recharge.requests.toLocaleString(),
          hint: requestsHint,
        },
      ],
    },
    {
      icon: FlaskConical,
      title: t('Trial Quota'),
      subtitle: t('Granted by an administrator'),
      accent: TEST_ACCENT,
      granted: summary.test.granted,
      remaining: summary.test.remaining,
      meterLabel: t('Trial Quota'),
      stats: [
        {
          label: t('Total credited'),
          value: formatQuota(summary.test.granted),
          hint: t('{{count}} adjustments', {
            count: summary.test.adjust_count,
          }),
        },
        {
          label: t('Consumed'),
          value: formatQuota(summary.test.used),
          hint: t('Spent before recharged balance'),
        },
        {
          label: t('Remaining'),
          value: formatQuota(summary.test.remaining),
          emphasized: true,
        },
        {
          label: t('Requests'),
          value: summary.test.requests.toLocaleString(),
          hint: requestsHint,
        },
      ],
    },
    {
      icon: TicketPercent,
      title: t('Coupons'),
      subtitle:
        summary.coupon.total_count === 0
          ? t('No coupons yet')
          : t('Deducted before your wallet balance'),
      accent: COUPON_ACCENT,
      granted: summary.coupon.granted,
      remaining: summary.coupon.remaining,
      meterLabel: t('Coupons'),
      stats: [
        {
          label: t('Total credited'),
          value: formatQuota(summary.coupon.granted),
          hint: t('{{count}} coupons issued', {
            count: summary.coupon.total_count,
          }),
        },
        {
          label: t('Consumed'),
          value: formatQuota(summary.coupon.used),
          hint: t('Voided {{value}}', {
            value: formatQuota(
              summary.coupon.expired_quota + summary.coupon.revoked_quota
            ),
          }),
        },
        {
          label: t('Remaining'),
          value: formatQuota(summary.coupon.remaining),
          emphasized: true,
        },
        {
          label: t('Requests'),
          value: summary.coupon.requests.toLocaleString(),
          hint: requestsHint,
        },
      ],
    },
  ]

  if (summary.coupon.usable_count > 0) {
    rows[2].extra = (
      <Tooltip>
        <TooltipTrigger
          render={
            <span className='border-chart-4/30 bg-chart-4/10 text-chart-4 w-fit shrink-0 rounded-md border px-2 py-1 text-xs font-medium'>
              {summary.coupon.next_expires_at > 0
                ? t('Expires {{date}}', {
                    date: formatTimestampToDate(summary.coupon.next_expires_at),
                  })
                : t('{{count}} active', { count: summary.coupon.usable_count })}
            </span>
          }
        />
        <TooltipContent>
          {t('{{count}} usable coupons, valid until {{date}}', {
            count: summary.coupon.usable_count,
            date:
              summary.coupon.next_expires_at > 0
                ? formatTimestampToDate(summary.coupon.next_expires_at)
                : t('No expiry'),
          })}
        </TooltipContent>
      </Tooltip>
    )
  }
  return rows
}

/**
 * Wallet funding overview: three structurally identical rows for real
 * top-ups, administrator trial quota and coupons, plus a reconciliation
 * footer. Trial quota is spent first, so the two wallet rows are derived
 * from lifetime usage rather than per-request funding records.
 */
export function WalletStatsCard(props: WalletStatsCardProps) {
  const { t } = useTranslation()
  const {
    data: summary,
    isLoading: summaryLoading,
    isError,
    refetch,
    isFetching,
  } = useWalletFundingSummary(!props.loading)

  if (props.loading || summaryLoading) return <WalletStatsSkeleton />

  if (isError || !summary) {
    return (
      <div className='flex flex-wrap items-center justify-between gap-3 rounded-lg border px-4 py-4'>
        <div className='flex items-center gap-2.5'>
          <AlertCircle className='text-destructive size-4 shrink-0' />
          <span className='text-muted-foreground text-sm'>
            {t('Failed to load wallet summary')}
          </span>
        </div>
        <Button
          variant='outline'
          size='sm'
          disabled={isFetching}
          onClick={() => void refetch()}
        >
          {t('Retry')}
        </Button>
      </div>
    )
  }

  const rows = buildRows(summary, t)
  const otherDelta = summary.other_delta
  const footerStats = [
    {
      label: t('Current Balance'),
      value: formatQuota(summary.wallet_balance),
      hint: t('Remaining quota'),
    },
    {
      label: t('Other changes'),
      value: `${otherDelta > 0 ? '+' : ''}${formatQuota(otherDelta)}`,
      hint: t('Transfers, subscription purchases and legacy adjustments'),
      tooltip: t(
        'Balance movements not tied to a top-up or trial grant, such as transfers between wallets and subscription purchases. Recharged + trial remaining + this value equals your balance.'
      ),
    },
    {
      label: t('API Requests'),
      value: summary.request_count.toLocaleString(),
      hint: t('Total requests made'),
    },
    {
      label: t('Subscription Requests'),
      value: summary.subscription_request_count.toLocaleString(),
      hint: t('Included in total API requests'),
    },
  ]

  return (
    <div className='overflow-hidden rounded-lg border'>
      <div className='divide-border/60 divide-y'>
        {rows.map((row) => (
          <FundingRow key={row.title} {...row} />
        ))}
      </div>

      <div className='bg-muted/30 border-border/60 grid grid-cols-2 gap-x-4 gap-y-3 border-t px-3 py-3 sm:grid-cols-4 sm:px-5'>
        {footerStats.map((stat) => (
          <div key={stat.label} className='min-w-0'>
            {stat.tooltip ? (
              <Tooltip>
                <TooltipTrigger
                  render={
                    <div className='text-muted-foreground w-fit cursor-help text-xs font-medium tracking-wider uppercase underline decoration-dotted underline-offset-4'>
                      {stat.label}
                    </div>
                  }
                />
                <TooltipContent>
                  <div className='max-w-[320px] text-xs'>{stat.tooltip}</div>
                </TooltipContent>
              </Tooltip>
            ) : (
              <div className='text-muted-foreground text-xs font-medium tracking-wider uppercase'>
                {stat.label}
              </div>
            )}
            <div className='text-foreground mt-1 font-mono text-sm font-semibold tabular-nums'>
              {stat.value}
            </div>
            <div className='text-muted-foreground/70 hidden text-xs md:block'>
              {stat.hint}
            </div>
          </div>
        ))}
      </div>

      <div className='text-muted-foreground/70 border-border/60 flex items-center gap-2 border-t px-3 py-2 text-xs sm:px-5'>
        <Activity className='size-3.5 shrink-0' />
        <span>
          {t(
            'Coupons are deducted first, then trial quota, then recharged balance. Per-row request counts come from consumption logs.'
          )}
        </span>
      </div>
    </div>
  )
}
