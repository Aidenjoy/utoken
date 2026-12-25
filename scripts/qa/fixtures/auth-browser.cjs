/** Anonymous browser checks. Preserve the caller's return URL for the subsequent member login. */
const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')

module.exports = async function verifyAuth(page, url, snap) {
  assert.match(url, /^http:\/\/127\.0\.0\.1:\d+$/)
  assert.ok(process.env.QA_MAIL_FILE)
  const mail = () => readFileSync(process.env.QA_MAIL_FILE, 'utf8').trim()
  const login = page.url()
  const user = page.locator('input[name=username]')
  const pass = page.locator('input[name=password]')
  const confirm = page.locator('input[name=confirmPassword]')
  const email = page.locator('input[type=email]')
  const submit = page.locator('form button[type=submit]')
  const signup = page.locator('a[href^="/sign-up"]').first()
  const forgot = page.locator('a[href*="forgot=true"]')
  const consent = page.getByRole('checkbox')
  const toast = pattern => page.locator('[data-sonner-toast]').filter({hasText:pattern}).first().waitFor()
  const title = pattern => page.locator('h1').filter({hasText:pattern}).first().waitFor()
  const fieldError = pattern => page.locator('[data-slot=form-message]').filter({hasText:pattern}).first().waitFor()
  async function post(action, button, success = true) {
    const [response] = await Promise.all([
      page.waitForResponse(res => res.request().method() === 'POST' &&
        res.url().split('?')[0] === url + '/api/user/' + action),
      button.click()
    ])
    const body = await response.json()
    assert.equal(body.success, success, action)
    return body
  }
  async function toggle(field) {
    const eye = field.locator('..').locator('button[aria-pressed]')
    assert.equal(await field.getAttribute('type'), 'password')
    await eye.click()
    assert.equal(await field.getAttribute('type'), 'text')
    await eye.click()
    assert.equal(await field.getAttribute('type'), 'password')
  }
  async function send(button, address, message) {
    assert.equal(await button.isDisabled(), true)
    assert.equal(await email.getAttribute('placeholder'), 'name@example.com')
    await email.fill('invalid')
    assert.equal(await button.isDisabled(), true)
    await email.fill(address)
    await post('verification', button)
    await toast(message)
    assert.match(await button.innerText(), /^(60|5\d)s$/)
    assert.equal(await button.isDisabled(), true)
  }

  // 关闭注册及自用模式只替换本地状态开关，不改服务配置，所有实际表单均请求真实测试实例。
  for (const flags of [{register_enabled:false}, {self_use_mode_enabled:true}]) {
    const statusURL = url + '/api/status'
    await page.route(statusURL,async route=>{
      const response=await route.fetch({maxRedirects:0})
      const body=await response.json()
      Object.assign(body.data,flags)
      await route.fulfill({response,json:body})
    })
    await page.evaluate(()=>localStorage.removeItem('status'))
    await page.reload()
    await page.waitForFunction(value=>{
      const actual=JSON.parse(localStorage.getItem('status')||'{}')
      return Object.keys(value).every(k=>actual[k]===value[k])
    },flags,{timeout:8000})
    await user.waitFor()
    assert.equal(await signup.count(),0)
    await page.unroute(statusURL)
  }
  await page.evaluate(()=>localStorage.removeItem('status'))
  await page.reload()
  await user.waitFor()
  await signup.waitFor()
  assert.equal(await signup.evaluate(e=>getComputedStyle(e).textDecorationLine),'underline')
  await title(/^(登录|Sign in)$/)
  assert.match(await user.getAttribute('placeholder'), /用户名或电子邮件|Username or email/)
  assert.equal(await submit.isDisabled(), true)
  await user.fill('qa_missing@example.invalid')
  assert.equal(await submit.isDisabled(), true)
  await pass.fill('invalid-password')
  await toggle(pass)
  if (await consent.isVisible() && !await consent.isChecked()) await consent.click()
  await page.waitForFunction(()=>getComputedStyle(document.querySelector('form button[type=submit]')).backgroundColor==='rgb(0, 0, 0)',null,{timeout:4000})
  assert.ok(await submit.evaluate(e=>e.firstChild.nodeName.toLowerCase()==='svg'))
  await pass.clear()
  await snap('login')
  await pass.fill('invalid-password')
  const rejected = await post('login', submit, false)
  assert.ok(rejected.message)
  await toast(rejected.message)
  assert.equal(page.url(), login)
  await signup.click()
  await title(/创建.*账户|Create account/)
  assert.equal(await page.locator('h1').innerText(),'创建一个账户')
  const back=page.locator('p a[href^="/sign-in"]').first()
  assert.equal(await back.evaluate(e=>getComputedStyle(e).textDecorationLine),'underline')
  await back.click()
  await user.waitFor()
  await forgot.click()
  await title(/忘记密码|Forgot password/)
  await signup.click()
  await title(/创建.*账户|Create account/)
  const registration = new URL(page.url())
  registration.searchParams.set('invite', 'QA-INVITE')
  await page.goto(registration.href)

  const invite = page.locator('form input[maxlength="128"]')
  await invite.waitFor()
  assert.equal(await invite.inputValue(), 'QA-INVITE')
  await invite.clear()
  await user.fill('qa_web')
  await pass.fill('QA-web-1234')
  await confirm.fill('QA-web-1235')
  await toggle(pass)
  await toggle(confirm)
  const address = 'qa_web@example.invalid'
  await send(page.locator('form .pl-auth__send-code'), address, /验证码已发送|Verification code sent/)
  const code = page.locator('#registration-code')
  await code.fill('123456')
  assert.equal(await submit.isDisabled(), true)

  assert.equal(await submit.evaluate(e=>getComputedStyle(e).backgroundColor),'rgb(56, 61, 71)')
  // The isolated server only serves a limited API list. Supply the local agreement text only.
  const agreement = url + '/api/user-agreement'
  const text = '本地隔离验收协议正文'
  await page.route(agreement, route => route.fulfill({json:{success:true,data:text}}))
  const dialog = page.getByRole('dialog')
  const open = page.getByRole('button', {name:/数据使用与免责声明|Data use and disclaimer/})
  try {
    await open.click()
    await dialog.getByText(text).waitFor()
    await dialog.locator('[data-slot=dialog-footer] button').first().click()
    await dialog.waitFor({state:'hidden'})
    assert.equal(await consent.isChecked(), false)
    await open.click()
    await dialog.getByRole('button', {name:/^(同意|Agree)$/}).click()
    await dialog.waitFor({state:'hidden'})
    assert.equal(await consent.isChecked(), true)
  } finally {
    await page.unroute(agreement)
  }
  await code.fill('12345')
  assert.equal(await submit.isDisabled(), true)
  await code.fill('123456')
  await page.waitForFunction(()=>getComputedStyle(document.querySelector('form button[type=submit]')).backgroundColor==='rgb(0, 0, 0)',null,{timeout:4000})
  await submit.click()
  await fieldError(/两次输入的密码不一致|Passwords don't match/)
  await code.clear()
  await snap('auth-registration')
  await code.fill('123456')
  await pass.fill('1234567')
  await confirm.fill('1234567')
  await submit.click()
  await fieldError(/至少 8 个字符|at least 8 characters/)
  await pass.fill('a'.repeat(21))
  await confirm.fill('a'.repeat(21))
  await submit.click()
  await toast(/8–20/)

  // Never let the harness capture a delivered code on its failure screenshot.
  try {
    const match = mail().match(/\b[0-9]{6}\b/)
    assert.ok(match)
    await pass.fill('QA-web-1234')
    await confirm.fill('QA-web-1234')
    await code.fill(match[0])
    await post('register', submit)
    await toast(/账户已创建|Account created/)
    await forgot.waitFor()
  } catch {
    await page.goto(login)
    throw new Error('Browser registration with isolated SMTP code failed')
  }
  await forgot.click()
  await title(/忘记密码|Forgot password/)
  await send(submit, address, /重置邮件已发送|Reset email sent/)
  await snap('auth-forgot')
  await page.locator('form a[href^="/sign-in"]').click()
  await user.waitFor()
  for (const param of ['email=' + encodeURIComponent(address), 'token=invalid']) {
    await page.goto(url + '/sign-in?reset=true&' + param)
    await title(/重置密码|Reset password/)
    await page.locator('form [role=alert]').filter({hasText:/无效的重置链接|Invalid reset link/}).waitFor()
    assert.equal(await submit.isDisabled(), true)
    assert.equal(await email.isEditable(), false)
    assert.equal(await email.inputValue(), param.startsWith('email=') ? address : '')
  }
  await snap('auth-invalid-link')
  await page.locator('form a[href^="/sign-in"]').click()
  await user.waitFor()
  // Use a separate tab with an in-memory clipboard. Never write the generated password
  // to the host clipboard, a screenshot, a trace, or an assertion error.
  const reset = await page.context().newPage()
  reset.setDefaultTimeout(10000)
  let step = 'email link'
  try {
    const link = new URL(mail().split(/\s+/).pop())
    assert.ok(link.origin === url && link.pathname === '/sign-in')
    assert.ok(link.searchParams.get('email') === address && link.searchParams.get('token'))
    await reset.addInitScript(() => {
      const copies = []
      Object.defineProperty(navigator, 'clipboard', {
        value: {writeText: async value => { copies.push(value) }}
      })
      window.copyMatches = count => copies.length === count &&
        copies.every(value => value === document.querySelector('#new-password')?.value)
    })
    await reset.goto(link.href)
    const locked = reset.locator('input[type=email]')
    await locked.waitFor()
    assert.equal(await locked.inputValue(), address)
    assert.equal(await locked.isEditable(), false)
    await reset.getByText(/确认重置请求以生成新密码|Confirm your request to generate/).waitFor()
    step = 'confirm reset'
    await reset.locator('form button[type=submit]').click()
    const generated = reset.locator('#new-password')
    await generated.waitFor()
    assert.ok((await generated.inputValue()).length >= 8)
    assert.equal(await generated.isEditable(), false)
    await reset.locator('p').filter({hasText:/您的密码已成功重置|Your password has been reset/}).first().waitFor()
    step = 'copy generated password'
    await reset.waitForFunction(() => window.copyMatches(1))
    await reset.getByRole('button',{name:/^(复制|Copy)$/}).click()
    await reset.waitForFunction(() => window.copyMatches(2))
    step = 'return to login'
    await reset.locator('form a[href^="/sign-in"]').click()
    await reset.locator('input[name=username]').waitFor()
  } catch {
    throw new Error('Browser password recovery failed at ' + step)
  } finally {
    await reset.close()
  }
  await page.context().clearCookies()
  await page.evaluate(() => {
    localStorage.clear()
    sessionStorage.clear()
  })
  await page.goto(login)
  await user.waitFor()
}
