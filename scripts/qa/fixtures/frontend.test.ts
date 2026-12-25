import { expect, test } from 'bun:test'
import { formatCanvasYuan } from '../../../web/default/src/lib/canvas-money'
import { openCashier } from '../../../web/default/src/features/rewards/shop/payment'
import type { Order } from '../../../web/default/src/features/rewards/shop/api'
import { productPrices, modelList } from '../../../web/default/src/features/operation/canvas/product-form'

// 元价在展示和支付时只舍入一次，超出浮点安全范围的金额仍展示正确。
test('point value, membership prices and payment boundary', () => {
  expect(formatCanvasYuan('49900', '1125000')).toBe('¥0.04')
  expect(formatCanvasYuan('569', 12)).toBe('¥47.42')
  expect(formatCanvasYuan('9007199254740993', 100)).toBe('¥90,071,992,547,409.93')
  expect(formatCanvasYuan('0.005')).toBe('¥0.01')
  expect(formatCanvasYuan('1', 0)).toBe('—')
  expect(productPrices({ price: '10.00499999', original: '12.345', renew: '10.005' })).toMatchObject({
    price_cents: 1000, original_cents: 1235, renew_cents: 1001, price_yuan: '10.00499999',
  })
})

// 模型 ID 中的标点不能误拆分为额外权限。
test('model entitlement input deduplicates whole rows', () => {
  expect(modelList(' A/B \r\nA/B\n\nG.2+Pro\n')).toEqual(['A/B', 'G.2+Pro'])
})

// 拒绝在错误订单、过期状态和非 HTTPS 地址创建支付表单。此用例从不打开真实页面。
test('invalid cashier forms cannot submit', () => {
  const order = { order_id: '12', status: 'pending', method: 'test_form', expires_at: 2, server_time: 1 } as Order
  const data = { sign: 'local', type: 'test_form', out_trade_no: 'CV12' }
  const form = { data, message: 'success', url: 'https://mock.invalid/submit.php' }
  expect(openCashier({ ...order, server_time: 2 }, form)).toBe(false)
  expect(openCashier(order, { ...form, data: { ...data, out_trade_no: 'CV13' } })).toBe(false)
  expect(openCashier(order, { ...form, url: 'http://mock.invalid/submit.php' })).toBe(false)
  expect(openCashier({ ...order, status: 'fulfilled' }, form)).toBe(false)
})
