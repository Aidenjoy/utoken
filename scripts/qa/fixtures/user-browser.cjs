/** 用户端补验只使用本轮临时数据库。先以已升级会员运行，再以未开通的测试管理员运行。 */
const assert = require('node:assert/strict')

async function canvasRead(page, url, path) {
  assert.match(url, /^http:\/\/127\.0\.0\.1:\d+$/)
  assert.equal(new URL(page.url()).origin, url)
  const result = await page.request.get(url + '/api/canvas/' + path, {maxRedirects:0})
  assert.equal(result.status(), 200)
  const body = await result.json()
  assert.equal(body.success, true)
  return body.data
}

async function openWallet(page) {
  const trigger = page.getByRole('button', {name:/^可用积分 /}).first()
  const panel = page.getByRole('dialog').filter({hasText:'个人会员'})
  if (page.viewportSize().width < 768) {
    // 顶栏与移动端保存通知共用屏幕顶端，等待提示消失后再触控。
    await page.locator('[data-sonner-toast]').first().waitFor({state:'hidden'})
    await trigger.click()
  } else await trigger.hover()
  await panel.locator('dd').first().waitFor()
  return panel
}

// U038、U043、U097。从顶栏进入，核对排序弹层的余额、期限、编辑状态及实际持久化。
async function verifyWallet(page, url, snap) {
  const before = await canvasRead(page, url, 'points')
  const categories = ['free', 'member', 'recharge']
  assert.deepEqual(before.order, categories)
  const names = ['免费领取积分', '会员订购积分', '通用充值积分']
  const notes = [/每日登录.*零点清零.*注册礼/, /有效期 31 天/, /每笔充值独立计算有效期/]
  const order = page.getByRole('dialog').filter({hasText:'积分消耗顺序设置'}).filter({has:page.locator('ol')})
  async function checkOrder(indices) {
    const panel = await openWallet(page)
    await panel.getByRole('button', {name:'积分消耗顺序设置'}).click()
    await order.getByText(/优先消耗最早到期的积分.*新生成的任务生效/).waitFor()
    const rows = order.locator('ol li')
    assert.equal(await rows.count(), 3)
    for (const [position, index] of indices.entries()) {
      const row = rows.nth(position)
      await row.getByText(names[index], {exact:true}).waitFor()
      assert.match(await row.locator('p').innerText(), notes[index])
      assert.equal((await row.locator('strong').innerText()).replaceAll(',', ''), before.balance[categories[index]])
    }
  }
  async function save(indices) {
    const [result] = await Promise.all([
      page.waitForResponse(r => r.url() === url + '/api/canvas/points/order' && r.request().method() === 'PUT'),
      order.getByRole('button', {name:'保存', exact:true}).click()
    ])
    assert.equal((await result.json()).success, true)
    await order.waitFor({state:'hidden'})
    const after = await canvasRead(page, url, 'points')
    assert.deepEqual(after.balance, before.balance)
    assert.deepEqual(after.order, indices.map(i => categories[i]))
    await page.mouse.move(20, 800)
  }
  await checkOrder([0,1,2])
  const restore = order.getByRole('button', {name:'恢复默认顺序'})
  const dialogBox = await order.boundingBox()
  const restoreBox = await restore.boundingBox()
  assert.ok(restoreBox.x > dialogBox.x + dialogBox.width / 2 && restoreBox.y < dialogBox.y + 80)
  await snap('wallet-order')
  await order.getByRole('button', {name:'调整顺序'}).click()
  await order.getByRole('button', {name:/^下移/}).first().click()
  await save([1,0,2])
  await checkOrder([1,0,2])
  await restore.click()
  await save([0,1,2])
  const panel = await openWallet(page)
  await panel.getByRole('link', {name:'积分管理'}).click()
  await page.waitForURL(url + '/rewards?tab=points')
  await page.locator('main h1').filter({hasText:/^积分明细$/}).waitFor()
  await panel.waitFor({state:'hidden'})
}

