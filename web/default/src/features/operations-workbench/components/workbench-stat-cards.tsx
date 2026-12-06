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
  ArrowUpRight,
  Building2,
  FlaskConical,
  Gauge,
  PiggyBank,
  TrendingDown,
  Users,
  Wallet,
  Zap,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { StaggerContainer, StaggerItem } from '@/components/page-transition'
import { Button } from '@/components/ui/button'
import {
  StatCard,
  type StatCardDetail,
} from '@/features/dashboard/components/ui/stat-card'
import { formatLogQuota, formatNumber } from '@/lib/format'

import {
  formatWorkbenchPercent,
  workbenchArpu,
  workbenchGrossMargin,
} from '../lib/metrics'
import type { WorkbenchTab, WorkbenchTotals } from '../types'

interface WorkbenchStatCardsProps {
  totals?: WorkbenchTotals
  loading: boolean
  onNavigate: (tab: WorkbenchTab) => void
}

interface WorkbenchCard {
  key: string
  title: string
  value: string
  description: string
  icon: typeof Wallet
  tone: 'rose' | 'teal' | 'gray'
  tab: WorkbenchTab
  details?: StatCardDetail[]
}

export function WorkbenchStatCards(props: WorkbenchStatCardsProps) {
  const { t } = useTranslation()
  const totals = props.totals
  const value = (amount?: number) => formatLogQuota(amount ?? 0)
  const margin = workbenchGrossMargin(
    totals?.profit ?? 0,
    totals?.total_revenue ?? 0
  )
  const arpu = workbenchArpu(
    totals?.cash_consume ?? 0,
    totals?.active_users ?? 0
  )

  const cards: WorkbenchCard[] = [
    {
      key: 'total-revenue',
      title: t('Total Revenue'),
      value: value(totals?.total_revenue),
      description: t(
        'Personal cash consumption plus enterprise pool spend. Coupons and subscription points are never revenue.'
      ),
      icon: PiggyBank,
      tone: 'teal',
      tab: 'users',
      details: [
        { label: t('Cash Consumption'), value: value(totals?.cash_consume) },
        {
          label: t('Enterprise Pool Consumption'),
          value: value(totals?.org_pool_consume),
        },
      ],
    },
    {
      key: 'cash-recharge',
      title: t('Cash Recharge'),
      value: value(totals?.cash_recharge),
      description: t(
        'Online payments plus offline marked top-ups and redemption codes, minus offline refunds.'
      ),
      icon: Wallet,
      tone: 'teal',
      tab: 'promotion',
      details: [
        { label: t('Online Recharge'), value: value(totals?.online_recharge) },
        {
          label: t('Offline Recharge'),
          value: value(totals?.offline_recharge),
        },
        {
          label: t('Redemption Recharge'),
          value: value(totals?.redemption_recharge),
        },
        {
          label: t('Offline Refund'),
          value: value(totals?.offline_refund),
          tone: 'destructive',
        },
      ],
    },
    {
      key: 'test-recharge',
      title: t('Test Recharge'),
      value: value(totals?.test_recharge),
      description: t('Net unmarked admin quota adjustments, not real money.'),
      icon: FlaskConical,
      tone: 'gray',
      tab: 'users',
    },
    {
      key: 'consumption',
      title: t('Wallet Consumption'),
      value: value(totals?.wallet_consume),
      description: t(
        'Wallet spend is imputed test-first; coupons and subscription points stay separate.'
      ),
      icon: TrendingDown,
      tone: 'gray',
      tab: 'users',
      details: [
        { label: t('Test Consumption'), value: value(totals?.test_consume) },
        { label: t('Cash Consumption'), value: value(totals?.cash_consume) },
        {
          label: t('Coupon Consumption'),
          value: value(totals?.coupon_consume),
        },
        {
          label: t('Subscription Consumption'),
          value: value(totals?.subscription_consume),
        },
      ],
    },
    {
      key: 'org-pool',
      title: t('Enterprise Pool Consumption'),
      value: value(totals?.org_pool_consume),
      description: t(
        'Only pool-paid spend counts here; member requests falling back to personal wallets stay personal.'
      ),
      icon: Building2,
      tone: 'teal',
      tab: 'orgs',
      details: [
        {
          label: t('Enterprise Recharge'),
          value: value(totals?.org_recharge),
        },
        {
          label: t('Enterprise Requests'),
          value: formatNumber(totals?.org_request_count ?? 0),
        },
      ],
    },
    {
      key: 'upstream-cost',
      title: t('Upstream Cost'),
      value: value(totals?.upstream_cost),
      description: t(
        'All upstream spend, including enterprise pool usage; only models with a purchase discount carry cost.'
      ),
      icon: ArrowLeftRight,
      tone: 'rose',
      tab: 'channels',
    },
    {
      key: 'profit',
      title: t('Profit'),
      value: value(totals?.profit),
      description: t(
        'Personal cash plus enterprise pool consumption, minus all upstream cost.'
      ),
      icon: Gauge,
      tone: (totals?.profit ?? 0) < 0 ? 'rose' : 'teal',
      tab: 'models',
      details: [
        {
          label: t('Gross Margin'),
          value: formatWorkbenchPercent(margin),
        },
        { label: t('ARPU'), value: arpu === null ? '-' : value(arpu) },
      ],
    },
    {
      key: 'cache-saved',
      title: t('Cache Saved Quota'),
      value: value(totals?.cache_saved_quota),
      description: t(
        'Quota that response-cache hits would have spent upstream.'
      ),
      icon: Zap,
      tone: 'gray',
      tab: 'models',
      details: [
        {
          label: t('Cache Hits'),
          value: formatNumber(totals?.cache_hits ?? 0),
        },
      ],
    },
    {
      key: 'users',
      title: t('Active Users'),
      value: formatNumber(totals?.active_users ?? 0),
      description: t('Users with consumption in the selected range.'),
      icon: Users,
      tone: 'gray',
      tab: 'promotion',
      details: [
        { label: t('New Users'), value: formatNumber(totals?.new_users ?? 0) },
        {
          label: t('Paying Users'),
          value: formatNumber(totals?.paying_users ?? 0),
        },
      ],
    },
  ]

  return (
    <div className='bg-card overflow-hidden rounded-2xl border shadow-xs'>
      <StaggerContainer className='grid gap-3 p-4 sm:p-5 md:grid-cols-2 xl:grid-cols-3'>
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
                <Button
                  variant='ghost'
                  size='icon-xs'
                  aria-label={t('View details')}
                  title={t('View details')}
                  onClick={() => props.onNavigate(card.tab)}
                >
                  <ArrowUpRight aria-hidden='true' />
                </Button>
              }
            />
          </StaggerItem>
        ))}
      </StaggerContainer>
    </div>
  )
}
