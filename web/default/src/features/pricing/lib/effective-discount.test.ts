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

import { discountBadgeParts, sanitizeDiscountRatio } from './effective-discount'

describe('public model discount display', () => {
  test('invalid ratios never discount below zero or above full price', () => {
    for (const invalid of [
      0,
      -0.5,
      1.5,
      Number.NaN,
      Number.POSITIVE_INFINITY,
    ]) {
      assert.equal(sanitizeDiscountRatio(invalid), 1)
    }
    assert.equal(sanitizeDiscountRatio(undefined), 1)
    assert.equal(sanitizeDiscountRatio(0.8), 0.8)
    assert.equal(sanitizeDiscountRatio(1), 1)
  })

  test('badge parts carry both the Chinese 折 value and the percent-off value', () => {
    assert.deepEqual(discountBadgeParts(0.8), { value: 8, percent: 20 })
    assert.deepEqual(discountBadgeParts(0.85), { value: 8.5, percent: 15 })
    assert.deepEqual(discountBadgeParts(0.5), { value: 5, percent: 50 })
    assert.deepEqual(discountBadgeParts(1), { value: 10, percent: 0 })
    assert.deepEqual(discountBadgeParts(0), { value: 10, percent: 0 })
  })
})
