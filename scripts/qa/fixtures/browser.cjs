/** Browser acceptance uses built pages and same-origin APIs only. */
const assert = require('node:assert/strict')
const { chromium } = require(process.env.QA_PLAYWRIGHT)
const url = process.env.QA_URL
const out = process.env.QA_SCREENSHOTS
assert.match(url, /^http:\/\/127\.0\.0\.1:\d+$/)

async function exercise(browser, user, target, width) {
  const context = await browser.newContext({ locale: 'zh-CN', viewport: { width, height: 900 }, serviceWorkers: 'block' })
  await context.route('**/*', route => new URL(route.request().url()).origin === url
    ? route.continue() : route.abort())
  const page = await context.newPage()
  page.setDefaultTimeout(10000)
  const failures = []
  page.on('pageerror', err => failures.push(err.message))
  const snap = async name => {
    if (!name.startsWith('failed-')) {
      // 在同一帧关闭整组通知。逐个移动指针会暂停 Sonner 倒计时，移除首条后其余按钮的索引也会改变。
      await page.locator('[data-sonner-toast] [data-close-button]').evaluateAll(
        buttons => buttons.forEach(button => button.click())
      )
      await page.locator('[data-sonner-toast]:visible').first().waitFor({ state: 'hidden' })
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true)
    }
    await page.screenshot({ animations: 'disabled', path: out + '/' + name + '-' + page.viewportSize().width + '.png' })
  }
  const button = name => page.getByRole('button', {name})
  let checkingAuth = width === 1440 && user === 'qa_member'
  try {
    await page.goto(url + '/sign-in?redirect=' + encodeURIComponent(target))
    if (checkingAuth) {
      await require('./auth-browser.cjs')(page, url, snap)
      checkingAuth = false
    }
    await page.locator('input[name=username]').fill(user)
    await page.locator('input[name=password]').fill('QA-pass-1234')
    const legal = page.getByRole('checkbox')
    if (await legal.isVisible() && !await legal.isChecked()) await legal.click()
    await page.locator('form button[type=submit]').click()
    await page.waitForURL(url + target)
    const start = Date.now()
    let renderMs
    if (user === 'qa_member') {
      await page.locator('main tbody tr').first().waitFor()
      renderMs = Date.now()-start
      // 从实际顶栏展开面板，四个金额必须与同一账户的三类余额一致。
      const wallet = button(/^(可用积分|Available points) /).first()
      if (width >= 1000) await wallet.hover()
      else await wallet.click()
      const panel = page.getByRole("dialog").filter({hasText: /个人会员|Personal membership/})
      await panel.locator('dd').first().waitFor()
      const values = (await panel.locator('dd').allTextContents()).map(v => Number(v.replaceAll(',', '')))
      assert.equal(values.length, 4)
      assert.equal(values[0], values[1]+values[2]+values[3])
      assert.equal(values[0], Number((await wallet.innerText()).replaceAll(',', '')))
      await panel.locator('a[href*="tab=plans"]').waitFor()
      await panel.locator('a[href*="tab=points"]').waitFor()
      await snap('wallet')
      if (width >= 1000) {
        await page.mouse.move(10, 820)
        await panel.waitFor({state: 'hidden'})
        await wallet.hover()
      }
      // 观察二维码请求并由路由拦截，绝不访问外部图片、发送邮件或唤起本机邮件客户端。
      const qr = page.waitForRequest(req => req.url().endsWith('/1_director/qun_kefu.jpg'))
      await panel.getByRole('button', {name: /联系客服|Contact support/}).click()
      await qr
      await page.locator('a[href="mailto:server@yundashi.com"]').waitFor()
      await panel.waitFor({state: 'hidden'})
      await snap('support')
      await page.keyboard.press('Escape')
      await page.locator('a[href="mailto:server@yundashi.com"]').waitFor({state:'hidden'})
      const usage = button(/积分消耗顺序|Point usage order/)
      await usage.first().click()
      const dialog = page.getByRole('dialog')
      await dialog.getByRole('button', {name: /调整顺序|Adjust order/}).click()
      await dialog.getByRole('button', {name: /下移|Move down/}).first().click()
      await snap('order')
      const changed = page.waitForResponse(response => response.url().endsWith('/points/order') && response.status() === 200)
      await dialog.getByRole('button', {name: /^(保存|Save)$/}).click()
      assert.equal((await (await changed).json()).success, true)
      await dialog.waitFor({state:'hidden'})
      await usage.first().click()
      await dialog.getByRole('button', {name: /恢复默认|Restore default/}).click()
      const reset = page.waitForResponse(response => response.url().endsWith('/points/order') && response.status() === 200)
      await dialog.getByRole('button', {name: /^(保存|Save)$/}).click()
      assert.equal((await (await reset).json()).success, true)
      await dialog.waitFor({state:'hidden'})
      const download = page.waitForEvent('download')
      await button(/下载明细|Download details|下载详情/).first().click()
      const file = await download
      assert.match(file.suggestedFilename(), /\.csv$/)
      assert.equal(await file.failure(), null)
      await page.getByText('当前账户余额',{exact:true}).first().waitFor()
      await snap('points')
      await button(/^已消耗$/).first().click()
      await page.locator('main tbody').getByRole('button',{name:/^yh_[0-9]+$/}).first().click()
      for (const label of ['任务结算','预扣积分']) {
        await dialog.getByText(label,{exact:true}).first().waitFor()
      }
      await snap('settlement')
      await page.keyboard.press('Escape')
      await dialog.waitFor({state:'hidden'})
      await page.locator('a[aria-label][href*="tab=shop"]').first().click()
      await page.waitForURL(/tab=shop/)
      await page.getByText('轻量尝鲜', {exact:true}).first().waitFor()
      await snap('shop')
      const buy = button(/^立即购买$/)
      assert.equal(await buy.count(), 6)
      await buy.first().click()
      await dialog.getByText('¥499.00', {exact:true}).first().waitFor()
      const fields = await dialog.innerText()
      for (const value of ['轻量尝鲜', '7,500','3,750','11,250','749.00','250.00']) assert.ok(fields.includes(value),value)
      await dialog.locator('input[type=radio]').first().waitFor({state:'attached'})
      await snap('purchase')
      await dialog.getByRole('button',{name:'取消',exact:true}).click()
      await dialog.waitFor({state:'hidden'})
      await page.locator('a[aria-label][href*="tab=plans"]').first().click()
      await page.waitForURL(/tab=plans/)
      await page.locator('main').getByText('标准版', {exact:true}).first().waitFor()
      await snap('plans')
      assert.equal(await button(/^补差升级$/).count(), 3)
      for (const label of ['包季','包月']) assert.ok(await page.getByRole('button',{name:label,exact:true}).isDisabled())
      await button(/^补差升级$/).first().click()
      await dialog.getByText('¥3,899.00', {exact:true}).first().waitFor()
      const upgrade = await dialog.innerText()
      for (const value of ['高级版','16,300','2,700.00']) assert.ok(upgrade.includes(value),value)
      await snap('upgrade')
      await dialog.getByRole('button',{name:'取消',exact:true}).click()
      await dialog.waitFor({state:'hidden'})
      await require('./user-browser.cjs')(page, url, snap)
      await require('./qr-browser.cjs')(page, url, snap, false)
      if (width === 1440) {
        // U171：在 Web 工作台核对实际授权选项和倍率，不触发生成。
        await page.goto(url + '/viral-hero/hero-design')
        const model = page.getByRole('combobox', { name: '图片模型', exact: true })
        await model.filter({ hasText: /doubao-seedream-5-5.*1×/ }).waitFor()
        await model.click()
        await page.getByRole('option', { name: /doubao-seedream-5-5.*1×/ }).waitFor()
        await snap('workbench-rate')
        await page.keyboard.press('Escape')
      }
      for (const tab of ['usage', 'customers']) {
        await page.goto(url + '/operation?tab=' + tab)
        await page.waitForURL(/forbidden/)
      }
    } else {
      await page.getByText('doubao-seedream-5-5', {exact:false}).first().waitFor()
      renderMs = Date.now()-start
      await snap('usage')
      await require('../../../web/default/tests/operation-browser.cjs')(page, url, snap)
      await require('./user-browser.cjs').verifyGuest(page, url, snap)
      await require('../../../web/default/tests/products-browser.cjs')(page, url, snap)
      await require('./qr-browser.cjs')(page, url, snap, true)
      await require('../../../web/default/tests/directory-browser.cjs')(page, url, snap)
    }
    assert.deepEqual(failures, [])
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true)
    console.log(JSON.stringify({user, width, renderMs, totalInteractionMs:Date.now()-start}))
  } catch (error) {
    if (checkingAuth) throw new Error('注册和重置页检查失败，已隐藏表单与邮件凭证 ' + (error.stack?.split('\n').find(s => s.includes('auth-browser.cjs')) || error.name))
    await snap('failed-' + user)
    console.error((await page.locator('body').innerText()).slice(0,500))
    throw error
  } finally {
    await context.close()
  }
}

async function run() {
  const browser = await chromium.launch({ executablePath: process.env.QA_CHROME, headless: true,
    args: ['--disable-background-networking','--disable-component-update','--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1'] })
  try {
    await exercise(browser, 'qa_member', '/rewards?tab=points', 1440)
    await exercise(browser, 'qa_member', '/rewards?tab=points', 390)
    await exercise(browser, 'qa_admin', '/operation?tab=usage', 1440)
  } finally {
    await browser.close()
  }
}
run().catch(error => { console.error(error); process.exitCode = 1 })
