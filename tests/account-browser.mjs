import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { join } from 'node:path'

// Run only against TestOperationHTTP with its in-memory mail sink.
export async function accountSuite({ page, browser, click, baseURL }) {
  assert.equal(new URL(baseURL).hostname,'127.0.0.1')
  const password='offline-unique-test-pass'
  const email='local-suite@example.test'
  async function freshPage(){
    const p=await browser.newPage({baseURL,viewport:{width:1280,height:860}})
    await p.route(/^https?:\/\/(?!127\.0\.0\.1:)/,r=>r.abort())
    p.setDefaultTimeout(14000)
    p.on('dialog',d=>d.accept(d.type()==='prompt'?'fixture':undefined))
    await p.goto('/sign-in?redirect=%2Frewards')
    return p
  }
  async function submit(p,path,action){
    const [r]=await Promise.all([p.waitForResponse(r=>new URL(r.url()).pathname===path&&r.request().method()==='POST'),action()])
    const body=await r.json()
    assert.equal(body.success,true,path+' '+String(body.message))
    return body.data
  }
  async function originalLogin(p){
    await p.locator('[name=username]').fill('member')
    await p.locator('[name=password]').fill('fixture')
    const user=await submit(p,'/api/user/login',()=>p.locator('form button[type=submit]').click())
    await p.waitForURL('**/rewards')
    return user
  }
  async function credentials(p,address,name){
    await p.locator('[name=Username]').fill(name)
    await p.locator('[name=Email]').fill(address)
    await submit(p,'/api/account/code',()=>click('发送验证码',p))
    const code=await (await p.request.get('/fixture/mail?email='+encodeURIComponent(address))).text()
    assert.match(code,/^[0-9]{6}$/)
    await p.locator('[name=Code]').fill(code)
    await p.locator('[name=Password]').fill(password)
  }
  async function login(p,address){
    await click('独立登录',p)
    await p.locator('[name=Username]').fill(address)
    await p.locator('[name=Password]').fill(password)
    const u=await submit(p,'/api/account/login',()=>click('使用独立账户登录',p))
    await p.waitForURL('**/rewards')
    return u.id
  }
  async function balance(p){
    const r=await (await p.request.get('/api/points')).json()
    assert.equal(r.success,true)
    return r.data.balance
  }
  async function assets(p){
    const response=await p.request.get('/pg/source-assets')
    assert.equal(response.status(),200)
    return (await response.json()).assets.map(a=>[a.id,a.ref_id,a.user_id])
  }
  if(process.env.YH_RESTART!=='1'){
    await click('账户管理')
    for(const key of ['Local','Register','Public'])await page.locator('[name='+key+']').check()
    await page.locator('[name=Terms]').fill('fixture agreement')
    await page.locator('[name=Privacy]').fill('fixture privacy')
    await submit(page,'/api/operation/accounts/policy',()=>click('保存登录设置'))
    const registered=await freshPage()
    await click('邮箱注册',registered)
    await credentials(registered,email,'local_suite')
    await registered.locator('[name=Accept]').check()
    const created=await submit(registered,'/api/account/register',()=>click('使用邮箱注册',registered))
    assert.ok(created.id>10)
    await registered.waitForURL('**/rewards')
    await registered.close()

    const old=await freshPage()
    const original=await originalLogin(old)
    assert.equal(original.id,3)
    if(process.env.YH_E2E_DIR){
      // Retain the real local identity, replacing only the device cookie with the fixture's signed pre-upgrade cookie.
      await old.getByText('可用积分',{exact:true}).first().waitFor()
      const value=await readFile(join(process.env.YH_E2E_DIR,'legacy-cookie'),'utf8')
      await old.context().addCookies([{url:baseURL,name:'session',value,httpOnly:true,sameSite:'Strict'}])
      const [expired]=await Promise.all([
        old.waitForResponse(r=>new URL(r.url()).pathname==='/api/user/self'),
        old.reload({waitUntil:'domcontentloaded'}),
      ])
      assert.equal(expired.status(),401)
      assert.equal((await expired.json()).code,'ACCOUNT_SESSION_UPGRADE')
      await old.waitForURL(url=>url.pathname==='/sign-in')
      await old.getByText('账户安全已升级，请重新登录。',{exact:true}).waitFor()
      assert.equal((await originalLogin(old)).id,original.id)
      console.log('OK legacy cookie rejected, upgrade notice shown and original account restored')
    }
    const owned=await assets(old)
    assert.equal(owned.length,1)
    assert.deepEqual(owned[0].slice(1),['fixture-owned-before-bind',original.id])
    const before=await balance(old)
    assert.equal(before,"37")
    await old.goto('/profile')
    await old.locator('summary').filter({hasText:'绑定独立账户'}).click()
    await old.locator('[name=Original]').fill('member')
    await old.locator('[name=OriginalPassword]').fill('fixture')
    await credentials(old,'member-upgrade@example.test','upgraded_member')
    await click('绑定独立账户',old)
    await old.waitForURL('**/sign-in')
    assert.equal((await old.request.get('/api/account/security')).status(),401)
    await old.close()
    const migrated=await freshPage()
    assert.equal(await login(migrated,'upgraded_member'),original.id)
    assert.equal(await balance(migrated),before)
    assert.deepEqual(await assets(migrated),owned)
    await migrated.close()
  }
  const p=await freshPage()
  assert.ok(await login(p,email)>10)
  assert.deepEqual(await assets(p),[])
  return p
}
