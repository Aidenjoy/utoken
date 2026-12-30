import { describe, expect, test } from 'bun:test'

import { settlementDelta } from '../src/features/operation/canvas/labels'
import {
  canOpen,
  dictionaryValues,
  type Permissions,
} from '../src/features/operation/canvas/permissions'
import {
  blankPrices,
  configuredPrices,
  priceMode,
} from '../src/features/operation/canvas/pricing-model'
import {
  modelList,
  packForm,
  planForm,
  productPrices,
  replaceTier,
  yuan,
} from '../src/features/operation/canvas/product-form'
import {
  benefits,
  freeUnitPrice,
  modes,
  schemas,
} from '../src/features/operation/canvas/schema'
import { storageKey } from '../src/features/rewards/shop/pending'
import { formatCanvasYuan } from '../src/lib/canvas-money'

describe('Canvas pricing', () => {
  test('only free point rates that stay positive at eight decimals can be saved', () => {
    for (const invalid of ['', '-1', '0', '0.00000000499', '1'.repeat(32)]) {
      expect(freeUnitPrice.safeParse(invalid).success).toBe(false)
    }
    expect(freeUnitPrice.safeParse('0.032').success).toBe(true)
    expect(freeUnitPrice.safeParse('0.000000005').success).toBe(true)
    expect(formatCanvasYuan('0.000000005', 1, '1', 8)).toBe('¥0.00000001')
  })
  test('settlement differences preserve sign, precision and missing historical values', () => {
    expect(settlementDelta('0.20000000')).toBe('+¥0.20000000')
    expect(settlementDelta('-0.30000000')).toBe('-¥0.30000000')
    expect(settlementDelta('0.00000000')).toBe('¥0.00000000')
    expect(settlementDelta()).toBe('—')
  })
  test('all five modes can be recognized from older price snapshots', () => {
    for (const mode of modes) {
      const row = blankPrices(mode)[0]
      delete row.mode
      if (mode === 'second_io') row.input = '0'
      if (mode === 'video_token') row.video_without_input = '37'
      expect(priceMode(row)).toBe(mode)
    }
  })
  test('token prepayment needs positive input, disabled optional channels differ from zero', () => {
    const [row] = blankPrices('token')
    row.input = '0'
    row.output = '1'
    expect(configuredPrices('token', [row])).toBeUndefined()
    row.input = '0.00000001'
    row.audio_input = '0'
    expect(configuredPrices('token', [row])).toEqual([row])
    row.audio_output = '-1'
    expect(configuredPrices('token', [row])).toBeUndefined()
    row.audio_output = '1e6'
    expect(configuredPrices('token', [row])).toBeUndefined()
  })
  test('only configured specifications survive and zero IO input is allowed', () => {
    const rows = blankPrices('second_io')
    const hd = rows.find((r) => r.spec === '4k-hdr')
    if (!hd) throw new Error('Missing HDR spec')
    hd.input = '0'
    expect(configuredPrices('second_io', rows)).toBeUndefined()
    hd.output = '1.5'
    expect(configuredPrices('second_io', rows)).toEqual([hd])
    expect(blankPrices('second').some((r) => r.spec === '4k-hdr')).toBe(false)
  })
  test('video price rows require at least one rate and never inherit other mode prices', () => {
    const [row] = blankPrices('video_token')
    row.video_with_input = '0'
    expect(configuredPrices('video_token', [row])).toBeUndefined()
    row.video_with_input = '22'
    expect(configuredPrices('video_token', [row])).toEqual([row])
    expect(configuredPrices('image', blankPrices('image'))).toBeUndefined()
  })
  test('read error on an incomplete price snapshot protects existing rates', () => {
    const row = { ...blankPrices('token')[0], model: 'test', input: '1' }
    const prices = { revision: 1, free_unit_price: '0.001', items: [row] }
    expect(schemas.pricing.safeParse(prices).success).toBe(true)
    expect(
      schemas.pricing.safeParse({
        ...prices,
        items: [{ ...row, output: undefined }],
      }).success
    ).toBe(false)
    expect(
      schemas.pricing.safeParse({ ...prices, free_unit_price: '0' }).success
    ).toBe(false)
  })
})

