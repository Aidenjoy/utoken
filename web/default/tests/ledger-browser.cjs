/** A381、A392、A411。在隔离管理员会话内读取目录账号与模拟支付批次，核对三张表的筛选和翻页。 */
module.exports = async function verifyLedger(page, origin, snap) {
  const { default: assert } = await import('node:assert/strict')
  assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+$/)
  assert.equal(new URL(page.url()).origin, origin)
  const button = (scope, name) =>
    scope.getByRole('button', { name, exact: true })
  const main = page.locator('#content')
  const dialog = page.getByRole('dialog')
  const accounts = `${origin}/api/operation/canvas/accounts`

  // 每页同时核对请求、返回及可见记录。末页再变更条件，只有回到第一页才能看到唯一匹配项。
  async function checkPages(scope, path, filter, many, one) {
    const rows = scope.locator('tbody tr')
    const prev = button(scope, '上一页')
    await rows.nth(19).waitFor()
    assert.equal(await rows.count(), 20)
    assert.equal(await prev.isDisabled(), true)
    const field = scope.locator(`[name="${filter}"]`)
    const firstPage = new Set()
    for (const [number, key, count] of [
      [1, many, 20],
      [2, many, 1],
      [1, one, 1],
    ]) {
      if (number === 1) {
        if (filter === 'source') await field.selectOption(key)
        else await field.fill(key)
      }
      const [response] = await Promise.all([
        page.waitForResponse((r) => r.url().startsWith(`${path}?`)),
        button(scope, number === 1 ? '搜索' : '下一页').click(),
      ])
      const params = new URL(response.url()).searchParams
      assert.equal(params.get(filter), key)
      assert.equal(params.get('page'), String(number))
      assert.equal(params.get('page_size'), '20')
      assert.equal(response.status(), 200)
      const { success, data } = await response.json()
      assert.equal(success, true)
      assert.equal(data.total, key === many ? 21 : 1)
      assert.equal(data.items.length, count)
      const pages = key === many ? 2 : 1
      await scope.getByText(`共 ${data.total} 条`, { exact: true }).waitFor()
      await scope.getByText(`${number} / ${pages}`, { exact: true }).waitFor()
      assert.equal(await rows.count(), count)
      assert.equal(await prev.isDisabled(), number === 1)
      for (const item of data.items) {
        if (filter === 'source') {
          assert.equal(item.source, key)
          assert.equal(item.username, 'qa_member')
        } else assert.ok(item.username.includes(key))
        if (number === 2) assert.equal(firstPage.has(item.id), false)
        if (key === many && number === 1) firstPage.add(item.id)
      }
      assert.equal(firstPage.size, 20)
      const marker = data.items[0].batch_id ?? data.items[0].username
      await rows.first().getByText(marker, { exact: true }).waitFor()
      if (number === 2) await snap(`ledger-${path.split('/').pop()}`)
      if (key === one) return data.items[0]
    }
  }

  // 目录已创建 21 个 qa_grid_ 账号。两类明细均应指向同一会员、同一笔注册礼。
  await page.goto(`${origin}/operation?tab=accounts`)
  const member = await checkPages(
    main,
    accounts,
    'username',
    'grid_',
    'qa_member'
  )
  const user = main.getByRole('row').filter({ hasText: member.username })
  const giftIds = []
  for (const [label, kind] of [
    ['积分批次', 'batches'],
    ['积分流水', 'flows'],
  ]) {
    await button(user, label).click()
    const gift = await checkPages(
      dialog
        .locator('section')
        .filter({ has: page.locator('select[name=source]') }),
      `${accounts}/${member.id}/${kind}`,
      'source',
      'recharge',
      'register'
    )
    await dialog
      .locator('tbody')
      .last()
      .getByText('注册礼', { exact: true })
      .waitFor()
    const column = (name) =>
      dialog.getByRole('columnheader', { name, exact: true })
    await column('剩余积分').waitFor()
    if (kind === 'batches') {
      assert.equal(await column('剩余金额').count(), 0)
      await column('批次金额').waitFor()
    } else {
      assert.equal(await column('本批应付金额').count(), 0)
      await column('本批实付金额').waitFor()
    }
    giftIds.push(gift.batch_id)
    await page.keyboard.press('Escape')
    await dialog.waitFor({ state: 'hidden' })
  }
  assert.equal(giftIds[0], giftIds[1])
}
