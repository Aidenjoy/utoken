/** 仅由 scripts/qa 的隔离 Chrome 会话调用。目录、角色和字典写入仅作用于本轮测试库。 */

module.exports = async function verifyCanvasManagement(page, origin, snap) {
  const { default: assert } = await import('node:assert/strict')
  assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+$/)
  assert.equal(new URL(page.url()).origin, origin)
  const button = (name) => page.getByRole('button', { name, exact: true })
  const manage = (tab) => page.goto(`${origin}/operation?tab=${tab}`)
  async function confirm(path, name = '确认') {
    const [response] = await Promise.all([
      page.waitForResponse(
        (r) =>
          r.url() === `${origin}/api/operation/canvas/${path}` &&
          r.request().method() !== 'GET'
      ),
      button(name).last().click(),
    ])
    assert.equal(response.status(), 200, path)
    assert.equal((await response.json()).success, true, path)
    await button(name).last().waitFor({ state: 'hidden' })
  }

  // 使用日志应展示任务开始时锁定的基准价和分批结算，不能按当前模型重算。
  const image = page
    .getByRole('row')
    .filter({ hasText: 'doubao-seedream-5-5' })
    .filter({ hasText: '¥0.22400000' })
  await image.last().getByRole('button', { name: '详情' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByText('¥0.23000000', { exact: true }).first().waitFor()
  await dialog.getByText('¥0.22400000', { exact: true }).first().waitFor()
  await snap('usage-detail')

  await manage('accounts')
  const member = page.getByRole('row').filter({ hasText: 'qa_member' })
  await member.getByRole('button', { name: '积分流水' }).click()
  await dialog.locator('select[name=action]').selectOption('spent')
  const sources = await dialog
    .locator('select[name=source] option')
    .evaluateAll((options) => options.map((o) => o.value))
  assert.deepEqual(sources.sort(), ['', 'debit', 'upgrade'])
  const [spent] = await Promise.all([
    page.waitForResponse(
      (r) => r.url().includes('/flows?') && r.url().includes('action=spent')
    ),
    dialog.getByRole('button', { name: '搜索', exact: true }).click(),
  ])
  assert.equal((await spent.json()).success, true)
  await dialog
    .locator('tbody')
    .last()
    .getByText('生成消耗', { exact: true })
    .first()
    .waitFor()
  await snap('account-flows')

  await manage('directory')
  await button('添加用户').click()
  await dialog.locator('input[name=username]').fill('qa_ui_account')
  await dialog.locator('input[name=password]').fill('QA-ui-1234')
  await button('核对修改').click()
  await confirm('users')
  const row = page.getByRole('row').filter({ hasText: 'qa_ui_account' })
  await row.locator('input[type=checkbox]').check()
  await button('设置角色').click()
  await dialog.locator('select[name=role]').selectOption('5')
  await dialog.locator('input[value=member]').uncheck()
  await dialog.locator('input[value=operator]').check()
  await button('核对修改').click()
  await confirm('users')
  await row.getByText('用户管理员', { exact: true }).waitFor()
  await row.getByRole('button', { name: '禁用', exact: true }).click()
  await confirm('users')
  await row.getByText('已禁用', { exact: true }).waitFor()
  await snap('user-status')

  // 刚创建的测试账号有注册礼。即便没有订阅，从会员列表确认删除也必须被拒绝。
  await manage('members')
  const remove = row.getByRole('button', { name: '删除', exact: true })
  await remove.click()
  await dialog.getByText('qa_ui_account', { exact: true }).waitFor()
  const [conflict] = await Promise.all([
    page.waitForResponse(
      (r) =>
        r.url().endsWith('/canvas/users') && r.request().method() === 'POST'
    ),
    button('确认').last().click(),
  ])
  assert.equal(conflict.status(), 409)
  assert.equal((await conflict.json()).success, false)
  await dialog.getByRole('alert').waitFor()
  await snap('member-delete-denied')
  await button('取消').last().click()
  await dialog.waitFor({ state: 'hidden' })
  await remove.waitFor()

  await manage('access')
  await button('添加').first().click()
  await dialog.locator('input[name=name]').fill('QA 审核组')
  await dialog.locator('input[value=usage]').check()
  await button('核对修改').click()
  await confirm('access')
  await page.getByText('QA 审核组', { exact: true }).waitFor()
  await snap('access-roles')
  await page
    .getByRole('row')
    .filter({ hasText: 'QA 审核组' })
    .getByRole('button', { name: '编辑', exact: true })
    .click()
  await dialog.locator('input[name=name]').fill('QA 模型审核')
  await snap('role-drawer')
  await button('核对修改').click()
  await confirm('access')
  await page.getByText('QA 模型审核', { exact: true }).waitFor()
  await button('菜单管理').click()
  await page
    .getByRole('row')
    .filter({ hasText: '使用日志' })
    .getByRole('button', { name: '编辑', exact: true })
    .click()
  await dialog.locator('input[name=route]').fill('/operation?tab=usage')
  await button('核对修改').click()
  await confirm('access')
  await page.getByText('/operation?tab=usage', { exact: true }).waitFor()
  await button('字典管理').click()
  await page
    .getByRole('row')
    .filter({ hasText: 'Model Tag' })
    .getByRole('button', { name: '字典项管理' })
    .click()
  await dialog.getByRole('button', { name: '添加', exact: true }).click()
  await page.locator('input[name=value]').fill('QA 测试标签')
  await button('核对修改').click()
  await confirm('access')
  await page.getByText('QA 测试标签', { exact: true }).waitFor()

  await manage('pricing')
  await button('添加模型').click()
  await dialog.getByText('QA 测试标签', { exact: true }).waitFor()
  const name = dialog.getByPlaceholder('gpt-4')
  const multiplier = dialog.getByLabel('计费倍率', { exact: true })
  assert.equal(await name.getAttribute('required'), '')
  assert.equal(await multiplier.getAttribute('required'), '')
  assert.equal(await multiplier.inputValue(), '1')
  await name.fill('qa-ui-model')
  await button('保存模型价格').click()
  await dialog.getByRole('alert').filter({ hasText: '请检查价格' }).waitFor()
  await multiplier.fill('0')
  await button('保存模型价格').click()
  await dialog.getByRole('alert').filter({ hasText: '请输入大于零' }).waitFor()
  await multiplier.fill('1.2')
  const prices = dialog.locator('input[placeholder="0"]')
  const channels = [
    'output',
    'cache_read',
    'cache_write',
    'image_input',
    'audio_input',
    'audio_output',
  ]
  assert.equal(await prices.count(), 7)
  assert.equal(await dialog.getByRole('switch').count(), 6)
  await dialog.locator('input[id="-input"]').fill('0.1')
  for (const [index, channel] of channels.entries()) {
    const field = dialog.locator(`input[id="-${channel}"]`)
    assert.equal(await field.isDisabled(), true)
    await dialog.getByRole('switch').nth(index).click()
    await field.fill('0.02')
  }
  await snap('pricing-token')
  const extra = dialog.getByRole('combobox', { name: '定价模式' })
  const resolutions = ['480p', '720p', '1080p', '4k']
  for (const [mode, specs, rates] of [
    ['second', resolutions, ['output']],
    ['second_io', [...resolutions, '4k-hdr'], ['input', 'output']],
    ['video_token', resolutions, ['video_without_input', 'video_with_input']],
    ['image', [''], ['input', 'output']],
  ]) {
    if (mode === 'second') await button('按秒分辨率').click()
    else await extra.selectOption(mode)
    assert.equal(await prices.count(), specs.length * rates.length)
    for (const spec of specs) {
      for (const rate of rates) {
        const field = dialog.locator(`input[id="${spec}-${rate}"]`)
        assert.equal(
          await field.inputValue(),
          '',
          'switching modes clears previous rates'
        )
        assert.equal(await field.getAttribute('placeholder'), '0')
        await field.fill(rate === 'input' ? '0' : '0.53')
      }
    }
    if (mode !== 'image') await dialog.getByText(/HTTP 400/).waitFor()
    await snap(`pricing-${mode}`)
  }
  await button('按 Token').click()
  assert.equal(await dialog.locator('input[id="-input"]').inputValue(), '')
  await dialog.locator('input[id="-input"]').fill('1.235')
  await button('保存模型价格').click()
  await confirm('pricing', '确认发布')
  await page.getByText('qa-ui-model', { exact: true }).waitFor()
  await button('编辑 qa-ui-model').click()
  assert.equal(await dialog.locator('input[id="-input"]').inputValue(), '1.235')
  await dialog.locator('input[id="-input"]').fill('1.245')
  await button('保存模型价格').click()
  await confirm('pricing', '确认发布')
  const search = page.getByPlaceholder('搜索模型...')
  await search.fill('qa-ui-model')
  await snap('pricing-filtered')
  await button('更多操作 qa-ui-model').click()
  await page.getByRole('menuitem', { name: '删除' }).click()
  await confirm('pricing', '删除')
  await page
    .getByText('qa-ui-model', { exact: true })
    .waitFor({ state: 'hidden' })
  assert.equal(await search.inputValue(), 'qa-ui-model')
  await page.getByText('暂无模型', { exact: true }).waitFor()

  // 到期页组合筛选必须同时提交三个维度，保留同一组 CSV 参数。
  await page.goto(`${origin}/rewards?tab=points`)
  await button('已过期').click()
  await page.locator('section select').first().selectOption('image')
  await page.locator('section select').last().selectOption('login')
  const [expired] = await Promise.all([
    page.waitForResponse(
      (r) =>
        r.url().includes('/details?') &&
        ['model=qa', 'task_type=image', 'source=login', 'tab=expired'].every(
          (part) => r.url().includes(part)
        )
    ),
    page.getByRole('searchbox', { name: '模型' }).fill('qa'),
  ])
  assert.equal((await expired.json()).success, true)
  await snap('expired-filters')
}
