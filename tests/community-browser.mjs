// Isolated browser acceptance. Never accept a remote base URL or real credentials.
import assert from 'node:assert/strict'
import {socialSuite} from './social-browser.mjs'
import {marketSuite} from './market-browser.mjs'
import {contestSuite} from './contest-browser.mjs'

export async function communitySuite(env){
 const {page,headers,rewards,baseURL,isolatedPage}=env
 assert.equal(baseURL,'http://127.0.0.1:38762')
 const restart=!!process.env.YH_RESTART
 const user='/api/community/',admin='/api/operation/community/',engine='/api/operation/admin/',messages='/api/operation/messages/'
 const p=await rewards('member'),other=await rewards('second')
 const pageErrors=[]
 for(const b of [p,other,page])b.on('pageerror',err=>pageErrors.push(err.message))
 const read=async(b,path,ok=true)=>{
 const data=await(await b.request.get(path)).json()
 assert.equal(data.success,ok,path+' '+data.message)
 assert.doesNotMatch(JSON.stringify(data),/PRIVATE-FIXTURE|PRIVATE-REFERENCE|fixture-platform-only/)
 return data.data
 }
 const post=async(b,path,body,ok=true)=>{
 const result=await(await b.request.post(path,{headers,data:{RequestID:crypto.randomUUID(),Reason:'isolated',Confirm:true,...body}})).json()
 assert.equal(result.success,ok,path+' '+result.message)
 return result.data
 }
 const key=({ID,Revision})=>({ID,Revision})
 async function toggle(Enabled){
 const cfg=await read(page,admin+'config')
 const Policy={...cfg.Policy,Enabled,Publishing:true,Comments:true,Interactions:true,Templates:true,Contests:true,Boards:true,Rewards:true,Notifications:true,Recommendations:true,Popular:true,Week:true,Month:true,Leaders:true,Review:'pre',Categories:['插画'],Tags:['测试'],PublishLimit:100,CommentLimit:100}
 await post(page,admin+'policy',{Revision:cfg.Revision,Policy})
 }
 const waitFor=async(get,check)=>{
 const deadline=Date.now()+40000
 do{const data=await get();if(check(data))return data;await new Promise(resolve=>setTimeout(resolve,300))}while(Date.now()<deadline)
 assert.fail('expected persisted record was not produced')
 }
 const guest=await isolatedPage({baseURL})
 assert.equal((await guest.request.get(user+'works')).status(),401)
 await guest.close()
 assert.equal((await p.request.get(admin+'config')).status(),403)
 assert.equal((await p.request.post(admin+'work',{headers,data:{}})).status(),403)
 await read(p,user+'works',false)
 await toggle(true)
 const titles=['Original A','Original B']
 const creatorRules={}
 const publish=async(kind,overrides={})=>{
  const Rule={Name:'Review '+kind,Category:'creator',Kind:kind,Source:'creator',Period:'once',Target:1,Amount:3,UserTotal:3,Budget:30,Audience:'all',Mode:'review',Expiry:'days',Days:5,Zone:'Asia/Shanghai',Enabled:true,Stack:true,...overrides}
  const draft=await post(page,engine+'create',{Code:'check_'+kind,Rule})
  const active=await post(page,engine+'publish',key(draft))
  creatorRules[kind]=active.ID
  return active
 }
 const qualification=async(kind)=>{
  const path=engine+'rewards?activity='+creatorRules[kind]
  const data=await waitFor(()=>read(page,path),x=>x.Total>0)
  assert.equal(data.Total,1,kind)
  assert.equal(data.Rows[0].Status,'review')
  assert.equal(data.Rows[0].UserID,3)
  return {ID:data.Rows[0].ID}
 }
 if(!restart){
 const config=await read(page,engine+'settings')
 await post(page,engine+'settings',{Revision:config.Revision,Settings:{...config.Settings.Data,Categories:['canvas','creator'],Enabled:true,Budget:100000,IPRate:2000,UserRate:500}})
 const Rule={Name:'First approved publication',Stack:true,Category:'creator',Kind:'work_first',Source:'creator',Period:'once',Target:1,Amount:9,UserTotal:9,Budget:18,Audience:'all',Mode:'auto',Expiry:'days',Days:7,Zone:'Asia/Shanghai',Enabled:true}
 const activity=await post(page,engine+'create',{Code:'fixture_first',Rule})
 await post(page,engine+'publish',key(activity))
 for(const kind of ['work_quality','work_feature','creator_growth','template_first','template_quality','template_use'])await publish(kind)
 await publish('creator_total',{Target:2})
 const previous=await read(page,messages+'settings')
 await post(page,messages+'settings',{Enabled:true,Marketing:false,Revision:previous.Revision})
 const notice={Template:true,Kind:'community',Title:'Community response',Body:'Action {status}',Target:'/community'}
 await post(page,messages+'save',{...notice,Target:'/community?work=w1&next=https://invalid.example'},false)
 const draft=await post(page,messages+'save',notice)
 const submitted=await post(page,messages+'submit',key(draft))
 await post(page,messages+'publish',key(submitted))
 for(const [i,b] of [p,other].entries()){
 const visitor=i?p:other
 const src=(await read(b,user+'sources')).Rows[0]
 const path=user+'source?source=image&id='+src.SourceID
 assert.equal((await visitor.request.get(path)).status(),404)
 assert.equal((await b.request.get(path)).status(),200)
 const body={Source:src.Source,SourceID:src.SourceID,Index:0,Title:titles[i],Category:'插画',Tags:['测试']}
 await post(visitor,user+'save',body,false)
 await post(b,user+'save',{...body,Prompt:'access_token=fixture'},false)
 const id=crypto.randomUUID()
 const w=await post(b,user+'save',{...body,RequestID:id})
 assert.equal((await post(b,user+'save',{...body,RequestID:id})).ID,w.ID)
 await post(b,user+'save',body,false)
 assert.equal((await page.request.get(user+'media/'+w.ID)).status(),404)
 await read(visitor,user+'work?id='+w.ID,false)
 await post(b,user+'submit',{...key(w),Confirm:false},false)
 const pending=await post(b,user+'submit',key(w))
 await read(visitor,user+'work?id='+w.ID,false)
 assert.equal((await page.request.get(user+'media/'+w.ID)).status(),404)
 assert.equal((await page.request.get(admin+'media/'+w.ID)).status(),200)
 assert.equal((await visitor.request.get(admin+'media/'+w.ID)).status(),403)
 await post(page,admin+'work',{...key(pending),Action:'approve',Confirm:false},false)
 await post(page,admin+'work',{...key(pending),Action:'approve'})
 await post(page,admin+'work',{...key(pending),Action:'approve'},false)
 const card=await read(visitor,user+'work?id='+w.ID)
 assert.equal(card.Prompt,'')
 assert.equal(card.Model,'mock')
 assert.equal(card.UserID,3+i)
 }
 console.log('OK private sources, approval, credential rejection, snapshot and submission idempotency')
 await waitFor(()=>read(page,engine+'rewards?activity='+activity.ID),data=>data.Total===2&&data.Rows.every(r=>r.Status==='paid'&&r.Amount===9&&r.Creator))
 // Competing moderator actions must not silently clear a restriction.
 const change={UserID:3,PreviousRestricted:false,PreviousHonor:''}
 await post(page,admin+'creator',{...change,UserID:1,Honor:'Self'},false)
 await post(page,admin+'creator',{...change,Restricted:true})
 await post(page,admin+'creator',{...change,Honor:'Stale'},false)
 await read(p,user+'works',false)
 await post(p,user+'appeal',{Target:'user',UserID:3,Body:'Review access'})
 await post(p,user+'block',{UserID:4,Active:true},false)
 await post(page,admin+'creator',{...change,PreviousRestricted:true,Honor:'Illustrator'})
 const growth=await qualification('creator_growth')
 await post(page,engine+'cancel',growth)
 await post(page,engine+'approve',growth,false)
 const work=async()=> (await read(p,user+'works?sort=mine')).Rows.find(r=>r.Title===titles[0])
 const mark=async(Action,Active)=>post(page,admin+'work',{...key(await work()),Action,Active})
 await mark('feature',true)
 const feature=await qualification('work_feature')
 await mark('feature',false)
 await post(page,engine+'approve',feature,false)
 await post(page,engine+'cancel',feature)
 await mark('feature',true)
 await mark('quality',true)
 await post(page,engine+'cancel',await qualification('work_quality'))
 await post(page,messages+'save',{...notice,Target:'/community?work=w'+(await work()).ID})
 assert.equal((await read(page,engine+'rewards?activity='+creatorRules.work_feature)).Total,1)
 console.log('OK creator ledger, moderator conflict, appeal, removal of award eligibility, approval and media roles')
 }
 const works=(await read(p,user+'works?tag='+encodeURIComponent('测试'))).Rows
 const [workID,secondWorkID]=titles.map(s=>works.find(w=>w.Title===s).ID)
 for(const test of [socialSuite,marketSuite,contestSuite]){
 await page.goto('/operation')
 await test({...env,p,other,workID,secondWorkID,restart,qualification})
 }
 if(!restart){
  for(const kind of ['creator_total','template_first','template_quality','template_use']){
   const reward=await qualification(kind)
   if(kind!=='template_use')await post(page,engine+'approve',reward,false)
   await post(page,engine+'cancel',reward)
  }
  // A different entry must not stand in for the withdrawn qualifying publication.
  const source=(await read(p,user+'sources')).Rows.find(row=>row.Source==='image')
  const input={Source:source.Source,SourceID:source.SourceID,Index:source.Index,Category:'插画',Title:'Original entry'}
  const draft=await post(p,user+'save',input)
  const pending=await post(p,user+'submit',key(draft))
  await post(page,admin+'work',{...key(pending),Action:'approve'})
  const extra=await read(p,user+'work?id='+draft.ID)
  await publish('contest_join',{Model:'mock'})
  const start=Math.floor(Date.now()/1000)
  const reward=await publish('contest_win',{Mode:'auto',End:start+11})
  const ct='/api/operation/contests/',play='/api/contests/'
  const contest=await post(page,ct+'create',{Rule:{Name:'Expiry guard',Rules:'Fixed end',Kind:'image',Media:'image',Start:start-10,End:start+6,VoteStart:start+6,VoteEnd:start+10,AnnounceAt:start+10,Entries:2,DailyVotes:1,VoteWeight:100,Budget:3,Awards:[{Name:'Original',Places:1,ActivityID:reward.ID}]}})
  const active=await post(page,ct+'publish',key(await post(page,ct+'submit',key(contest))))
  for(const WorkID of [extra.ID,workID])await post(p,play+'enter',{...key(active),WorkID})
  const pendingJoin=await qualification('contest_join')
  const taken=await post(p,user+'withdraw',key(extra))
  await post(page,engine+'approve',pendingJoin,false)
  await post(page,engine+'cancel',pendingJoin)
  await post(p,user+'delete',key(taken))
  await post(page,engine+'edit',{...key(reward),Rule:{...reward.Rule.Data,End:start+600}})
  const until=async seconds=>new Promise(r=>setTimeout(r,Math.max(0,(start+seconds)*1000+200-Date.now())))
  await until(6)
  const entries=(await read(other,play+active.ID)).Items
  assert.equal(entries.length,1)
  assert.equal(entries[0].WorkID,workID)
  await post(other,play+'vote',{...key(active),EntryID:entries[0].ID})
  await until(11)
  const locked=await post(page,ct+'settle',key(active))
  assert.equal(locked.Pending,1)
  const retried=await post(page,ct+'award',key(locked))
  assert.equal(retried.Pending,1)
  assert.equal((await read(page,engine+'rewards?activity='+reward.ID)).Total,0)
  console.log('OK all ten creator rule kinds, stale version rejection, entry binding and original prize deadline')
 }
 for(const sort of ['popular','week','month'])assert.ok((await read(other,user+'works?sort='+sort)).Total>=2)
 const stats=await read(page,admin+'stats')
 assert.equal(stats.Works,2)
 assert.equal(stats.Points,'55')
 assert.equal(stats.Participants,2)
 assert.equal(stats.Uses,1)
 await waitFor(()=>read(p,'/api/messages/list?category=creation'),data=>data.Rows.some(r=>r.Title==='Community response'&&r.Body==='Action work_approve'))
 const reports=engine+'insights?section='
 assert.equal((await p.request.get(reports+'audience')).status(),403)
 const ops=await rewards('ops')
 assert.equal((await ops.request.get(reports+'audit')).status(),403)
 assert.equal((await ops.request.get(reports+'creation&user=3')).status(),403)
 await read(ops,reports+'community')
 await ops.close()
 await read(page,reports+'audience&from=2000-01-01&to=2000-04-01',false)
 for(const section of ['audience','creation','activity','points','sales','costs','audit','community','health']){
  const tables=await read(page,reports+section)
  assert.ok(tables.length>0)
  if(section==='audit')assert.ok(tables[0].Rows.length>0&&tables[0].Rows.every(row=>row.at(-1)==='false'))
  if(section==='community'){
   assert.equal(tables.find(t=>t.Title==='Verified template uses').Rows[0][0],'1')
   assert.equal(tables.find(t=>t.Title==='Creator rewards').Rows[0][1],stats.Points)
  }
 }
 await page.goto('/operation')
 await page.getByRole('button',{name:'数据中心',exact:true}).click()
 await page.getByText('登录活跃',{exact:true}).waitFor()
 console.log('OK insights scopes, time bounds, ledger consistency and template conversions')
 await toggle(false)
 for(const path of [user+'works',user+'work?id='+workID,'/api/market','/api/contests'])await read(other,path,false)
 assert.equal((await other.request.get(user+'media/'+workID)).status(),404)
 console.log('OK community notifications, metrics and disabled access',JSON.stringify(stats))
 assert.deepEqual(pageErrors,[])
 await Promise.all([p.close(),other.close()])
}
