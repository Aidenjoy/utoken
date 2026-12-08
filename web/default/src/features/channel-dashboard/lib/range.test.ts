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

import dayjs from '@/lib/dayjs'

import { granularityLabelKey, presetRange, toUnixSeconds } from './range'

test('today preset spans the local day', () => {
  const now = dayjs('2026-12-08T15:30:00')
  const range = presetRange('today', now)
  assert.equal(range.start, now.startOf('day').unix())
  assert.equal(range.end, now.endOf('day').unix())
})

test('7d preset includes today and the six previous days', () => {
  const now = dayjs('2026-12-08T15:30:00')
  const range = presetRange('7d', now)
  assert.equal(range.start, dayjs('2026-12-02T00:00:00').unix())
  assert.equal(range.end, now.endOf('day').unix())
})

test('30d preset includes today and the 29 previous days', () => {
  const now = dayjs('2026-12-08T15:30:00')
  const range = presetRange('30d', now)
  assert.equal(range.start, dayjs('2026-11-09T00:00:00').unix())
  assert.equal(range.end, now.endOf('day').unix())
})

test('date conversion floors to seconds and treats missing as unbounded', () => {
  assert.equal(toUnixSeconds(new Date(1796083200_999)), 1796083200)
  assert.equal(toUnixSeconds(undefined), 0)
})

test('granularity maps to existing i18n label keys', () => {
  assert.equal(granularityLabelKey('day'), 'Daily')
  assert.equal(granularityLabelKey('week'), 'Weekly')
  assert.equal(granularityLabelKey('month'), 'Monthly')
})
