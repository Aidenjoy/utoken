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

import {
  granularityLabelKey,
  monthRange,
  presetRange,
  toUnixSeconds,
} from './range'

test('today preset spans the local day as a half-open range', () => {
  const now = dayjs('2026-12-08T15:30:00')
  const range = presetRange('today', now)
  assert.equal(range.start, now.startOf('day').unix())
  assert.equal(range.end, dayjs('2026-12-09T00:00:00').unix())
})

test('7d preset includes today and the six previous days', () => {
  const now = dayjs('2026-12-08T15:30:00')
  const range = presetRange('7d', now)
  assert.equal(range.start, dayjs('2026-12-02T00:00:00').unix())
  assert.equal(range.end, dayjs('2026-12-09T00:00:00').unix())
})

test('month preset is the current calendar month', () => {
  const now = dayjs('2026-12-08T15:30:00')
  assert.deepEqual(presetRange('month', now), monthRange(now))
})

test('monthRange is [first day 00:00, next month first day 00:00)', () => {
  const range = monthRange(dayjs('2026-12-08T15:30:00'))
  assert.equal(range.start, dayjs('2026-12-01T00:00:00').unix())
  assert.equal(range.end, dayjs('2027-01-01T00:00:00').unix())
})

test('monthRange handles february in a leap year', () => {
  const range = monthRange(dayjs('2028-02-15'))
  assert.equal(range.start, dayjs('2028-02-01T00:00:00').unix())
  assert.equal(range.end, dayjs('2028-03-01T00:00:00').unix())
})

test('monthRange handles a 31-day month', () => {
  const range = monthRange(dayjs('2026-07-31T23:59:59'))
  assert.equal(range.start, dayjs('2026-07-01T00:00:00').unix())
  assert.equal(range.end, dayjs('2026-08-01T00:00:00').unix())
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
