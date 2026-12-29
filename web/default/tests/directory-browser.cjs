/** 仅在本轮隔离管理员会话内运行。测试账号不登录工作区，既有角色、菜单、字典保留原值。 */
module.exports = async function verifyDirectory(page, origin, snap) {
  const { default: assert } = await import('node:assert/strict')
  assert.match(origin, /^http:\/\/127\.0\.0\.1:\d+$/)
  assert.equal(new URL(page.url()).origin, origin)
  const base = `${origin}/api/operation/canvas/`
  const go = (tab) => page.goto(`${origin}/operation?tab=${tab}`)
  const dialog = page.getByRole('dialog').last()
  const button = (name, parent = page) =>
    parent.getByRole('button', { name, exact: true })
  const row = (name, parent = page) =>
    parent.getByRole('row').filter({ hasText: name })
  const field = (key) => dialog.locator(`input[name="${key}"]`)
  const exact = (text, parent = page) => parent.getByText(text, { exact: true })
  const table = page.locator('main tbody')
  const nameFilter = page.getByRole('searchbox', { name: '名称', exact: true })
  const fillers = Array.from({ length: 21 }, (_, i) =>
    String(i + 1).padStart(2, '0')
  )

  // 所有准备数据都经真实业务入口写入，不替换浏览器响应，不允许跨站跳转。
  async function api(path, method = 'GET', data) {
    const response = await page.request.fetch(base + path, {
      headers: { 'X-Operation': '1' },
      method,
      data,
      maxRedirects: 0,
    })
    assert.equal(response.status(), 200, `${method} ${path}`)
    const body = await response.json()
    assert.equal(body.success, true, path)
    return body.data
  }

  // 以写入响应和重新加载列表为完成条件，防止弹窗关闭时读取到旧的缓存。
  async function confirm(path, label = '确认') {
    const [response] = await Promise.all([
      page.waitForResponse(
        (r) => r.url() === base + path && r.request().method() !== 'GET'
      ),
      button(label, dialog).click(),
    ])
    assert.equal(response.status(), 200, path)
    assert.equal((await response.json()).success, true, path)
    if (label === '删除') {
      await exact('确认删除').waitFor({ state: 'hidden' })
    } else {
      await button(label, dialog).waitFor({ state: 'hidden' })
    }
    return response.request().postDataJSON()
  }
  async function save(path = 'access') {
    await button('核对修改', dialog).click()
    return confirm(path)
  }

  // A078、A089、A091、A094。第 21 条只能在翻页后看到，再改搜索条件须自动回到第一页。
  for (const n of fillers) {
    await api('users', 'POST', {
      action: 'create',
      ids: [],
      username: `qa_grid_${n}`,
      password: 'QA-grid-1234',
      role: 1,
      roles: [],
    })
  }
  await go('directory')
  await exact('qa_grid_21').waitFor()
  assert.equal(await table.locator('tr').count(), 20)
  assert.equal(await button('上一页').isDisabled(), true)
  const user = page.locator('input[name=username]')
  async function searchUsers(keyword, pageNumber = 1) {
    const [response] = await Promise.all([
      page.waitForResponse(
        (r) =>
          r.url().startsWith(`${base}users?`) &&
          new URL(r.url()).searchParams.get('username') === keyword
      ),
      button(
        pageNumber === 1 ? '搜索' : '下一页',
        page.locator('#content')
      ).click(),
    ])
    const params = new URL(response.url()).searchParams
    assert.equal(params.get('page'), String(pageNumber))
    assert.equal(params.get('page_size'), '20')
    return (await response.json()).data
  }
  await user.fill('grid_')
  assert.equal((await searchUsers('grid_')).total, 21)
  await exact('共 21 条').waitFor()
  const last = await searchUsers('grid_', 2)
  assert.equal(last.items.length, 1)
  assert.equal(last.items[0].username, 'qa_grid_01')
  await exact('qa_grid_01').waitFor()
  assert.equal(await table.locator('tr').count(), 1)
  await snap('directory-page')
  await user.fill('grid_01')
  assert.equal((await searchUsers('grid_01')).total, 1)
  await exact('共 1 条').waitFor()
  assert.equal(await button('上一页').isDisabled(), true)
  const old = row('qa_grid_01')
  await old.locator('span[title="请求 0 次"]').hover()
  await button('编辑', old).click()
  await exact('编辑用户', dialog).waitFor()
  assert.equal(await field('username').inputValue(), 'qa_grid_01')
  assert.equal(
    await field('password').getAttribute('placeholder'),
    '留空保持原密码不变。'
  )
  assert.equal(await field('password').inputValue(), '')
  assert.equal(await dialog.locator('select[name=role]').inputValue(), '1')
  assert.equal(
    await dialog.locator('select[name=role] option[value="10"]').count(),
    0
  )
  await field('username').fill('qa_grid_01_edit')
  await snap('directory-edit')
  const edited = await save('users')
  assert.equal(edited.password, '')
  const renamed = row('qa_grid_01_edit')
  await renamed.waitFor()
  await button('绑定邮箱', renamed).click()
  const email = 'qa-grid-01@example.invalid'
  await field('email').fill(email)
  await save('users')
  await exact(email, renamed).waitFor()
  await button('绑定邮箱', renamed).click()
  await exact('该用户已绑定邮箱。').waitFor()
  assert.equal(await dialog.count(), 0)
  await page.locator('input[name=email]').fill(email)
  await page.locator('select[name=status]').selectOption('1')
  assert.equal((await searchUsers('grid_01')).total, 1)
  await button('删除', renamed).click()
  await exact('删除用户', dialog).waitFor()
  await button('取消', dialog).click()
  await dialog.waitFor({ state: 'hidden' })
  await exact(email, renamed).waitFor()
  await snap('directory-bound')
  // 在独立上下文验证空密码编辑不改变密码，不替换管理员登录 Cookie。
  const isolated = await page.context().browser().newContext()
  try {
    const login = await isolated.request.post(`${origin}/api/user/login`, {
      maxRedirects: 0,
      data: { username: 'qa_grid_01_edit', password: 'QA-grid-1234' },
    })
    assert.equal((await login.json()).success, true)
  } finally {
    await isolated.close()
  }

  const { default: verifyLedger } = await import('./ledger-browser.cjs')
  await verifyLedger(page, origin, snap)

  // A098–A154。分页夹具只添加独立测试记录，新菜单与已启用的使用日志入口拥有相同的读权限。
  const cfg = await api('access')
  // A156：同一份字典经权限过滤后必须与定价表单一致，标签可多选，其余选择互斥。
  await go('pricing')
  await button('添加模型').click()
  const values = (type) =>
    cfg.dictionaries
      .find((d) => d.type === type)
      .items.toSorted((a, b) => a.sort - b.sort)
      .map((item) => item.value)
  const tags = values('Model Tag')
  const methods = values('Billing Method')
  const modes = values('Pricing Mode')
  const checks = dialog.getByRole('checkbox')
  await checks.first().waitFor()
  assert.equal(await checks.count(), tags.length)
  for (const tag of tags) {
    await dialog.getByRole('checkbox', { name: tag, exact: true }).waitFor()
  }
  await checks.nth(0).check()
  await checks.nth(1).check()
  assert.equal(await dialog.locator('input[type=checkbox]:checked').count(), 2)
  const billing = dialog.getByRole('combobox', { name: '计费方式' })
  const modesList = dialog.getByRole('combobox', { name: '定价模式' })
  assert.equal(await billing.getAttribute('multiple'), null)
  assert.equal(await modesList.getAttribute('multiple'), null)
  assert.deepEqual(
    (await billing.locator('option').allTextContents()).slice(1),
    methods
  )
  assert.deepEqual(
    (await modesList.locator('option').allTextContents()).slice(1),
    modes.slice(2)
  )
  await billing.selectOption(methods[1])
  assert.equal(await billing.inputValue(), methods[1])
  assert.equal(modes[0], '按 Token')
  assert.equal(
    await button(modes[0], dialog).getAttribute('aria-pressed'),
    'true'
  )
  await button(modes[1], dialog).click()
  assert.equal(
    await button(modes[0], dialog).getAttribute('aria-pressed'),
    'false'
  )
  assert.equal(
    await button(modes[1], dialog).getAttribute('aria-pressed'),
    'true'
  )
  await snap('directory-pricing')
  await button('关闭', dialog).click()
  await dialog.waitFor({ state: 'hidden' })
  const baseNames = new Set(cfg.menus.map((m) => m.name))
  for (const expected of [
    '使用日志',
    '用户积分管理',
    '赠送配置',
    '商品配置',
    '模型定价',
  ]) {
    assert.ok(baseNames.has(expected))
  }
  for (const n of fillers) {
    cfg.roles.push({
      id: `qa_role_${n}`,
      name: `QA 角色 ${n}`,
      permissions: ['usage'],
      created_at: 0,
    })
    cfg.menus.push({
      id: `qa_menu_${n}`,
      name: `QA 菜单 ${n}`,
      icon: 'Key',
      sort: 100 + Number(n),
      route: '',
      permission: 'usage',
      type: 'menu',
      enabled: true,
      created_at: 0,
    })
    cfg.dictionaries.push({
      id: `qa_dict_${n}`,
      name: `QA 字典 ${n}`,
      type: `QA Type ${n}`,
      sort: 100 + Number(n),
      remark: 'QA',
      items: [],
      created_at: 0,
    })
  }
  await api('access', 'PUT', cfg)
  await go('access')
  await exact('普通用户', table).waitFor()
  async function paging(title) {
    await table.locator('tr').nth(19).waitFor()
    assert.equal(await table.locator('tr').count(), 20)
    assert.equal(await button('上一页').isDisabled(), true)
    await nameFilter.fill(title)
    await exact('共 21 条').waitFor()
    assert.equal(await table.locator('tr').count(), 20)
    assert.equal(await table.locator('td').first().innerText(), '1')
    await button('下一页').click()
    await exact(`QA ${title} 21`, table).waitFor()
    assert.equal(await table.locator('tr').count(), 1)
    assert.equal(await table.locator('td').first().innerText(), '21')
    await nameFilter.fill(`${title} 0`)
    await exact('共 9 条').waitFor()
    assert.equal(await button('上一页').isDisabled(), true)
    assert.equal(await table.locator('td').first().innerText(), '1')
    assert.equal(await table.locator('tr').count(), 9)
    await nameFilter.clear()
  }

  // 删除先取消并断言版本和列表不变，再确认且验证目标消失。
  async function drop(target) {
    const before = await api('access')
    await button('删除', target).click()
    await exact('确认删除', dialog).waitFor()
    await button('取消', dialog).click()
    await target.waitFor()
    assert.equal((await api('access')).revision, before.revision)
    await button('删除', target).click()
    await confirm('access', '删除')
    await target.waitFor({ state: 'hidden' })
    assert.equal((await api('access')).revision, before.revision + 1)
  }
  await paging('角色')
  await nameFilter.fill('角色 04')
  await drop(row('QA 角色 04'))
  await button('菜单管理').click()
  for (const menu of cfg.menus.slice(0, 5)) {
    await exact(menu.name, table).waitFor()
  }
  await paging('菜单')
  await button('添加').click()
  await field('name').fill('QA 新菜单')
  await field('icon').fill('Notebook')
  await field('sort').fill('99')
  await field('route').fill('/operation?tab=usage')
  await dialog.locator('select[name=type]').selectOption('menu')
  await dialog.locator('select[name=permission]').selectOption('usage')
  await save()
  await nameFilter.fill('新菜单')
  const menu = row('QA 新菜单')
  for (const text of [
    'Notebook',
    '99',
    '/operation?tab=usage',
    '左菜单',
    '已启用',
    '查看使用日志',
  ]) {
    await exact(text, menu).waitFor()
  }
  await snap('directory-menu')
  await drop(menu)
  await button('字典管理').click()
  await paging('字典')
  const typeFilter = page.getByRole('searchbox', { name: '类型', exact: true })
  await typeFilter.fill('type 1')
  await nameFilter.fill('字典 17')
  await exact('QA 字典 17', table).waitFor()
  assert.equal(await table.locator('tr').count(), 1)
  const dictionary = row('QA 字典 17')
  await button('编辑', dictionary).click()
  const formKeys = () =>
    dialog
      .locator('input[name]')
      .evaluateAll((elements) => elements.map((e) => e.name).sort())
  await field('name').waitFor()
  assert.deepEqual(await formKeys(), ['name', 'remark', 'sort', 'type'])
  await field('remark').fill('QA 字典备注')
  await save()
  await exact('QA 字典备注', dictionary).waitFor()
  await button('字典项管理', dictionary).click()
  await exact('暂无数据', dialog).waitFor()
  await button('添加', dialog).click()
  await field('value').waitFor()
  assert.deepEqual(await formKeys(), ['remark', 'sort', 'value'])
  assert.equal(await field('value').getAttribute('required'), '')
  await field('value').fill('QA 行值')
  await field('remark').fill('QA 数据备注')
  await field('sort').fill('13')
  await save()
  const item = row('QA 行值', dialog)
  await exact('QA 数据备注', item).waitFor()
  await exact('13', item).waitFor()
  const cells = item.locator('td')
  assert.equal(await cells.nth(0).innerText(), '1')
  const id = await cells.nth(2).innerText()
  assert.match(id, /^[a-f0-9]{16}$/)
  await button('编辑', item).click()
  await field('value').fill('QA 行值修改')
  await field('remark').fill('QA 更新备注')
  await save()
  await exact('QA 更新备注', item).waitFor()
  assert.equal(await cells.nth(2).innerText(), id)
  await snap('directory-item')
  await drop(item)
  await exact('暂无数据', dialog).waitFor()
  await page.keyboard.press('Escape')
  await dialog.waitFor({ state: 'hidden' })
  await drop(dictionary)
  await nameFilter.clear()
  await typeFilter.clear()
  await button('添加').click()
  await field('type').waitFor()
  assert.deepEqual(await formKeys(), ['name', 'remark', 'sort', 'type'])
  await field('name').fill('QA 新建字典')
  await field('type').fill('QA New Type')
  await save()
  await exact('QA 新建字典', table).waitFor()
  await drop(row('QA 新建字典'))
  for (const [type, value] of [
    ['Arrival Source', '注册礼'],
    ['Consume Source', '生成消耗'],
    ['Expire Source', '到期清零'],
  ]) {
    const source = row(type)
    await source.waitFor()
    assert.equal(await button('删除', source).count(), 0)
    await button('编辑', source).click()
    assert.equal(await field('type').getAttribute('readonly'), '')
    await page.keyboard.press('Escape')
    await dialog.waitFor({ state: 'hidden' })
    await button('字典项管理', source).click()
    await exact(value, dialog).waitFor()
    assert.equal(await button('添加', dialog).count(), 0)
    assert.equal(await button('删除', dialog).count(), 0)
    await button('编辑', row(value, dialog)).click()
    assert.equal(await field('value').getAttribute('readonly'), '')
    assert.equal(await field('remark').getAttribute('readonly'), '')
    assert.equal(await field('sort').isEditable(), true)
    await page.keyboard.press('Escape')
    await exact(value, dialog).waitFor()
    await page.keyboard.press('Escape')
    await dialog.waitFor({ state: 'hidden' })
  }

  // A129：草稿不产生写入。站内跳转、刷新、关闭标签页分别触发浏览器确认。
  const before = await api('benefits')
  await go('benefits')
  const emailInput = page.locator('input[name="support.email"]')
  assert.equal(await emailInput.inputValue(), before.support.email)
  await emailInput.fill('qa-support@example.invalid')
  await button('保存修改').click()
  await dialog.getByText('qa-support@example.invalid').waitFor()
  await button('取消', dialog).click()
  await dialog.waitFor({ state: 'hidden' })
  await snap('directory-benefits')
  async function guard(trigger, type, leave = false) {
    const seen = page.waitForEvent('dialog')
    const action = trigger()
    const prompt = await seen
    assert.equal(prompt.type(), type)
    if (leave) await prompt.accept()
    else await prompt.dismiss()
    await action
  }
  const plans = () =>
    page.getByRole('link', { name: '会员套餐', exact: true }).click()
  await guard(plans, 'confirm')
  // 取消刷新时不会发生导航，不使用会等待新文档加载的 page.reload()。
  await guard(
    () => page.evaluate(() => window.location.reload()),
    'beforeunload'
  )
  assert.equal(await emailInput.inputValue(), 'qa-support@example.invalid')
  await guard(() => page.close({ runBeforeUnload: true }), 'beforeunload')
  assert.equal(page.isClosed(), false)
  assert.equal(await emailInput.inputValue(), 'qa-support@example.invalid')
  await guard(plans, 'confirm', true)
  await page.waitForURL(/tab=plans/)
  assert.deepEqual(await api('benefits'), before)
}
