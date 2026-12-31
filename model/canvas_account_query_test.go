package model

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin/binding"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCanvasAccountReadFilters 复用后台查询绑定，在真实账本上核对用户隔离、各类统计和到期前后只读筛选。
func TestCanvasAccountReadFilters(t *testing.T) {
	uid, now := canvasLedgerFixture(t)
	ctx := t.Context()
	peer, empty := User{Username: "point_peer"}, User{Username: "visitor"}
	require.NoError(t, peer.Insert())
	require.NoError(t, empty.Insert())
	require.NoError(t, grantCanvasGift(DB, peer.Id, true, *now))
	require.NoError(t, grantCanvasGift(DB, uid, true, *now))
	require.NoError(t, grantCanvasGift(DB, uid, false, *now))
	for _, g := range []PointCommand{
		{Action: "grant", RequestKey: "legacy", Amount: 500},
		{Canvas: true, Action: "grant", RequestKey: "plan", Source: "member", Amount: 50, PriceCents: 150, PricePoints: 50, ExpiresAt: now.Add(time.Hour).Unix()},
		{Canvas: true, Action: "grant", RequestKey: "pack", Source: "recharge", Amount: 60, PriceCents: 120, PricePoints: 60, ExpiresAt: now.Add(time.Hour).Unix()},
	} {
		_, err := ApplyPoints(ctx, uid, uid, g)
		require.NoError(t, err)
	}
	issued := now.Unix()
	*now = now.Add(time.Second)
	var defaults CanvasAdminFilter
	require.NoError(t, binding.Query.Bind(httptest.NewRequest("GET", "/accounts", nil), &defaults))
	require.True(t, defaults.Valid())
	assert.Equal(t, 1, defaults.Page)
	assert.Equal(t, 20, defaults.PageSize)
	all, err := CanvasAccounts(ctx, defaults)
	require.NoError(t, err)
	require.Len(t, all.Items, 3)
	assert.Zero(t, all.Items[0].Balance)
	var q CanvasAdminFilter
	require.NoError(t, binding.Query.Bind(httptest.NewRequest("GET", "/accounts?username=oint&page_size=1&page=2", nil), &q))
	users, err := CanvasAccounts(ctx, q)
	require.NoError(t, err)
	assert.EqualValues(t, 2, users.Total)
	assert.Equal(t, []CanvasAccountView{{ID: uid, Username: "point_owner", Balance: CanvasBalance{Total: 190, Free: 80, Member: 50, Recharge: 60}, Order: []string{"free", "member", "recharge"}}}, users.Items)
	var count int64
	require.NoError(t, DB.Model(&PointAccount{}).Where("user_id=?", empty.Id).Count(&count).Error)
	assert.Zero(t, count)
	q = CanvasAdminFilter{Page: 2, PageSize: 1, Category: "free"}
	batches, err := CanvasAccountEntries(ctx, uid, false, q)
	require.NoError(t, err)
	assert.EqualValues(t, 2, batches.Total)
	require.Len(t, batches.Items, 1)
	assert.Equal(t, "register", batches.Items[0].Source)
	assert.Equal(t, "2.56000000", batches.Items[0].Amount)
	assert.Equal(t, issued, batches.Items[0].Time)
	q.Page, q.Source, q.Status = 1, "login", "expired"
	daily, err := CanvasAccountEntries(ctx, uid, false, q)
	require.NoError(t, err)
	require.Len(t, daily.Items, 1)
	require.NotNil(t, daily.Items[0].Remaining)
	assert.Zero(t, *daily.Items[0].Remaining)
	require.NoError(t, DB.Model(&PointRecord{}).Where("user_id=? AND action=?", uid, "expire").Count(&count).Error)
	assert.Zero(t, count)
	_, _, err = CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	for _, source := range []string{"register", "login", "member", "recharge"} {
		q = CanvasAdminFilter{Page: 1, PageSize: 20, Username: "own", Source: source, Action: "earned", From: issued, Until: now.Unix()}
		entries, err := CanvasAccountEntries(ctx, uid, true, q)
		require.NoError(t, err)
		require.Len(t, entries.Items, 1)
		row := entries.Items[0]
		assert.Equal(t, source, row.Source)
		assert.Equal(t, issued, row.Time)
		assert.Empty(t, row.Due)
		assert.Empty(t, row.Paid)
		assert.Empty(t, row.TaskID)
		assert.Empty(t, row.RequestID)
		assert.Empty(t, row.Model)
	}
	q = CanvasAdminFilter{Page: 1, PageSize: 20, From: now.Unix(), Until: now.Unix() + 1, Action: "expired", Source: "expire"}
	flow, err := CanvasAccountEntries(ctx, uid, true, q)
	require.NoError(t, err)
	require.Len(t, flow.Items, 1)
	assert.Equal(t, now.Unix(), flow.Items[0].Time)
	assert.Equal(t, daily.Items[0].BatchID, flow.Items[0].BatchID)
	assert.EqualValues(t, -20, flow.Items[0].Points)
	q.Username = "peer"
	miss, err := CanvasAccountEntries(ctx, uid, true, q)
	require.NoError(t, err)
	assert.Empty(t, miss.Items)
}

