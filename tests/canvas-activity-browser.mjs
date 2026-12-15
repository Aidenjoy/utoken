import assert from "node:assert/strict";

// Seed only the loopback fixture. Manual claims keep the canvas billing balance unchanged.
export async function setupCanvasActivities({ page, headers, userID }) {
  const admin = "/api/operation/admin/";
  const user = "/api/operation/user/";
  const button = (name, scope = page) => scope.getByRole("button", { name, exact: true });
  const field = (name) => page.getByLabel(name, { exact: true });
  const activities = new Map();
  assert.equal(new URL(page.url()).hostname, "127.0.0.1");
  await page.goto("/operation");

  async function save(action, name, scope = page) {
    const [response] = await Promise.all([
      page.waitForResponse((r) => r.url().endsWith(admin + action) && r.request().method() === "POST"),
      button(name, scope).click(),
    ]);
    const body = await response.json();
    assert.equal(body.success, true, action + " " + body.message);
    return body.data;
  }
  async function read(p, path) {
    const body = await (await p.request.get(path)).json();
    assert.equal(body.success, true, body.message);
    return body.data;
  }

  await button("系统设置").click();
  await field("开启").check();
  await field("智能画布").check();
  await field("总积分预算").fill("1000");
  await save("settings", "保存修改");
  await page.getByText("已保存", { exact: true }).first().waitFor();

  async function create(kind) {
    const client = kind.startsWith("client_");
    const code = "verify_" + kind;
    await button("创建活动").click();
    await field("活动类型").selectOption(kind);
    await field("活动名称").fill(code);
    await field("活动编码").fill(code);
    await field("参与范围").selectOption("users");
    await field("指定本地用户ID").fill(String(userID));
    await field("奖励积分").fill("1");
    await field("每人累计积分上限").fill("2");
    await field("总积分预算").fill("5");
    if (kind !== "canvas_streak") await field("每人每日次数").fill("1");
    await field("领取方式").selectOption("manual");
    await field("允许同类叠加").check();
    if (kind === "canvas_model") await field("指定模型名").fill("pic");
    if (kind === "canvas_daily" || kind === "canvas_total") await field("目标次数").fill("2");
    if (kind === "canvas_total") await field("允许重复参与").uncheck();
    if (kind === "canvas_streak") await page.getByLabel(/^中间阶梯/).fill("1:1");
    if (kind === "client_invite") {
      await field("首登后邀请有效天数").fill("7");
      await field("每日邀请人数").fill("2");
      await field("累计邀请人数").fill("4");
      await field("好友奖励积分").fill("1");
    }
    if (!client) {
      await field("展示").check();
      await field("开启").check();
    }
    await field("操作原因").fill("fixture");
    const saved = await save("create", "保存草稿");
    const card = page.locator("article").filter({ hasText: code });
    await card.waitFor();
    if (client) {
      assert.equal(saved.Rule.Data.Enabled, false);
      assert.equal(await button("发布", card).count(), 0);
      for (const action of ["publish", "enable", "submit"]) {
        const response = await page.request.post(admin + action, {
          headers,
          data: { ID: saved.ID, Revision: saved.Revision, RequestID: crypto.randomUUID(), Reason: "fixture" },
        });
        assert.equal((await response.json()).success, false, action);
      }
      return;
    }
    const published = await save("publish", "发布", card);
    assert.equal(published.Status, "published");
    activities.set(kind, saved.ID);
    await button("暂停", card).waitFor();
  }

  await button("客户端推广").click();
  for (const kind of ["client_first", "client_streak", "client_invite"]) await create(kind);
  await button("画布活动").click();
  for (const kind of ["canvas_first", "workflow_first", "canvas_daily", "canvas_streak", "canvas_total", "canvas_model"]) {
    await create(kind);
  }
  console.log("OK canvas campaigns published and unverified client drafts blocked");

  // The caller runs a single-node success and several mixed/successful workflows before verification.
  return async function verify(p) {
    let benefits;
    for (let i = 0; i < 60; i++) {
      benefits = await read(p, user + "benefits");
      if (benefits.filter((b) => b.Rule.Category === "canvas" && b.Last?.Status === "claim").length === 6) break;
      await new Promise((resolve) => setTimeout(resolve, 250));
    }
    assert.equal(benefits.some((b) => b.Rule.Category === "client"), false);
    for (const [kind, id] of activities) {
      const offer = benefits.find((b) => b.ID === id);
      assert.equal(offer?.Last?.Status, "claim", JSON.stringify({kind, offer}));
      assert.equal(offer.Last.Amount, 1);
      if (kind === "canvas_streak") assert.equal(offer.Streak, 1);
      const rewards = await read(page, admin + "rewards?activity=" + id);
      assert.equal(rewards.Total, 1, kind);
      assert.equal(rewards.Rows[0].ID, offer.Last.ID);
      assert.equal(rewards.Rows[0].UserID, Number(userID));
    }
    assert.equal((await read(page, admin + "growth")).CanvasPaid, 0);
    await p.goto("/rewards");
    await p.getByRole("heading", { name: "画布创作任务", exact: true }).waitFor();
    for (const kind of activities.keys()) {
      const card = p.locator("article").filter({ hasText: "verify_" + kind });
      await button("领取积分", card).waitFor();
    }
    const streak = p.locator("article").filter({ hasText: "verify_canvas_streak" });
    assert.equal(await streak.getByRole("link", { name: /打开画布/ }).getAttribute("href"), "/canvas");
    console.log("OK six canvas claims, deduplicated progress, restricted audience and welfare center");
  };
}
