import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'

// 仅在已有的隔离浏览器夹具执行，返回用于后续内容和消息验收的会员固定分群。
export async function segmentSuite({page,headers,click,button}) {
  assert.equal(new URL(page.url()).hostname,'127.0.0.1')
  const base='/api/operation/segments'
  const name='member-'+randomUUID().slice(0,8)
  const mutate=async(label,action,scope)=>{
    const [response]=await Promise.all([
      page.waitForResponse(r=>r.request().method()==='POST'&&r.url().endsWith(base+'/'+action)),
      click(label,scope)
    ])
    const body=await response.json()
    assert.equal(body.success,true,JSON.stringify(body))
    return body.data
  }
  await click('用户分群')
  await click('全部可用用户')
  await page.getByLabel('分群名称',{exact:true}).fill(name)
  await page.locator('select[name=Mode]').selectOption('fixed')
  await page.getByLabel('本地用户编号',{exact:true}).fill('3')
  await page.getByLabel('可用积分余额 下限',{exact:true}).fill('0')
  const preview=await mutate('预览用户数','preview')
  assert.equal(preview.Count,1)
  const draft=await mutate('保存草稿','create')
  assert.equal(draft.Status,'draft')
  assert.equal(draft.Mode,'fixed')
  assert.deepEqual(draft.Rule.Users,[3])
  assert.equal(draft.Rule.Balance.Min,0)
  const card=page.locator('article').filter({hasText:name})
  await button('提交审核',card).waitFor()
  const command={ID:draft.ID,Revision:draft.Revision,Confirm:true,Reason:'fixture'}
  // 不能跳过送审，不能以旧版本审批。
  for(const action of ['publish','submit','publish']){
    if(action==='submit'){
      const submitted=await mutate('提交审核',action,card)
      assert.equal(submitted.Status,'submitted')
      continue
    }
    const failed=await page.request.post(new URL(base+'/publish',page.url()).href,{
      headers,data:{...command,RequestID:randomUUID()}
    })
    assert.equal((await failed.json()).success,false)
  }
  const published=await mutate('发布','publish',card)
  assert.equal(published.Status,'published')
  assert.equal(published.FrozenCount,1)
  const audience=await mutate('生成活动名单','users',card)
  assert.deepEqual(audience.Users,[3])
  const paused=await mutate('暂停','pause',card)
  assert.equal(paused.Status,'paused')
  const resumed=await mutate('恢复','resume',card)
  assert.equal(resumed.Status,'published')
  assert.equal(resumed.FrozenAt,published.FrozenAt)
  assert.equal(resumed.FrozenCount,1)
  await button('暂停',card).waitFor()
  console.log('OK segments preview, approval, snapshot, revision and resume')
  return published.ID
}
