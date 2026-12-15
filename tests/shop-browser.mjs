import assert from "node:assert/strict";

// Only TestOperationHTTP exposes the signed replay and virtual member clock.
export async function shopSuite({ page, p, button, click, headers, baseURL }) {
  assert.equal(baseURL, "http://127.0.0.1:38762");
  const admin = "/api/operation/shop/";
  const user = "/api/shop/";
  async function data(response) {
    const body = await response.json();
    assert.equal(body.success, true, JSON.stringify(body));
    return body.data;
  }
  async function get(path, who = p) {
    return data(await who.request.get(path));
  }
  async function act(who, scope, name, op) {
    const path = (who === page ? admin : user) + op;
    const [res] = await Promise.all([
      who.waitForResponse((r) => r.url().endsWith(path) && r.request().method() === "POST"),
      click(name, scope),
    ]);
    return data(res);
  }
  async function fill(fields, submit, op) {
    const form = page.locator("form").filter({ has: button(submit) });
    for (const [name, value] of Object.entries({ ...fields, Reason: "fixture" })) {
      const field = form.locator('[name="' + name + '"]');
      if (typeof value === "boolean") await field.setChecked(value);
      else if (await field.evaluate((el) => el.tagName === "SELECT"))
        await field.selectOption(String(value));
      else await field.fill(String(value));
    }
    await act(page, form, submit, op);
  }
  async function create(member) {
    await click(member ? "会员套餐" : "充值商品");
    await click("新建商品");
    const code = member ? "weekly-plan" : "starter-pack";
    const terms = member
      ? {
          Level: "Silver",
          Cycle: "days",
          Days: 30,
          Grant: "days",
          Interval: 7,
          Rate: 5000,
          Jobs: 2,
        }
      : { Bonus: 20, BonusDays: 7 };
    await fill(
      {
        Code: code,
        Name: code,
        Price: member ? 2500 : 999,
        Points: member ? 30 : 100,
        Visible: true,
        ...terms,
      },
      "保存商品草稿",
      "save",
    );
    const card = page.locator("article").filter({ hasText: code });
    await act(page, card, "上架商品", "on");
    await button("下架", card).waitFor();
    await click("版本历史", card);
    await card.locator("summary").filter({ hasText: "v1" }).waitFor();
    console.log("OK listed", code);
  }
  async function purchase(member) {
    await p.goto("/rewards?tab=" + (member ? "membership" : "recharge"));
    const order = await act(p, p, "创建订单", "buy");
    assert.equal(order.Amount, member ? 2500 : 999);
    assert.equal(order.Status, "pending");
    await p.waitForURL("**/rewards?tab=payments");
    const card = p.locator("article").filter({ hasText: order.ID });
    await act(p, card, "模拟支付", "pay");
    await card.getByText("已发放", { exact: true }).waitFor();
    return order;
  }
  const balance = async () => Number((await get("/api/operation/user/wallet")).Balance);
  const batches = async () => (await get("/api/operation/user/ledger?batches=1")).Rows;
  const orders = async () => (await get(user + "orders")).Rows;
  const grants = async () => (await get(user + "grants")).Rows;
  async function render(expected) {
    await p.goto("/director/drama");
    await p.locator("select[aria-label=计价模型]").selectOption("picture");
    await p.locator("[name=Quantity]").fill("1");
    await p.locator("[name=Prompt]").fill("success");
    const [quote, res] = await Promise.all([
      p.waitForResponse((r) => r.url().endsWith("/billing/quote")),
      p.waitForResponse((r) => r.url().endsWith("/billing/submit")),
      click("获取报价", p),
    ]);
    const q = await data(quote);
    assert.equal(q.Points, expected);
    if (expected === 10) assert.equal(q.Original, 20);
    const order = await data(res);
    for (let i = 0; i < 60; i++) {
      const rows = (await get("/api/billing/orders")).Rows;
      const placed = rows.find((x) => x.ID === order.ID);
      if (placed?.Status === "settled") {
        assert.equal(placed.Settled, expected);
        return;
      }
      await new Promise((r) => setTimeout(r, 200));
    }
    assert.fail("No settled mock image");
  }
  assert.equal((await get(admin + "settings", page)).Sandbox, true);
  assert.equal((await p.request.get(admin + "orders")).status(), 403);
  if (process.env.YH_RESTART) {
    const rows = await orders();
    assert.equal(rows.filter((x) => x.Status === "done").length, 2);
    assert.equal(rows.filter((x) => x.Status === "refunded").length, 1);
    assert.equal(await balance(), 120);
    assert.equal((await grants()).length, 1);
    const member = (await get(user + "members")).Rows[0];
    assert.equal(member.Level, "Silver");
    await p.goto("/rewards?tab=membership");
    await p.getByText("会员生效中", { exact: true }).waitFor();
    const step = async (action) =>
      data(
        await page.request.post("/fixture/member?step=" + action + "&user=" + member.UserID, {
          headers,
        }),
      );
    await step("grant");
    assert.equal((await grants()).length, 2);
    assert.equal(await balance(), 150);
    await step("expire");
    await p.reload();
    await p.getByText("会员已到期", { exact: true }).waitFor();
    console.log("OK persisted payments and membership, periodic grant, expiry");
    return;
  }
  await click("支付渠道");
  await fill(
    {
      Visible: true,
      Channel: true,
      Recharge: true,
      Membership: true,
      recharge: true,
      member: true,
      Timeout: 15,
    },
    "保存销售设置",
    "policy",
  );
  await create(false);
  const starter = await purchase(false);
  assert.equal(await balance(), 120);
  const assets = (await batches()).filter((x) => x.OrderID === starter.ID);
  assert.deepEqual(assets.map((x) => [x.Source, x.Quantity]).sort(), [
    ["bonus", "20"],
    ["purchase", "100"],
  ]);
  const invalid=await page.request.post("/fixture/replay?tampered=1&order=" + starter.ID, { headers });
  assert.equal(invalid.status(),400);
  await data(await page.request.post("/fixture/replay?order=" + starter.ID, { headers }));
  assert.equal(await balance(), 120);
  await render(20);
  assert.equal(await balance(), 100);
  await create(true);
  await purchase(true);
  assert.equal(await balance(), 130);
  await p.goto("/rewards?tab=membership");
  await p.getByText("会员生效中", { exact: true }).waitFor();
  await click("会员积分发放记录", p);
  await p.getByText(/\+30/).first().waitFor();
  assert.equal((await grants())[0].Amount, 30);
  await render(10);
  assert.equal(await balance(), 120);
  const fresh = await purchase(false);
  assert.equal(await balance(), 240);
  await act(p, p.locator("article").filter({ hasText: fresh.ID }), "申请全额退款", "refund");
  await click("支付订单");
  await click("退款记录");
  await act(page, page.locator("article").filter({ hasText: fresh.ID }), "批准退款", "approve");
  await page.getByText("已退款", { exact: true }).first().waitFor();
  assert.equal(await balance(), 120);
  assert.equal((await orders()).find((x) => x.ID === fresh.ID).Status, "refunded");
  await click("充值商品");
  const off = await act(
    page,
    page.locator("article").filter({ hasText: "starter-pack" }),
    "下架",
    "off",
  );
  assert.equal(off.Status, "off");
  assert.equal(off.ID, (await orders()).find((x) => x.ID === starter.ID).ProductID);
  const denied = await p.request.post(user + "buy", {
    headers,
    data: {
      ID: off.ID,
      Revision: off.Revision,
      RequestID: "after-unlist",
      Reason: "fixture",
      Confirm: true,
    },
  });
  assert.equal((await denied.json()).success, false);
  assert.equal((await get(user + "products?kind=recharge")).Total, 0);
  await click("财务统计");
  await page.getByText("净收款", { exact: true }).waitFor();
  assert.equal((await get(admin + "finance", page)).Net, "3499");
  await page.getByText("¥34.99", { exact: true }).first().waitFor();
  console.log(
    "OK mock payments, replay, top-up/bonus, image, member discount, refund, unlist, finance",
  );
}
