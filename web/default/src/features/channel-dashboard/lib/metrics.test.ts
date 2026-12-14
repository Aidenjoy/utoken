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
  channelMarginDeltaPoints,
  channelPeriodDelta,
  channelProfitMargin,
  formatChannelDelta,
  formatChannelMarginDelta,
  formatChannelPercent,
} from './metrics'

test('profit margin is undefined when revenue is not positive', () => {
  assert.equal(channelProfitMargin(100, 0), null)
  assert.equal(channelProfitMargin(100, -50), null)
  assert.equal(channelProfitMargin(Number.NaN, 100), null)
  assert.equal(channelProfitMargin(100, Number.POSITIVE_INFINITY), null)
})

test('profit margin keeps the sign of a loss', () => {
  assert.equal(channelProfitMargin(250, 1000), 25)
  assert.equal(channelProfitMargin(-250, 1000), -25)
})

test('period delta compares against the magnitude of the previous period', () => {
  assert.equal(channelPeriodDelta(120, 100), 20)
  assert.equal(channelPeriodDelta(80, 100), -20)
  // 上期为负（亏损）时按绝对值算变化率：亏损收窄是正向改善。
  assert.equal(channelPeriodDelta(-50, -100), 50)
})

test('period delta is undefined without a usable previous period', () => {
  assert.equal(channelPeriodDelta(100, 0), null)
  assert.equal(channelPeriodDelta(Number.NaN, 100), null)
  assert.equal(channelPeriodDelta(100, Number.POSITIVE_INFINITY), null)
})

test('margin delta is a percentage-point difference', () => {
  // 25% → 30% = +5 个百分点。
  assert.equal(channelMarginDeltaPoints(300, 1000, 250, 1000), 5)
  assert.equal(channelMarginDeltaPoints(100, 1000, 250, 1000), -15)
})

test('margin delta is undefined when either margin is undefined', () => {
  assert.equal(channelMarginDeltaPoints(100, 0, 250, 1000), null)
  assert.equal(channelMarginDeltaPoints(300, 1000, 100, 0), null)
})

test('percent and delta formatting keep sign and placeholder', () => {
  assert.equal(formatChannelPercent(null), '-')
  assert.equal(formatChannelPercent(25), '25.0%')
  assert.equal(formatChannelPercent(-12.34), '-12.3%')
  assert.equal(formatChannelDelta(null), '—')
  assert.equal(formatChannelDelta(12.34), '+12.3%')
  assert.equal(formatChannelDelta(-4.56), '-4.6%')
  assert.equal(formatChannelDelta(0), '0.0%')
  assert.equal(formatChannelMarginDelta(null), '—')
  assert.equal(formatChannelMarginDelta(5), '+5.0')
  assert.equal(formatChannelMarginDelta(-1.25), '-1.3')
})
