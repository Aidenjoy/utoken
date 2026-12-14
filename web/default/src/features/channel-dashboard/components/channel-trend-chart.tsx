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

import { granularityLabelKey } from '../lib/range'
import { buildChannelTrendSpec } from '../lib/trend'
import type {
  ChannelDashboardTrendPoint,
  ChannelTrendGranularity,
} from '../types'
import { DashboardChart } from './dashboard-chart'

interface ChannelTrendChartProps {
  points: ChannelDashboardTrendPoint[]
  granularity: ChannelTrendGranularity
  truncated?: boolean
  loading: boolean
}

export function ChannelTrendChart(props: ChannelTrendChartProps) {
  const { t } = useTranslation()

  const spec = useMemo(
    () =>
      buildChannelTrendSpec(
        props.points,
        {
          revenue: t('User Revenue'),
          upstream: t('Channel Received'),
          profit: t('Profit'),
        },
        formatLogQuota,
        props.granularity
      ),
    [props.points, props.granularity, t]
  )

  return (
    <PanelWrapper
      title={t('Revenue / Cost / Profit Trend')}
      description={t(
        'Trend granularity: {{granularity}}. Buckets are UTC-aligned; long ranges aggregate to weeks or months automatically.',
        { granularity: t(granularityLabelKey(props.granularity)) }
      )}
      loading={props.loading}
      empty={props.points.length === 0}
      height='h-72'
      contentClassName='p-2 sm:p-3'
    >
      <DashboardChart
        spec={spec}
        chartKey={`channel-trend-${props.granularity}-${props.points.length}`}
        height='h-72'
      />
      {props.truncated && (
        <p className='text-muted-foreground px-2 pt-1 text-xs'>
          {t('Only the most recent {{count}} trend buckets are shown.', {
            count: props.points.length,
          })}
        </p>
      )}
    </PanelWrapper>
  )
}
