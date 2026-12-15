import assert from "node:assert/strict";

// Only run with TestOperationHTTP and the separate loopback platform fixture.
export async function billingSuite({
  page,
  client,
  click,
  create,
  settings,
  button,
  isolatedPage,
  baseURL,
  headers,
}) {
  const root = "/api/operation/billing/";
  const key = "fixture-platform-only";
  const restart = !!process.env.YH_RESTART;
  const form = page.locator("form").filter({ has: button("保存配置") });
  const input = (name) => form.locator('[name="' + name + '"]');
  async function save(route, values) {
    for (const [name, v] of Object.entries({ ...values, Reason: "fixture" })) {
      const el = input(name);
      if (typeof v === "boolean") await el.setChecked(v);
      else if ((await el.evaluate((x) => x.tagName)) === "SELECT") await el.selectOption(String(v));
      else await el.fill(String(v));
    }
    const [res] = await Promise.all([
      page.waitForResponse((r) => r.url().endsWith(root + route)),
      button("保存配置", form).click(),
    ]);
    const data = await res.json();
    assert.equal(data.success, true, JSON.stringify(data));
    assert.ok(!JSON.stringify(data).includes(key));
    await page.getByText("已保存", { exact: true }).first().waitFor();
    await input("Reason").evaluate((el) => el.value);
    console.log("OK save", route);
  }
  async function get(p, path) {
    const res = await p.get(path);
    const data = await res.json();
    assert.ok(!JSON.stringify(data).includes(key));
    assert.ok(data.success, JSON.stringify(data));
    return data.data;
  }
  if (!restart) {
    await click("模型服务管理");
    await save("service", {
      Code: "demo",
      Name: "Platform",
      Account: "fixture",
      BaseURL: "http://127.0.0.1:38763",
      Key: key,
      Models: "pic,clip",
      DailyCost: 1000,
      Jobs: 5,
      Status: "on",
    });
    await click("验证连接");
    await page.getByText(/已验证模型.*pic/).waitFor();
    await click("模型价格管理");
    await save("price", {
      Code: "picture",
      Service: "demo",
      Model: "pic",
      Capability: "image",
      Spec: "1024x1024",
      Unit: "image",
      Price: 20,
      Maximum: 1,
      Cost: 2,
      DailyCost: 500,
      Jobs: 3,
      Status: "on",
    });
    await page.locator("article").filter({ hasText: "picture" }).waitFor();
    await save("price", {
      Code: "video",
      Service: "demo",
      Model: "clip",
      Capability: "video",
      Spec: "720p",
      Unit: "second",
      Price: 50,
      Maximum: 5,
      Cost: 3,
      DailyCost: 500,
      Jobs: 3,
      Status: "on",
    });
    await click("消费风控");
    await save("policy", {
      Enabled: true,
      Legacy: true,
      Director: true,
      Image: true,
      Video: true,
      Default: "points",
      Users: "3",
      DailyCost: 1000,
      DailyPoints: 3000,
      MaxPoints: 300,
      UserPoints: 1000,
      UserJobs: 5,
    });
    await settings(true, true);
    await create("billing-sign", "login", 300, 900);
  }
  const p = await isolatedPage({ baseURL, viewport: { width: 1440, height: 900 } });
  p.setDefaultTimeout(14000);
  p.on("dialog", async (d) => {
    assert.match(d.message(), /预计消费积分/);
    await d.accept();
  });
  await p.goto("/sign-in?redirect=%2Frewards");
  await p.locator("[name=username]").fill("member");
  await p.locator("[name=password]").fill("fixture");
  await p.locator("form button[type=submit]").click();
  await p.waitForURL("**/rewards");
  const orders = async () => (await get(p.request, "/api/billing/orders")).Rows;
  const wallet = async () => get(p.request, "/api/operation/user/wallet");
  async function expectState(status) {
    for (let i = 0; i < 70; i++) {
      const rows = await orders();
      if (rows[0]?.Status === status) return rows[0];
      await new Promise((r) => setTimeout(r, 200));
    }
    assert.fail(JSON.stringify(await orders()));
  }
  if (restart) {
    const video = await expectState("settled");
    assert.equal(video.Settled, 250);
    assert.equal((await wallet()).Frozen, "20");
    assert.equal((await wallet()).Balance, "10");
    assert.equal(await (await p.request.get("http://127.0.0.1:38763/calls")).text(), "0");
    await p.goto("/rewards?tab=orders");
    await p.getByText(/clip · 720p/).waitFor();
    await click("消费订单管理");
    await page
      .getByText(/clip.*已结算/)
      .first()
      .waitFor();
    await click("模型成本统计");
    await page.getByText("clip", { exact: true }).first().waitFor();
    console.log("OK resumed with previous credential, historical price, no resubmit");
    return;
  }
  await button("立即签到", p).click();
  await p.locator("header a[aria-label=积分明细]").getByText("300", { exact: true }).waitFor();
  await p.goto("/director/drama");
  const choose = p.locator("select[aria-label=计价模型]");
  async function generate(code, prompt, n) {
    await choose.selectOption(code);
    await p.locator("[name=Quantity]").fill(String(n));
    await p.locator("[name=Prompt]").fill(prompt);
    const [req, res] = await Promise.all([
      p.waitForRequest((r) => r.url().endsWith("/billing/submit")),
      p.waitForResponse((r) => r.url().endsWith("/billing/submit")),
      button("获取报价", p).click(),
    ]);
    const result = await res.json();
    assert.ok(result.success, JSON.stringify(result));
    return req.postDataJSON();
  }
  const buy = await generate("picture", "success", 1);
  const image = await expectState("settled");
  assert.equal(image.Settled, 20);
  assert.equal((await wallet()).Balance, "280");
  assert.equal(
    (await get(p.request, "/api/operation/user/ledger?action=settle")).Rows[0].Quantity,
    "20",
  );
  const replay = await (await p.request.post("/api/billing/submit", { headers, data: buy })).json();
  assert.equal(replay.data.ID, image.ID);
  await generate("picture", "fail", 1);
  assert.equal((await expectState("refunded")).Returned, 20);
  await generate("picture", "timeout", 1);
  await expectState("unknown");
  assert.equal((await wallet()).Balance, "260");
  await generate("video", "restart", 5);
  await expectState("generating");
  const frozen = await wallet();
  assert.equal(frozen.Frozen, "270");
  assert.equal(frozen.Balance, "10");
  const denied = await (
    await p.request.post("/api/billing/quote", { headers, data: { ...buy, RequestID: "new" } })
  ).json();
  assert.equal(denied.success, false);
  assert.equal(await (await p.request.get("http://127.0.0.1:38763/calls")).text(), "4");
  assert.equal((await p.request.get(root + "services")).status(), 403);
  assert.equal((await p.request.get("/api/billing/orders?user=1")).status(), 403);
  const legacy = await p.request.post("/pg/images/generations", {
    data: { model: "gpt-image-1", prompt: "legacy" },
  });
  assert.match(await legacy.text(), /fixture-image/);
  assert.equal((await wallet()).Balance, "10");
  await click("模型价格管理");
  await button("编辑", page.locator("article").filter({ hasText: "picture" }).first()).click();
  await save("price", { Price: 40 });
  await page.locator("article").filter({ hasText: "picture" }).filter({ hasText: "v2" }).waitFor();
  await button("编辑", page.locator("article").filter({ hasText: "video" }).first()).click();
  await save("price", { Status: "off" });
  assert.equal(
    (await get(p.request, "/api/billing/catalog")).Offers.some((x) => x.Model === "clip"),
    false,
  );
  assert.equal((await orders()).find((x) => x.ID === image.ID).Price, 20);
  await click("模型服务管理");
  await click("编辑");
  await save("service", { Key: key + "-new", Status: "off" });
  await get(page.request, root + "services");
  await get(page.request, "/api/operation/admin/audit");
  await click("消费风控");
  await save("policy", { Enabled: false });
  assert.deepEqual((await get(p.request, "/api/billing/catalog")).Offers, []);
  console.log(
    "OK 300 grant / 20 image / failed / 504 held / 250 video frozen / disabled / key rotation",
  );
}
