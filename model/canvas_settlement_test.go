package model

import (
	"fmt"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCanvasSupplementLedger(t *testing.T) {
	uid, now := canvasLedgerFixture(t)
	ctx := t.Context()
	require.NoError(t, prepareTables(&CompatRequest{}, &Option{}))
	grant := PointCommand{Canvas: true, Action: "grant", RequestKey: "initial_credit", Source: "recharge", Amount: 20, PriceCents: 100, PricePoints: 20, ExpiresAt: now.Add(time.Hour).Unix()}
	_, err := ApplyPoints(ctx, uid, uid, grant)
	require.NoError(t, err)
	r, created, err := BeginCompatRequest(ctx, CompatRequest{UserID: uid, TokenID: 123, ServiceID: ChannelServiceID, RequestHash: "shortfall", Digest: "v1", Kind: "video", Model: "wan3.0-video", Spec: "480p", Meter: &CanvasUsage{Output: 3}})
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, r.Finish("accepted", 200, "application/json", "task-a", nil))
	q := CanvasAdminFilter{Username: "owner", Page: 1, PageSize: 10}
	list, err := CanvasAccounts(ctx, q)
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	assert.EqualValues(t, 2, list.Items[0].Balance.Recharge)
	grant.RequestKey = "during_execution"
	_, err = ApplyPoints(ctx, uid, uid, grant)
	require.NoError(t, err)
	r.ChannelPaid = "0.10"
	body := []byte(fmt.Sprintf(`{"id":%q,"status":"succeeded"}`, r.PublicID()))
	for range 2 {
		_, err = r.CompleteVideo(ctx, body, &CanvasUsage{Spec: "480p", Output: 5})
		require.NoError(t, err)
	}
	q.Status, q.Type, q.Model = "success", "consume", "wan3"
	q.TaskID, q.RequestID = r.PublicID(), r.PublicID()
	q.From, q.Until = now.Unix()-1, now.Unix()+1
	report, err := ListCanvasUsageReport(ctx, q)
	require.NoError(t, err)
	require.Len(t, report.Items, 1)
	raw, err := common.Marshal(report)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), `"due":`)
	assert.Contains(t, string(raw), `"paid":"1.00000000"`)
	require.Len(t, report.Items[0].Details, 1)
	assert.Equal(t, "1.00000000", report.Items[0].Details[0].Paid)

	logs, err := ListCanvasUsage(ctx, q)
	require.NoError(t, err)
	require.Len(t, logs.Items, 1)
	log := logs.Items[0]
	assert.Equal(t, "0.90000000", log.Prepaid)
	assert.Equal(t, "1.50000000", log.Due)
	assert.Equal(t, "1.00000000", log.Paid)
	assert.Equal(t, "0.50000000", log.Unpaid)
	assert.EqualValues(t, 20, log.Points)
	require.NotNil(t, log.Profit)
	assert.Equal(t, "0.90000000", *log.Profit)
	require.Len(t, log.Details, 1)
	assert.Equal(t, "1.00000000", log.Details[0].Due)
	q.Status, q.Category, q.Source = "available", "recharge", "recharge"
	batches, err := CanvasAccountEntries(ctx, uid, false, q)
	require.NoError(t, err)
	require.Len(t, batches.Items, 1)
	require.NotNil(t, batches.Items[0].Remaining)
	assert.EqualValues(t, 20, *batches.Items[0].Remaining)
	assert.Equal(t, "1.00000000", batches.Items[0].Amount)
	raw, err = common.Marshal(batches)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), `"remaining_amount":`)
	assert.NotEqual(t, log.Details[0].BatchID, batches.Items[0].BatchID)
	q.Action, q.Source = "spent", "debit"
	flows, err := CanvasAccountEntries(ctx, uid, true, q)
	require.NoError(t, err)
	require.Len(t, flows.Items, 2)
	raw, err = common.Marshal(flows)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), `"due":`)
	assert.Contains(t, string(raw), `"paid":"0.10000000"`)
	for _, f := range flows.Items {
		assert.Equal(t, r.PublicID(), f.RequestID)
		assert.Equal(t, log.Details[0].BatchID, f.BatchID)
		require.NotNil(t, f.CategoryBalance)
		require.NotNil(t, f.Remaining)
	}
	assert.EqualValues(t, -2, flows.Items[0].Points)
	assert.Zero(t, *flows.Items[0].Remaining)
	assert.EqualValues(t, 20, *flows.Items[0].CategoryBalance)
}

