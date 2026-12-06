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
import type { WorkbenchDailyPoint } from '../types'

export interface WorkbenchTrendLabels {
  wallet: string
  orgPool: string
  coupon: string
  subscription: string
  upstream: string
  profit: string
}

export interface WorkbenchTrendValue {
  Time: string
  Series: string
  value: number
}

/** 后端按 UTC 午夜分桶，展示也必须用 UTC，否则本地时区会把日期错移一天。 */
export function formatWorkbenchDay(day: number): string {
  return new Date(day * 1000).toISOString().slice(0, 10)
}

export function buildWorkbenchTrendValues(
  points: WorkbenchDailyPoint[],
  labels: WorkbenchTrendLabels
): WorkbenchTrendValue[] {
  const values: WorkbenchTrendValue[] = []
  for (const point of points) {
    const time = formatWorkbenchDay(point.day)
    values.push(
      { Time: time, Series: labels.wallet, value: point.wallet_consume },
      { Time: time, Series: labels.orgPool, value: point.org_pool_consume },
      { Time: time, Series: labels.coupon, value: point.coupon_consume },
      {
        Time: time,
        Series: labels.subscription,
        value: point.subscription_consume,
      },
      { Time: time, Series: labels.upstream, value: point.upstream_cost },
      { Time: time, Series: labels.profit, value: point.profit }
    )
  }
  return values
}

export function buildWorkbenchTrendSpec(
  points: WorkbenchDailyPoint[],
  labels: WorkbenchTrendLabels,
  formatValue: (value: number) => string
) {
  return {
    type: 'line' as const,
    data: [
      {
        id: 'workbenchTrend',
        values: buildWorkbenchTrendValues(points, labels),
      },
    ],
    xField: 'Time',
    yField: 'value',
    seriesField: 'Series',
    legends: { visible: true, orient: 'bottom' },
    axes: [
      { orient: 'bottom', type: 'band' },
      {
        orient: 'left',
        type: 'linear',
        label: { formatMethod: (value: number) => formatValue(value) },
      },
    ],
    tooltip: {
      mark: {
        content: [
          {
            key: (datum: Record<string, unknown>) => datum?.Series,
            value: (datum: Record<string, unknown>) =>
              formatValue(Number(datum?.value) || 0),
          },
        ],
      },
    },
    background: { fill: 'transparent' },
    animation: true,
  }
}