describe('Canvas point and membership products', () => {
  const pack = {
    id: 'pack',
    name: 'A',
    tag: '',
    description: '',
    listed: true,
    price: '1.00000003',
    original: '1.00000004',
    paid: '1',
    bonus: '0',
    months: 1,
  }
  const period = {
    name: 'A',
    tag: '',
    description: '',
    original: '0',
    price: '0',
    points: '0',
    renew: '',
    concurrency: 0,
    storage: 0,
    models: '',
  }
  const tier = {
    id: 'plan',
    listed: true,
    year: { ...period, name: 'Y' },
    quarter: { ...period, name: 'Q' },
    month: period,
  }
  test('eight decimal prices reach the backend intact, with cents half up', () => {
    expect(
      productPrices({ price: '1.005', original: '1.00900000', renew: '' })
    ).toMatchObject({
      price_cents: 101,
      original_cents: 101,
      price_yuan: '1.005',
      original_yuan: '1.00900000',
      renew_cents: null,
    })
    expect(yuan(1)).toBe('0.01')
    expect(yuan(Number.MAX_SAFE_INTEGER)).toBe('90071992547409.91')
  })
  test('same rounded price in cents cannot hide an invalid discount', () => {
    expect(packForm.safeParse(pack).success).toBe(true)
    expect(
      packForm.safeParse({ ...pack, original: '1.00000002' }).success
    ).toBe(false)
    expect(packForm.safeParse({ ...pack, months: 0 }).success).toBe(false)
    expect(packForm.safeParse({ ...pack, paid: '0' }).success).toBe(false)
    expect(
      packForm.safeParse({
        ...pack,
        paid: String(Number.MAX_SAFE_INTEGER),
        bonus: '1',
      }).success
    ).toBe(false)
  })
  test('zero points and independent period names are supported, free paid-points grants are rejected', () => {
    expect(planForm.safeParse(tier).success).toBe(true)
    expect(
      planForm.safeParse({ ...tier, year: { ...tier.year, points: '100' } })
        .success
    ).toBe(false)
    expect(
      planForm.safeParse({
        ...tier,
        year: {
          ...tier.year,
          price: '1',
          original: '1',
          points: '9007199254740991',
        },
      }).success
    ).toBe(false)
    expect(modelList(' A, B \nA, B\r\nX Z ')).toEqual(['A, B', 'X Z'])
  })
  test('tier updates retain other products and fail closed on an incomplete membership tier', () => {
    const row = {
      id: 'p',
      name: 'X',
      tag: '',
      kind: 'pack',
      cycle: 'once',
      price_cents: 10,
      original_cents: 10,
      renew_cents: null,
      paid_points: '1',
      bonus_points: '0',
      valid_years: 0,
      valid_months: 6,
      period_points: '0',
      rank: 1,
      concurrency: 1,
      storage_gb: 1,
      models: [],
    }
    const product = schemas.products.parse({ revision: 1, items: [row] })
      .items[0]
    expect(
      schemas.products.safeParse({
        revision: 1,
        items: [{ ...row, kind: 'plan', cycle: 'year' }],
      }).success
    ).toBe(false)
    const next = { ...product, id: 'p2' }
    expect(
      replaceTier([product, next], [{ ...product, off_sale: true }])
    ).toEqual([{ ...product, off_sale: true }, next])
  })
  test('customer-targeted checkouts use separate keys from personal orders', () => {
    expect(storageKey('7:for:42')).not.toBe(storageKey(7))
    expect(storageKey('7:for:42')).not.toBe(storageKey('7:for:43'))
  })
  test('fractional yuan never passes through a floating point balance', () => {
    expect(formatCanvasYuan('1/3', 1, '300', 3)).toBe('¥100.000')
    expect(formatCanvasYuan('0.0005', 1, '1', 3)).toBe('¥0.001')
    expect(formatCanvasYuan('9007199254740991', 100)).toBe(
      '¥90,071,992,547,409.91'
    )
    expect(formatCanvasYuan('1/0')).toBe('—')
    expect(formatCanvasYuan('-1')).toBe('—')
  })
})

describe('Management permissions', () => {
  test('failed permissions read never grants access, read and write are independent', () => {
    const user: Permissions = {
      roles: [],
      permissions: ['pricing', 'products'],
      menus: [],
      dictionaries: [],
    }
    expect(canOpen(undefined, 'access')).toBe(false)
    expect(canOpen(user, 'pricing')).toBe(true)
    expect(canOpen(user, 'pricing', true)).toBe(false)
    expect(canOpen(user, 'packs')).toBe(true)
    expect(canOpen(user, 'plans')).toBe(true)
    expect(canOpen(user, 'customers')).toBe(false)
  })
  test('dictionary order is honored without mutating the edit snapshot', () => {
    const items = ['second', 'first'].map((value, index) => ({
      id: value,
      value,
      sort: 2 - index,
      remark: '',
      created_at: 0,
    }))
    const user: Permissions = {
      roles: [],
      permissions: [],
      menus: [],
      dictionaries: [
        {
          id: 'tag',
          name: 'tags',
          type: 'Model Tag',
          remark: '',
          sort: 1,
          created_at: 0,
          items,
        },
      ],
    }
    expect(dictionaryValues(user, 'Model Tag')).toEqual(['first', 'second'])
    expect(dictionaryValues(user, 'Billing Method')).toEqual([])
    expect(items[0].value).toBe('second')
  })
  test('support links reject credentials and insecure destinations', () => {
    const config = {
      revision: 0,
      register_enabled: true,
      register_points: '1',
      register_days: 1,
      login_enabled: true,
      login_points: '1',
      non_member_concurrency: 1,
      non_member_storage_gb: 0,
      support: { qr_url: 'https://example.invalid/qr', email: '' },
    }
    expect(benefits.safeParse(config).success).toBe(true)
    for (const url of [
      'http://example.invalid',
      'https://user@example.invalid',
      'javascript:alert(1)',
    ]) {
      expect(
        benefits.safeParse({
          ...config,
          support: { ...config.support, qr_url: url },
        }).success
      ).toBe(false)
    }
  })
})
