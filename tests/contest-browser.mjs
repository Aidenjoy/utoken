// Run only through the isolated TestOperationHTTP browser harness.
import assert from "node:assert/strict";

export async function contestSuite({
  page, p, other, headers, click, baseURL, workID, secondWorkID, restart,
}) {
  assert.equal(baseURL, "http://127.0.0.1:38762");
  const admin = "/api/operation/contests";
  const user = "/api/contests";
  const engine = "/api/operation/admin";
  const title = "Fixture jury challenge";
  const prize = "Fixture winner";
  async function read(browser, path) {
    const result = await (await browser.request.get(path)).json();
    assert.equal(result.success, true, path + " " + result.message);
    return result.data;
  }
  async function send(browser, path, body) {
    const response = await browser.request.post(path, {
      headers,
      data: { RequestID: crypto.randomUUID(), Confirm: true, Reason: "fixture", ...body },
    });
    return response.json();
  }
  async function write(browser, path, body, ok = true) {
    const result = await send(browser, path, body);
    assert.equal(result.success, ok, path + " " + result.message);
    return result.data;
  }
  async function concurrent(browser, path, body) {
    const results = await Promise.all([send(browser, path, body), send(browser, path, body)]);
    assert.equal(results.filter((r) => r.success).length, 1, path + " " + results.map((r) => r.message));
    return results.find((r) => r.success).data;
  }
  const key = ({ ID, Revision }) => ({ ID, Revision });
  const entries = (contest) => read(page, admin + "/" + contest.ID);
  const pauseUntil = (timestamp) =>
    new Promise((resolve) => setTimeout(resolve, Math.max(0, timestamp * 1000 + 250 - Date.now())));
  async function verify(contest) {
    assert.equal(contest.Status, "ended");
    const result = await entries(contest);
    const award = result.Rows[0].Rule.Awards[0];
    assert.equal(result.Rows[0].Reserved, 1);
    assert.equal(result.Rows[0].Pending, 0);
    assert.equal(award.Points, 37);
    assert.equal(award.Days, 5);
    assert.equal(result.Items.length, 2);
    const [first, second] = result.Items;
    if (workID) assert.equal(first.WorkID, String(workID));
    assert.equal(first.Place, 1);
    assert.equal(first.Votes, 1);
    assert.equal(first.Total, 9920);
    assert.deepEqual(first.Jury, [{ JudgeID: 1, Scores: [98, 100], Weighted: 5920 }]);
    assert.equal(first.Award, prize);
    assert.equal(second.Total, 5200);
    assert.equal(second.Award, "");
    assert.equal(first.RewardState, "paid");
    const records = await read(page, engine + "/rewards?activity=" + award.ActivityID);
    assert.equal(records.Total, 1);
    assert.equal(records.Rows[0].ID, first.RewardID);
    assert.equal(records.Rows[0].UserID, 3);
    assert.equal(records.Rows[0].Revision, award.Revision);
    assert.equal(records.Rows[0].Amount, 37);
    await write(page, admin + "/award", key(contest), false);
    assert.deepEqual((await entries(contest)).Items, result.Items);
  }

  if (restart) {
    const saved = (await read(page, admin)).Rows.find((r) => r.Rule.Name === title);
    assert.ok(saved);
    await verify(saved);
    console.log("OK contest results and single prize survive restart");
    return;
  }

  assert.equal((await p.request.get(admin)).status(), 403);
  assert.equal((await p.request.post(admin + "/settle", { headers, data: {} })).status(), 403);
  const rule = {
    Name: "Fixture contest prize", Source: "creator", Kind: "contest_win", Category: "creator",
    Period: "once", Mode: "auto", Target: 1, UserTotal: 37, Amount: 37, Budget: 37,
    Enabled: true, Audience: "all", Zone: "Asia/Shanghai", Expiry: "days", Days: 5,
  };
  const draft = await write(page, engine + "/create", { Code: "fixture_contest_win", Rule: rule });
  const activity = await write(page, engine + "/publish", key(draft));
  const now = Math.floor(Date.now() / 1000);
  const Rule = {
    Name: title, Rules: "Jury and votes", Kind: "holiday", Media: "any",
    Start: now - 30, End: now + 9, VoteStart: now + 9, VoteEnd: now + 19,
    ReviewStart: now + 9, ReviewEnd: now + 19, AnnounceAt: now + 19, CoverID: String(workID),
    Entries: 1, DailyVotes: 1, VoteWeight: 40, Judges: [1, 8], MinReviews: 1,
    Criteria: [{ Name: "Quality", Weight: 40 }, { Name: "Originality", Weight: 20 }],
    Awards: [{ Name: prize, Places: 1, ActivityID: activity.ID, Points: 9999 }], Budget: 37,
  };
  await write(page, admin + "/create", { Rule: { ...Rule, Budget: 36 } }, false);
  await write(page, admin + "/create", { Rule: { ...Rule, VoteWeight: 45 } }, false);
  const contest = await write(page, admin + "/create", { Rule });
  assert.equal(contest.Rule.Awards[0].Points, 37);
  assert.equal((await read(p, user)).Rows.some((r) => r.ID === contest.ID), false);
  await write(page, admin + "/publish", key(contest), false);
  const review = await write(page, admin + "/submit", key(contest));
  const active = await write(page, admin + "/publish", key(review));
  const ref = key(active);
  await write(page, admin + "/edit", { ...ref, Rule }, false);
  await write(page, admin + "/settle", ref, false);
  const enter = (client, id, ok) => write(client, user + "/enter", { ...ref, WorkID: String(id) }, ok);
  await enter(p, secondWorkID, false);
  await enter(p, workID, true);
  await enter(p, workID, false);
  await enter(other, secondWorkID, true);
  const visible = await read(p, user + "/" + ref.ID);
  assert.equal(visible.Rows[0].Rule.Judges, null);
  assert.equal(visible.Rows[0].Rule.Awards[0].ActivityID, "0");
  const [mine, theirs] = [true, false].map((own) => ({
    ...ref, EntryID: visible.Items.find((w) => w.Mine === own).ID,
  }));
  await write(p, user + "/vote", theirs, false);
  await pauseUntil(Rule.VoteStart);
  await write(p, user + "/vote", mine, false);
  await write(page, user + "/vote", mine, false);
  await concurrent(p, user + "/vote", theirs);
  assert.equal((await read(p, user + "/" + ref.ID)).Rows[0].CanVote, false);
  await write(other, user + "/vote", mine);
  await write(other, user + "/score", { ...mine, Scores: [100, 100] }, false);
  await write(page, user + "/score", { ...mine, Scores: [101, 0] }, false);
  await write(page, user + "/score", { ...mine, Scores: [98, 100] });
  await write(page, user + "/score", { ...mine, Scores: [1, 0] }, false);
  await write(page, user + "/score", { ...theirs, Scores: [20, 20] });
  // Lower the current budget after approval. Neither prize amount nor expiry may be recalculated.
  const editedRule = { ...rule, Amount: 30, Budget: 30, Days: 2 };
  const constrained = await write(page, engine + "/edit", { ...key(activity), Rule: editedRule });
  await pauseUntil(Rule.AnnounceAt);
  const locked = await concurrent(page, admin + "/settle", ref);
  assert.equal(locked.Pending, 1);
  assert.equal(locked.Reserved, 0);
  assert.equal((await read(page, engine + "/rewards?activity=" + activity.ID)).Total, 0);
  const before = (await entries(locked)).Items[0];
  assert.equal(before.RewardState, "pending");
  let latest = await write(page, engine + "/edit", { ...key(constrained), Rule: { ...editedRule, Budget: 37 } });
  const settled = await concurrent(page, admin + "/award", key(locked));
  assert.equal(settled.Reserved, 1);
  await write(page, admin + "/settle", key(settled), false);
  await write(other, user + "/vote", { ...mine, ...key(settled) }, false);
  for (let i = 0; i < 90 && (await entries(settled)).Items[0].RewardState !== "paid"; i++) {
    await new Promise((resolve) => setTimeout(resolve, 250));
  }
  await verify(settled);
  const losingView = await read(other, user + "/" + settled.ID);
  assert.equal(losingView.Items[0].RewardID, "0");
  assert.equal(losingView.Items[0].Jury, undefined);
  assert.equal(losingView.Items[0].Total, before.Total);
  // One person has already received 37. Reuse that history to distinguish unique users from wins.
  async function capacity(limits, slots, accepted) {
    const repeat = { ...rule, Budget: 111, UserTotal: 74, Period: "cumulative", Repeat: true, ...limits };
    latest = await write(page, engine + "/edit", { ...key(latest), Rule: repeat });
    const time = Math.floor(Date.now() / 1000);
    const plan = {
      Name: "Fixture capacity " + latest.Revision, Rules: "Per-author limits", Kind: "image", Media: "image",
      Start: time, End: time + 60, VoteStart: time + 60, VoteEnd: time + 120, AnnounceAt: time + 120,
      Entries: 1, DailyVotes: 1, VoteWeight: 100, Budget: slots * 37,
      Awards: Array.from({ length: slots }, (_, i) => ({ Name: "Award " + i, Places: 1, ActivityID: activity.ID })),
    };
    await write(page, admin + "/create", { Rule: plan }, accepted);
  }
  await capacity({ UserDaily: 36 }, 1, false);
  await capacity({ DailyBudget: 36 }, 1, false);
  await capacity({ Budget: 74 }, 2, false);
  await capacity({ Participants: 1, Total: 2 }, 2, false);
  await capacity({ Participants: 1, Total: 1 }, 1, false);
  await capacity({ Participants: 1, UserTotal: 37 }, 1, false);
  await capacity({ Participants: 1, Period: "once" }, 1, false);
  await capacity({ Participants: 1, Total: 2 }, 1, true);
  await capacity({ Participants: 3, Total: 1, DailyBudget: 37 }, 2, true);
  await verify(settled);
  console.log("OK contest prize capacity, daily minima, cumulative limits and distinct returning winners");
  // An opted-in jury contest must stay settleable without bypassing a block.
  const start = Math.floor(Date.now() / 1000);
  const juryRule = {
    Name: "Review conflicts", Rules: "Withdraw unscored entries on author block", Kind: "holiday", Media: "any",
    Start: start - 10, End: start + 5, ReviewStart: start + 5, ReviewEnd: start + 10, AnnounceAt: start + 10,
    Entries: 1, VoteWeight: 0, Judges: [1], WithdrawOnJudgeBlock: true,
    Criteria: [{ Name: "Quality", Weight: 100 }], Awards: [], Budget: 0,
  };
  await write(page, admin + "/create", { Rule: { ...juryRule, Judges: [] } }, false);
  const proposal = await write(page, admin + "/create", { Rule: juryRule });
  const approval = await write(page, admin + "/submit", key(proposal));
  const jury = key(await write(page, admin + "/publish", key(approval)));
  await write(p, user + "/enter", { ...jury, WorkID: String(workID) });
  await write(other, user + "/enter", { ...jury, WorkID: String(secondWorkID) });
  const beforeBlock = await read(p, user + "/" + jury.ID);
  assert.equal(beforeBlock.Rows[0].Rule.WithdrawOnJudgeBlock, true);
  const own = beforeBlock.Items.find((w) => w.Mine);
  const kept = beforeBlock.Items.find((w) => !w.Mine);
  const block = async (browser, UserID) => {
    for (const Active of [true, false]) await write(browser, "/api/community/block", { UserID, Active });
  };
  await block(page, 3);
  assert.equal((await entries(jury)).Items.length, 2);
  const paused = await write(page, admin + "/pause", jury);
  await block(p, 1);
  const resumed = key(await write(page, admin + "/resume", key(paused)));
  assert.deepEqual((await entries(resumed)).Items.map((w) => w.ID), [kept.ID]);
  await write(p, user + "/enter", { ...resumed, WorkID: String(workID) }, false);
  await pauseUntil(juryRule.ReviewStart);
  await write(page, user + "/score", { ...resumed, EntryID: own.ID, Scores: [99] }, false);
  await write(page, user + "/score", { ...resumed, EntryID: kept.ID, Scores: [87] });
  await block(other, 1);
  await pauseUntil(juryRule.AnnounceAt);
  const complete = await write(page, admin + "/settle", resumed);
  const final = await entries(complete);
  assert.deepEqual(final.Items.map((w) => [w.ID, w.Place, w.Total]), [[kept.ID, 1, 8700]]);
  await verify(settled);
  console.log("OK opt-in author withdrawal, reverse block, pause, scored entry and prior locked result");

  await p.goto("/contests?contest=c" + settled.ID);
  await p.getByRole("heading", { name: title, exact: true }).waitFor();
  await p.locator("article").getByText(prize, { exact: false }).first().waitFor();
  assert.ok(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await page.goto("/operation");
  await click("创作比赛管理", page.locator("nav"));
  await page.getByRole("heading", { name: title, exact: true }).waitFor();
  console.log("OK contest approval, qualified entries, votes, jury, lock, current budget recovery, single frozen award and responsive results");
}
