// Browser acceptance against TestOperationHTTP only. Never point this at a deployed host.
import assert from "node:assert/strict";
const { chromium, request } = await import(process.env.YH_PLAYWRIGHT || "playwright");
const baseURL = "http://127.0.0.1:38762";
const browser = await chromium.launch({ channel: "chrome", headless: true });
// The local fixture never needs remote fonts, telemetry or media.
async function isolatedPage(options){
  const p=await browser.newPage(options);
  await p.route(/^https?:\/\/(?!127\.0\.0\.1:)/,route=>route.abort());
  return p;
}
const page = await isolatedPage({ baseURL, viewport: { width: 1440, height: 960 } });
page.setDefaultTimeout(15000);
page.on("dialog", (d) => d.accept(d.type() === "prompt" ? "e2e" : undefined));
page.on("pageerror", (e) => console.log("page error", e.message));
const button = (name, scope = page) => scope.getByRole("button", { name, exact: true });
const field = (name) => page.getByLabel(name, { exact: true });
const click = async (name, scope) => button(name, scope).click();
const admin = "/api/operation/admin/";
const user = "/api/operation/user/";
const headers = { "X-Operation": "1" };
async function mutate(name, action, scope) {
  const [res] = await Promise.all([
    page.waitForResponse(
      (r) => r.url().endsWith(admin + action) && r.request().method() === "POST",
    ),
    click(name, scope),
  ]);
  const body = await res.json();
  assert.equal(body.success, true, JSON.stringify(body));
  await page.getByText("已保存", { exact: true }).first().waitFor();
  console.log("OK", action);
  return body.data;
}
const clients = [];
async function client(name) {
  const c = await request.newContext({ baseURL, extraHTTPHeaders: headers });
  clients.push(c);
  const login = await (
    await c.post("/api/user/login", { data: { username: name, password: "fixture" } })
  ).json();
  assert.equal(login.success, true);
  return c;
}
async function balance(c) {
  return (await (await c.get("/api/points")).json()).data.balance;
}
async function checkin(c, expected) {
  const r = await (await c.post(user + "checkin", { data: {} })).json();
  for (let i = 0; i < 40 && (await balance(c)) !== String(expected); i++)
    await new Promise((resolve) => setTimeout(resolve, 150));
  assert.equal(await balance(c), String(expected), JSON.stringify(r));
  return r;
}
async function settings(enabled, category) {
  await click("系统设置");
  await field("开启").setChecked(enabled);
  await field("每日登录").setChecked(category);
  await field("总积分预算").fill("1000");
  await mutate("保存修改", "settings");
}
async function create(code, category, amount, budget) {
  await click("活动管理");
  await click("创建活动");
  await field("活动名称").fill(code);
  await field("活动编码").fill(code);
  await page
    .locator("label")
    .filter({ hasText: "活动分类" })
    .locator("select")
    .selectOption(category);
  await field("奖励积分").fill(String(amount));
  await page.locator("label").filter({ hasText: "有效期" }).locator("select").selectOption("days");
  await field("有效天数").fill("7");
  await field("总积分预算").fill(String(budget));
  await field("展示").check();
  await field("操作原因").fill("fixture");
  await mutate("保存草稿", "create");
  const card = page.locator("article").filter({ hasText: code });
  await mutate("发布", "publish", card);
  await mutate("开启", "enable", card);
  return card;
}
// Sign in through the existing UI with isolated browser storage per local account.
async function rewards(name) {
  const p=await isolatedPage({baseURL,viewport:{width:390,height:844}});
  p.setDefaultTimeout(8000);
  await p.goto("/sign-in?redirect=%2Frewards");
  await p.locator("[name=username]").fill(name);
  await p.locator("[name=password]").fill("fixture");
  await p.locator("form button[type=submit]").click();
  await p.waitForURL("**/rewards");
  await p.locator("main").getByText("可用积分",{exact:true}).first().waitFor();
  const overflow=await p.evaluate(()=>Array.from(document.querySelectorAll("header, header *,main")).filter(el=>el.getBoundingClientRect().right>innerWidth+1).map(el=>el.className).slice(0,5));
  assert.equal(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true,JSON.stringify(overflow));
  return p;
}
async function wallet(p,n){
  await p.locator("header a[aria-label=积分明细]").getByText(String(n),{exact:true}).waitFor();
}
try {
  await page.goto("/sign-in?redirect=%2Foperation");
  await page.locator("[name=username]").fill("admin");
  await page.locator("[name=password]").fill("fixture");
  await page.locator("form button[type=submit]").click();
  await page.waitForURL("**/operation");
  await button("系统设置").waitFor();
  console.log("OK login");
  if(process.env.YH_COMMUNITY_E2E){
    const {communitySuite}=await import("./community-browser.mjs");
    await communitySuite({page,client,rewards,button,click,headers,baseURL,isolatedPage});
  }else if(process.env.YH_REACH_E2E) {
    const {reachSuite}=await import("./reach-browser.mjs");
    await reachSuite({page,client,button,click,create,settings,mutate,headers,rewards});
  } else if (process.env.YH_CANVAS_E2E) {
    const {canvasSuite}=await import("./canvas-browser.mjs");
    await canvasSuite({page,browser,isolatedPage,baseURL,headers,button,click,client});
  } else if (process.env.YH_SHOP_E2E) {
    const {accountSuite}=await import("./account-browser.mjs");
    const {shopSuite}=await import("./shop-browser.mjs");
    const p=await accountSuite({page,browser,isolatedPage,baseURL,headers,button,click});
    if (!process.env.YH_RESTART) {
      const setup = async (resource,body) => {
        const res=await page.request.post("/api/operation/billing/"+resource,{
          headers,data:{Confirm:true,Reason:"isolated",RequestID:crypto.randomUUID(),...body}
        });
        const result=await res.json();
        assert.equal(result.success,true,result.message);
      };
      await setup("service",{Service:{Code:"demo",Name:"Platform",BaseURL:"http://127.0.0.1:38763",Account:"fixture",Models:{Data:["pic"]},DailyCost:500,Jobs:5,Status:"on"},Key:"fixture-platform-only"});
      await setup("price",{Price:{Code:"picture",Service:"demo",Model:"pic",Business:"director",Capability:"image",Spec:"1024x1024",Unit:"image",Price:20,Cost:2,DailyCost:500,Jobs:3,Maximum:1,Status:"on"}});
      await setup("policy",{Revision:1,Policy:{Default:"points",Legacy:true,Enabled:true,Director:true,Image:true,DailyCost:1000,DailyPoints:3000,UserPoints:1000,MaxPoints:300,UserJobs:5}});
    }
    await shopSuite({page,p,button,click,headers,baseURL});
    if(!process.env.YH_RESTART){
      const {clientSuite}=await import("./client-browser.mjs");
      await clientSuite({page,browser,click,headers,baseURL,emailSession:p});
    }
  } else if (process.env.YH_GROWTH_E2E) {
    const {growthSuite}=await import("./growth-browser.mjs");
    await growthSuite({page,isolatedPage,baseURL,headers,button,click});
  } else if (process.env.YH_BILLING_E2E) {
    const {billingSuite}=await import("./billing-browser.mjs");
    await billingSuite({page,client,click,create,settings,button,isolatedPage,baseURL,headers});
  } else if (process.env.YH_RESTART) {
    await click("活动管理");
    await page.getByRole("heading", { name: "Daily-A", exact: true }).waitFor();
    assert.equal(await balance(await client("member")), "20");
    const restored=await rewards("member");
    await wallet(restored,20);
    await restored.getByText("Daily-A",{exact:true}).first().waitFor();
    console.log("OK persisted");
    const card = page.locator("article").filter({ hasText: "Daily-A" });
    const seventh = await client("seventh");
    if ((await balance(seventh)) === "0") {
      if (await button("开启", card).count()) await mutate("开启", "enable", card);
      await seventh.post(user + "checkin", { data: {} });
      let failed;
      for (let i = 0; i < 30; i++) {
        const history = await (await seventh.get(user + "rewards")).json();
        failed = history.data.Rows.find((row) => row.Status === "failed");
        if (failed) break;
        await new Promise((resolve) => setTimeout(resolve, 150));
      }
      assert.ok(failed);
      const unlucky=await rewards("seventh");
      await unlucky.getByText(/发放失败/).first().waitFor();
      await click("奖励记录", page.locator("nav").filter({ hasText: "运营概览" }));
      await mutate("重试", "retry");
      assert.equal(await balance(seventh), "50");
      await button("刷新",unlucky).click();
      await wallet(unlucky,50);
      const repeat = await (
        await page.request.post(admin + "retry", {
          headers,
          data: { ID: failed.ID, Reason: "test", RequestID: "second_retry" },
        })
      ).json();
      assert.equal(repeat.success, false);
      assert.equal(await balance(seventh), "50");
      console.log("OK retry exactly once");
    }
    await settings(false, true);
    await restored.reload();await wallet(restored,20);
    const fifth = await client("fifth");
    const submit = await (
      await fifth.post("/api/director/storyboard/video", { data: { id: 1, prompt: "test" } })
    ).json();
    assert.equal(submit.success, true, JSON.stringify(submit));
    let result;
    for (let i = 0; i < 50; i++) {
      result = await (
        await fifth.get("/api/director/videoGeneration?id=" + submit.data.generationId)
      ).json();
      if (result.data.status !== "processing") break;
      await new Promise((resolve) => setTimeout(resolve, 200));
    }
    assert.equal(result.data.status, "success", JSON.stringify(result));
    assert.ok(result.data.videoUrl.endsWith("/result.mp4"));
    console.log("OK async video");
    await settings(true, true);
    for (const path of [
      "/director/drama",
      "/try-on/model-studio",
      "/viral-hero/hero-design",
      "/viral-design/fashion",
      "/director/assets",
      "/director/settings",
      "/profile",
    ]) {
      await page.goto(path);
      await page.locator("[data-slot=sidebar-inset]").first().waitFor();
      assert.ok(page.url().includes(path));
      const text = await page.locator("body").innerText();
      assert.doesNotMatch(text, /页面发生错误|未找到页面|Something went wrong/);
      console.log("OK page", path);
    }
  } else {
    await settings(true, true);
    const card = await create("Daily-A", "login", 20, 120);
    const first = await client("member");
    const member=await rewards("member");
    await member.getByText("+20",{exact:true}).waitFor();
    await button("立即签到",member).click();
    await wallet(member,20);
    await member.getByText("今日已签到",{exact:true}).waitFor();
    assert.equal(await button("立即签到",member).count(),0);
    await member.locator("header a[aria-label=积分明细]").click();
    await member.locator("article").filter({hasText:"Daily-A"}).getByText(/剩余积分.*20/).waitFor();
    assert.equal((await member.request.get(user+"ledger?user=1")).status(),403);
    console.log("OK mobile checkin, balance and ledger");
    assert.equal((await checkin(first, 20)).success, false);
    const entry = (await (await first.get("/api/points/history")).json()).data.history[0];
    assert.ok(Math.abs(entry.expires_at - Date.now() / 1000 - 7 * 86400) < 120);
    await click("编辑", card);
    await field("奖励积分").fill("50");
    await field("操作原因").fill("revision");
    await mutate("保存修改", "edit");
    const second=await rewards("second");
    await second.getByText("+50",{exact:true}).waitFor();
    await button("立即签到",second).click();
    await wallet(second,50);
    await member.reload();await wallet(member,20);
    await member.locator("article").filter({hasText:"Daily-A"}).getByText("+20",{exact:true}).waitFor();
    await click("编辑",card);
    await field("展示").uncheck();
    await field("操作原因").fill("hide");
    await mutate("保存修改","edit");
    await second.reload();
    await second.getByText(/暂无开放活动/).waitFor();
    await click("编辑",card);
    await field("展示").check();
    await field("操作原因").fill("show");
    await mutate("保存修改","edit");
    assert.equal(await balance(first), "20");
    await mutate("关闭", "disable", card);
    await second.reload();
    await second.getByText(/已关闭/).first().waitFor();
    const third = await client("third");
    assert.equal((await checkin(third, 0)).success, false);
    await create("Daily-B", "login", 5, 10);
    await checkin(third, 5);
    await settings(true, false);
    await second.reload();await second.getByText(/暂无开放活动/).waitFor();
    assert.equal((await checkin(await client("fourth"), 0)).success, false);
    await settings(false, true);
    await member.reload();await wallet(member,20);
    await member.locator("article").filter({hasText:"Daily-A"}).waitFor();
    const fifth = await client("fifth");
    assert.equal((await checkin(fifth, 0)).success, false);
    assert.equal(
      (await (await fifth.get("/api/director/videoGeneration/list")).json()).success,
      true,
    );
    assert.match(
      await (
        await fifth.post("/pg/images/generations", {
          data: { model: "gpt-image-1", prompt: "fixture" },
        })
      ).text(),
      /fixture-image/,
    );
    await settings(true, true);
    await click("活动管理");
    await button("开启", card).waitFor();
    await checkin(fifth, 5);
    const sixth=await rewards("sixth");
    await sixth.getByText("预算已耗尽",{exact:true}).first().waitFor();
    await checkin(await client("sixth"), 0);
    const expired=await rewards("eighth");
    await expired.locator("header a[aria-label=积分明细]").click();
    await expired.locator("article").getByText("-8",{exact:true}).waitFor();
    await expired.getByText(/已过期/).first().waitFor();
    const post=async(action,body)=>{
      const res=await (await page.request.post(admin+action,{headers,data:{...body,Reason:"fixture",RequestID:crypto.randomUUID()}})).json();
      assert.equal(res.success,true,JSON.stringify(res));return res.data;
    };
    const draft=await post("create",{Code:"Selected",Rule:{Name:"Selected",Kind:"targeted",Category:"login",Period:"once",Mode:"manual",Audience:"users",Users:[6],Zone:"Asia/Shanghai",Amount:12,Budget:12,Target:1,Visible:true,Enabled:true,Expiry:"permanent"}});
    await post("publish",{ID:draft.ID,Revision:draft.Revision});
    const fourth=await rewards("fourth");
    const offer=fourth.locator("article").filter({hasText:"Selected"});
    await button("立即参与",offer).click();
    await offer.getByText("1 / 1",{exact:true}).waitFor();
    await button("领取积分",offer).click();
    await wallet(fourth,12);
    await fourth.locator("main nav").getByText("奖励动态").click();
    await fourth.locator("article").filter({hasText:"Selected"}).getByText(/已发放/).waitFor();
    await sixth.reload();await sixth.getByText("预算已耗尽",{exact:true}).first().waitFor();
    assert.equal(await sixth.getByText("Selected").count(),0);
    console.log("OK targeted manual claim, budget, expiry, visibility");
    assert.equal((await first.get(admin + "activities")).status(), 403);
    const ops = await client("ops");
    assert.equal(
      (
        await ops.post("/api/operation/points/3/grant", {
          data: { amount: "10", request_key: "denied", confirm: true, reason: "fixture" },
        })
      ).status(),
      403,
    );
    await click("积分管理");
    await field("本地用户ID").fill("3");
    await page.getByText("可用积分", { exact: true }).waitFor();
    await page.getByText("累计获得", { exact: true }).waitFor();
    await click("操作日志");
    await page.locator("tbody tr").first().waitFor();
    console.log("OK switches, budget, audit, access");
    const ordinary = await isolatedPage({ baseURL });
    await ordinary.goto("/sign-in?redirect=%2Foperation");
    await ordinary.locator("[name=username]").fill("member");
    await ordinary.locator("[name=password]").fill("fixture");
    await ordinary.locator("form button[type=submit]").click();
    await ordinary.waitForURL("**/errors/forbidden", { timeout: 8000 });
    console.log("OK ordinary redirect");
  }
} catch (error) {
  console.error(page.url(), (await page.locator("body").innerText()).slice(0, 1100));
  throw error;
} finally {
  await Promise.all(clients.map((c) => c.dispose()));
  await browser.close();
}
