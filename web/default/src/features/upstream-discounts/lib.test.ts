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
import { describe, test } from 'node:test'

import {
  datetimeLocalToTimestamp,
  displayAmountToQuota,
  formatSignedAmount,
  formatUpstreamDiscountPercent,
  offerAmountInputError,
  offerWindowInputError,
  quotaToDisplayAmount,
  sortUpstreamDiscountEntries,
  timestampToDatetimeLocal,
} from './lib'

describe('upstream discount hover popover helpers', () => {
  test('entries are sorted by model name for the popover list', () => {
    const entries = sortUpstreamDiscountEntries({
      'gpt-4o': 0.85,
      'claude-opus-5': 0.9,
      'doubao-pro': 0.8,
    })
    assert.deepEqual(
      entries.map(([model]) => model),
      ['claude-opus-5', 'doubao-pro', 'gpt-4o']
    )
  })

  test('explicit zero (test channel) renders 0%, not the 100% fallback', () => {
    assert.equal(formatUpstreamDiscountPercent(0, 'en'), '0%')
  })

  test('full price and fractional discounts render as percents', () => {
    assert.equal(formatUpstreamDiscountPercent(1, 'en'), '100%')
    assert.equal(formatUpstreamDiscountPercent(0.85, 'en'), '85%')
    assert.equal(formatUpstreamDiscountPercent(0.855, 'en'), '85.5%')
  })

  test('dirty out-of-range values fall back to list price', () => {
    assert.equal(formatUpstreamDiscountPercent(Number.NaN, 'en'), '100%')
    assert.equal(formatUpstreamDiscountPercent(-0.5, 'en'), '100%')
    assert.equal(formatUpstreamDiscountPercent(1.5, 'en'), '100%')
  })
})

describe('display amount ↔ quota conversion (trial quota / rebate input)', () => {
  const usd = { config: { quotaPerUnit: 500_000 }, meta: { kind: 'USD' } }
  const cny = {
    config: { quotaPerUnit: 500_000 },
    meta: { kind: 'CNY', exchangeRate: 7 },
  }
  const tokens = {
    config: { quotaPerUnit: 500_000 },
    meta: { kind: 'tokens' },
  }

  test('USD display: $2 becomes 1,000,000 quota and back', () => {
    const quota = displayAmountToQuota(2, usd)
    assert.equal(quota, 1_000_000)
    assert.equal(quotaToDisplayAmount(quota, usd), 2)
  })

  test('CNY display divides by the exchange rate before converting', () => {
    // ¥7 = $1 = 500,000 quota; ¥500 test quota example → 35,714,286.
    assert.equal(displayAmountToQuota(7, cny), 500_000)
    assert.equal(quotaToDisplayAmount(500_000, cny), 7)
    assert.equal(displayAmountToQuota(500, cny), 35_714_286)
  })

  test('TOKENS display keeps billing amounts in USD (rate 1)', () => {
    assert.equal(displayAmountToQuota(2, tokens), 1_000_000)
    assert.equal(quotaToDisplayAmount(1_000_000, tokens), 2)
  })

  test('non-finite inputs fall back to 0 on both directions', () => {
    assert.equal(displayAmountToQuota(Number.NaN, usd), 0)
    assert.equal(quotaToDisplayAmount(Number.POSITIVE_INFINITY, usd), 0)
  })
})

describe('timestamp ↔ datetime-local conversion (rebate period input)', () => {
  test('empty and invalid inputs map to empty string / zero', () => {
    assert.equal(timestampToDatetimeLocal(0), '')
    assert.equal(timestampToDatetimeLocal(Number.NaN), '')
    assert.equal(datetimeLocalToTimestamp(''), 0)
  })

  test('round-trips a local datetime at minute precision', () => {
    const value = timestampToDatetimeLocal(1_700_000_000)
    assert.match(value, /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/)
    assert.equal(
      datetimeLocalToTimestamp(value),
      1_700_000_000 - (1_700_000_000 % 60)
    )
  })
})

describe('signed offer amount display (recharge / void-clawback)', () => {
  const format = (quota: number) => (quota < 0 ? `-¥${-quota}` : `¥${quota}`)

  test('positive amounts get an explicit + sign (recharge)', () => {
    assert.equal(formatSignedAmount(200, format), '+¥200')
  })

  test('negative amounts keep the minus sign (void / clawback)', () => {
    assert.equal(formatSignedAmount(-50, format), '-¥50')
  })

  test('zero is not prefixed', () => {
    assert.equal(formatSignedAmount(0, format), '¥0')
  })

  test('an already-signed formatter output is not double-prefixed', () => {
    assert.equal(
      formatSignedAmount(200, () => '+¥200'),
      '+¥200'
    )
  })
})

describe('offer input validation (mutually exclusive record kinds)', () => {
  test('amount is required, finite and non-zero; sign is allowed', () => {
    assert.equal(offerAmountInputError('200'), null)
    assert.equal(offerAmountInputError('-50'), null)
    assert.equal(
      offerAmountInputError(''),
      'Amount is required and cannot be zero'
    )
    assert.equal(
      offerAmountInputError('0'),
      'Amount is required and cannot be zero'
    )
    assert.equal(
      offerAmountInputError('abc'),
      'Amount is required and cannot be zero'
    )
    assert.equal(
      offerAmountInputError('Infinity'),
      'Amount is required and cannot be zero'
    )
  })

  test('amount magnitude is bounded in both directions', () => {
    assert.equal(
      offerAmountInputError('1000000001'),
      'Amount exceeds the limit'
    )
    assert.equal(
      offerAmountInputError('-1000000001'),
      'Amount exceeds the limit'
    )
    assert.equal(offerAmountInputError('1000000000'), null)
    assert.equal(offerAmountInputError('-1000000000'), null)
  })

  test('window start and end are required in pairs and ordered', () => {
    assert.equal(offerWindowInputError(1000, 2000), null)
    assert.equal(offerWindowInputError(1000, 1000), null)
    assert.equal(
      offerWindowInputError(0, 2000),
      'Window start and end must be filled in pairs'
    )
    assert.equal(
      offerWindowInputError(1000, 0),
      'Window start and end must be filled in pairs'
    )
    assert.equal(
      offerWindowInputError(2000, 1000),
      'End time must not be earlier than start time'
    )
  })
})
