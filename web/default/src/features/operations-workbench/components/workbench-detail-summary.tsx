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

import { formatLogQuota, formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import { formatWorkbenchPercent, workbenchGrossMargin } from '../lib/metrics'
import type { WorkbenchDetailData } from '../types'

interface SummaryItem {
  label: string
  value: string
  tone?: 'rose' | 'teal'
}

export function WorkbenchDetailSummary(props: { data: WorkbenchDetailData }) {
  const { t } = useTranslation()
  const summary = props.data.summary
  const items: SummaryItem[] = []

  if (props.data.kind === 'user') {
    const user = props.data.user_summary
    const revenue = (user?.cash_consume ?? 0) + summary.org_pool_consume
    items.push(
      {
        label: t('Total Consumption'),
        value: formatLogQuota(user?.total_consume ?? 0),
      },
      {
        label: t('Personal Wallet'),
        value: formatLogQuota(summary.wallet_consume),
      },
      {
        label: t('Enterprise Pool Consumption'),
        value: formatLogQuota(summary.org_pool_consume),
      },
      {
        label: t('Test Consumption'),
        value: formatLogQuota(user?.test_consume ?? 0),
      },
      {
        label: t('Cash Consumption'),
        value: formatLogQuota(user?.cash_consume ?? 0),
      },
      {
        label: t('Coupon Consumption'),
        value: formatLogQuota(summary.coupon_consume),
      },
      {
        label: t('Subscription Consumption'),
        value: formatLogQuota(summary.subscription_consume),
      },
      {
        label: t('Upstream Cost'),
        value: formatLogQuota(summary.upstream_cost),
        tone: 'rose',
      },
      {
        label: t('Profit'),
        value: formatLogQuota(summary.profit),
        tone: summary.profit < 0 ? 'rose' : 'teal',
      },
      {
        label: t('Gross Margin'),
        value: formatWorkbenchPercent(
          workbenchGrossMargin(summary.profit, revenue)
        ),
      },
      {
        label: t('Requests'),
        value: formatNumber(summary.request_count),
      }
    )
  } else if (props.data.kind === 'org') {
    items.push(
      {
        label: t('Enterprise Recharge'),
        value: formatLogQuota(summary.pool_recharge),
      },
      {
        label: t('Enterprise Pool Consumption'),
        value: formatLogQuota(summary.org_pool_consume),
      },
      {
        label: t('Upstream Cost'),
        value: formatLogQuota(summary.upstream_cost),
        tone: 'rose',
      },
      {
        label: t('Profit'),
        value: formatLogQuota(summary.profit),
        tone: summary.profit < 0 ? 'rose' : 'teal',
      },
      {
        label: t('Gross Margin'),
        value: formatWorkbenchPercent(
          workbenchGrossMargin(summary.profit, summary.org_pool_consume)
        ),
      },
      { label: t('Requests'), value: formatNumber(summary.request_count) },
      {
        label: t('Active Members'),
        value: formatNumber(summary.active_members),
      }
    )
  } else {
    const revenue = summary.wallet_consume + summary.org_pool_consume
    items.push(
      { label: t('Revenue'), value: formatLogQuota(revenue) },
      {
        label: t('Personal Wallet'),
        value: formatLogQuota(summary.wallet_consume),
      },
      {
        label: t('Enterprise Pool Consumption'),
        value: formatLogQuota(summary.org_pool_consume),
      },
      {
        label: t('Coupon Consumption'),
        value: formatLogQuota(summary.coupon_consume),
      },
      {
        label: t('Subscription Consumption'),
        value: formatLogQuota(summary.subscription_consume),
      },
      {
        label: t('Upstream Cost'),
        value: formatLogQuota(summary.upstream_cost),
        tone: 'rose',
      },
      {
        label: t('Profit'),
        value: formatLogQuota(summary.profit),
        tone: summary.profit < 0 ? 'rose' : 'teal',
      },
      {
        label: t('Gross Margin'),
        value: formatWorkbenchPercent(
          workbenchGrossMargin(summary.profit, revenue)
        ),
      },
      { label: t('Requests'), value: formatNumber(summary.request_count) },
      { label: t('Tokens'), value: formatNumber(summary.token_used) },
      { label: t('Cache Hits'), value: formatNumber(summary.cache_hits) },
      {
        label: t('Cache Saved Quota'),
        value: formatLogQuota(summary.cache_saved_quota),
      }
    )
  }

  return (
    <div className='grid grid-cols-2 gap-2 sm:grid-cols-3'>
      {items.map((item) => (
        <div key={item.label} className='bg-muted/30 rounded-md px-2.5 py-1.5'>
          <p className='text-muted-foreground text-[11px]'>{item.label}</p>
          <p
            className={cn(
              'font-mono text-sm tabular-nums',
              item.tone === 'rose' && 'text-rose-500',
              item.tone === 'teal' && 'text-teal-600'
            )}
          >
            {item.value}
          </p>
        </div>
      ))}
    </div>
  )
}
