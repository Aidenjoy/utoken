// Requires the authenticated administrator from the isolated operation fixture.
import assert from "node:assert/strict";

export async function reachUISuite({ page, headers, button, click }) {
  const path = "/api/operation/content";
  const title = "隔离验收画布横幅";
  const slug = "ui-banner";
  const card = page.locator("article").filter({ hasText: slug });
  async function submit(action, label, scope) {
    const [response] = await Promise.all([
      page.waitForResponse(
        (r) => r.url().endsWith(`${path}/${action}`) && r.request().method() === "POST",
      ),
      click(label, scope),
    ]);
    assert.equal(response.request().headers()["x-operation"], "1");
    const result = await response.json();
    assert.equal(result.success, true, result.message);
    return result.data;
  }

  await click("Banner 管理");
  await click("新建内容");
  await page.locator("input[name=Title]").fill(title);
  await page.locator("input[name=Slug]").fill(slug);
  await page.locator("select[name=Page]").selectOption("canvas");
  await page.locator("textarea[name=Body]").fill("## 新功能\n- **智能画布**");
  await page.locator("input[name=Enabled]").check();
  await page.locator("input[name=Reason]").fill("隔离环境横幅验收");
  const created = await submit("create", "保存草稿");
  assert.equal(created.Status, "draft");
  assert.equal(created.Spec.Page, "canvas");
  assert.equal(created.Spec.Enabled, true);
  assert.equal(created.Slug, slug);

  const dialog = page.getByRole("dialog");
  await click("预览", card);
  await dialog.getByText(title, { exact: true }).waitFor();
  await dialog.locator("strong").filter({ hasText: "智能画布" }).waitFor();
  await click("移动端预览", dialog);
  assert.equal(await button("移动端预览", dialog).getAttribute("aria-pressed"), "true");
  await click("关闭预览", dialog);
  await dialog.waitFor({ state: "hidden" });

  let revision = created.Revision;
  for (const [action, label, status] of [
    ["submit", "提交审核", "pending"],
    ["publish", "发布", "published"],
    ["pause", "暂停", "paused"],
    ["resume", "恢复投放", "published"],
    ["archive", "归档", "archived"],
  ]) {
    await click(label, card);
    await dialog.locator("input[name=Reason]").fill("隔离环境状态流转");
    const updated = await submit(action, "确认", dialog);
    await dialog.waitFor({ state: "hidden" });
    assert.equal(updated.ID, created.ID);
    assert.equal(updated.Revision, ++revision);
    assert.equal(updated.Status, status);
    await card.getByText(new RegExp(`v${revision}$`)).waitFor();
  }
  const list = await (await page.request.get(path, { headers })).json();
  assert.equal(list.success, true, list.message);
  const row = list.data.Rows.find((x) => x.ID === created.ID);
  assert.equal(row.Status, "archived");
  assert.equal(row.Revision, revision);
}