// U057、U068、U079。按北京时区选择测试库建立前的日期，不能把加载失败或上一页残留当作空表。
async function verifyEmptyDetails(page, url, snap) {
  const main = page.locator('main')
  for (const [tab, name] of [['earned','已获取'], ['spent','已消耗'], ['expired','已过期']]) {
    const switcher = main.getByRole('button',{name, exact:true})
    if (tab !== 'earned') await switcher.click()
    assert.equal(await switcher.getAttribute('aria-pressed'), 'true')
    const [result] = await Promise.all([
      page.waitForResponse(r => {
        const target = new URL(r.url())
        return target.pathname === '/api/canvas/points/details' && target.searchParams.get('tab') === tab &&
          target.searchParams.get('until') === String(Date.parse('2001-01-02T00:00:00+08:00')/1000)
      }),
      main.locator('input[type=date]').last().fill('2001-01-01')
    ])
    const body = await result.json()
    assert.equal(body.success, true)
    assert.equal(body.data.total, 0)
    await main.getByText('暂无数据', {exact:true}).waitFor()
    assert.equal(await main.locator('tbody tr').count(), 0)
    for (const label of ['下载明细','上一页','下一页']) {
      assert.equal(await main.getByRole('button', {name:label, exact:true}).isDisabled(), true)
    }
    await snap('empty-' + tab)
  }
}

// U084。隔离账号无跨日退款，用只读展示夹具验证布局。真实账本取值与导出内容由 Go 场景核对。
async function verifyExpiredTask(page, url, snap) {
  const main = page.locator('main')
  const item = {
    id:'71', batch_id:'101', source:'login', detail:'每日登录',
    time:1798128000, effective_at:1798100000, original_points:'20', points:'7',
    task_id:'yh_102', task_type:'image', model:'qa-expired-image',
    project:'过期退款示例', task_detail:'2K · 输入0张 · 输出1张',
  }
  const details = target => target.origin === url && target.pathname === '/api/canvas/points/details' &&
    target.searchParams.get('tab') === 'expired' && target.searchParams.get('model') === item.model
  const fixture = route => route.fulfill({json:{success:true, data:{items:[item], total:1}}})
  await page.route(details, fixture)
  try {
    await main.getByRole('button', {name:'重置', exact:true}).click()
    await main.getByRole('searchbox', {name:'模型', exact:true}).fill(item.model)
    const row = main.locator('tbody tr').filter({hasText:item.task_id})
    const summary = row.getByText(item.task_detail, {exact:true})
    await summary.scrollIntoViewIfNeeded()
    assert.ok((await row.innerText()).includes(item.detail))
    await snap('expired-task-fixture')
    const [download, response] = await Promise.all([
      page.waitForEvent('download'),
      page.waitForResponse(r => r.url().startsWith(url + '/api/canvas/points/export?')),
      main.getByRole('button', {name:'下载明细', exact:true}).click(),
    ])
    const params = new URL(response.url()).searchParams
    assert.equal(params.get('tab'), 'expired')
    assert.equal(params.get('model'), item.model)
    assert.equal(params.get('include_task_detail'), 'true')
    assert.equal(response.status(), 200)
    assert.equal(await download.failure(), null)
    assert.match(await response.text(), /任务详情\r?\n$/)
  } finally {
    await page.unroute(details, fixture)
  }
}

