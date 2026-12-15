import assert from "node:assert/strict";

// Only target the loopback TestOperationHTTP fixture.
export async function growthSuite({ page, isolatedPage, baseURL, headers, button, click }) {
  const admin = "/api/operation/admin/";
  const user = "/api/operation/user/";
  async function get(p, path) {
    const r = await (await p.request.get(path)).json();
    assert.ok(r.success, r.message);
    return r.data;
  }
  async function post(action, body) {
    const r = await (
      await page.request.post(admin + action, {
        headers,
        data: { ...body, Confirm: true, Reason: "fixture", RequestID: crypto.randomUUID() },
      })
    ).json();
    assert.ok(r.success, action + " " + r.message);
    return r.data;
  }
  if (process.env.YH_RESTART) {
    await click("用户增长统计");
    await page.getByText("累计邀请人数", { exact: true }).waitFor();
    const s = await get(page, admin + "growth");
    assert.equal(s.Valid, 1);
    assert.equal(s.Paid, 17);
    assert.equal(s.Used, 1);
    assert.equal(s.Recipients, 1);
    console.log("OK persisted growth and verified amounts");
    return;
  }
  const cfg = await get(page, admin + "settings");
  await post("settings", {
    Revision: cfg.Revision,
    Settings: {
      ...cfg.Settings.Data,
      Categories: ["invite", "redeem", "benefit"],
      Budget: 1000,
      Enabled: true,
    },
  });
  async function publish(Kind, Category, extra) {
    const a = await post("create", {
      Code: Kind,
      Rule: {
        Name: Kind,
        Category,
        Kind,
        Zone: "Asia/Shanghai",
        Amount: 10,
        Mode: "auto",
        Target: 1,
        Period: "cumulative",
        Repeat: true,
        UserTotal: 100,
        Budget: 300,
        Audience: "all",
        Visible: true,
        Enabled: true,
        Expiry: "permanent",
        ...extra,
      },
    });
    return post("publish", { ID: a.ID, Revision: a.Revision });
  }
  await publish("invitation", "invite", {
    Trigger: "login",
    InviteDaily: 4,
    InviteTotal: 5,
    FriendPoints: 4,
    BindDays: 2,
    Tiers: "1:3",
  });
  const v = await publish("voucher", "redeem", {
    End: Math.floor(Date.now() / 1000) + 3600,
    CodeUses: 1,
    Total: 1,
  });
  const b = await publish("bulk", "benefit", {
    Audience: "users",
    Users: [4],
    Period: "once",
    Repeat: false,
  });
  // The fixture published the activities outside React Query's cache.
  await page.reload();
  await click("兑换码管理");
  await page.getByLabel("筛选活动", { exact: true }).selectOption(v.ID);
  await page.getByLabel("生成数量", { exact: true }).fill("1");
  const [download] = await Promise.all([
    page.waitForEvent("download"),
    click("生成并一次性下载"),
  ]);
  assert.equal(download.suggestedFilename(), "codes-" + v.ID + ".txt");
  const parts = [];
  for await (const chunk of await download.createReadStream()) parts.push(chunk);
  const code = Buffer.concat(parts).toString("utf8").trim();
  await download.delete();
  assert.ok(/^[a-f0-9]{32}$/.test(code), "Expected one complete voucher");
  await page.getByText(code.slice(-6), { exact: true }).waitFor();
  const preview = await post("growth/preview", { ID: b.ID, Revision: b.Revision });
  assert.deepEqual(preview.Users, [4]);
  await post("growth/queue", { ID: b.ID, Revision: b.Revision, Snapshot: preview.Snapshot });
  const token = (await get(page, user + "growth")).Offers[0].Code;
  const p = await isolatedPage({ baseURL, viewport: { width: 390, height: 844 } });
  p.setDefaultTimeout(12000);
  p.on("dialog", (d) => d.accept());
  await p.goto("/sign-in?redirect=%2Frewards&invite=" + token);
  await p.locator("[name=username]").fill("member");
  await p.locator("[name=password]").fill("fixture");
  await p.locator("form button[type=submit]").click();
  await p.waitForURL("**/rewards");
  assert.equal(await p.getByLabel("邀请码", { exact: true }).inputValue(), token);
  async function press(name, path) {
    const [res] = await Promise.all([
      p.waitForResponse((r) => r.url().endsWith(user + path)),
      button(name, p).click(),
    ]);
    const r = await res.json();
    assert.ok(r.success, r.message);
  }
  await press("绑定邀请", "bind");
  await p.getByLabel("兑换码", { exact: true }).fill(code);
  await press("确认兑换", "redeem");
  await p
    .getByText("***" + code.slice(-6), { exact: false })
    .first()
    .waitFor();
  assert.equal((await p.request.get(admin + "vouchers")).status(), 403);
  for (let i = 0; i < 40; i++) {
    const s = await get(page, admin + "growth");
    if (s.Paid === 17 && s.Recipients === 1) break;
    await new Promise((resolve) => setTimeout(resolve, 200));
  }
  assert.equal((await get(p, "/api/points")).balance, "14");
  await click("邀请管理");
  await page.getByText("valid", { exact: true }).first().waitFor();
  await click("兑换码管理");
  await page.getByLabel("筛选活动", { exact: true }).selectOption(v.ID);
  await page.getByPlaceholder("状态", { exact: true }).fill("enabled");
  const [filtered] = await Promise.all([
    page.waitForResponse((res) => {
      const url = new URL(res.url());
      return url.pathname === admin + "vouchers" &&
        url.searchParams.get("activity") === v.ID && url.searchParams.get("status") === "enabled";
    }),
    click("搜索", page.locator("form").filter({has: page.getByPlaceholder("状态", { exact: true })})),
  ]);
  const result = await filtered.json();
  assert.equal(result.success, true);
  assert.equal(result.data.Total, 1);
  assert.equal(result.data.Rows[0].Used, 1);
  assert.equal(result.data.Rows[0].Hint, code.slice(-6));
  assert.ok(!JSON.stringify(result).includes(code));
  await page.getByText(code.slice(-6), { exact: true }).waitFor();
  assert.ok(!(await page.locator("body").innerText()).includes(code));
  await click("批量福利管理");
  await page.getByText("paid", { exact: true }).first().waitFor();
  const root = "/api/operation/billing/";
  async function configure(name, body) {
    const result = await (
      await page.request.post(root + name, {
        headers,
        data: { Confirm: true, Reason: "fixture", RequestID: crypto.randomUUID(), ...body },
      })
    ).json();
    assert.ok(result.success, result.message);
  }
  await configure("service", {
    Service: {
      Code: "studio",
      Name: "studio",
      BaseURL: "http://127.0.0.1:38763",
      Account: "fixture",
      Models: { Data: ["pic"] },
      DailyCost: 500,
      Jobs: 2,
      Status: "on",
    },
    Key: "fixture-platform-only",
  });
  await configure("price", {
    Price: {
      Code: "wear",
      Service: "studio",
      Model: "pic",
      Business: "workbench",
      Capability: "image",
      Spec: "2048x2048",
      Unit: "image",
      Price: 10,
      Cost: 1,
      DailyCost: 100,
      Jobs: 2,
      Maximum: 1,
      Status: "on",
    },
  });
  await configure("policy", {
    Revision: 1,
    Policy: {
      Default: "legacy",
      Legacy: true,
      Enabled: true,
      Workbench: true,
      Image: true,
      DailyCost: 100,
      DailyPoints: 100,
      UserPoints: 100,
      MaxPoints: 50,
      UserJobs: 2,
    },
  });
  const input = {
    Business: "workbench",
    Code: "wear",
    Quantity: 1,
    Size: "2048x2048",
    RequestID: "wear",
    Prompt: "workbench",
    Images: [
      "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=",
    ],
  };
  const quote = await (await p.request.post("/api/billing/quote", { headers, data: input })).json();
  assert.equal(quote.data.Points, 10);
  const submit = await (
    await p.request.post("/api/billing/submit", {
      headers,
      data: { ...input, Quote: quote.data.Quote },
    })
  ).json();
  assert.ok(submit.success, submit.message);
  await p.goto("/rewards?tab=orders");
  await p.getByText("已结算", { exact: true }).first().waitFor();
  assert.equal((await get(p, "/api/points")).balance, "4");
  console.log("OK workbench 2K reference image settled");
  console.log("OK first login invite / tier / redeem / bulk / role / masked history");
}
