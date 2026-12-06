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
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { PanelWrapper } from '@/features/dashboard/components/ui/panel-wrapper'
import { formatLogQuota } from '@/lib/format'

import { buildWorkbenchTrendSpec } from '../lib/trend'
import type { WorkbenchDailyPoint } from '../types'
import { WorkbenchChart } from './workbench-chart'

interface WorkbenchTrendChartProps {
  points: WorkbenchDailyPoint[]
  truncated?: boolean
  loading: boolean
}

export function WorkbenchTrendChart(props: WorkbenchTrendChartProps) {
  const { t } = useTranslation()

  const spec = useMemo(
    () =>
      buildWorkbenchTrendSpec(
        props.points,
        {
          wallet: t('Wallet Consumption'),
          orgPool: t('Enterprise Pool Consumption'),
          coupon: t('Coupon Consumption'),
          subscription: t('Subscription Consumption'),
          upstream: t('Upstream Cost'),
          profit: t('Profit'),
        },
        formatLogQuota
      ),
    [props.points, t]
  )

  return (
    <PanelWrapper
      title={t('Daily Trend')}
      description={t(
        'Daily profit uses wallet plus enterprise pool consumption minus upstream cost; the profit card uses cash-only consumption.'
      )}
      loading={props.loading}
      empty={props.points.length === 0}
      height='h-72'
      contentClassName='p-2 sm:p-3'
    >
      <WorkbenchChart
        spec={spec}
        chartKey={`trend-${props.points.length}`}
        height='h-72'
      />
      {props.truncated && (
        <p className='text-muted-foreground px-2 pt-1 text-xs'>
          {t('Only the most recent {{count}} days are shown.', {
            count: props.points.length,
          })}
        </p>
      )}
    </PanelWrapper>
  )
}