// TestCanvasAccountGenerationHistory 同一任务跨升档退回。本人消费摘要及后台操作分类、批次、时间范围须一一对应。
func TestCanvasAccountGenerationHistory(t *testing.T) {
	f := newCanvasUpgradeFixture(t, "month", 6600)
	ctx := t.Context()
	require.NoError(t, prepareTables(&CompatRequest{}))
	f.now = f.now.Add(time.Minute)
	start := f.now.Unix()
	r, created, err := BeginCompatRequest(ctx, CompatRequest{UserID: f.uid, TokenID: 123, ServiceID: ChannelServiceID, RequestHash: "clip", Digest: "v1", Kind: "video", Spec: "720p", Model: "wan3.0-video", MeterProject: "春季样片", Meter: &CanvasUsage{Output: 5}})
	require.NoError(t, err)
	require.True(t, created)
	f.now = f.now.Add(time.Minute)
	_, payment := f.checkout(t, "advanced", 13300)
	require.NoError(t, f.ConfirmPayment(ctx, payment))
	f.now = f.now.Add(time.Minute)
	require.NoError(t, r.Finish("failed", 502, "", "", nil))
	filter := CanvasDetailQuery{Tab: "spent", TaskType: "video", Model: "wan3.0-video", From: start, Until: f.now.Unix(), Page: 1, PageSize: 20}
	hits, total, err := CanvasDetails(ctx, f.uid, filter)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	assert.EqualValues(t, 1, total)
	item := hits[0]
	assert.Equal(t, start, item.Time)
	assert.Equal(t, "video", item.TaskType)
	assert.Equal(t, "春季样片", item.Project)
	assert.Equal(t, "720p · 5秒", item.Detail)
	assert.Equal(t, r.PublicID(), item.TaskID)
	// 原价 3 元，会员单价 0.044 元，对应折扣 0.88。应扣 52.8 向上取整。
	assert.Equal(t, "53", item.Points)
	other, _, err := CanvasDetails(ctx, f.admin, filter)
	require.NoError(t, err)
	assert.Empty(t, other)
	filter.TaskType = "image"
	other, _, err = CanvasDetails(ctx, f.uid, filter)
	require.NoError(t, err)
	assert.Empty(t, other)
	for _, tc := range []struct {
		action, source string
		change         int64
	}{
		{"spent", "debit", -53}, {"spent", "upgrade", -1447},
		{"earned", "upgrade_grant", 4547}, {"earned", "refund", 53},
	} {
		q := CanvasAdminFilter{Page: 1, PageSize: 20, Username: "user", Category: "member", Action: tc.action, Source: tc.source, From: start, Until: f.now.Unix() + 1}
		rows, err := CanvasAccountEntries(ctx, f.uid, true, q)
		require.NoError(t, err)
		require.Len(t, rows.Items, 1, tc.source)
		v := rows.Items[0]
		assert.Equal(t, tc.change, v.Points)
		if tc.source == "debit" || tc.source == "refund" {
			assert.Equal(t, r.PublicID(), v.RequestID)
			assert.Equal(t, r.PublicID(), v.TaskID)
			assert.Equal(t, filter.Model, v.Model)
		} else {
			assert.Empty(t, v.Due)
			assert.Empty(t, v.Paid)
		}
	}
	q := CanvasAdminFilter{Page: 2, PageSize: 1, Category: "member", Action: "spent"}
	spent, err := CanvasAccountEntries(ctx, f.uid, true, q)
	require.NoError(t, err)
	assert.EqualValues(t, 2, spent.Total)
	require.Len(t, spent.Items, 1)
	assert.Equal(t, start, spent.Items[0].Time)
	assert.Equal(t, "debit", spent.Items[0].Source)
	q.Page, q.Source, q.Status = 1, "member", "cleared"
	cleared, err := CanvasAccountEntries(ctx, f.uid, false, q)
	require.NoError(t, err)
	require.Len(t, cleared.Items, 1)
	assert.Equal(t, spent.Items[0].BatchID, cleared.Items[0].BatchID)
	q.Source, q.Status = "refund", "available"
	reissued, err := CanvasAccountEntries(ctx, f.uid, false, q)
	require.NoError(t, err)
	require.Len(t, reissued.Items, 1)
	require.NotNil(t, reissued.Items[0].Remaining)
	assert.EqualValues(t, 53, *reissued.Items[0].Remaining)
	assert.Equal(t, "2.33200000", reissued.Items[0].Amount)
	assert.NotEqual(t, spent.Items[0].BatchID, reissued.Items[0].BatchID)
}
