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

import type { WorkbenchDailyPoint } from '../types'
import {
  buildWorkbenchTrendSpec,
  buildWorkbenchTrendValues,
  formatWorkbenchDay,
} from './trend'

const labels = {
  wallet: 'Wallet',
  orgPool: 'Org Pool',
  coupon: 'Coupon',
  subscription: 'Subscription',
  upstream: 'Upstream',
  profit: 'Profit',
}

function point(day: number, profit: number): WorkbenchDailyPoint {
  return {
    day,
    wallet_consume: 100,
    coupon_consume: 20,
    subscription_consume: 5,
    org_pool_consume: 40,
    upstream_cost: 80,
    profit,
    request_count: 3,
  }
}

test('day labels use UTC so local timezone never shifts the bucket', () => {
  const day = Date.UTC(2026, 0, 2) / 1000
  assert.equal(formatWorkbenchDay(day), '2026-01-02')
  assert.equal(formatWorkbenchDay(day + 23 * 3600 + 1800), '2026-01-02')
})

test('each day emits all six series and keeps negative profit', () => {
  const day = Date.UTC(2026, 0, 2) / 1000
  const values = buildWorkbenchTrendValues([point(day, -40)], labels)
  assert.equal(values.length, 6)
  assert.deepEqual(
    values.map((value) => value.Series),
    ['Wallet', 'Org Pool', 'Coupon', 'Subscription', 'Upstream', 'Profit']
  )
  assert.ok(values.every((value) => value.Time === '2026-01-02'))
  assert.equal(values[1].value, 40)
  assert.equal(values[5].value, -40)
})

test('spec wires fields, legend and value formatter', () => {
  const day = Date.UTC(2026, 0, 2) / 1000
  const spec = buildWorkbenchTrendSpec(
    [point(day, 20), point(day + 86400, 30)],
    labels,
    (value) => `$${value}`
  )
  assert.equal(spec.type, 'line')
  assert.equal(spec.xField, 'Time')
  assert.equal(spec.yField, 'value')
  assert.equal(spec.seriesField, 'Series')
  assert.equal(spec.data[0].values.length, 12)
  const left = spec.axes[1] as {
    label: { formatMethod: (value: number) => string }
  }
  assert.equal(left.label.formatMethod(12), '$12')
})