// U155。鼠标实际点击语义禁用按钮，验证提示居中、自动消失，且没有发起购买报价。
async function verifyTierLimits(page, snap) {
  const attempts = []
  const watch = request => {
    if (request.url().endsWith('/api/canvas/shop/quote')) attempts.push(request.method())
  }
  page.on('request', watch)
  try {
    for (const target of ['标准版', '进阶版']) {
      const card = page.locator('main article').filter({hasText:target})
      const button = card.getByRole('button')
      assert.equal(await button.getAttribute('aria-disabled'), 'true')
      await button.scrollIntoViewIfNeeded()
      const box = await button.boundingBox()
      await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2)
      const notice = page.getByRole('status').filter({hasText:'当前已是进阶版，不可购买' + target})
      await notice.waitFor()
      const info = await notice.boundingBox()
      const size = page.viewportSize()
      assert.ok(Math.abs(info.x + info.width / 2 - size.width / 2) < 2)
      assert.ok(Math.abs(info.y + info.height / 2 - size.height / 2) < 2)
      if (target === '标准版') await snap('plan-denied')
      else await notice.waitFor({state:'hidden',timeout:5000})
    }
    assert.deepEqual(attempts, [])
  } finally {
    page.off('request', watch)
  }
}

// U157。测试易支付没有代扣能力。仅模拟两个只读接口的开关，取消提交走真实接口的幂等分支。
async function verifyRenewalControls(page, url, snap) {
  const before = await canvasRead(page, url, 'points')
  const member = before.membership
  assert.equal(member.status, 'active')
  assert.equal(member.auto_renew, false)
  assert.equal((await canvasRead(page, url, 'shop')).auto_renew, false)
  const cancel = page.getByRole('button', {name:'取消自动续费',exact:true})
  assert.equal(await cancel.count(), 0)
  const points = url + '/api/canvas/points'
  const shop = url + '/api/canvas/shop'
  const fixture = async route => {
    const response = await route.fetch({maxRedirects:0})
    const body = await response.json()
    const record = route.request().url() === points ? body.data.membership : body.data
    record.auto_renew = true
    await route.fulfill({response, json:body})
  }
  await page.route(points, fixture)
  await page.route(shop, fixture)
  try {
    await page.reload()
    await cancel.waitFor()
    await snap('renewal-fixture')
    page.once('dialog', dialog => dialog.dismiss())
    await cancel.click()
    assert.equal(await cancel.isEnabled(), true)
  } finally {
    await page.unroute(points, fixture)
    await page.unroute(shop, fixture)
  }
  page.once('dialog', dialog => dialog.accept())
  const [response] = await Promise.all([
    page.waitForResponse(r => r.url() === url + '/api/canvas/membership/cancel'),
    cancel.click()
  ])
  assert.deepEqual(response.request().postDataJSON(), {plan_id:member.plan_id, expires_at:member.expires_at})
  assert.equal((await response.json()).success, true)
  await cancel.waitFor({state:'hidden'})
  await page.locator('main').getByText('未开启自动续费', {exact:true}).waitFor()
  const after = await canvasRead(page, url, 'points')
  assert.deepEqual(after.membership, member)
  assert.deepEqual(after.balance, before.balance)
}

module.exports = async function verifyUser(page, url, snap) {
  assert.match(url, /^http:\/\/127\.0\.0\.1:\d+$/)
  assert.equal(page.url(), url + '/rewards?tab=plans')
  await verifyTierLimits(page, snap)
  await verifyRenewalControls(page, url, snap)
  await verifyWallet(page, url, snap)
  await verifyEmptyDetails(page, url, snap)
  await verifyExpiredTask(page, url, snap)
}

