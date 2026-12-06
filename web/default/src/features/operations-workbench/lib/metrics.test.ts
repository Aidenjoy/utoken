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
  formatWorkbenchPercent,
  workbenchArpu,
  workbenchGrossMargin,
  workbenchUsageRate,
} from './metrics'

test('gross margin is undefined when revenue is not positive', () => {
  assert.equal(workbenchGrossMargin(100, 0), null)
  assert.equal(workbenchGrossMargin(100, -50), null)
  assert.equal(workbenchGrossMargin(Number.NaN, 100), null)
  assert.equal(workbenchGrossMargin(100, Number.POSITIVE_INFINITY), null)
})

test('gross margin keeps the sign of a loss', () => {
  assert.equal(workbenchGrossMargin(250, 1000), 25)
  assert.equal(workbenchGrossMargin(-250, 1000), -25)
})

test('ARPU needs at least one active user', () => {
  assert.equal(workbenchArpu(1000, 0), null)
  assert.equal(workbenchArpu(1000, -1), null)
  assert.equal(workbenchArpu(1000, 4), 250)
  assert.equal(workbenchArpu(0, 4), 0)
})

test('coupon usage rate never goes negative or divides by zero', () => {
  assert.equal(workbenchUsageRate(30, 0), null)
  assert.equal(workbenchUsageRate(-30, 100), 0)
  assert.equal(workbenchUsageRate(30, 120), 25)
  assert.equal(workbenchUsageRate(120, 120), 100)
})

test('percent placeholder replaces null so cards never render NaN%', () => {
  assert.equal(formatWorkbenchPercent(null), '-')
  assert.equal(formatWorkbenchPercent(25), '25.0%')
  assert.equal(formatWorkbenchPercent(-12.34), '-12.3%')
})
