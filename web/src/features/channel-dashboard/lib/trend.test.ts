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
import assert from 'node:assert/strict'
import { test } from 'node:test'

import type { ChannelDashboardTrendPoint } from '../types'
import {
  buildChannelTrendSpec,
  buildChannelTrendValues,
  formatChannelBucket,
} from './trend'

const labels = {
  revenue: 'Revenue',
  upstream: 'Upstream Cost',
  profit: 'Profit',
}

const points: ChannelDashboardTrendPoint[] = [
  {
    // 2026-12-01 00:00 UTC
    bucket: 1796083200,
    revenue_quota: 1000,
    upstream_paid_quota: 400,
    profit: 600,
    request_count: 10,
    token_used: 100,
  },
]

test('bucket labels are formatted in UTC at the bucket precision', () => {
  assert.equal(formatChannelBucket(points[0].bucket, 'day'), '2026-12-01')
  assert.equal(formatChannelBucket(points[0].bucket, 'week'), '2026-12-01')
  assert.equal(formatChannelBucket(points[0].bucket, 'month'), '2026-12')
})

test('trend values carry exactly the three money series per point', () => {
  const values = buildChannelTrendValues(points, labels, 'day')
  assert.deepEqual(values, [
    { Time: '2026-12-01', Series: 'Revenue', value: 1000 },
    { Time: '2026-12-01', Series: 'Upstream Cost', value: 400 },
    { Time: '2026-12-01', Series: 'Profit', value: 600 },
  ])
})

test('trend spec is a band-axis line chart over the three series', () => {
  const spec = buildChannelTrendSpec(points, labels, (v) => `$${v}`, 'month')
  assert.equal(spec.type, 'line')
  assert.equal(spec.xField, 'Time')
  assert.equal(spec.seriesField, 'Series')
  assert.equal(spec.data[0].values.length, 3)
  assert.equal(spec.data[0].values[0].Time, '2026-12')
})

test('tooltip formats quota in both point and between-point hover modes', () => {
  const spec = buildChannelTrendSpec(points, labels, (v) => `$${v}`, 'day')
  const datum = { Series: 'Revenue', value: 1000 }
  for (const mode of [spec.tooltip.mark, spec.tooltip.dimension]) {
    assert.equal(mode.content[0].key(datum), 'Revenue')
    assert.equal(mode.content[0].value(datum), '$1000')
  }
})
