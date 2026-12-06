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
  buildDiscountRows,
  discountRowsToMap,
  validateDiscountRows,
} from './model-discount-rows'

const t = (key: string) => key

describe('model discount rows', () => {
  test('every online model gets a row at list price, saved discounts override it', () => {
    const rows = buildDiscountRows(['gpt-4o', 'claude-opus-5'], {
      'gpt-4o': 0.85,
    })
    assert.deepEqual(
      rows.map((row) => [row.model, row.percent]),
      [
        ['claude-opus-5', '100'],
        ['gpt-4o', '85'],
      ]
    )
  })

  test('saved wildcard rows survive alongside the online model catalog', () => {
    const rows = buildDiscountRows(['gpt-4o'], { 'doubao-seedance-*': 0.7 })
    assert.deepEqual(
      rows.map((row) => row.model),
      ['doubao-seedance-*', 'gpt-4o']
    )
  })

  test('rows left at list price are not submitted', () => {
    const rows = buildDiscountRows(['gpt-4o', 'claude-opus-5'], {
      'gpt-4o': 0.85,
    })
    assert.deepEqual(discountRowsToMap(rows), { 'gpt-4o': 0.85 })
  })

  test('percent converts to the backend 4-decimal ratio without float tails', () => {
    const rows = buildDiscountRows(['gpt-4o'], {})
    rows[0].percent = '85.12345'
    assert.deepEqual(discountRowsToMap(rows), { 'gpt-4o': 0.8512 })
  })

  test('out-of-range percentages are rejected before the request', () => {
    const rows = buildDiscountRows(['gpt-4o'], {})
    for (const percent of ['', '0', '-5', '101', 'abc']) {
      rows[0].percent = percent
      assert.equal(
        validateDiscountRows(rows, t),
        'Discount must be between {{min}} and {{max}}'
      )
    }
    rows[0].percent = '100'
    assert.equal(validateDiscountRows(rows, t), '')
    rows[0].percent = '0.1'
    assert.equal(validateDiscountRows(rows, t), '')
  })
})