// TestCanvasFailureAfterExpiry 验证失败退款随原批过期，任务关联、金额和用户摘要均可追溯。
func TestCanvasFailureAfterExpiry(t *testing.T) {
	uid, now := canvasLedgerFixture(t)
	ctx := t.Context()
	require.NoError(t, prepareTables(&CompatRequest{}, &Option{}))
	require.NoError(t, grantCanvasGift(DB, uid, false, *now))
	r, _, err := BeginCompatRequest(ctx, CompatRequest{UserID: uid, TokenID: 123, ServiceID: ChannelServiceID, RequestHash: "expiry", Digest: "v1", Kind: "image", Model: "doubao-seedream-5-5", Spec: "2K", Meter: &CanvasUsage{Output: 1}})
	require.NoError(t, err)
	*now = now.Add(time.Minute)
	require.NoError(t, r.Finish("failed", 502, "", "", nil))
	bal, _, err := CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Zero(t, bal.Total)
	logs, err := ListCanvasUsage(ctx, CanvasAdminFilter{RequestID: r.PublicID(), Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Len(t, logs.Items, 2)
	refund, debit := logs.Items[0], logs.Items[1]
	assert.Equal(t, "refund", refund.Type)
	assert.Equal(t, "failed", debit.Status)
	assert.Equal(t, "-"+debit.Due, refund.Due)
	assert.Equal(t, "-"+debit.Paid, refund.Paid)
	assert.Equal(t, -debit.Points, refund.Points)
	assert.Nil(t, debit.Profit)
	require.NotNil(t, refund.Profit)
	assert.Equal(t, "0.00000000", *refund.Profit)
	q := CanvasAdminFilter{Page: 1, PageSize: 20, Category: "free", Status: "expired"}
	batches, err := CanvasAccountEntries(ctx, uid, false, q)
	require.NoError(t, err)
	require.Len(t, batches.Items, 1)
	require.NotNil(t, batches.Items[0].Remaining)
	assert.Zero(t, *batches.Items[0].Remaining)
	q.Action = "expired"
	rows, err := CanvasAccountEntries(ctx, uid, true, q)
	require.NoError(t, err)
	require.Len(t, rows.Items, 2)
	assert.EqualValues(t, -20, rows.Items[0].Points+rows.Items[1].Points)
	returned, total, err := CanvasDetails(ctx, uid, CanvasDetailQuery{Tab: "expired", TaskType: "image", Model: r.Model})
	require.NoError(t, err)
	require.Len(t, returned, 1)
	assert.EqualValues(t, 1, total)
	assert.Equal(t, r.PublicID(), returned[0].TaskID)
	assert.Equal(t, "每日登录", returned[0].Detail)
	assert.Equal(t, "2K · 输入0张 · 输出1张", returned[0].TaskDetail)
}

// TestCanvasTwoStageLedger 从受理到终态核对扣退、利润和未扣尾差。
// 首批免费 10 分，每分 0.032 元；第二批充值 30 分，每分 0.045 元。
func TestCanvasTwoStageLedger(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		seconds, otherSeconds, points int64
		delta, unpaid, paid, profit   string
	}{
		{"equal", 15, 0, 23, "0.00000000", "0.00000000", "0.90500000", "0.48500000"},
		{"supplement", 17, 0, 27, "0.20000000", "0.00000000", "1.08500000", "0.66500000"},
		{"partial", 17, 8, 25, "0.20000000", "0.08888889", "0.99500000", "0.57500000"},
		{"empty", 17, 9, 23, "0.20000000", "0.20000000", "0.90500000", "0.48500000"},
		{"refund_last", 12, 0, 18, "-0.30000000", "0.00000000", "0.68000000", "0.26000000"},
		{"refund_across", 5, 0, 7, "-1.00000000", "0.00000000", "0.22400000", "-0.10000000"},
		{"failure", 0, 0, 0, "", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			uid, now := canvasLedgerFixture(t)
			ctx := t.Context()
			require.NoError(t, prepareTables(&CompatRequest{}, &Option{}))
			admin := User{Username: "pricing_manager", Role: common.RoleAdminUser}
			require.NoError(t, admin.Insert())
			cfg := defaultCanvasPricing()
			rate := "0.10"
			for i := range cfg.Items {
				if cfg.Items[i].Model == "wan3.0-video" && cfg.Items[i].Spec == "480p" {
					cfg.Items[i].Output = &rate
				}
			}
			_, err := SaveCanvasPricing(ctx, admin.Id, cfg)
			require.NoError(t, err)
			expiry := now.Add(time.Hour).Unix()
			_, err = ApplyPoints(ctx, uid, uid, PointCommand{Canvas: true, Action: "grant", RequestKey: "gift", Source: "register", Amount: 10, ExpiresAt: expiry})
			require.NoError(t, err)
			pack := PointCommand{Canvas: true, Action: "grant", RequestKey: "pack", Source: "recharge", Amount: 30, PriceCents: 135, PricePoints: 30, ExpiresAt: expiry}
			_, err = ApplyPoints(ctx, uid, uid, pack)
			require.NoError(t, err)
			req := CompatRequest{UserID: uid, TokenID: 123, ServiceID: ChannelServiceID, RequestHash: "main", Digest: "first", Kind: "video", Model: "wan3.0-video", Spec: "480p", Meter: &CanvasUsage{Output: 15}}
			r, created, err := BeginCompatRequest(ctx, req)
			require.NoError(t, err)
			require.True(t, created)
			require.EqualValues(t, 23, r.CanvasTerms.Data.Estimate.Points)
			require.Len(t, r.CanvasTerms.Data.Parts, 2)
			assert.Equal(t, "0.78125000", r.CanvasTerms.Data.Parts[0].Due)
			assert.Equal(t, "0.71875000", r.CanvasTerms.Data.Parts[1].Due)
			require.NoError(t, r.Finish("accepted", 200, "application/json", "upstream", nil))
			r, err = ReadCompatRequest(ctx, uid, req.TokenID, r.ID)
			require.NoError(t, err)
			if tc.otherSeconds > 0 {
				// 另一任务在预扣后用去 15 或 17 分，随后充值的 30 分不可用于主任务。
				req.RequestHash = "other"
				req.Meter = &CanvasUsage{Output: tc.otherSeconds}
				_, _, err = BeginCompatRequest(ctx, req)
				require.NoError(t, err)
				pack.RequestKey = "new_credit"
				_, err = ApplyPoints(ctx, uid, uid, pack)
				require.NoError(t, err)
			}
			status := "succeeded"
			if tc.seconds == 0 {
				status = "failed"
			}
			body := []byte(fmt.Sprintf(`{"id":%q,"status":%q}`, r.PublicID(), status))
			r.ChannelPaid = "0.1"
			for range 2 {
				got, err := r.CompleteVideo(ctx, body, &CanvasUsage{Spec: "480p", Output: tc.seconds})
				require.NoError(t, err)
				assert.Equal(t, body, got)
			}
			balance, _, err := CanvasBalanceFor(ctx, uid)
			require.NoError(t, err)
			logs, err := ListCanvasUsageReport(ctx, CanvasAdminFilter{RequestID: r.PublicID(), Page: 1, PageSize: 10})
			require.NoError(t, err)
			if tc.seconds == 0 {
				require.Len(t, logs.Items, 2)
				assert.EqualValues(t, 10, balance.Free)
				assert.EqualValues(t, 30, balance.Recharge)
				assert.Equal(t, "-0.90500000", logs.Items[0].Paid)
				assert.EqualValues(t, -23, logs.Items[0].Points)
				return
			}
			if tc.otherSeconds > 0 {
				assert.EqualValues(t, 30, balance.Recharge)
			} else {
				assert.Equal(t, 40-tc.points, balance.Total)
			}
			require.Len(t, logs.Items, 1)
			log := logs.Items[0]
			assert.Equal(t, "success", log.Status)
			assert.Equal(t, "1.50000000", log.Prepaid)
			assert.Equal(t, tc.delta, log.Delta)
			assert.Equal(t, tc.unpaid, log.Unpaid)
			assert.Equal(t, tc.points, log.Points)
			assert.Equal(t, tc.paid, log.Paid)
			require.NotNil(t, log.Profit)
			assert.Equal(t, tc.profit, *log.Profit)
		})
	}
}
