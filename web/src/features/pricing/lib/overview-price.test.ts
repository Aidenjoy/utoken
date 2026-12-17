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
import { getModelOverviewPriceInfo } from './overview-price'

const tokenModel: PricingModel = {
  id: 1,
  model_name: 'claude-test',
  quota_type: QUOTA_TYPE_VALUES.TOKEN,
  model_ratio: 2.5,
  completion_ratio: 4,
  cache_ratio: 0.1,
  create_cache_ratio: 1.25,
  enable_groups: ['default'],
}

describe('model overview cache price slots', () => {
  beforeAll(() => {
    useSystemConfigStore.getState().setConfig({
      currency: { ...DEFAULT_CURRENCY_CONFIG },
    })
  })

  test('token models expose cache read and cache write columns', () => {
    const { rows } = getModelOverviewPriceInfo(tokenModel)
    const cached = rows.find((row) => row.field === 'cached')
    const cacheWrite = rows.find((row) => row.field === 'cacheWrite')
    assert.equal(cached?.value, '$0.5')
    assert.equal(cacheWrite?.labelKey, 'Cache Write')
    assert.equal(cacheWrite?.sub, '/ 1M tokens')
    assert.equal(cacheWrite?.value, '$6.25')
  })

  test('cache write column is absent without create_cache_ratio', () => {
    const { rows } = getModelOverviewPriceInfo({
      ...tokenModel,
      create_cache_ratio: null,
    })
    assert.equal(
      rows.some((row) => row.field === 'cacheWrite'),
      false
    )
    assert.equal(
      rows.some((row) => row.field === 'cached'),
      true
    )
  })

  test('site discount applies to the cache write column', () => {
    const { rows } = getModelOverviewPriceInfo(tokenModel, { discount: 0.6 })
    const cacheWrite = rows.find((row) => row.field === 'cacheWrite')
    assert.equal(cacheWrite?.value, '$6.25')
    assert.equal(cacheWrite?.discountedValue, '$3.75')
  })

  test('tiered expression cache create price feeds the cache write column', () => {
    const { rows } = getModelOverviewPriceInfo({
      ...tokenModel,
      billing_mode: 'tiered_expr',
      billing_expr: 'tier("base", p * 5 + c * 20 + cr * 0.5 + cc * 6.25)',
    })
    const cached = rows.find((row) => row.field === 'cached')
    const cacheWrite = rows.find((row) => row.field === 'cacheWrite')
    assert.equal(cached?.value, '$0.5')
    assert.equal(cacheWrite?.value, '$6.25')
  })
})
