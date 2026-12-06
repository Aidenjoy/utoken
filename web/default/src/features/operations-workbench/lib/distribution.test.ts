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

import {
  buildWorkbenchGroupSpec,
  buildWorkbenchHourlyValues,
} from './distribution'

test('sparse hourly rows are padded to all 24 UTC buckets in order', () => {
  const values = buildWorkbenchHourlyValues([
    { hour: 23, quota: 90, request_count: 4 },
    { hour: 0, quota: 10, request_count: 1 },
    { hour: 7, quota: 50, request_count: 2 },
  ])
  assert.equal(values.length, 24)
  assert.deepEqual(
    values.map((value) => value.Hour),
    Array.from({ length: 24 }, (_, hour) => String(hour).padStart(2, '0'))
  )
  assert.deepEqual(values[0], { Hour: '00', Quota: 10, Requests: 1 })
  assert.deepEqual(values[1], { Hour: '01', Quota: 0, Requests: 0 })
  assert.deepEqual(values[7], { Hour: '07', Quota: 50, Requests: 2 })
  assert.deepEqual(values[23], { Hour: '23', Quota: 90, Requests: 4 })
})

test('empty hourly input still renders a full zero axis', () => {
  const values = buildWorkbenchHourlyValues([])
  assert.equal(values.length, 24)
  assert.ok(values.every((value) => value.Quota === 0 && value.Requests === 0))
})

test('group slices keep quota values and label the empty group', () => {
  const spec = buildWorkbenchGroupSpec(
    [
      { use_group: 'vip', quota: 300, request_count: 3 },
      { use_group: '', quota: 100, request_count: 1 },
    ],
    (value) => `$${value}`
  )
  assert.equal(spec.type, 'pie')
  assert.equal(spec.categoryField, 'type')
  assert.equal(spec.valueField, 'value')
  assert.deepEqual(spec.data[0].values, [
    { type: 'vip', value: 300 },
    { type: '-', value: 100 },
  ])
})
