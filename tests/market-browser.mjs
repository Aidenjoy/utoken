import assert from 'node:assert/strict'

// TestOperationHTTP is the sole target. The model, credentials and ledger below belong to its loopback fixture.
export async function marketSuite({page,p,other,headers,button,workID,restart,qualification}){
 const base='/api/market'
 const admin='/api/operation/market'
 const canvas='/api/canvas/'
 for(const browser of [page,p,other])assert.equal(new URL(browser.url()).origin,'http://127.0.0.1:38762')
 const check=async(response,ok=true)=>{
  const result=await response.json()
  assert.equal(result.success,ok,response.url()+' '+result.message)
  assert.ok(!JSON.stringify(result).includes('fixture-platform-only'))
  return result.data
 }
 const get=async(browser,url,ok=true)=>check(await browser.request.get(url),ok)
 const post=async(browser,url,data,ok=true)=>check(await browser.request.post(url,{headers,data}),ok)
 const change=(browser,action,fields,ok=true)=>post(browser,base+'/'+action,{RequestID:crypto.randomUUID(),Confirm:true,...fields},ok)
 const config=(url,fields)=>post(page,url,{Reason:'isolated',RequestID:crypto.randomUUID(),Confirm:true,...fields})
 const waitFor=async(read,predicate)=>{
  for(let attempt=0;attempt<100;attempt++){
   const result=await read()
   if(predicate(result))return result
   await new Promise(resolve=>setTimeout(resolve,250))
  }
  assert.fail('market task did not reach the required terminal state')
 }
 const settled=async(browser,id)=>waitFor(()=>get(browser,canvas+'runs?id='+id),rows=>rows[0]?.Nodes.every(n=>n.Status==='settled'))
 const chart=()=>get(other,base+'?view=top')
 if(restart){
  const rows=(await chart()).Rows
  assert.ok(rows.some(row=>row.Title==='Market studio'&&row.Uses===1))
  const stored=await get(other,base+'/projects')
  assert.ok(stored.Rows.some(r=>r.Nodes[0].Prompt==='private copy'))
  assert.equal(stored.Rows.some(r=>r.Version===2),false)
  console.log('OK market persisted copies and verified usage after restart')
  return
 }
 for(const id of [3,4])await post(page,'/api/operation/points/'+id+'/grant',{amount:'100',request_key:'market_'+id,confirm:true,reason:'isolated'})
 const billing='/api/operation/billing/'
 await config(billing+'service',{Service:{Code:'studio',Name:'Platform',BaseURL:'http://127.0.0.1:38763',Account:'fixture',Models:{Data:['pic']},DailyCost:50000,Jobs:20,Status:'on'},Key:'fixture-platform-only'})
 const Price={Code:'painting',Model:'pic',Capability:'image',Unit:'image',Spec:'1024x1024',Maximum:1,Service:'studio',Business:'canvas',Price:10,Cost:2,DailyCost:5000,Jobs:12,Status:'on'}
 await config(billing+'price',{Price})
 await config(billing+'policy',{Revision:1,Policy:{Default:'legacy',Legacy:true,Enabled:true,Canvas:true,Image:true,DailyCost:100000,DailyPoints:20000,UserPoints:10000,MaxPoints:2000,UserJobs:12}})
 const raw={Mode:'points',RequestID:crypto.randomUUID(),Nodes:[{Key:'private_name',Code:'painting',Quantity:1,Prompt:'private prompt'}]}
 const quote=await post(p,canvas+'quote',raw)
 raw.Nodes[0].Quote=quote.Offers[0].Quote
 const run=await post(p,canvas+'submit',raw)
 await settled(p,run.ID)
 const source=(await get(p,base+'/sources?view=canvas')).Rows.find(r=>r.SourceID===run.ID)
 assert.ok(source)
 assert.ok(!JSON.stringify(source).includes('private'))
 assert.equal(source.Nodes[0].Key,'n1')
 assert.equal(source.Nodes[0].Prompt,'')
 const spec={...source,Title:'Market studio',Category:'image',Description:'example',CoverID:workID}
 spec.Nodes[0].Prompt='safe prompt'
 spec.Nodes[0].Hint='subject'
 await change(other,'save',spec,false)
 for(const attack of [{After:'n1'},{Model:'plugin'},{Capability:'plugin'},{Code:'unapproved'},{Prompt:'file:///tmp/out'},{Hint:'Bearer abcdef'},{Prompt:'<script>alert(1)</script>'},{Quantity:99}]){
  await change(p,'save',{...spec,Nodes:[{...spec.Nodes[0],...attack}]},false)
 }
 const saved=await change(p,'save',spec)
 const identity=row=>({ID:row.ID,Revision:row.Revision})
 const submitted=await change(p,'submit',identity(saved))
 assert.equal(submitted.Status,'submitted')
 const url=base+'?template='+submitted.ID
 await get(other,url,false)
 assert.equal((await other.request.post(admin+'/approve',{headers,data:identity(submitted)})).status(),403)
 const decide=(row,action,extra={})=>config(admin+'/'+action,{...identity(row),...extra})
 const approved=await decide(submitted,'approve')
 const detail=(await get(other,url)).Rows[0]
 assert.equal(detail.Estimate,10)
 assert.equal(detail.SourceID,undefined)
 assert.equal(detail.Nodes[0].Prompt,'safe prompt')
 assert.equal(detail.CoverID,workID)
 for(let i=0;i<2;i++)await change(other,'favorite',{ID:approved.ID,Favorite:true})
 assert.equal((await get(other,base+'?view=favorites')).Rows.filter(r=>r.ID===approved.ID).length,1)
 const copy={...identity(approved),RequestID:crypto.randomUUID()}
 const project=await change(other,'copy',copy)
 assert.equal((await change(other,'copy',copy)).ID,project.ID)
 const edit={...identity(project),Nodes:[{...project.Nodes[0],Prompt:'private copy'}]}
 await change(p,'update',edit,false)
 await change(other,'update',{...edit,Nodes:[{...edit.Nodes[0],Code:'changed'}]},false)
 const updated=await change(other,'update',edit)
 assert.equal((await get(other,url)).Rows[0].Nodes[0].Prompt,'safe prompt')
 assert.equal((await get(other,url)).Rows[0].Uses,0)
 const input={...identity(updated),RequestID:crypto.randomUUID(),Inputs:[{}]}
 await change(p,'quote',input,false)
 const stale=await change(other,'quote',input)
 await config(billing+'price',{Revision:1,Price:{...Price,Price:12}})
 await change(other,'run',{...input,Inputs:[{Quote:stale.Offers[0].Quote}]},false)
 assert.equal((await get(other,url)).Rows[0].Estimate,12)
 const catalog=()=>get(other,canvas+'catalog')
 const before=await catalog()
 for(let i=0;i<2;i++){
  const task={...input,RequestID:crypto.randomUUID()}
  const offered=await change(other,'quote',task)
  assert.equal(offered.Total,12)
  const signed={...task,Inputs:[{Quote:offered.Offers[0].Quote}]}
  const [accepted,replayed]=await Promise.all([change(other,'run',signed),change(other,'run',signed)])
  assert.equal(replayed.ID,accepted.ID)
  assert.equal((await settled(other,accepted.ID))[0].Settled,12)
  await change(other,'save',{...spec,SourceID:accepted.ID,CoverID:'0'},false)
 }
 assert.equal(Number((await catalog()).Balance),Number(before.Balance)-24)
 await waitFor(chart,result=>result.Rows.some(row=>row.ID===approved.ID&&row.Uses===1))
 const pending={...input,RequestID:crypto.randomUUID()}
 const quoted=await change(other,'quote',pending)
 const signed={...pending,Inputs:[{Quote:quoted.Offers[0].Quote}]}
 const unavailable=async()=>{
  await get(other,url,false)
  assert.equal((await get(other,base+'/projects')).Total,0)
  await change(other,'update',{...identity(updated),Nodes:updated.Nodes},false)
  await change(other,'quote',pending,false)
  await change(other,'run',signed,false)
 }
 const block=Active=>post(p,'/api/community/block',{UserID:4,Active,RequestID:crypto.randomUUID()})
 await block(true)
 await unavailable()
 await change(other,'copy',copy,false)
 await block(false)
 const exclusive=await decide(approved,'access',{MemberOnly:true})
 await unavailable()
 const opened=await decide(exclusive,'access',{MemberOnly:false})
 const hidden=await decide(opened,'hide')
 await unavailable()
 await change(other,'copy',identity(hidden),false)
 const restored=await decide(hidden,'restore')
 const featured=await decide(restored,'quality',{Quality:true})
 for(const kind of ['template_first','template_quality','template_use'])await qualification(kind)
 const withdrawn=await change(p,'withdraw',identity(featured))
 await unavailable()
 assert.equal(Number((await catalog()).Balance),Number(before.Balance)-24)
 // A post-review copy must stay inaccessible after rejection, even when a clean successor goes live.
 const reviewMode=async Review=>{
  const settings=await get(page,'/api/operation/community/config')
  await config('/api/operation/community/policy',{Revision:settings.Revision,Policy:{...settings.Policy,Review}})
 }
 await reviewMode('post')
 const version=await change(p,'save',{...spec,...identity(withdrawn),Description:'updated'})
 assert.equal(version.Version,2)
 const next=await change(p,'submit',identity(version))
 assert.equal(next.Status,'published')
 const interim=await change(other,'copy',identity(next))
 const interimTask={...identity(interim),Inputs:[{}],RequestID:crypto.randomUUID()}
 const interimQuote=await change(other,'quote',interimTask)
 const rejected=await decide(next,'reject')
 await reviewMode('pre')
 const replacement=await change(p,'save',{...spec,...identity(rejected),Description:'reviewed replacement'})
 const live=await decide(await change(p,'submit',identity(replacement)),'approve')
 assert.equal(live.Version,3)
 await change(other,'copy',{...copy,...identity(live)},false)
 await change(other,'update',{...identity(interim),Nodes:interim.Nodes},false)
 await change(other,'quote',interimTask,false)
 await change(other,'run',{...interimTask,Inputs:[{Quote:interimQuote.Offers[0].Quote}]},false)
 const projects=await get(other,base+'/projects')
 assert.equal(projects.Total,1)
 const previous=projects.Rows.find(v=>v.ID===project.ID)
 assert.equal(previous.Version,1)
 assert.equal(previous.Nodes[0].Prompt,'private copy')
 await other.goto('/templates?template=t'+approved.ID)
 await other.getByRole('heading',{name:'Market studio',exact:true}).waitFor()
 await button('复制到我的项目',other).waitFor()
 await other.goto('/templates?view=projects')
 await button('编辑并执行',other).first().click()
 await button('获取模板报价',other).click()
 await button('确认并执行模板',other).waitFor()
 console.log('OK market trusted source, sanitization, review, member gates, copies, price refresh, settlement, usage, versions and browser quote')
}
