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

import { beforeAll, describe, test } from 'vitest'

import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import { QUOTA_TYPE_VALUES } from '../constants'
import type { PricingModel } from '../types'
import {
  formatPrice,
  formatRequestPrice,
  formatUnitPriceWithRatio,
} from './price'

const tokenModel: PricingModel = {
  id: 1,
  model_name: 'gpt-test',
  quota_type: QUOTA_TYPE_VALUES.TOKEN,
  model_ratio: 2.5,
  completion_ratio: 4,
  enable_groups: ['default'],
}

const requestModel: PricingModel = {
  ...tokenModel,
  id: 2,
  model_name: 'request-test',
  quota_type: QUOTA_TYPE_VALUES.REQUEST,
  model_price: 0.02,
}

function setCurrency(currency: Partial<typeof DEFAULT_CURRENCY_CONFIG>) {
  useSystemConfigStore.getState().setConfig({
    currency: { ...DEFAULT_CURRENCY_CONFIG, ...currency },
  })
}

describe('price formatting with a discount', () => {
  beforeAll(() => {
    setCurrency({})
  })

  test('token prices are multiplied by the discount ratio', () => {
    assert.equal(formatPrice(tokenModel, 'input', 'M'), '$5')
    assert.equal(
      formatPrice(tokenModel, 'input', 'M', false, 1, 1, undefined, 0.8),
      '$4'
    )
    assert.equal(
      formatPrice(tokenModel, 'output', 'M', false, 1, 1, undefined, 0.8),
      '$16'
    )
    assert.equal(
      formatPrice(tokenModel, 'input', 'K', false, 1, 1, undefined, 0.5),
      '$0.0025'
    )
  })

  test('per-request and per-unit prices are multiplied by the discount ratio', () => {
    assert.equal(formatRequestPrice(requestModel), '$0.02')
    assert.equal(
      formatRequestPrice(requestModel, false, 1, 1, undefined, 0.8),
      '$0.016'
    )
    assert.equal(formatUnitPriceWithRatio(0.1, 1), '$0.1')
    assert.equal(formatUnitPriceWithRatio(0.1, 1, false, 1, 1, 0.8), '$0.08')
    assert.equal(formatUnitPriceWithRatio(0.1, 2, false, 1, 1, 0.5), '$0.1')
  })

  test('invalid discount ratios keep the full price', () => {
    for (const invalid of [0, -1, 1.5, Number.NaN]) {
      assert.equal(
        formatPrice(tokenModel, 'input', 'M', false, 1, 1, undefined, invalid),
        '$5'
      )
    }
  })

  test('the discount applies before the display currency conversion', () => {
    setCurrency({ quotaDisplayType: 'CNY', usdExchangeRate: 7 })
    assert.equal(formatPrice(tokenModel, 'input', 'M'), '¥35')
    assert.equal(
      formatPrice(tokenModel, 'input', 'M', false, 1, 1, undefined, 0.8),
      '¥28'
    )
    setCurrency({})
  })

  test('the discount stacks with the recharge rate', () => {
    assert.equal(
      formatPrice(tokenModel, 'input', 'M', true, 4, 7, undefined, 0.8),
      '$2.2857'
    )
  })
})
