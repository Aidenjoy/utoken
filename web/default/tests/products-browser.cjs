/** 仅用于 scripts/qa 的临时数据库。只发布临时档位，代购仅报价，拦截创建订单。 */
module.exports = async function verifyProducts(page, origin, snap) {
  const { default: assert } = await import('node:assert/strict')
  assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+$/)
  assert.equal(new URL(page.url()).origin, origin)
  const manage = (tab) => page.goto(`${origin}/operation?tab=${tab}`)
  const row = (text) => page.getByRole('row').filter({ hasText: text })
  const dialog = page.getByRole('dialog').last()
  const button = (name, scope = page) =>
    scope.getByRole('button', { name, exact: true })
  const search = (name) => page.getByRole('searchbox', { name, exact: true })
  const field = (name) => page.locator(`[name="${name}"]`)
  const plan = 'qa_browser_plan'
  const pack = 'qa_browser_pack'
  async function publish(id, off = false) {
    const [response] = await Promise.all([
      page.waitForResponse(
        (r) =>
          r.url() === `${origin}/api/operation/canvas/products` &&
          r.request().method() === 'PUT'
      ),
      button(off ? '下架' : '确认发布', dialog).click(),
    ])
    assert.equal(response.status(), 200)
    const body = await response.json()
    assert.equal(body.success, true)
    const items = body.data.items.filter((item) => item.id === id)
    assert.equal(items.length, id === plan ? 3 : 1)
    assert.ok(items.every((item) => Boolean(item.off_sale) === off))
    await dialog.waitFor({ state: 'hidden' })
    return items
  }
  async function changeSale(id, name) {
    for (const [action, before, after] of [
      ['下架', '在售', '已下架'],
      ['重新上架', '已下架', '在售'],
    ]) {
      const toggle = button(action, row(name))
      await toggle.click()
      await button('取消', dialog).click()
      await row(name).getByText(before, { exact: true }).waitFor()
      await toggle.click()
      await publish(id, action === '下架')
      await row(name).getByText(after, { exact: true }).waitFor()
    }
    await button('下架', row(name)).click()
    await publish(id, true)
    await row(name).getByText('已下架', { exact: true }).waitFor()
  }
  const submit = () => button('保存修改').click()
  // 方案按周期各自排序、检索和配置。新增默认在售，旧档的名称、权益和状态不应被改动。
  await manage('plans')
  await row('标准版').waitFor()
  assert.equal(await page.locator('tbody tr').count(), 5)
  await search('档位名称').fill('准')
  await search('定位标签').fill('尝鲜')
  assert.equal(await page.locator('tbody tr').count(), 1)
  await search('档位名称').fill('')
  await search('定位标签').fill('')
  await button('编辑 至尊版').click()
  assert.equal(await field('year.renew').isEditable(), false)
  assert.equal(await field('year.renew').inputValue(), '')
  await button('取消', dialog).click()
  await button('新增会员档位').click()
  const form = page.getByRole('form', { name: '新增会员档位' })
  assert.equal(await form.getByRole('switch').isChecked(), true)
  await field('id').fill(plan)
  const values = [
    [
      'year',
      '包年',
      '新档位',
      '120.00490000',
      '125.00500000',
      '100',
      '1',
      '5',
      ['¥5.00', '¥10', '¥0.100'],
    ],
    [
      'quarter',
      '包季',
      'QA 季度',
      '16.5',
      '19',
      '25',
      '2',
      '0',
      ['¥2.50', '¥6', '¥0.220'],
    ],
    ['month', '包月', '新档位', '0', '0', '0', '0', '3', ['¥0.00', '¥0', '—']],
  ]
  for (const [
    cycle,
    label,
    name,
    price,
    original,
    points,
    concurrency,
    storage,
    display,
  ] of values) {
    const group = form.getByRole('group', { name: label })
    for (const key of ['price', 'original', 'points']) {
      assert.equal(await field(`${cycle}.${key}`).inputValue(), '0')
    }
    assert.equal(await field(`${cycle}.name`).inputValue(), '新档位')
    assert.equal(await field(`${cycle}.renew`).inputValue(), '')
    for (const [key, value] of Object.entries({
      name,
      price,
      original,
      points,
      concurrency,
      storage,
      tag: `QA ${label}`,
    })) {
      await field(`${cycle}.${key}`).fill(value)
    }
    assert.deepEqual(await group.locator('dd').allTextContents(), display)
  }
  await field('year.renew').fill('130')
  await field('year.original').fill('120.0048')
  await field('quarter.price').fill('0')
  await field('month.renew').fill('0')
  await submit()
  for (const name of ['year.original', 'quarter.price', 'month.renew']) {
    assert.equal(await field(name).getAttribute('aria-invalid'), 'true')
  }
  await field('year.original').fill('125.00500000')
  await field('quarter.price').fill('16.5')
  await field('month.renew').fill('')
  await submit()
  await form.getByText('请为该付费周期选择至少一个模型。').waitFor()
  const year = form.getByRole('group', { name: '包年' })
  await year.locator('summary').click()
  const models = ['doubao-seedream-5-5', 'wan3.0-video']
  for (const model of models) {
    const box = year.getByRole('checkbox', { name: new RegExp(model) })
    await box.check()
    assert.match(await box.locator('..').locator('span').innerText(), /\d/)
  }
  assert.equal(await field('year.models').inputValue(), models.join('\n'))
  await year.locator('summary').click()
  await field('quarter.models').fill(models[1])
  await field('month.models').fill(models[0])
  await field('year.name').fill('标准版')
  await submit()
  await form.getByRole('alert').first().waitFor()
  assert.equal(await field('year.name').getAttribute('aria-invalid'), 'true')
  await field('year.name').fill('新档位')
  await year.evaluate((el) => el.scrollIntoView({ block: 'start' }))
  await snap('plan-editor')
  await submit()
  await dialog.getByText('QA 季度', { exact: true }).first().waitFor()
  const [annual, quarter, monthly] = await publish(plan)
  assert.deepEqual(annual.models, models)
  assert.equal(annual.price_yuan, '120.00490000')
  assert.equal(annual.renew_cents, 13000)
  assert.deepEqual(quarter.models, [models[1]])
  assert.equal(quarter.concurrency, 2)
  assert.equal(monthly.storage_gb, 3)
  assert.equal(monthly.price_cents, 0)
  assert.equal(monthly.period_points, '0')
  await search('可用模型').fill('SeedReam')
  assert.equal(await page.locator('tbody tr').count(), 1)
  await search('可用模型').fill('')
  for (const valueRow of values) {
    const [, label, name] = valueRow
    const display = valueRow.at(-1)
    await button(label).click()
    const first = page.locator('tbody tr').first()
    assert.ok((await first.innerText()).includes(name))
    for (const value of display) {
      await first.getByText(value, { exact: true }).first().waitFor()
    }
  }
  await button('新增会员档位').click()
  assert.equal(await field('year.name').inputValue(), '新档位2')
  assert.equal(await field('quarter.name').inputValue(), '新档位')
  await button('取消', form).click()
  await button('包年').click()
  await button('编辑 新档位').click()
  assert.equal(await field('year.price').inputValue(), '120.00490000')
  await field('year.name').fill('QA 年度')
  await submit()
  await publish(plan)
  await changeSale(plan, 'QA 年度')
  for (const [, label, name] of values.slice(1)) {
    await button(label).click()
    await row(name).getByText('已下架', { exact: true }).waitFor()
  }
  await page.reload()
  await row('QA 年度').getByText('已下架', { exact: true }).waitFor()
  await snap('plan-status')
  // 充值档重复名、零到账、有效期、八位标价和赠量联动。
  await manage('packs')
  await row('轻量尝鲜').waitFor()
  assert.equal(await page.locator('tbody tr').count(), 6)
  await button('新增积分档位').click()
  const packForm = page.getByRole('form', { name: '新增积分档位' })
  assert.equal(await packForm.getByRole('switch').isChecked(), true)
  for (const [name, value] of Object.entries({
    name: '新档位',
    bonus: '0',
    months: '24',
    paid: '',
    price: '',
    original: '',
  })) {
    assert.equal(await field(name).inputValue(), value)
  }
  for (const [name, value] of Object.entries({
    id: pack,
    paid: '0',
    months: '0',
    price: '15.00490000',
    original: '20.00500000',
  })) {
    await field(name).fill(value)
  }
  await submit()
  for (const name of ['months', 'bonus']) {
    assert.equal(await field(name).getAttribute('aria-invalid'), 'true')
  }
  await field('months').fill('24')
  await field('paid').fill('1000')
  await field('bonus').fill('80')
  await field('name').fill('轻量尝鲜')
  await submit()
  assert.equal(await field('name').getAttribute('aria-invalid'), 'true')
  await field('name').fill('新档位')
  assert.match(
    await packForm.locator('[aria-live=polite]').innerText(),
    /1,080.*¥5.00/
  )
  const viewport = page.viewportSize()
  await page.setViewportSize({ width: 390, height: 844 })
  await page.waitForFunction(
    () => document.documentElement.scrollWidth <= window.innerWidth
  )
  await field('paid').evaluate((el) =>
    el.parentElement.scrollIntoView({ block: 'start' })
  )
  await snap('pack-editor-mobile')
  await page.setViewportSize(viewport)
  await submit()
  const [saved] = await publish(pack)
  assert.equal(saved.valid_months, 24)
  assert.equal(saved.bonus_points, '80')
  await button('新增积分档位').click()
  assert.equal(await field('name').inputValue(), '新档位2')
  await button('取消', packForm).click()
  await button('编辑 新档位').click()
  await field('name').fill('QA 充值')
  await field('months').fill('18')
  await submit()
  const [edited] = await publish(pack)
  assert.equal(edited.valid_months, 18)
  await search('档位名称').fill('充值')
  assert.equal(await page.locator('tbody tr').count(), 1)
  await changeSale(pack, 'QA 充值')
  await page.reload()
  await row('QA 充值').getByText('已下架', { exact: true }).waitFor()
  await snap('pack-status')
  // 代购只允许读取目录和报价。任何误触下单都中止请求，并让测试失败。
  const orders = /\/api\/(?:operation\/canvas\/users\/\d+|canvas)\/orders$/
  let attempted = 0
  const stop = (route) => {
    attempted++
    return route.abort()
  }
  await page.route(orders, stop)
  const close = async () => {
    await page.keyboard.press('Escape')
    await dialog.waitFor({ state: 'hidden' })
  }
  async function verifyQuote(user, tier, amount, details, screenshot) {
    const card = dialog.getByRole('article').filter({ hasText: tier })
    const [response] = await Promise.all([
      page.waitForResponse(
        (r) =>
          r.url().startsWith(`${origin}/api/operation/canvas/users/`) &&
          r.url().endsWith('/shop/quote')
      ),
      card.getByRole('button').last().click(),
    ])
    assert.equal(response.status(), 200)
    const quote = (await response.json()).data
    assert.equal(quote.offer.name, tier)
    assert.equal(quote.payable_cents, amount)
    assert.ok(!quote.auto_renew)
    const confirm = page.getByRole('dialog', {
      name: new RegExp(`确认订单.*${user}`),
    })
    await confirm
      .locator('input[type=radio]')
      .first()
      .waitFor({ state: 'attached' })
    const text = await confirm.innerText()
    assert.ok(!text.includes('续费价'))
    for (const value of [tier, '本订单为一次性支付', ...details]) {
      assert.ok(text.includes(value), value)
    }
    await snap(screenshot)
    await button('取消', confirm).click()
    await confirm.waitFor({ state: 'hidden' })
    await card.waitFor()
    await close()
    return quote
  }
  try {
    await manage('members')
    const member = row('qa_member')
    const admin = row('qa_admin')
    // 后台暂时隐藏开通和充值，入口恢复后继续核对代购报价。
    const expectJoinAndTopUp = false
    await admin.waitFor()
    if (expectJoinAndTopUp) {
      await button('开通会员', admin).click()
      for (const cycle of ['包季', '包月', '包年']) {
        await button(cycle, dialog).click()
        assert.equal(await dialog.getByRole('article').count(), 5)
        assert.equal(
          await dialog
            .getByRole('article')
            .filter({ hasText: /QA 年度|QA 季度|新档位/ })
            .count(),
          0
        )
      }
      await verifyQuote(
        'qa_admin',
        '标准版',
        56900,
        ['包年', '¥569.00', '1,500', '18,000'],
        'admin-join'
      )
    } else {
      assert.equal(await button('开通会员', admin).count(), 0)
    }
    // 全量脚本在进入 Chrome 前已将 qa_member 升为进阶版；空白预览库没有购买记录。
    const upgrade = button('升级会员', member)
    const active = (await upgrade.count()) === 1
    if (process.env.QA_MAIL_FILE) assert.equal(active, true)
    if (active) {
      // A559：对比服务端变更记录，避免只检查尚未刷新的列表行。
      const read = async (path) => {
        const response = await page.request.get(
          `${origin}/api/operation/canvas/members${path}`,
          { maxRedirects: 0 }
        )
        assert.equal(response.status(), 200)
        const body = await response.json()
        assert.equal(body.success, true)
        return body.data
      }
      const users = await read('?username=qa_member')
      assert.equal(users.total, 1)
      const changes = `/${users.items[0].user_id}/changes`
      const history = await read(changes)
      assert.ok(history.total >= 2)
      const before = await member.innerText()
      await upgrade.click()
      await dialog.getByRole('article').first().waitFor()
      assert.deepEqual(
        await dialog.getByRole('article').locator('h2').allTextContents(),
        ['高级版', '豪华版', '至尊版']
      )
      assert.equal(
        await dialog.getByRole('button', { name: /包季|包月/ }).count(),
        0
      )
      await snap('admin-upgrade-offers')
      const q = await verifyQuote(
        'qa_member',
        '高级版',
        270000,
        [
          '进阶版',
          '包年',
          '1,199.00',
          '3,899.00',
          '2,700.00',
          '每期差价',
          '225.00',
          '剩余 12',
          '补发 16,300',
          '会员到期日不变',
        ],
        'admin-upgrade'
      )
      assert.equal(q.upgrade_detail.from_price_cents, 119900)
      assert.equal(q.upgrade_detail.remaining_periods, 12)
      assert.equal(q.upgrade_detail.bonus_points, '16300')
      assert.equal(await member.innerText(), before)
      assert.deepEqual(await read(changes), history)
    }
    await manage('customers')
    await button('购买与到期记录', member).click()
    if (active) {
      await dialog
        .locator('tbody tr')
        .filter({ hasText: '轻量尝鲜' })
        .first()
        .waitFor()
    } else {
      await dialog.getByText('暂无购买记录').waitFor()
    }
    await snap('admin-purchases')
    await close()
    if (expectJoinAndTopUp) {
      await button('积分充值', member).click()
      await dialog.getByRole('article').first().waitFor()
      assert.equal(await dialog.getByRole('article').count(), 6)
      assert.equal(await dialog.getByText('QA 充值').count(), 0)
      await verifyQuote(
        'qa_member',
        '轻量尝鲜',
        49900,
        ['7,500', '3,750', '11,250', '499.00'],
        'admin-recharge'
      )
    } else {
      assert.equal(await button('积分充值', member).count(), 0)
    }
    assert.equal(attempted, 0)
  } finally {
    await page.unroute(orders, stop)
  }
}
