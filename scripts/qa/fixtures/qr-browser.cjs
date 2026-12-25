const assert = require('node:assert/strict')

// 仅验证二维码展示与交互。使用回环报价，所有订单请求均在浏览器内截断，码内只有 QA-TEST 明文。
module.exports = async function verifyQr(page, origin, snap, delegated) {
  assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+$/)
  assert.equal(new URL(page.url()).origin, origin)
  const base = delegated ? /^\/api\/operation\/canvas\/users\/\d+\/shop\/quote$/ : /^\/api\/canvas\/shop\/quote$/
  const quotes = url => url.origin === origin && base.test(url.pathname)
  const orders = url => url.origin === origin && /^\/api\/(?:operation\/canvas\/users\/\d+|canvas)\/orders(?:\/|$)/.test(url.pathname)
  let id = delegated ? '900002' : '900001'
  const name = delegated ? '高级版' : '轻量尝鲜'
  const label = delegated ? 'admin-qr-fixture' : 'qr-fixture'
  const method = 'qa_test'
  const writes = []
  let orderPath, quote, submitted
  let phase = 'open'
  let finishCancel
  const cancelling = new Promise(resolve => { finishCancel = resolve })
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
    } else if (req.method() === 'POST' && path === `${orderPath}/${id}/cancel` && phase === 'cancel') {
      await cancelling
      phase = 'cancelled'
    } else if (req.method() !== 'GET' || path !== `${orderPath}/${id}` || !submitted) {
      return route.abort()
    } else if (phase === 'unavailable' || phase === 'cancelled') {
      // 已关单后查单也不可用，浏览器必须采纳取消接口已确认的终态。
      return route.fulfill({ status: 503, json: { success: false } })
    }
    const status = ['expired', 'cancelled'].includes(phase) ? phase : 'pending'
    let remaining = status === 'expired' ? 0 : 900
    if (phase === 'reopened') remaining = 2
    if (phase === 'reopened') phase = 'expired'
    await route.fulfill({ json: { success: true, data: {
      order_id: id, method, status,
      expires_at: 100900, server_time: 100900 - remaining,
      can_cancel: status === 'pending', qr_code: status === 'pending' ? 'QA-TEST' : null,
      quote: { ...quote, offer: { ...quote.offer, name: `QA-TEST 仅展示 · ${quote.offer.name}` } },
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
    const buy = shop.getByRole('article').filter({ hasText: name }).getByRole('button').last()
    await buy.click()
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
    // 首次查单成功后使下次轮询失败。保留核对信息，但不可再使用旧码或另开收银台。
    phase = 'unavailable'
    const checking = page.getByRole('dialog', { name: /订单状态/ })
    await checking.getByRole('alert').filter({ hasText: '订单查询失败' }).waitFor()
    assert.equal(await checking.locator('svg:has(title)').count(), 0)
    assert.doesNotMatch(await checking.innerText(), /扫码支付|取消订单|重新打开收银台|请前往收银台/)
    assert.ok((await checking.innerText()).includes(id))
    await snap(`${label}-unavailable`)
    phase = 'open'
    await checking.getByRole('button', { name: '刷新状态', exact: true }).click()
    await qr.waitFor()
    await pending.getByRole('button', { name: '取消订单', exact: true }).waitFor()
    await snap(`${label}-recovered`)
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
    await snap(`${label}-expired`)
    await page.keyboard.press('Escape')
    await expired.waitFor({ state: 'hidden' })
    await reopen.waitFor({ state: 'hidden' })
    assert.deepEqual(writes, [['POST', orderPath]])
    if (!delegated && page.viewportSize().width === 390) {
      // 第二笔展示单只在本地拦截。等断言完成才放行取消结果，不用延时猜测请求进度。
      id = '900003'
      submitted = undefined
      phase = 'cancel'
      await buy.click()
      await confirm.locator('input[value="qa_test"]').waitFor({ state: 'attached' })
      await confirm.getByRole('button', { name: '确认支付', exact: true }).click()
      await qr.waitFor()
      page.once('dialog', dialog => dialog.accept())
      await pending.getByRole('button', { name: '取消订单', exact: true }).click()
      await checking.getByText('正在查询订单…', { exact: true }).waitFor()
      assert.equal(await checking.locator('svg:has(title)').count(), 0)
      assert.doesNotMatch(await checking.innerText(), /扫码支付|取消订单|重新打开收银台/)
      assert.ok(await checking.getByRole('button', { name: '刷新状态' }).isDisabled())
      finishCancel()
      const cancelled = page.getByRole('dialog', { name: /订单已取消/ })
      await cancelled.waitFor()
      assert.equal(await cancelled.locator('svg:has(title)').count(), 0)
      assert.doesNotMatch(await cancelled.innerText(), /扫码支付|取消订单|重新打开收银台/)
      await snap(`${label}-cancelled`)
      await page.keyboard.press('Escape')
      await cancelled.waitFor({ state: 'hidden' })
      await reopen.waitFor({ state: 'hidden' })
      assert.deepEqual(writes.slice(1), [['POST', orderPath], ['POST', `${orderPath}/${id}/cancel`]])
    }
  } finally {
    finishCancel()
    await page.unroute(quotes, displayQuote)
    await page.unroute(orders, displayOrder)
  }
}
