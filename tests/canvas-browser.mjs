import assert from 'node:assert/strict'
import {clientSuite} from './client-browser.mjs'
import {setupCanvasActivities} from './canvas-activity-browser.mjs'

// Both servers and the model credentials are scoped to the loopback TestOperationHTTP fixture.
export async function canvasSuite(options) {
 const {page,baseURL,headers,button,isolatedPage,client}=options
 assert.equal(baseURL,'http://127.0.0.1:38762')
 const path='/api/canvas/'
 const admin='/api/operation/billing/'
 const restart=!!process.env.YH_RESTART
 const p=await isolatedPage({baseURL,viewport:{width:1240,height:850}})
 p.setDefaultTimeout(15000)
 p.on('pageerror',e=>console.log('canvas error',e.message))
 const get=async(http,url,extra={})=>{
  const result=await (await http.get(url,{headers:extra})).json()
  assert.equal(result.success,true,result.message)
  assert.ok(!JSON.stringify(result).includes('fixture-platform-only'))
  return result.data
 }
 const send=async(http,url,data,ok=true,auth={})=>{
  const result=await (await http.post(url,{headers:{...headers,...auth},data})).json()
  assert.equal(result.success,ok,url+' '+result.message)
  assert.ok(!JSON.stringify(result).includes('fixture-platform-only'))
  return result.data
 }
 const config=(kind,data)=>send(page.request,admin+kind,{Reason:'isolated',RequestID:crypto.randomUUID(),Confirm:true,...data})
 const member=p.request
 const catalog=()=>get(member,path+'catalog')
 const history=()=>get(member,path+'runs')
 async function wait(id,states){
  let rows
  for(let i=0;i<100;i++){
   rows=(await get(member,path+'runs?id='+id))[0]
   if(rows.Nodes.map(n=>n.Status).join(',')===states)return rows
   await new Promise(resolve=>setTimeout(resolve,250))
  }
  assert.fail(JSON.stringify({expected:states,seen:rows.Nodes.map(n=>n.Status)}))
 }
 const task=(Code,Prompt='test',Quantity=1,extra={})=>({Code,Prompt,Quantity,...extra})
 const request=(...tasks)=>({Mode:'points',RequestID:crypto.randomUUID(),Nodes:tasks.map((n,i)=>({Key:'n'+i,...n}))})
 async function quote(body){
  const before=await catalog()
  const preview=await send(member,path+'quote',body)
  const after=await catalog()
  assert.equal(after.Balance,before.Balance)
  assert.equal(after.Frozen,before.Frozen)
  return {...body,Nodes:body.Nodes.map((n,i)=>({...n,Quote:preview.Offers[i].Quote}))}
 }
 const submit=async(...tasks)=>(await send(member,path+'submit',await quote(request(...tasks)))).ID
 const calls=async()=>Number(await (await member.get('http://127.0.0.1:38763/calls')).text())
 if(!restart){
  const {token,userID}=await clientSuite(options)
  const auth={Authorization:'Bearer '+token}
  const desktop=await get(page.request,path+'catalog',auth)
  assert.equal(desktop.UserID,userID)
  assert.equal(desktop.Offers.length,0)
  assert.equal(desktop.Balance,'1500')
  const verify=await setupCanvasActivities({page,headers,userID})
  await config('service',{Service:{Code:'studio',Name:'Platform',BaseURL:'http://127.0.0.1:38763',Account:'fixture',Models:{Data:['pic','clip','chat','voice','speech']},DailyCost:50000,Jobs:20,Status:'on'},Key:'fixture-platform-only'})
  const price=(Code,Model,Capability,Unit,Spec,Maximum,extra={})=>({Code,Model,Capability,Unit,Spec,Maximum,Service:'studio',Business:'canvas',Price:10,Cost:2,DailyCost:5000,Jobs:12,Status:'on',...extra})
  const pic=price('painting','pic','image','image','1024x1024',1)
  const text=price('writing','chat','text','token','standard',100,{InputPrice:100,Price:200,InputCost:10,InputLimit:1000})
  await button('模型价格管理').click()
  const form=page.locator('form').filter({has:button('保存配置')})
  for(const key of ['Business','Capability','Unit','Model','Status']){
   await form.locator('[name='+key+']').selectOption(text[key])
  }
  for(const key of ['Code','Cost','InputLimit','InputCost','Price','InputPrice','Maximum','DailyCost','Jobs','Reason','Quantity']){
   const value={...text,Reason:'fixture',Quantity:100}[key]
   await form.locator('[name='+key+']').fill(String(value))
  }
  const [preview]=await Promise.all([page.waitForResponse(r=>r.url().endsWith(admin+'preview')),button('预览价格',form).click()])
  assert.equal((await preview.json()).data.Points,120)
  const [saved]=await Promise.all([page.waitForResponse(r=>r.url().endsWith(admin+'price')),button('保存配置',form).click()])
  assert.equal((await saved.json()).success,true)
  await page.locator('article').filter({hasText:'writing'}).waitFor()
  console.log('OK admin canvas token pricing form, preview and publication')
  for(const Price of [pic,price('film','clip','video','second','720p',5,{CanvasMode:'i2v'}),price('voice','voice','audio','call','alloy',1),price('asr','speech','asr','call','wav',1),...['edit','expand','img2img'].map(mode=>({...pic,Code:mode,CanvasMode:mode}))]){
   await config('price',{Price})
  }
  await config('policy',{Revision:1,Policy:{Default:'legacy',Legacy:true,Enabled:true,Canvas:true,Text:true,ASR:true,Audio:true,Image:true,Video:true,DailyCost:100000,DailyPoints:20000,UserPoints:10000,MaxPoints:2000,UserJobs:12}})
  await p.goto('/sign-in?redirect=%2Fcanvas')
  await p.locator('[name=username]').fill('member')
  await p.locator('[name=password]').fill('fixture')
  await p.locator('form button[type=submit]').click()
  await p.waitForURL('**/canvas')
  await p.locator('[name=canvasModel]').selectOption('painting')
  await p.locator('[name=canvasPrompt]').fill('painting')
  await button('获取工作流报价',p).click()
  await button('确认并执行',p).click()
  await p.getByText(/订单已受理/).waitFor()
  const first=await wait((await history())[0].ID,'settled')
  assert.equal(first.Settled,10)
  assert.equal((await get(page.request,path+'catalog',auth)).Balance,'1490')
  assert.equal((await get(page.request,path+'runs',auth))[0].ID,first.ID)
  const other=await client('second')
  const ops=await client('ops')
  assert.equal((await other.get(admin+'prices')).status(),403)
  assert.equal((await ops.post(admin+'price',{headers,data:{Price:pic}})).status(),403)
  assert.equal((await ops.get('/api/operation/clients')).status(),403)
  assert.equal((await (await other.get(path+'runs?id='+first.ID)).json()).success,false)
  await send(other,path+'quote',request(task('painting')),false)
  await send(member,path+'quote',request(task('painting','test',1,{After:'n0'})),false)
  await send(member,path+'quote',request(task('painting','test',1,{Image:'https://invalid.test'})),false)
  await send(member,'/api/billing/quote',{...task('painting'),Business:'canvas',RequestID:'invalid'},false)
  assert.equal((await member.post(path+'success',{headers,data:{UserID:3}})).status()===200,false)
  assert.equal((await member.post(path+'quote',{data:request(task('painting'))})).status(),403)
  const stale=await quote(request(task('painting')))
  await config('price',{Revision:1,Price:{...pic,Price:12}})
  await send(member,path+'submit',stale,false)
  const batch=await quote(request(task('painting','fail'),task('painting','blocked',1,{After:'n0'}),task('writing','story',100)))
  const forged=structuredClone(batch)
  forged.Nodes[0].Prompt='changed'
  await send(member,path+'submit',forged,false)
  const before=await calls()
  const [a,b]=await Promise.all([send(member,path+'submit',batch),send(page.request,path+'submit',batch,true,auth)])
  assert.equal(a.ID,b.ID)
  const mixed=await wait(a.ID,'refunded,refunded,settled')
  assert.equal((await calls())-before,2)
  assert.equal(mixed.Settled,2)
  assert.equal(mixed.Returned,142)
  assert.equal(mixed.Frozen,0)
  assert.equal(mixed.Nodes[2].Results[0],'fixture answer')
  console.log('OK account, quote, price change, parallel replay, partial failures, token release')
  const image='data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/p9sAAAAASUVORK5CYII='
  const wav=Buffer.alloc(48)
  wav.write('RIFF');wav.writeUInt32LE(40,4);wav.write('WAVEfmt ',8);wav.writeUInt32LE(16,16)
  wav.writeUInt16LE(1,20);wav.writeUInt16LE(1,22);wav.writeUInt32LE(8000,24);wav.writeUInt32LE(16000,28)
  wav.writeUInt16LE(2,32);wav.writeUInt16LE(16,34);wav.write('data',36);wav.writeUInt32LE(4,40)
  const media=await submit(task('voice'),task('asr','',1,{Audio:'data:audio/wav;base64,'+wav.toString('base64'),After:'n0'}),task('edit','masked',1,{CanvasMode:'edit',Image:image,Mask:image}),task('expand','masked',1,{CanvasMode:'expand',Image:image,Mask:image}),task('img2img','painting',1,{CanvasMode:'img2img',Image:image}))
  const successful=await wait(media,'settled,settled,settled,settled,settled')
  assert.equal(successful.Settled,50)
  const audio=successful.Nodes[0].Results[0]
  assert.equal((await member.get(audio)).status(),200)
  assert.equal((await other.get(audio)).status(),404)
  assert.equal(successful.Nodes[1].Results[0],'fixture transcript')
  await p.reload()
  await button('重新执行工作流',p).first().click()
  assert.equal(await p.locator('[name=canvasModel]').count(),5)
  await button('重新执行此节点',p).last().click()
  await p.locator('[name=canvasModel]').first().waitFor()
  assert.equal(await p.locator('[name=canvasModel]').count(),1)
  await p.setViewportSize({width:390,height:844})
  await p.reload()
  await button('重新执行工作流',p).first().waitFor()
  const overflow=await p.evaluate(()=>Array.from(document.querySelectorAll('main,main *,header')).filter(el=>el.getBoundingClientRect().right>innerWidth+2).map(el=>[el.tagName,el.className,el.getBoundingClientRect().right]).slice(0,8))

  assert.equal(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true,JSON.stringify(overflow))
  await p.setViewportSize({width:1240,height:850})
  await verify(p)
  await send(member,path+'quote',request(task('painting'),task('painting','chain',1,{After:'n0',UseParentText:true})),false)
  const chained=await submit(task('writing','story',100),task('painting','chain',1,{After:'n0',UseParentText:true}))
  const chain=await wait(chained,'settled,settled')
  assert.equal(chain.Settled,14)
  assert.equal(chain.Nodes[1].Prompt,'chain')
  assert.equal(chain.Nodes[1].UseParentText,true)
  console.log('OK audio, ASR, masked edits, image input, history, mobile and dependencies')
  const bad=await submit(...['overflow','missing','conflict'].map(s=>task('writing',s,100)),task('painting','timeout'),task('painting','cancel',1,{After:'n3'}))
  const node=(await get(member,path+'runs?id='+bad))[0].Nodes[4]
  const cancel={ID:node.ID,RequestID:crypto.randomUUID(),Reason:'cancel',Confirm:true}
  await send(other,path+'cancel',cancel,false)
  await send(member,path+'cancel',cancel)
  await send(member,path+'cancel',cancel,false)
  const review=await wait(bad,'review,review,review,unknown,refunded')
  assert.equal(review.Frozen,372)
  assert.ok(review.Nodes.every(n=>!n.Results?.length))
  const video=await submit(task('film','movie',5,{CanvasMode:'i2v',Image:image}))
  const accepted=await wait(video,'accepted')
  assert.equal(accepted.Frozen,50)
  assert.equal((await catalog()).Frozen,'422')
  console.log('OK usage anomalies, unknown acceptance, cancellation and queued video')
 }else{
  await p.goto('/sign-in?redirect=%2Fcanvas')
  await p.locator('[name=username]').fill('member')
  await p.locator('[name=password]').fill('fixture')
  await p.locator('form button[type=submit]').click()
  await p.waitForURL('**/canvas')
  const video=await wait((await history())[0].ID,'settled')
  assert.equal(video.Settled,50)
  assert.equal((await catalog()).Frozen,'372')
  assert.equal(await calls(),0)
  console.log('OK restart, async video polling, unknown stays frozen, no resubmission')
 }
 await p.context().close()
}