// U106、U128。以配置中的基础值独立重算前台每张卡的派生数字，避免直接采用接口的展示值。
async function verifyCard(card, offer) {
  const number = n => Number(n).toLocaleString('en-US')
  const currency = cents => '¥' + (cents / 100).toLocaleString('en-US', {minimumFractionDigits:2})
  const savings = offer.original_cents - offer.price_cents
  const text = await card.innerText()
  assert.equal(await card.locator('h2').innerText(), offer.name)
  assert.equal(offer.saving_cents, savings)
  assert.ok(text.includes(currency(offer.price_cents)), offer.name)
  if (savings > 0) {
    assert.equal(await card.locator('s').innerText(), currency(offer.original_cents))
    assert.ok(text.includes('立省 ' + currency(savings)), offer.name)
  }
  if (offer.kind === 'pack') {
    const sum = BigInt(offer.paid_points) + BigInt(offer.bonus_points)
    assert.equal(offer.total_points, String(sum))
    assert.equal(await card.locator('strong').first().innerText(), number(sum))
    assert.ok(text.includes('充 ' + number(offer.paid_points) + ' + 赠 ' + number(offer.bonus_points)))
    assert.ok(text.includes('2 年有效'))
  } else {
    const periods = {year:12, quarter:3, month:1}[offer.cycle]
    const points = BigInt(offer.period_points) * BigInt(periods)
    assert.equal(offer.total_points, String(points))
    assert.ok(text.includes(offer.tag))
    assert.ok(text.includes('每期 ' + number(offer.period_points) + ' 积分 · 31 天'))
    assert.ok(text.includes('折合 ¥' + number(Math.round(offer.price_cents / (periods * 100))) + '/月'))
    const milli = (20n * BigInt(offer.price_cents) + points) / (2n * points)
    assert.ok(text.includes('1 积分参考价 ¥' + (Number(milli) / 1000).toFixed(3)))
  }
}

// U032、U138、U146。未开通的真实测试账号切换各个周期，每档模型和权益与年付版逐项比较。
module.exports.verifyGuest = async function verifyGuest(page, url, snap) {
  const snapshot = await canvasRead(page, url, 'points')
  assert.equal(snapshot.membership.status, 'none')
  await page.goto(url + '/rewards?tab=points')
  const panel = await openWallet(page)
  await panel.getByText('未开通会员',{exact:true}).waitFor()
  await snap('wallet-inactive')
  await panel.getByRole('link',{name:'开通会员'}).click()
  await page.waitForURL(url + '/rewards?tab=plans')
  await panel.waitFor({state:'hidden'})
  const {items} = await canvasRead(page, url, 'shop')
  const annual = items.filter(item => item.cycle === 'year')
  const names = ['标准版','进阶版','高级版','豪华版','至尊版']
  assert.deepEqual(annual.map(item => item.name), names)
  const cards = page.locator('main article')
  const plan = page.locator('main').getByRole('button', {name:'立即开通',exact:true})
  await plan.first().waitFor()
  for (const [cycle, label] of [['year','包年'], ['quarter','包季'], ['month','包月']]) {
    const tab = page.getByRole('button',{name:label,exact:true})
    if (cycle !== 'year') await tab.click()
    assert.equal(await tab.getAttribute('aria-pressed'), 'true')
    const offers = items.filter(o => o.cycle === cycle)
    assert.equal(offers.length, 5)
    assert.equal(await plan.count(), 5)
    for (const [i, offer] of offers.entries()) {
      const base = annual[i]
      assert.equal(offer.name, names[i])
      assert.equal(offer.id, base.id)
      assert.equal(offer.concurrency, [5,8,11,20,30][i])
      assert.equal(offer.storage_gb, [10,20,30,50,60][i])
      assert.deepEqual(offer.models, base.models)
      const card = cards.nth(i)
      await verifyCard(card, offer)
      assert.deepEqual(await card.locator('li').allInnerTexts(), [
        offer.concurrency + ' 个并发任务',
        '云端存储空间 ' + offer.storage_gb + ' GB',
        '可用模型 · ' + (offer.models.join('、') || '沿用站点权限')
      ])
    }
    await snap('guest-' + cycle)
  }
  await page.locator('a[aria-label][href*="tab=shop"]').first().click()
  await page.waitForURL(url + '/rewards?tab=shop')
  await page.locator('main').getByText('轻量尝鲜', {exact:true}).waitFor()
  const packs = items.filter(o => o.kind === 'pack')
  assert.equal(packs.length, 6)
  assert.equal(await cards.count(), 6)
  for (const [i, item] of packs.entries()) await verifyCard(cards.nth(i), item)
}
