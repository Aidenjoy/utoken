// Invoked by the isolated TestOperationHTTP browser fixture, never a deployed service.
import assert from "node:assert/strict";

export async function socialSuite({
  page,
  p,
  other,
  baseURL,
  headers,
  click,
  workID,
  secondWorkID,
  qualification,
  restart,
}) {
  assert.equal(baseURL, "http://127.0.0.1:38762");
  const user = "/api/community/",
    admin = "/api/operation/community/";
  const ticket = "fixture report from 3";
  async function read(client, path, ok = true) {
    const result = await (await client.request.get(path)).json();
    assert.equal(result.success, ok, `${path} ${result.message}`);
    return result.data;
  }
  async function write(client, path, data, ok = true) {
    const result = await (
      await client.request.post(path, {
        headers,
        data: { RequestID: crypto.randomUUID(), ...data },
      })
    ).json();
    assert.equal(result.success, ok, `${path} ${result.message}`);
    return result.data;
  }
  async function via(client, path, trigger) {
    const [response] = await Promise.all([
      client.waitForResponse((r) => r.url().endsWith(path) && r.request().method() === "POST"),
      trigger(),
    ]);
    const result = await response.json();
    assert.equal(result.success, true, `${path} ${result.message}`);
    return { data: result.data, body: response.request().postDataJSON() };
  }
  const seeReport = async () => {
    const cases = (await read(p, `${user}cases`)).Rows.filter((c) => c.Body === ticket);
    assert.equal(cases.length, 1);
    assert.equal(cases[0].Status, "resolved");
    assert.equal(cases[0].Reason, "fixture review");
    assert.equal(
      (await read(other, `${user}cases`)).Rows.some((c) => c.Body === ticket),
      false,
    );
  };
  if (restart) {
    await seeReport();
    process.stdout.write("OK persisted report, decision and ownership after restart\n");
    return;
  }
  assert.equal((await p.request.get(`${admin}stats`)).status(), 403);
  const policy = (await read(p, `${user}config`)).Policy;
  assert.equal(policy.Review, "pre");
  assert.equal(policy.Exempt?.length ?? 0, 0);
  const ref = (row) => ({ ID: row.ID, Revision: row.Revision });
  const moderate = (resource, row, Action) =>
    write(page, admin + resource, { ...ref(row), Action, Confirm: true, Reason: "fixture review" });
  const decide = async (name, card, action) => {
    await click(name, card);
    const modal = page.getByRole("dialog");
    await modal.getByLabel(/(操作|处理)原因/).fill("fixture review");
    await via(page, admin + action, () => click("确认", modal));
    await modal.waitFor({ state: "hidden" });
  };
  const title = "Fixture public snapshot";
  await p.goto("/community?publish=1");
  await p.locator('button:has(img[src^="/api/community/source?"])').first().click();
  await p.locator("[name=Title]").fill(title);
  await p.locator("[name=Category]").selectOption("插画");
  await click("测试", p);
  const { data: draft } = await via(p, `${user}save`, () => click("保存草稿", p));
  assert.equal(draft.Status, "draft");
  assert.equal(draft.Prompt, "");
  assert.deepEqual(draft.Tags, ["测试"]);
  assert.ok(![String(workID), String(secondWorkID)].includes(draft.ID));
  await read(other, `${user}work?id=${draft.ID}`, false);
  const media = `${user}media/${draft.ID}`;
  assert.equal((await other.request.get(media)).status(), 404);
  const own = p.locator("article").filter({ hasText: title });
  await click("提交发布", own);
  const modal = p.getByRole("dialog");
  await modal.getByRole("checkbox").check();
  const { data: pending } = await via(p, `${user}submit`, () => click("确认", modal));
  assert.equal(pending.Status, "pending");
  await read(other, `${user}work?id=${draft.ID}`, false);
  await page.goto("/operation");
  await click("作品管理");
  const card = page.locator("article").filter({ hasText: title });
  await decide("审核通过", card, "work");
  const published = await read(other, `${user}work?id=${draft.ID}`);
  assert.equal(published.Status, "published");
  assert.ok(published.Reviewed);
  for (const key of ["SourceID", "Source", "URL", "ResultIndex"]) {
    assert.equal(key in published, false);
  }
  assert.equal((await other.request.get(media)).status(), 200);
  await qualification("creator_total");
  await moderate("work", published, "remove");
  await read(other, `${user}work?id=${draft.ID}`, false);
  assert.equal((await other.request.get(media)).status(), 404);
  await moderate("work", await read(p, `${user}work?id=${draft.ID}`), "restore");
  assert.equal((await read(other, `${user}work?id=${draft.ID}`)).Status, "published");
  await p.reload();
  await click("撤回作品", own);
  assert.equal(
    (await via(p, `${user}withdraw`, () => click("确认", modal))).data.Status,
    "withdrawn",
  );
  assert.equal((await other.request.get(media)).status(), 404);
  await modal.waitFor({ state: "hidden" });
  await own.getByText("已撤回", { exact: true }).waitFor();
  await click("删除作品", own);
  assert.equal((await via(p, `${user}delete`, () => click("确认", modal))).data.Status, "deleted");
  await read(p, `${user}work?id=${draft.ID}`, false);
  process.stdout.write(
    "OK mobile draft, publication confirmation, review, takedown, restore, withdrawal and deletion\n",
  );

  const target = String(secondWorkID),
    work = `${user}work?id=${target}`;
  const detail = `/community?work=w${target}`;
  const original = await read(p, work);
  assert.equal(original.UserID, 4);
  await p.goto(detail);
  await p.getByRole("heading", { name: original.Title, exact: true }).waitFor();
  assert.equal(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
  for (const [action, label, field, active] of [
    ["like", /^点赞 ·/, "Likes", "Liked"],
    ["savepoint", /^收藏 ·/, "Saves", "Saved"],
  ]) {
    const { body } = await via(p, user + action, () =>
      p.getByRole("button", { name: label }).click(),
    );
    assert.equal(body.Active, true);
    await Promise.all([
      write(p, user + action, body),
      write(p, user + action, { ID: target, Active: true }),
    ]);
    const row = await read(p, work);
    assert.equal(row[active], true);
    assert.equal(row[field], original[field] + 1);
  }
  await p.getByLabel("评论内容").fill("fixture root comment");
  const { body: posted } = await via(p, `${user}comment`, () => click("发表评论", p));
  await write(p, `${user}comment`, posted);
  await write(p, `${user}comment`, { ...posted, Body: "changed" }, false);
  const mine = async (client, text) => {
    const rows = (await read(client, `${user}comments?mine=1`)).Rows.filter(
      (row) => row.Body === text,
    );
    assert.equal(rows.length, 1);
    assert.equal(rows[0].Status, "pending");
    return rows[0];
  };
  const root = await mine(p, posted.Body);
  const publicComments = async () => (await read(other, `${user}comments?work=${target}`)).Rows;
  assert.equal(
    (await publicComments()).some((c) => c.ID === root.ID),
    false,
  );
  await moderate("comment", root, "approve");
  await other.goto(detail);
  await click("回复", other.locator("article").filter({ hasText: posted.Body }));
  await other.getByLabel("评论内容").fill("fixture response");
  const { body: replyBody } = await via(other, `${user}comment`, () => click("发送回复", other));
  assert.equal(replyBody.ParentID, root.ID);
  const reply = await mine(other, replyBody.Body);
  await moderate("comment", reply, "approve");
  assert.ok((await publicComments()).some((c) => c.ID === reply.ID && c.ParentID === root.ID));
  await write(other, `${user}remove`, { ID: root.ID }, false);
  await write(other, `${user}report`, {
    Target: "comment",
    ID: root.ID,
    Body: "fixture comment report",
  });
  await write(p, `${user}remove`, { ID: root.ID });
  assert.equal(
    (await publicComments()).some((c) => c.ID === root.ID || c.ID === reply.ID),
    false,
  );
  await click("举报", p.locator("article").filter({ hasText: original.Title }).first());
  await modal.getByLabel("请说明具体情况").fill(ticket);
  const { body: report } = await via(p, `${user}report`, () => click("提交", modal));
  await write(p, `${user}report`, report);
  await click("举报管理");
  await decide("处理完成", page.locator("article").filter({ hasText: ticket }), "resolve");
  await seeReport();

  await p.goto("/community?creator=4");
  const followers = (await read(p, `${user}creator?user=4`)).Followers;
  const { body: follow } = await via(p, `${user}follow`, () => click("关注", p));
  await write(p, `${user}follow`, follow);
  await write(p, `${user}follow`, { UserID: 4, Active: true });
  assert.equal((await read(p, `${user}creator?user=4`)).Followers, followers + 1);
  p.once("dialog", (dialog) => dialog.accept());
  await via(p, `${user}block`, () => click("屏蔽创作者", p));
  await read(p, work, false);
  await read(other, `${user}work?id=${String(workID)}`, false);
  assert.equal((await p.request.get(`${user}cover/${target}`)).status(), 404);
  await p.goto("/community?view=blocks");
  await via(p, `${user}block`, () => click("解除屏蔽", p));
  const restored = await read(p, work);
  assert.ok(restored.Reviewed && restored.Status === "published");
  assert.equal(restored.Likes, original.Likes);
  assert.equal(restored.Saves, original.Saves);
  assert.equal((await read(p, `${user}creator?user=4`)).Followers, followers);
  assert.equal((await read(other, `${user}work?id=${String(workID)}`)).Status, "published");
  await click("社区数据统计");
  await page.getByText("审核通过率", { exact: true }).waitFor();
  const stats = await read(page, `${admin}stats`);
  assert.ok(stats.Works >= 2 && stats.Approved >= 3 && stats.Reviewed >= stats.Approved);
  process.stdout.write(
    "OK likes, bookmarks, follow, comment retries, reply isolation, report handling, blocking, stats\n",
  );
}
