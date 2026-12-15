import assert from 'node:assert/strict'
import { createHash, randomBytes } from 'node:crypto'

// Called by the local TestOperationHTTP suite. Only the desktop's loopback landing page is simulated.
export async function clientSuite({page,browser,click,headers,baseURL,emailSession}){
  assert.equal(new URL(baseURL).hostname,'127.0.0.1')
  const base='/api/desktop-auth'
  const admin='/api/operation/clients'
  const callback='http://127.0.0.1:38942/desktop-auth/callback'
  const id='yun-token-desktop'
  const web=emailSession??await browser.newPage({baseURL,viewport:{width:1000,height:800}})
  const emailAccount=emailSession && (await (await web.request.get("/api/canvas/catalog")).json()).data
  const desktop=await browser.newContext({baseURL})
  const http=desktop.request
  web.setDefaultTimeout(15000)
  await web.route(/^https?:\/\/(?!127\.0\.0\.1:)/,r=>r.abort())
  await web.route(callback+'**',r=>r.fulfill({status:200,contentType:'text/plain',body:'received'}))
  const bearer=token=>({Authorization:'Bearer '+token})
  const verifier=()=>randomBytes(32).toString('hex')
  const request=proof=>new URLSearchParams({
    response_type:'code',client_id:id,redirect_uri:callback,state:randomBytes(16).toString('hex'),
    code_challenge_method:'S256',code_challenge:createHash('sha256').update(proof).digest('base64url'),
  })

  async function authorize(login){
    const proof=verifier()
    const params=request(proof)
    await web.goto(base+'/authorize?'+params)
    if(login){
      await web.locator('[name=username]').fill('member')
      await web.locator('[name=password]').fill('fixture')
      await web.locator('form button[type=submit]').click()
    }
    await web.waitForURL(url=>url.pathname.replace(/\/$/,'')==='/profile'&&url.searchParams.has('desktop'))
    const signed=new URL(web.url()).searchParams.get('desktop')
    await Promise.all([web.waitForURL(url=>url.href.startsWith(callback+'?')),click('确认授权桌面端',web)])
    const target=new URL(web.url())
    assert.equal(target.searchParams.get('state'),params.get('state'))
    const code=target.searchParams.get('code')
    assert.ok(code)
    const form={grant_type:'authorization_code',client_id:id,redirect_uri:callback,code,code_verifier:proof}
    const exchange=data=>http.post(base+'/token',{form:data})
    if(login){
      assert.equal((await exchange({...form,code_verifier:verifier()})).status(),400)
      assert.equal((await exchange({...form,redirect_uri:callback.replace('38942','38943')})).status(),400)
      const duplicate=await web.request.post(base+'/approve',{headers,data:{Request:signed,Confirm:true}})
      assert.equal((await duplicate.json()).success,false)
    }
    const responses=await Promise.all([exchange(form),exchange(form)])
    assert.deepEqual(responses.map(r=>r.status()).sort(),[200,400])
    const tokens=await responses.find(r=>r.status()===200).json()
    assert.equal(tokens.user.id,emailAccount?.UserID??3)
    assert.equal(tokens.token_type,'Bearer')
    assert.ok(tokens.expires_in>0)
    assert.deepEqual(Object.keys(tokens).sort(),['access_token','expires_in','token_type','user'])
    assert.deepEqual(Object.keys(tokens.user).sort(),['display_name','id','username'])
    return tokens.access_token
  }

  try{
    const config=(await (await page.request.get(admin)).json()).data
    if(!config.Policy.Enabled){
      assert.equal((await http.get(base+'/authorize?'+request(verifier()),{maxRedirects:0})).status(),400)
      await click('账户管理')
      await page.locator('[name=desktopEnabled]').check()
      const [saved]=await Promise.all([
        page.waitForResponse(r=>r.url().endsWith(admin+'/policy')),
        click('保存桌面授权设置'),
      ])
      assert.equal((await saved.json()).success,true)
    }
    if(emailAccount){
      assert.ok(emailAccount.UserID>10 && emailAccount.Level)
      const token=await authorize(false)
      const auth=bearer(token)
      const profile=(await (await http.get(base+'/me',{headers:auth})).json()).data
      const wallet=(await (await http.get(base+'/balance',{headers:auth})).json()).data
      const member=(await (await http.get(base+'/membership',{headers:auth})).json()).data
      assert.equal(profile.id,emailAccount.UserID)
      assert.equal(wallet.balance,emailAccount.Balance)
      assert.equal(member.level,emailAccount.Level)
      assert.equal(member.active,true)
      assert.equal((await http.post(base+'/revoke',{headers:auth})).status(),200)
      console.log('OK independent email account, desktop grant and shared membership and balance')
      return
    }
    const invalid=request(verifier())
    invalid.set('redirect_uri','https://example.invalid/desktop-auth/callback')
    assert.equal((await http.get(base+'/authorize?'+invalid,{maxRedirects:0})).status(),400)
    assert.equal((await http.get(base+'/me?user=3',{headers:{'New-Api-User':'3'}})).status(),401)
    assert.equal((await page.request.get('/api/canvas/runs',{headers:bearer('invalid')})).status(),401)

    const access=await authorize(true)
    const auth=bearer(access)
    const mine=await http.get(base+'/me',{headers:{...auth,'New-Api-User':'1'}})
    assert.equal((await mine.json()).data.id,3)
    assert.equal((await http.get(base+'/me?user=1',{headers:auth})).status(),403)
    const balance=(await (await web.request.get('/api/points')).json()).data.balance
    assert.equal((await (await http.get(base+'/balance',{headers:auth})).json()).data.balance,balance)
    assert.equal(typeof (await (await http.get(base+'/membership',{headers:auth})).json()).data.active,'boolean')
    assert.equal((await http.post(base+'/session',{headers:auth})).status(),200)
    assert.equal((await http.get('/api/canvas/runs')).status(),200)
    assert.equal((await http.get('/api/user/self')).status(),401)
    assert.equal((await http.get(admin,{headers:auth})).status(),401)
    assert.equal((await web.request.get(admin)).status(),403)
    const records=(await (await page.request.get(admin+'?user=3')).json()).data
    assert.ok(records.Usage.Users>0&&records.Usage.ActiveUsers>0&&records.Usage.NewUsers>0)
    const grant=records.Rows.find(r=>r.Status==='active')
    assert.ok(grant)
    const rejected=await page.request.post(base+'/disconnect',{headers,data:{ID:grant.ID}})
    assert.equal((await rejected.json()).success,false)
    assert.equal((await http.get('/api/canvas/runs',{headers:auth})).status(),200)
    assert.equal((await (await http.post(base+'/revoke',{headers:auth})).json()).success,true)
    assert.equal((await http.get('/api/canvas/runs',{headers:auth})).status(),401)
    assert.equal((await http.get('/api/canvas/runs')).status(),401)

    const token=await authorize(false)
    console.log('OK desktop authorization, S256, replay rejection, identity isolation, usage and revocation')
    return {token,userID:3}
  }finally{
    await desktop.close()
    await web.close()
  }
}
