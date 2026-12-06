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
  discountBadgeParts,
  resolveEffectiveDiscount,
  sanitizeDiscountRatio,
} from './effective-discount'

describe('effective model discount', () => {
  test('personal discount wins over the public discount in both directions', () => {
    assert.equal(
      resolveEffectiveDiscount('gpt-4o', { 'gpt-4o': 0.5 }, 0.8),
      0.5
    )
    assert.equal(
      resolveEffectiveDiscount('gpt-4o', { 'gpt-4o': 0.9 }, 0.8),
      0.9
    )
  })

  test('models without a personal discount fall back to the public discount', () => {
    assert.equal(resolveEffectiveDiscount('claude-opus-5', {}, 0.8), 0.8)
    assert.equal(
      resolveEffectiveDiscount('claude-opus-5', { 'gpt-4o': 0.5 }, 0.8),
      0.8
    )
    assert.equal(resolveEffectiveDiscount('gpt-4o', undefined, 0.8), 0.8)
  })

  test('wildcard personal discounts resolve by longest matching prefix', () => {
    const discounts = { 'gpt-*': 0.9, 'gpt-4*': 0.7, 'gpt-4o': 0.5 }
    assert.equal(resolveEffectiveDiscount('gpt-4o', discounts, 0.8), 0.5)
    assert.equal(resolveEffectiveDiscount('gpt-4o-mini', discounts, 0.8), 0.7)
    assert.equal(resolveEffectiveDiscount('gpt-5', discounts, 0.8), 0.9)
    assert.equal(resolveEffectiveDiscount('claude-opus-5', discounts, 0.8), 0.8)
  })

  test('an explicit personal 1.0 still falls back to the public discount', () => {
    assert.equal(resolveEffectiveDiscount('gpt-4o', { 'gpt-4o': 1 }, 0.8), 0.8)
  })

  test('invalid ratios never discount below zero or above full price', () => {
    for (const invalid of [
      0,
      -0.5,
      1.5,
      Number.NaN,
      Number.POSITIVE_INFINITY,
    ]) {
      assert.equal(resolveEffectiveDiscount('gpt-4o', {}, invalid), 1)
      assert.equal(
        resolveEffectiveDiscount('gpt-4o', { 'gpt-4o': invalid }, 0.8),
        0.8
      )
      assert.equal(sanitizeDiscountRatio(invalid), 1)
    }
    assert.equal(resolveEffectiveDiscount('gpt-4o', {}, undefined), 1)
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
