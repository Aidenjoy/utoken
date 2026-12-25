const assert = require('node:assert/strict')

// 仅验证二维码展示与交互。使用回环报价，所有订单请求均在浏览器内截断，码内只有 QA-TEST 明文。
module.exports = async function verifyQr(page, origin, snap, delegated) {
  assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+$/)
  assert.equal(new URL(page.url()).origin, origin)
  const base = delegated ? /^\/api\/operation\/canvas\/users\/\d+\/shop\/quote$/ : /^\/api\/canvas\/shop\/quote$/
  const quotes = url => url.origin === origin && base.test(url.pathname)
  const orders = url => url.origin === origin && /^\/api\/(?:operation\/canvas\/users\/\d+|canvas)\/orders(?:\/|$)/.test(url.pathname)
  const id = delegated ? '900002' : '900001'
  const name = delegated ? '高级版' : '轻量尝鲜'
  const label = delegated ? 'admin-qr-fixture' : 'qr-fixture'
  const method = 'qa_test'
  const writes = []
  let orderPath, quote, submitted
  let phase = 'open'
  const displayQuote = async route => {
    const response = await route.fetch({ maxRedirects: 0 })
    const body = await response.json()
    orderPath = new URL(route.request().url()).pathname.replace(/shop\/quote$/, 'orders')
    quote = body.data
    if (quote) quote.methods = [method]
    await route.fulfill({ response, json: body })
  }
  const displayOrder = async route => {
    const req = route.request()
    const path = new URL(req.url()).pathname
    if (req.method() !== 'GET') writes.push([req.method(), path])
    if (req.method() === 'POST' && path === orderPath && !submitted) {
      submitted = req.postDataJSON()
    } else if (req.method() !== 'GET' || path !== orderPath + '/' + id || !submitted) {
      return route.abort()
    }
    const expired = phase === 'expired'
    const remaining = expired ? 0 : phase === 'reopened' ? 2 : 900
    if (phase === 'reopened') phase = 'expired'
    await route.fulfill({ json: { success: true, data: {
      order_id: id, method, status: expired ? 'expired' : 'pending',
      expires_at: 100900, server_time: 100900 - remaining,
      can_cancel: !expired, qr_code: expired ? null : 'QA-TEST',
      quote: { ...quote, offer: { ...quote.offer, name: 'QA-TEST 仅展示 · ' + quote.offer.name } },
    } } })
  }
  await page.route(orders, displayOrder)
  await page.route(quotes, displayQuote)
  try {
    await page.goto(origin + (delegated ? '/operation?tab=members' : '/rewards?tab=shop'))
    if (delegated) {
      const member = page.getByRole('row').filter({ hasText: 'qa_member' })
      await member.getByRole('button', { name: '升级会员', exact: true }).click()
    }
    const shop = delegated ? page.getByRole('dialog') : page.locator('main')
    await shop.getByRole('article').filter({ hasText: name }).getByRole('button').last().click()
    const confirm = page.getByRole('dialog', { name: /确认订单/ })
    await confirm.locator('input[value="qa_test"]').waitFor({ state: 'attached' })
    assert.equal(quote.offer.name, name)
    assert.equal(quote.payable_cents, delegated ? 270000 : 49900)
    assert.ok(!quote.auto_renew)
    await confirm.getByText('本订单为一次性支付，后续不会产生自动代扣。', { exact: true }).waitFor()
    await confirm.getByRole('button', { name: '确认支付', exact: true }).click()
    const pending = page.getByRole('dialog', { name: delegated ? /等待付款.*qa_member/ : /等待付款/ })
    const qr = pending.locator('svg:has(title)')
    await qr.waitFor()
    assert.equal(await qr.locator('title').textContent(), '扫码支付')
    assert.equal(submitted.method, method)
    assert.equal(submitted.payable_cents, quote.payable_cents)
    await pending.getByText(delegated ? '¥2,700.00' : '¥499.00', { exact: true }).waitFor()
    assert.match(await pending.innerText(), /请使用\s*qa_test\s*扫码支付\s+二维码将在\s*00:15:00\s*后失效。/)
    assert.match(await pending.innerText(), /关闭窗口不会取消订单/)
    assert.doesNotMatch(await pending.innerText(), /重新打开收银台|请前往收银台/)
    await snap(label)
    await pending.getByText(/^00:14:5\d$/).waitFor()
    await pending.getByRole('button', { name: '关闭', exact: true }).click()
    await pending.waitFor({ state: 'hidden' })
    const reopen = shop.getByRole('button', { name: '订单状态', exact: true })
    await reopen.waitFor()
    phase = 'reopened'
    await reopen.click()
    await qr.waitFor()
    await pending.getByText(/^00:00:0[12]$/).waitFor()
    const expired = page.getByRole('dialog', { name: /支付已超时/ })
    await expired.waitFor()
    assert.equal(await expired.locator('svg:has(title)').count(), 0)
    assert.doesNotMatch(await expired.innerText(), /扫码支付|取消订单|重新打开收银台/)
    await snap(label + '-expired')
    await page.keyboard.press('Escape')
    await expired.waitFor({ state: 'hidden' })
    await reopen.waitFor({ state: 'hidden' })
    assert.deepEqual(writes, [['POST', orderPath]])
  } finally {
    await page.unroute(quotes, displayQuote)
    await page.unroute(orders, displayOrder)
  }
}
