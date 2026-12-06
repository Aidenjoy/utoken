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
import type { WorkbenchGroupPoint, WorkbenchHourlyPoint } from '../types'

export interface WorkbenchHourlyValue {
  Hour: string
  Quota: number
  Requests: number
}

export interface WorkbenchDistributionLabels {
  quota: string
  requests: string
}

/** 后端按 UTC 小时分桶且只返回有数据的小时；展示必须补齐 0-23，否则时段会被错移。 */
export function buildWorkbenchHourlyValues(
  points: WorkbenchHourlyPoint[]
): WorkbenchHourlyValue[] {
  const byHour = new Map<number, WorkbenchHourlyPoint>()
  for (const point of points) {
    byHour.set(point.hour, point)
  }
  return Array.from({ length: 24 }, (_, hour) => {
    const point = byHour.get(hour)
    return {
      Hour: String(hour).padStart(2, '0'),
      Quota: point?.quota ?? 0,
      Requests: point?.request_count ?? 0,
    }
  })
}

export function buildWorkbenchHourlySpec(
  points: WorkbenchHourlyPoint[],
  labels: WorkbenchDistributionLabels,
  formatValue: (value: number) => string
) {
  return {
    type: 'bar' as const,
    data: [
      { id: 'workbenchHourly', values: buildWorkbenchHourlyValues(points) },
    ],
    xField: 'Hour',
    yField: 'Quota',
    legends: { visible: false },
    axes: [
      { orient: 'bottom', type: 'band' },
      {
        orient: 'left',
        type: 'linear',
        label: { formatMethod: (value: number) => formatValue(value) },
      },
    ],
    tooltip: {
      dimension: {
        content: [
          {
            key: () => labels.quota,
            value: (datum: Record<string, unknown>) =>
              formatValue(Number(datum?.Quota) || 0),
          },
          {
            key: () => labels.requests,
            value: (datum: Record<string, unknown>) =>
              String(Number(datum?.Requests) || 0),
          },
        ],
      },
    },
    background: { fill: 'transparent' },
    animation: true,
  }
}

export function buildWorkbenchGroupSpec(
  points: WorkbenchGroupPoint[],
  formatValue: (value: number) => string
) {
  return {
    type: 'pie' as const,
    data: [
      {
        id: 'workbenchGroup',
        values: points.map((point) => ({
          type: point.use_group || '-',
          value: point.quota,
        })),
      },
    ],
    outerRadius: 0.8,
    innerRadius: 0.5,
    padAngle: 0.6,
    valueField: 'value',
    categoryField: 'type',
    legends: { visible: true, orient: 'bottom' },
    label: { visible: false },
    tooltip: {
      mark: {
        content: [
          {
            key: (datum: Record<string, unknown>) => datum?.type,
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
