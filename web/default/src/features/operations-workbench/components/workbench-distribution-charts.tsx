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

import {
  buildWorkbenchGroupSpec,
  buildWorkbenchHourlySpec,
} from '../lib/distribution'
import type { WorkbenchGroupPoint, WorkbenchHourlyPoint } from '../types'
import { WorkbenchChart } from './workbench-chart'

interface WorkbenchDistributionChartsProps {
  hourly: WorkbenchHourlyPoint[]
  group: WorkbenchGroupPoint[]
  loading: boolean
}

export function WorkbenchDistributionCharts(
  props: WorkbenchDistributionChartsProps
) {
  const { t } = useTranslation()

  const hourlySpec = useMemo(
    () =>
      buildWorkbenchHourlySpec(
        props.hourly,
        { quota: t('Consumption'), requests: t('Requests') },
        formatLogQuota
      ),
    [props.hourly, t]
  )
  const groupSpec = useMemo(
    () => buildWorkbenchGroupSpec(props.group, formatLogQuota),
    [props.group]
  )

  return (
    <div className='grid gap-3 lg:grid-cols-2'>
      <PanelWrapper
        title={t('Hourly Distribution')}
        description={t('UTC hours 0-23; quota includes enterprise pool spend.')}
        loading={props.loading}
        empty={props.hourly.length === 0}
        height='h-64'
        contentClassName='p-2 sm:p-3'
      >
        <WorkbenchChart
          spec={hourlySpec}
          chartKey={`hourly-${props.hourly.length}`}
          height='h-64'
        />
      </PanelWrapper>
      <PanelWrapper
        title={t('Group Distribution')}
        description={t('Consumption share by user group.')}
        loading={props.loading}
        empty={props.group.length === 0}
        height='h-64'
        contentClassName='p-2 sm:p-3'
      >
        <WorkbenchChart
          spec={groupSpec}
          chartKey={`group-${props.group.length}`}
          height='h-64'
        />
      </PanelWrapper>
    </div>
  )
}
