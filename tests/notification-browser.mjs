import assert from 'node:assert/strict'

// Only the ephemeral TestOperationHTTP fixture may run this suite.
export async function notificationSuite({page,p,other,headers,click,button,segmentID,restart}) {
 const admin='/api/operation/messages/'
 const inbox='/api/messages/'
 const root=page.request, member=p.request, second=other.request
 for(const tab of [page,p,other])assert.equal(new URL(tab.url()).origin,'http://127.0.0.1:38762')
 const get=async(http,url)=>{
   const body=await (await http.get(url)).json()
   assert.equal(body.success,true,url+' '+body.message)
   return body.data
 }
 const post=async(http,url,data,ok=true)=>{
   const body=await (await http.post(url,{headers,data})).json()
   assert.equal(body.success,ok,url+' '+body.message)
   return body.data
 }
 const change=(action,data,ok=true)=>post(root,admin+action,{RequestID:crypto.randomUUID(),Reason:'fixture',...data},ok)
 const key=({ID,Revision})=>({ID,Revision})
 const publish=async data=>{
   const draft=await change('save',data)
   const submitted=await change('submit',key(draft))
   return change('publish',key(submitted))
 }
 const settings=async(Enabled,Marketing)=>{
   const previous=await get(root,admin+'settings')
   await change('settings',{Revision:previous.Revision,Enabled,Marketing})
 }
 const waitFor=async(http,url,check)=>{
   const deadline=Date.now()+38000
   do{
    const data=await get(http,url)
    if(check(data))return data
    await new Promise(resolve=>setTimeout(resolve,300))
   }while(Date.now()<deadline)
   assert.fail('Timed out waiting for '+url)
 }
 const base={Title:'inbox segmented',Kind:'promotion',Body:'Delivery',Target:'/rewards'}
 const queued='inbox restart'
 if(restart){
   const task=(await get(root,admin+'tasks')).Rows.find(r=>r.Title===queued)
   assert.equal(task.Status,'published')
   assert.equal((await get(root,admin+'deliveries?task='+task.ID)).Total,0)
   await settings(true,true)
   const dispatched=await waitFor(root,admin+'deliveries?task='+task.ID,data=>data.Total===2)
   assert.deepEqual(dispatched.Rows.map(r=>r.UserID).sort(),[3,4])
   for(const http of [member,second]){
     const list=await get(http,inbox+'list?category=system')
     assert.equal(list.Rows.filter(r=>r.Title===queued).length,1)
   }
   const signals=await get(member,inbox+'list?category=points')
   assert.equal(signals.Rows.filter(r=>r.Title==='inbox credit').length,1)
   await settings(false,false)
   console.log('OK inbox persisted scheduled batch after restart, unsubscribe isolation, no duplicate credit')
   return
 }
 assert.equal((await get(member,inbox+'unread')).Enabled,false)
 assert.equal((await member.get(admin+'tasks')).status(),403)
 await change('save',{...base,Kind:'grant',Users:[3]},false)
 await change('save',{...base,Users:[3,3]},false)
 await change('save',{...base,Users:[3],Target:'//invalid.example'},false)
 await change('save',{...base,Users:[3],Body:'<b>invalid</b>'},false)
 await change('save',{...base},false)
 await post(second,inbox+'preference',{Marketing:false})
 await page.goto('/operation')
 await click('消息中心')
 await click('新建消息')
 const form=page.locator('form').filter({has:button('保存草稿')})
 await form.locator('[name=Title]').fill(base.Title)
 await form.locator('[name=Body]').fill(base.Body)
 await form.locator('[name=Target]').fill(base.Target)
 await form.locator('[name=Audience]').selectOption('segment')
 await form.locator('[name=SegmentID]').selectOption(String(segmentID))
 await form.locator('[name=Reason]').fill('fixture')
 const ui=async(label,scope,action)=>{
   const [res]=await Promise.all([page.waitForResponse(r=>r.url().endsWith(admin+action)&&r.request().method()==='POST'), click(label,scope)])
   const body=await res.json()
   assert.equal(body.success,true,body.message)
   return body.data
 }
 await ui('保存草稿',form,'save')
 const card=page.locator('article').filter({hasText:base.Title})
 const submitted=await ui('提交审核',card,'submit')
 const published=await ui('发布',card,'publish')
 await change('publish',key(submitted),false)
 assert.equal((await get(root,admin+'deliveries?task='+published.ID)).Total,0)
 const bulk=await publish({...base,Title:'inbox bulk',Users:[3,4]})
 const signal=await publish({...base,Title:'inbox credit',Template:true,Kind:'grant',Body:'Credit {amount}'})
 await publish({...base,Title:'inbox expiry',Template:true,Kind:'expiring',LeadDays:3,Body:'Remaining {amount}'})
 await settings(true,true)
 const grant={amount:'1',request_key:'inbox_event',confirm:true,reason:'fixture',expires_at:Math.floor(Date.now()/1000)+2*86400}
 for(let i=0;i<2;i++)await post(root,'/api/operation/points/3/grant',grant)
 const data=await waitFor(member,inbox+'list',d=>d.Rows.some(r=>r.Title===base.Title)&&d.Rows.some(r=>r.TaskID===bulk.ID)&&d.Rows.some(r=>r.Title===signal.Title)&&d.Rows.some(r=>r.Title==='inbox expiry'&&r.Body==='Remaining 1'))
 assert.equal(data.Rows.filter(r=>r.Title===signal.Title&&r.Body==='Credit 1').length,1)
 assert.equal((await get(second,inbox+'list?category=marketing')).Total,0)
 const delivery=data.Rows.find(r=>r.Title===base.Title)
 await post(second,inbox+'read',{ID:delivery.ID},false)
 assert.equal((await get(root,admin+'deliveries?task='+published.ID)).Unread,1)
 await p.goto('/messages')
 await click('活动推广',p)
 const item=p.locator('article').filter({hasText:base.Title})
 await click('标为已读',item)
 await waitFor(root,admin+'deliveries?task='+published.ID,d=>d.Unread===0&&d.Total===1)
 await post(member,inbox+'read',{ID:delivery.ID})
 await click('全部已读',p)
 await waitFor(member,inbox+'unread',d=>d.Unread===0)
 assert.equal(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true)
 await click('消息模板')
 await page.locator('article').filter({hasText:signal.Title}).waitFor()
 await click('投放记录',page.locator('nav'))
 await page.locator('article').filter({hasText:signal.Title}).first().waitFor()
 await settings(false,false)
 const scheduled=await publish({...base,Title:queued,Kind:'announcement',Users:[3,4],ScheduledAt:Math.floor(Date.now()/1000)+2})
 assert.equal((await get(root,admin+'deliveries?task='+scheduled.ID)).Total,0)
 console.log('OK inbox UI segment approval, bulk opt-out, dedup, reminders, unread ownership, scheduled batch queued')
}
