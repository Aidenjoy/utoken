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
 for(const b of [p,other,page])b.on('console',m=>{if(m.type()==='error')console.log('browser error',m.text().slice(0,800))})
 for(const b of [p,other])b.on('pageerror',err=>console.log('community page error',err.message))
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
 if(!restart){
 const config=await read(page,engine+'settings')
 await post(page,engine+'settings',{Revision:config.Revision,Settings:{...config.Settings.Data,Categories:['canvas','creator'],Enabled:true,Budget:100000,IPRate:2000,UserRate:500}})
 const Rule={Name:'First approved publication',Category:'creator',Kind:'work_first',Source:'creator',Period:'once',Target:1,Amount:9,UserTotal:9,Budget:18,Audience:'all',Mode:'auto',Expiry:'days',Days:7,Zone:'Asia/Shanghai',Enabled:true}
 const activity=await post(page,engine+'create',{Code:'fixture_first',Rule})
 await post(page,engine+'publish',key(activity))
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
 await post(page,admin+'work',{...key(pending),Action:'approve'})
 await post(page,admin+'work',{...key(pending),Action:'approve'},false)
 const card=await read(visitor,user+'work?id='+w.ID)
 assert.equal(card.Prompt,'')
 assert.equal(card.Model,'mock')
 assert.equal(card.UserID,3+i)
 }
 console.log('OK private sources, approval, credential rejection, snapshot and submission idempotency')
 await waitFor(()=>read(page,engine+'rewards?activity='+activity.ID),data=>data.Total===2&&data.Rows.every(r=>r.Status==='paid'&&r.Amount===9&&r.Creator))
 console.log('OK creator activity via original ledger')
 }
 const works=(await read(p,user+'works?tag='+encodeURIComponent('测试'))).Rows
 const [workID,secondWorkID]=titles.map(s=>works.find(w=>w.Title===s).ID)
 for(const test of [socialSuite,marketSuite,contestSuite]){
 await page.goto('/operation')
 try{ await test({...env,p,other,workID,secondWorkID,restart}) }catch(err){for(const b of [p,other])console.log(b.url(),(await b.locator("body").innerText()).slice(-500));throw err}
 }
 for(const sort of ['popular','week','month'])assert.ok((await read(other,user+'works?sort='+sort)).Total>=2)
 const stats=await read(page,admin+'stats')
 assert.equal(stats.Works,2)
 assert.equal(stats.Points,'55')
 assert.equal(stats.Participants,2)
 assert.equal(stats.Uses,1)
 await waitFor(()=>read(p,'/api/messages/list?category=creation'),data=>data.Rows.some(r=>r.Title==='Community response'&&r.Body==='Action work_approve'))
 await toggle(false)
 for(const path of [user+'works',user+'work?id='+workID,'/api/market','/api/contests'])await read(other,path,false)
 assert.equal((await other.request.get(user+'media/'+workID)).status(),404)
 console.log('OK community notifications, metrics and disabled access',JSON.stringify(stats))
 await Promise.all([p.close(),other.close()])
}
