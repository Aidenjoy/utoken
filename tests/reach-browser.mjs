import assert from 'node:assert/strict'
import { segmentSuite } from './segment-browser.mjs'
import { notificationSuite } from './notification-browser.mjs'
import { reachUISuite } from './reach-ui-browser.mjs'

// Use the same authenticated pages, SQLite and local-only model fixture as stages 3–7.
export async function reachSuite({page,client,button,click,settings,headers,rewards}) {
  assert.equal(new URL(page.url()).origin,'http://127.0.0.1:38762')
  const admin=page.request
  const root='/api/operation/content'
  const user='/api/operation/user/'
  const publicPath='/api/reach'
  const adminActivity='/api/operation/admin/'
  const get=async(http,path,ok=true)=>{
    const result=await (await http.get(path)).json()
    assert.equal(result.success,ok,path+' '+result.message)
    return result.data
  }
  const send=async(http,path,data,ok=true)=>{
    const result=await (await http.post(path,{headers,data})).json()
    assert.equal(result.success,ok,path+' '+result.message)
    return result.data
  }
  const command=data=>({RequestID:crypto.randomUUID(),Confirm:true,Reason:'isolated fixture',...data})
  const change=(action,data,ok=true)=>send(admin,root+'/'+action,command(data),ok)
  const event=(http,action,data,ok=true)=>send(http,publicPath+'/'+action,data,ok)
  const key=({ID,Revision})=>({ID,Revision})
  const signal=(entry,Page,Visit)=>({...key(entry),Ticket:entry.Ticket,Page,Visit})
  const activity=(action,data)=>send(admin,adminActivity+action,command(data))
  const target=publicPath+'/campaign/targeted'
  const p=await rewards('member')
  const other=await rewards('second')
  const first=p.request, second=other.request
  const context={page,headers,button,click}
  if (process.env.YH_RESTART) {
    assert.equal((await get(admin,root)).Policy.Enabled,false)
    assert.equal((await get(first,publicPath+'?page=rewards')).Rows.length,0)
    const total=(await get(admin,root+'/analytics')).Total
    assert.equal(total.Points,'17')
    assert.equal(total.Creators,1)
    assert.equal(total.Recharges,1)
    assert.equal(total.Memberships,1)
    await notificationSuite({...context,p,other,restart:true})
    console.log('OK persisted analytics and disabled placements')
    return
  }
  for (const route of [root,root+'/analytics','/api/operation/segments','/api/operation/messages/tasks']) {
    assert.equal((await first.get(route)).status(),403)
  }
  assert.equal((await admin.post(root+'/create',{data:{}})).status(),403)
  const ops=await client('ops')
  assert.equal((await ops.post(root+'/publish',{data:{}})).status(),403)
  assert.equal((await ops.post(root+'/policy',{data:{}})).status(),403)
  assert.equal((await get(admin,root)).Policy.Enabled,false)
  assert.deepEqual((await get(first,publicPath+'?page=home')).Rows,[])
  await reachUISuite(context)
  const segmentID=await segmentSuite(context)
  await settings(true,true)
  const rule={SegmentID:segmentID,Name:'Targeted gift',Kind:'targeted',Category:'login',Period:'once',Mode:'manual',Audience:'users',Users:[3],Zone:'Asia/Shanghai',Amount:12,Budget:100,Target:1,Visible:true,Enabled:true,Expiry:'permanent'}
  let a=await activity('create',{Code:'Targeted',Rule:rule})
  a=await activity('publish',key(a))
  const base={Title:'Promotion',Page:'rewards',Position:'top',ActivityID:a.ID,SegmentID:segmentID,Enabled:true,Blocks:[]}
  const proposed=(Slug,Kind,rest)=>({Slug,Kind,Spec:{...base,...rest}})
  const publish=async(Slug,Kind,spec)=>{
    const drafted=await send(ops,root+'/create',command(proposed(Slug,Kind,spec)))
    const submitted=await send(ops,root+'/submit',command(key(drafted)))
    return change('publish',key(submitted))
  }
  for(const invalid of [{Title:'<script>'},{Target:'https://invalid.example'},{Target:'//invalid.example'},{Target:'/rewards?tab=//example.org'},{Image:'data:image/svg+xml;base64,AA=='},{Image:'https://invalid.example'},{Target:'/canvas%0d%0a'}]){
    await change('create',proposed('invalid','banner',invalid),false)
  }
  await change('create',proposed('invalid','campaign',{Blocks:[{Kind:'intro',Body:'<img onerror=bad>'}]}),false)
  await change('image',{Image:'data:image/png;base64,PHN2Zy8+'},false)
  const image=await p.evaluate(()=>document.createElement('canvas').toDataURL('image/png'))
  const asset=await change('image',{Image:image})
  assert.equal((await first.get(asset)).status(),404)
  const banner=await publish('gift-banner','banner',{Title:'Member promotion',Priority:9,Button:'Open gift',Target:'/campaign/targeted',Image:asset})
  const low=await publish('low','banner',{Title:'Lower priority',Priority:2})
  const draft=await change('copy',{...key(low),Slug:'duplicate'})
  assert.equal(draft.Spec.Enabled,false)
  await change('publish',key(draft),false)
  const future=await publish('future','banner',{Start:Math.floor(Date.now()/1000)+3600})
  const notice=await publish('service','notice',{Title:'Fixture notice',Pinned:true,Category:'maintenance',Importance:'important',Body:'## Updates\n- **New**'})
  await click('活动专题')
  await click('新建内容')
  await page.locator('input[name=Title]').fill('Layout preview')
  await page.locator('input[name=Slug]').fill('editor-campaign')
  await page.locator('select[name=ActivityID]').selectOption(a.ID)
  for (const kind of ['intro','reward','claim']){
    await page.locator('select[name=Block]').selectOption(kind)
    await click('添加组件')
  }
  await button('上移').last().click()
  await button('删除组件').first().click()
  await page.locator('input[name=Reason]').fill('check component order')
  const [saved]=await Promise.all([page.waitForResponse(r=>r.url().endsWith(root+'/create')),click('保存草稿')])
  const layout=(await saved.json()).data
  assert.equal(layout.Status,'draft')
  assert.deepEqual(layout.Spec.Blocks.map(b=>b.Kind),['claim','reward'])
  await get(first,publicPath+'/campaign/editor-campaign',false)
  await publish('targeted','campaign',{Page:'campaign',Title:'Eligibility test',SegmentID:'0',Layout:'compact',Theme:'#912345',Blocks:[{Kind:'reward'},{Kind:'claim'}]})
  const config={Enabled:true,Banner:true,Notice:false,Service:true,Popup:true,Campaign:true,Analytics:true,WindowHours:24}
  await change('policy',{Revision:1,Policy:config})
  await change('policy',{Revision:1,Policy:config},false)
  assert.equal((await first.get(asset)).status(),200)
  assert.equal((await second.get(asset)).status(),404)
  const feed=async(c,visit)=> (await get(c,publicPath+'?page=rewards&visit='+visit)).Rows
  const v=crypto.randomUUID()
  const rows=await feed(first,v)
  assert.deepEqual(rows.map(r=>r.ID),[notice.ID,banner.ID,low.ID])
  assert.ok(!rows.find(r=>r.ID===future.ID))
  assert.equal((await feed(second,v)).length,0)
  const read=signal(rows[0],'rewards',v)
  await event(second,'read',read,false)
  await event(first,'read',read)
  assert.equal((await feed(first,v))[0].Read,true)
  const hit=signal(rows[1],'rewards',v)
  await event(first,'click',hit,false)
  await event(first,'view',{...hit,Visit:crypto.randomUUID()},false)
  await event(first,'view',{...hit,Revision:hit.Revision+1},false)
  const pause=await change('pause',key(low))
  assert.equal((await feed(first,v)).length,2)
  await change('resume',key(pause))
  const popup={Category:'bonus',Trigger:'enter',Page:'canvas',Interval:60,Daily:2,Total:2,Repeat:false,Exclusive:true}
  const pop=await publish('high','popup',{...popup,Priority:12,Title:'Highest priority'})
  const next=await publish('lower','popup',{...popup,Priority:1})
  const navigation={Visit:crypto.randomUUID(),Page:'canvas',Trigger:'enter'}
  const claims=await Promise.all([1,2].map(()=>event(first,'open',navigation)))
  assert.equal(claims.filter(Boolean).length,1)
  const top=claims.find(Boolean)
  assert.equal(top.ID,pop.ID)
  await event(first,'close',signal(top,'canvas',navigation.Visit))
  assert.equal(await event(first,'open',navigation),null)
  assert.equal((await event(first,'open',{...navigation,Visit:crypto.randomUUID()})).ID,next.ID)
  assert.equal(await event(first,'open',{...navigation,Visit:crypto.randomUUID()}),null)
  assert.equal(await event(second,'open',navigation),null)
  console.log('OK content security, images, role and segment checks, read, priority, atomic exclusivity and refresh caps')
  const displayed=await publish('dialog','popup',{...popup,Page:'member',Title:'On-screen promotion',Body:'Member offer'})
  await p.goto('/rewards?tab=membership')
  const modal=p.getByRole('dialog').filter({hasText:'Member offer'})
  await modal.waitFor()
  const [closed]=await Promise.all([p.waitForResponse(r=>r.url().endsWith('/reach/close')),modal.locator('article button').click()])
  assert.equal((await closed.json()).success,true)
  const [reloaded]=await Promise.all([p.waitForResponse(r=>r.url().endsWith('/reach/open')),p.reload()])
  assert.equal((await reloaded.json()).data,null)
  await change('pause',key(displayed))
  assert.equal((await get(first,target)).Benefit.Rule.Amount,12)
  assert.equal((await get(second,target)).Benefit,undefined)
  a=await activity('edit',{...key(a),Rule:{...rule,Amount:17}})
  assert.equal((await get(first,target)).Benefit.Rule.Amount,17)
  const viewed=p.waitForResponse(async r=>r.url().endsWith('/reach/view')&&r.request().postDataJSON().ID===banner.ID&&(await r.json()).success)
  await p.goto('/rewards')
  const open=p.getByRole('link',{name:'Open gift'})
  await open.scrollIntoViewIfNeeded()
  await viewed
  // Even a replay of a valid signal for the same visit contributes only once.
  await event(first,'view',hit)
  await event(first,'view',hit)
  await event(first,'click',hit)
  await event(first,'click',hit)
  await event(second,'click',hit,false)
  await open.click()
  await p.waitForURL('**/campaign/targeted')
  await p.getByText(/^\+17 /).first().waitFor()
  await button('立即参与',p).click()
  await button('领取积分',p).waitFor()
  const receipt=(await get(first,target)).Benefit.Last
  assert.equal(receipt.Status,'claim')
  a=await activity('pause',key(a))
  assert.equal((await get(first,target)).Benefit,undefined)
  await send(first,user+'claim',{ID:receipt.ID},false)
  a=await activity('resume',key(a))
  await button('领取积分',p).click()
  await p.getByText(/已到账|已发放|领取成功/).first().waitFor()
  assert.equal((await get(first,'/api/points')).balance,'17')
  await send(first,user+'claim',{ID:receipt.ID},false)
  const report=await get(admin,root+'/analytics?activity='+a.ID)
  assert.equal(report.Total.Participants,1)
  assert.equal(report.Total.Completions,1)
  assert.equal(report.Total.Points,'17')
  assert.equal(report.Total.Budget,'17')
  assert.equal(report.Total.Recipients,1)
  assert.equal(report.Total.Creators+report.Total.Memberships+report.Total.Recharges,0)
  const filtered=await get(admin,root+'/analytics?page=rewards&position=top&segment='+segmentID)
  const measured=filtered.Rows.find(r=>r.ContentID===banner.ID)
  assert.equal(measured.Views,2)
  assert.equal(measured.Viewers,1)
  assert.equal(measured.Clickers,1)
  assert.equal(measured.Clicks,2)
  assert.equal((await get(admin,root+'/analytics?page=tryon')).Rows.length,0)
  await click('运营效果统计')
  await page.locator('table').getByText(/Member promotion/).waitFor()
  await change('policy',{Revision:2,Policy:{...config,Enabled:false}})
  await get(first,target,false)
  await p.goto('/rewards')
  await p.locator('main').getByText('可用积分',{exact:true}).first().waitFor()
  assert.equal((await feed(first,v)).length,0)
  console.log('OK campaign live rules and claim pause, actual exposure, click replay, budget, unique recipients, analytics and master switch')
  await notificationSuite({...context,p,other,segmentID,restart:false})
}
