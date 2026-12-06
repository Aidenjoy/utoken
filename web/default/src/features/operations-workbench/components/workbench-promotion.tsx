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

import { PanelWrapper } from '@/features/dashboard/components/ui/panel-wrapper'
import { formatLocalCurrencyAmount } from '@/lib/currency'
import { formatLogQuota, formatNumber } from '@/lib/format'

import { formatWorkbenchPercent, workbenchUsageRate } from '../lib/metrics'
import type { WorkbenchPromotionData } from '../types'

interface WorkbenchPromotionProps {
  data?: WorkbenchPromotionData
  loading: boolean
}

function MetricRow(props: { label: string; value: string }) {
  return (
    <div className='flex items-center justify-between gap-2 py-1 text-sm'>
      <span className='text-muted-foreground'>{props.label}</span>
      <span className='font-mono text-xs tabular-nums'>{props.value}</span>
    </div>
  )
}

export function WorkbenchPromotion(props: WorkbenchPromotionProps) {
  const { t } = useTranslation()
  const subscription = props.data?.subscription
  const coupons = props.data?.coupons
  const invites = props.data?.invites
  const checkins = props.data?.checkins

  const statusLabels: Record<string, string> = {
    active: t('Active'),
    expired: t('Expired'),
    used_up: t('Used Up'),
    revoked: t('Revoked'),
  }

  return (
    <div className='grid gap-3 lg:grid-cols-2'>
      <PanelWrapper
        title={t('Subscription Sales')}
        description={t(
          'Successful subscription orders in range; balance payments are wallet spend, not new cash.'
        )}
        loading={props.loading}
        height='h-40'
        contentClassName='p-3 sm:p-4'
      >
        <div className='divide-border divide-y'>
          <MetricRow
            label={t('Orders')}
            value={formatNumber(subscription?.order_count ?? 0)}
          />
          <MetricRow
            label={t('Paid Amount')}
            value={formatLocalCurrencyAmount(subscription?.paid_money ?? 0)}
          />
          <MetricRow
            label={t('Online Payments')}
            value={`${formatNumber(subscription?.online_order_count ?? 0)} · ${formatLocalCurrencyAmount(subscription?.online_money ?? 0)}`}
          />
          <MetricRow
            label={t('Balance Payments')}
            value={`${formatNumber(subscription?.balance_order_count ?? 0)} · ${formatLocalCurrencyAmount(subscription?.balance_money ?? 0)}`}
          />
          <MetricRow
            label={t('Active Subscriptions')}
            value={formatNumber(subscription?.active_subscriptions ?? 0)}
          />
        </div>
        <p className='text-muted-foreground pt-2 text-xs'>
          {t('Active subscriptions are a current snapshot, not range-bound.')}
        </p>
      </PanelWrapper>

      <PanelWrapper
        title={t('Coupon Campaigns')}
        description={t(
          'Newly issued coupons in range plus a current status snapshot; redemption rate shows campaign effectiveness.'
        )}
        loading={props.loading}
        height='h-40'
        contentClassName='p-3 sm:p-4'
      >
        <div className='divide-border divide-y'>
          <MetricRow
            label={t('Issued Coupons')}
            value={formatNumber(coupons?.issued_count ?? 0)}
          />
          <MetricRow
            label={t('Issued Amount')}
            value={formatLogQuota(coupons?.issued_amount ?? 0)}
          />
        </div>
        <div className='mt-2 space-y-1'>
          {(coupons?.by_status ?? []).map((row) => (
            <div
              key={row.status}
              className='flex items-center justify-between gap-2 text-xs'
            >
              <span className='w-20 shrink-0'>
                {statusLabels[row.status] ?? row.status}
              </span>
              <span className='text-muted-foreground font-mono tabular-nums'>
                {formatNumber(row.count)}
              </span>
              <span className='font-mono tabular-nums'>
                {formatLogQuota(row.amount_used)} /{' '}
                {formatLogQuota(row.amount_total)}
              </span>
              <span className='text-muted-foreground w-14 shrink-0 text-right font-mono tabular-nums'>
                {formatWorkbenchPercent(
                  workbenchUsageRate(row.amount_used, row.amount_total)
                )}
              </span>
            </div>
          ))}
        </div>
      </PanelWrapper>

      <PanelWrapper
        title={t('Invite Growth')}
        description={t('Registrations attributed to an inviter in range.')}
        loading={props.loading}
        height='h-28'
        contentClassName='p-3 sm:p-4'
      >
        <div className='divide-border divide-y'>
          <MetricRow
            label={t('Invited Registrations')}
            value={formatNumber(invites?.invited_registrations ?? 0)}
          />
          <MetricRow
            label={t('Active Inviters')}
            value={formatNumber(invites?.active_inviters ?? 0)}
          />
          <MetricRow
            label={t('Invite Code Uses')}
            value={formatNumber(invites?.invite_code_uses ?? 0)}
          />
        </div>
      </PanelWrapper>

      <PanelWrapper
        title={t('Check-in Activity')}
        description={t(
          'Check-ins grant test quota, so they drive engagement rather than revenue.'
        )}
        loading={props.loading}
        height='h-28'
        contentClassName='p-3 sm:p-4'
      >
        <div className='divide-border divide-y'>
          <MetricRow
            label={t('Check-ins')}
            value={formatNumber(checkins?.count ?? 0)}
          />
          <MetricRow
            label={t('Check-in Users')}
            value={formatNumber(checkins?.users ?? 0)}
          />
          <MetricRow
            label={t('Quota Awarded')}
            value={formatLogQuota(checkins?.quota_awarded ?? 0)}
          />
        </div>
      </PanelWrapper>
    </div>
  )
}
