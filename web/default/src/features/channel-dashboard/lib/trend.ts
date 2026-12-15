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
import type {
  ChannelDashboardTrendPoint,
  ChannelTrendGranularity,
} from '../types'

export interface ChannelTrendLabels {
  revenue: string
  upstream: string
  profit: string
}

export interface ChannelTrendValue {
  Time: string
  Series: string
  value: number
}

/** 后端按 UTC 分桶（天/周一/月首），展示必须用 UTC，否则本地时区会错移日期。 */
export function formatChannelBucket(
  bucket: number,
  granularity: ChannelTrendGranularity
): string {
  const iso = new Date(bucket * 1000).toISOString()
  if (granularity === 'month') return iso.slice(0, 7)
  return iso.slice(0, 10)
}

export function buildChannelTrendValues(
  points: ChannelDashboardTrendPoint[],
  labels: ChannelTrendLabels,
  granularity: ChannelTrendGranularity
): ChannelTrendValue[] {
  const values: ChannelTrendValue[] = []
  for (const point of points) {
    const time = formatChannelBucket(point.bucket, granularity)
    values.push(
      { Time: time, Series: labels.revenue, value: point.revenue_quota },
      { Time: time, Series: labels.upstream, value: point.upstream_paid_quota },
      { Time: time, Series: labels.profit, value: point.profit }
    )
  }
  return values
}

export function buildChannelTrendSpec(
  points: ChannelDashboardTrendPoint[],
  labels: ChannelTrendLabels,
  formatValue: (value: number) => string,
  granularity: ChannelTrendGranularity
) {
  // 悬停在数据点上走 mark tooltip，两点之间走 dimension tooltip，
  // 两者必须用同一格式化，否则后者会露出原始 quota 整数。
  const tooltipContent = [
    {
      key: (datum: Record<string, unknown>) => datum?.Series,
      value: (datum: Record<string, unknown>) =>
        formatValue(Number(datum?.value) || 0),
    },
  ]
  return {
    type: 'line' as const,
    data: [
      {
        id: 'channelDashboardTrend',
        values: buildChannelTrendValues(points, labels, granularity),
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
      mark: { content: tooltipContent },
      dimension: { content: tooltipContent },
    },
    background: { fill: 'transparent' },
    animation: true,
  }
}
