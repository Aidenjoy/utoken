package model

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCanvasPriceCalculation 核对五种预扣与实际用量的独立计算口径。
func TestCanvasPriceCalculation(t *testing.T) {
	cfg := defaultCanvasPricing()
	for _, tc := range []struct {
		model, spec     string
		request, actual CanvasUsage
		pre, due        string
	}{
		{"wan3.0-video", "", CanvasUsage{Output: -1}, CanvasUsage{Spec: "720p", Output: 5}, "6.00000000", "3.00000000"},
		{"happywan", "480p", CanvasUsage{Input: 3, Output: 60}, CanvasUsage{Input: 3, Output: 5, Spec: "480p"}, "13.50000000", "2.40000000"},
		{"doubao-seedance-2.0", "4k", CanvasUsage{VideoWithInput: 1}, CanvasUsage{VideoWithInput: 1000000, Spec: "4k"}, "4.00000000", "16.00000000"},
		{"dreamina-seedance-2.0", "4k", CanvasUsage{}, CanvasUsage{VideoWithoutInput: 1000000, Spec: "4k"}, "6.50000000", "26.00000000"},
		{"gpt-6.3-astra", "", CanvasUsage{Input: 1, Output: 500}, CanvasUsage{Input: 1000000, Output: 1000000, CacheRead: 1000000, CacheWrite: 1000000}, "0.05840000", "499.32000000"},
		{"doubao-seedream-5-0-flash", "2K", CanvasUsage{Input: 3, Output: 2}, CanvasUsage{Input: 3, Output: 2}, "0.24000000", "0.24000000"},
	} {
		terms, err := cfg.precharge(CanvasEstimateRequest{Model: tc.model, Spec: tc.spec, Usage: tc.request}, []PointBatch{{Source: "login", Remaining: 100000}})
		require.NoError(t, err, tc.model)
		assert.Equal(t, tc.pre, terms.Estimate.Amount)
		final, err := terms.actualCharge(tc.actual)
		require.NoError(t, err)
		assert.Equal(t, tc.due, final.Amount)
	}
	_, err := cfg.precharge(CanvasEstimateRequest{Model: "wan3.0-video", Usage: CanvasUsage{Output: math.MaxInt64}}, nil)
	require.ErrorIs(t, err, ErrPointInput)
}

// TestCanvasPriceRequest 验证真实账本的原批冻结、逐镜头结算、重试、跨账号拒绝与过期不复活。
func TestCanvasPriceRequest(t *testing.T) {
	ledgerDB(t)
	ctx := t.Context()
	require.NoError(t, prepareTables(&CompatRequest{}, &Option{}))
	require.NoError(t, InitCanvasMembership())
	actor := User{Username: "price_admin", Role: common.RoleAdminUser}
	user := User{Username: "price_client"}
	require.NoError(t, actor.Insert())
	require.NoError(t, user.Insert())
	in := CompatRequest{UserID: user.Id, TokenID: 123, ServiceID: ChannelServiceID, RequestHash: "first", Digest: "image", Kind: "image", Model: "doubao-seedream-5-5", Meter: &CanvasUsage{Output: 1}}
	_, _, err := BeginCompatRequest(ctx, in)
	require.ErrorIs(t, err, ErrPointBalance)
	for i, n := range []int64{1, 99} {
		_, err := ApplyPoints(ctx, user.Id, user.Id, PointCommand{Canvas: true, Action: "grant", RequestKey: fmt.Sprintf("grant_%d", i), Source: []string{"login", "register"}[i], Amount: n, ExpiresAt: time.Now().Unix() + 3600})
		require.NoError(t, err)
	}
	first, created, err := BeginCompatRequest(ctx, in)
	require.NoError(t, err)
	require.True(t, created)
	prior, created, err := BeginCompatRequest(ctx, in)
	require.NoError(t, err)
	require.False(t, created)
	assert.Equal(t, first.ID, prior.ID)
	changed := in
	changed.Digest = "changed"
	_, _, err = BeginCompatRequest(ctx, changed)
	require.ErrorIs(t, err, ErrPointConflict)
	_, err = ReadCanvasCharge(ctx, actor.Id, first.ID)
	require.ErrorIs(t, err, ErrCanvasNotFound)
	frozen, err := ReadCanvasCharge(ctx, user.Id, first.ID)
	require.NoError(t, err)
	assert.Equal(t, "frozen", frozen.Status)
	assert.EqualValues(t, 3, frozen.Estimate.Points)
	details, total, err := CanvasDetails(ctx, user.Id, CanvasDetailQuery{Tab: "spent", TaskType: "image"})
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	assert.Equal(t, first.PublicID(), details[0].TaskID)
	assert.Equal(t, "1", details[0].Points)
	assert.Equal(t, "2", details[1].Points)
	cfg := defaultCanvasPricing()
	_, err = SaveCanvasPricing(ctx, user.Id, cfg)
	require.ErrorIs(t, err, ErrCanvasForbidden)
	cfg.FreeUnitPrice = "0.01"
	_, err = SaveCanvasPricing(ctx, actor.Id, cfg)
	require.NoError(t, err)
	_, err = SaveCanvasPricing(ctx, actor.Id, cfg)
	require.ErrorIs(t, err, ErrPointConflict)
	in.RequestHash = "second"
	second, created, err := BeginCompatRequest(ctx, in)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, first.Finish("success", 200, "application/json", "", nil, &CanvasUsage{Output: 1}))
	settled, err := ReadCanvasCharge(ctx, user.Id, first.ID)
	require.NoError(t, err)
	assert.EqualValues(t, 3, settled.ChargedPoints)
	assert.Equal(t, "settled", settled.Status)
	require.NoError(t, DB.Model(&PointBatch{}).Where("user_id=?", user.Id).Update("expires_at", 1).Error)
	require.NoError(t, second.Finish("failed", 400, "", "", nil))
	require.Error(t, second.Finish("failed", 400, "", "", nil))
	refunded, err := ReadCanvasCharge(ctx, user.Id, second.ID)
	require.NoError(t, err)
	assert.Equal(t, "refunded", refunded.Status)
	assert.EqualValues(t, 3, refunded.ReturnedPoints)
	balance, err := ApplyPoints(ctx, user.Id, user.Id, PointCommand{Action: "balance"})
	require.NoError(t, err)
	assert.Zero(t, balance.Frozen)
	assert.Zero(t, balance.Balance)
}

// TestCanvasPriceLastBatch 按批次向上取整，验证余额不足与溢出保护。
func TestCanvasPriceLastBatch(t *testing.T) {
	cfg := defaultCanvasPricing()
	in := CanvasEstimateRequest{Model: "doubao-seedream-5-5", Usage: CanvasUsage{Output: 1}}
	// 单张 0.23 元，首批 4 分承担 0.20 元，剩余 0.03 元用不同的末批单价结算。
	first := PointBatch{Source: "member", Remaining: 4, PriceCents: 100, PricePoints: 20}
	for _, tc := range []struct {
		cents, available, want int64
		enough                 bool
	}{
		{450, 100, 5, true}, {1000, 1, 5, false}, {1000, 2, 6, true}, {2000, 100, 7, true},
	} {
		last := PointBatch{Source: "recharge", Remaining: tc.available, PriceCents: tc.cents, PricePoints: 100}
		terms, err := cfg.precharge(in, []PointBatch{first, last})
		require.NoError(t, err)
		assert.Equal(t, tc.want, terms.Estimate.Points)
		assert.Equal(t, tc.enough, terms.Estimate.Sufficient)
	}
	// 极大倍率造成跨批次总积分超过 int64 上限时，必须拒绝而不能产生负扣费。
	cfg.FreeUnitPrice = "0.05"
	cfg.Items[0].Multiplier = "10000000000000000000"
	_, err := cfg.precharge(CanvasEstimateRequest{Model: cfg.Items[0].Model, Spec: "480p"}, []PointBatch{{Source: "login", Remaining: math.MaxInt64}, {Source: "register", Remaining: 1}})
	require.ErrorIs(t, err, ErrPointInput)
}

// 原价略高于一积分的承担上限时，展示值相同也不能提前舍入。
func TestCanvasTokenPrecisionAndLegacyMultiplier(t *testing.T) {
	rate := "50.000001"
	price := CanvasPrice{Model: "precise-text", Unit: "million_tokens", Input: &rate, Multiplier: "2"}
	cfg := CanvasPricing{Items: []CanvasPrice{price}, FreeUnitPrice: "0.05"}
	input := CanvasEstimateRequest{Model: price.Model, Usage: CanvasUsage{Input: 500}}
	terms, err := cfg.precharge(input, []PointBatch{{Source: "login", Remaining: 3}})
	require.NoError(t, err)
	assert.Equal(t, "0.02500000", terms.Estimate.Amount)
	assert.Equal(t, "0.0250000005", terms.Estimate.billingAmount())
	assert.EqualValues(t, 2, terms.Estimate.Points)
	actual, err := terms.actualCharge(input.Usage)
	require.NoError(t, err)
	assert.Equal(t, terms.Estimate.billingAmount(), actual.billingAmount())

	// 老任务锁定了含倍率的金额，不能在升级后把倍率从其结算金额中移除。
	legacy := canvasTerms{Prices: []CanvasPrice{price}, Price: price}
	actual, err = legacy.actualCharge(input.Usage)
	require.NoError(t, err)
	assert.Equal(t, "0.05000000", actual.Amount)
}

// TestCanvasPriceVideoReload 在重新读取的任务上处理取消及乱序终态，旧任务不入新账。
func TestCanvasPriceVideoReload(t *testing.T) {
	t.Setenv("CANVAS_VIDEO_MAX_TOKENS", "")
	ledgerDB(t)
	ctx := t.Context()
	require.NoError(t, prepareTables(&CompatRequest{}))
	require.NoError(t, InitCanvasMembership())
	u := User{Username: "price_video"}
	require.NoError(t, u.Insert())
	_, err := ApplyPoints(ctx, u.Id, u.Id, PointCommand{Canvas: true, Action: "grant", Source: "member", Amount: 100, PriceCents: 320, PricePoints: 100, RequestKey: "member", ExpiresAt: time.Now().Unix() + 3600})
	require.NoError(t, err)
	in := CompatRequest{UserID: u.Id, TokenID: 123, ServiceID: ChannelServiceID, RequestHash: "video", Digest: "video", Kind: "video", Spec: "720p", Model: "doubao-seedance-2.0", Meter: &CanvasUsage{Output: 5}}
	_, _, err = BeginCompatRequest(ctx, in)
	require.ErrorIs(t, err, ErrPointBalance)
	var debits int64
	require.NoError(t, DB.Model(&PointRecord{}).Where("user_id = ? AND action = ?", u.Id, "debit").Count(&debits).Error)
	assert.Zero(t, debits)
	var requests int64
	require.NoError(t, DB.Model(&CompatRequest{}).Where("user_id = ?", u.Id).Count(&requests).Error)
	assert.Zero(t, requests)
	in.Model = "wan3.0-video"
	row, ok, err := BeginCompatRequest(ctx, in)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, row.Finish("accepted", 200, "application/json", "upstream", nil))
	require.NoError(t, InitCanvasMembership())
	loaded, err := ReadCompatRequest(ctx, u.Id, in.TokenID, row.ID)
	require.NoError(t, err)
	cancelled := []byte(fmt.Sprintf(`{"id":%q,"status":"cancelled"}`, row.PublicID()))
	_, err = loaded.CompleteVideo(ctx, cancelled)
	require.NoError(t, err)
	prior, err := loaded.CompleteVideo(ctx, []byte(fmt.Sprintf(`{"id":%q,"status":"succeeded"}`, row.PublicID())))
	require.NoError(t, err)
	assert.Equal(t, cancelled, prior)
	charge, err := ReadCanvasCharge(ctx, u.Id, row.ID)
	require.NoError(t, err)
	assert.EqualValues(t, 39, charge.ReturnedPoints)
	balance, err := ApplyPoints(ctx, u.Id, u.Id, PointCommand{Action: "balance"})
	require.NoError(t, err)
	assert.EqualValues(t, 100, balance.Balance)
	assert.Zero(t, balance.Frozen)
	// 历史未计费任务已在库中，不能再通过新任务入口创建。
	legacy := in
	legacy.PointAudit = pointAudit("legacy")
	legacy.Meter, legacy.RequestHash, legacy.State = nil, "legacy", "running"
	require.NoError(t, DB.Create(&legacy).Error)
	require.NoError(t, legacy.Finish("accepted", 200, "application/json", "old", nil))
	_, err = legacy.CompleteVideo(ctx, []byte(`{"status":"completed"}`))
	require.NoError(t, err)
	_, err = ReadCanvasCharge(ctx, u.Id, legacy.ID)
	require.ErrorIs(t, err, ErrCanvasNotFound)
}

// TestCanvasPriceDynamicMixed 以实际受理和终态事务验证动态锁价、异价分批、超限回滚及原批释放。
func TestCanvasPriceDynamicMixed(t *testing.T) {
	uid, now := canvasLedgerFixture(t)
	ctx := t.Context()
	require.NoError(t, prepareTables(&CompatRequest{}, &Option{}))
	actor := User{Username: "pricing_admin", Role: common.RoleAdminUser}
	require.NoError(t, actor.Insert())
	const video = "doubao-seedance-2.0"
	req := CompatRequest{UserID: uid, TokenID: 123, ServiceID: ChannelServiceID, RequestHash: "mixed", Digest: "first", Kind: "video", Model: video, Spec: "720p", Meter: &CanvasUsage{Output: 5}}
	alias := req
	alias.Model, alias.MeterModel = "wan3.0-video", video
	_, _, aliasErr := BeginCompatRequest(ctx, alias)
	require.ErrorIs(t, aliasErr, ErrCanvasPrice)
	// 步骤1：固定二十五万 Token，服务端旧上限不改变预扣。
	require.NoError(t, grantCanvasGift(DB, uid, false, *now))
	for _, g := range []PointCommand{
		{Source: "member", RequestKey: "restricted", Amount: 200, PriceCents: 100, PricePoints: 200, CanvasModels: []string{"wan3.0-video"}},
		{Source: "member", RequestKey: "eligible", Amount: 30, PriceCents: 120, PricePoints: 30, CanvasModels: []string{video}},
		{Source: "recharge", RequestKey: "pack", Amount: 600, PriceCents: 1200, PricePoints: 600},
	} {
		g.Canvas, g.Action, g.ExpiresAt = true, "grant", now.Add(time.Hour).Unix()
		_, err := ApplyPoints(ctx, uid, uid, g)
		require.NoError(t, err)
	}
	// 步骤2：11.50 元依次由免费 20 分、会员 30 分和充值 65 分承担。限制模型的 200 分保持不动。
	quote, err := QuoteCanvasPoints(ctx, uid, CanvasEstimateRequest{Model: video, Spec: "720p", Usage: CanvasUsage{VideoWithoutInput: 100000}})
	require.NoError(t, err)
	assert.EqualValues(t, 115, quote.Points)
	row, created, err := BeginCompatRequest(ctx, req)
	require.NoError(t, err)
	require.True(t, created)
	assert.Equal(t, quote, row.CanvasTerms.Data.Estimate)
	require.NoError(t, row.Finish("accepted", 200, "application/json", "video-task", nil))
	balance, _, err := CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, CanvasBalance{Total: 735, Member: 200, Recharge: 535}, balance)
	// 步骤3：受理后改价、调整消费顺序、重启并改冻额上限，不得影响原任务。
	cfg := defaultCanvasPricing()
	cfg.FreeUnitPrice = "0.01"
	for i := range cfg.Items {
		if cfg.Items[i].Model == video {
			cfg.Items[i].Multiplier = "12.5"
		}
	}
	_, err = SaveCanvasPricing(ctx, actor.Id, cfg)
	require.NoError(t, err)
	require.NoError(t, SetCanvasOrder(ctx, uid, []string{"recharge", "member", "free"}))
	t.Setenv("CANVAS_VIDEO_MAX_TOKENS", "10000")
	require.NoError(t, InitCanvasMembership())
	loaded, err := ReadCompatRequest(ctx, uid, req.TokenID, row.ID)
	require.NoError(t, err)
	body := []byte(fmt.Sprintf(`{"id":%q,"status":"succeeded"}`, row.PublicID()))
	_, err = loaded.CompleteVideo(ctx, body)
	require.ErrorIs(t, err, ErrCanvasPending)
	_, err = loaded.CompleteVideo(ctx, body, &CanvasUsage{VideoWithoutInput: math.MaxInt64, Spec: "720p"})
	require.ErrorIs(t, err, ErrPointConflict)
	_, err = loaded.CompleteVideo(ctx, body, &CanvasUsage{VideoWithInput: 30000, Spec: "720p"})
	require.ErrorIs(t, err, ErrPointConflict)
	held, err := ReadCanvasCharge(ctx, uid, row.ID)
	require.NoError(t, err)
	assert.Equal(t, "review", held.Status)
	assert.Nil(t, held.Actual)
	// 步骤4：1.38 元只需保留 18 免费分，退回 2 免费、30 会员及 65 充值分。
	_, err = loaded.CompleteVideo(ctx, body, &CanvasUsage{VideoWithoutInput: 30000, Spec: "720p"})
	require.NoError(t, err)
	_, err = loaded.CompleteVideo(ctx, body, &CanvasUsage{VideoWithoutInput: 60000, Spec: "720p"})
	require.NoError(t, err)
	final, err := ReadCanvasCharge(ctx, uid, row.ID)
	require.NoError(t, err)
	assert.Equal(t, quote, final.Estimate)
	require.NotNil(t, final.Actual)
	assert.EqualValues(t, 30000, final.Actual.Usage.VideoWithoutInput)
	assert.Equal(t, "1.38000000", final.Actual.Amount)
	assert.EqualValues(t, 18, final.Actual.Points)
	assert.EqualValues(t, 18, final.ChargedPoints)
	assert.EqualValues(t, 97, final.ReturnedPoints)
	assert.Equal(t, "partial", final.Status)
	balance, _, err = CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, CanvasBalance{Total: 832, Free: 2, Member: 230, Recharge: 600}, balance)
	logs, err := ListCanvasUsage(ctx, CanvasAdminFilter{Page: 1, PageSize: 20, RequestID: row.PublicID()})
	require.NoError(t, err)
	require.Len(t, logs.Items, 1)
	assert.Nil(t, logs.Items[0].Profit)
	assert.Equal(t, "0.57600000", logs.Items[0].Paid)
	// 新请求改用含视频列 28×0.25，12.5 倍需充值积分 700 分，余额不足时不产生新的消费。
	req.RequestHash = "with_input"
	req.Meter = &CanvasUsage{Output: 5, VideoWithInput: 1}
	_, _, err = BeginCompatRequest(ctx, req)
	require.ErrorIs(t, err, ErrPointBalance)
	_, err = ApplyPoints(ctx, uid, uid, PointCommand{Canvas: true, Action: "grant", Source: "recharge", Amount: 200, PriceCents: 400, PricePoints: 200, ExpiresAt: now.Add(time.Hour).Unix(), RequestKey: "more_credit"})
	require.NoError(t, err)
	balance.Recharge += 200
	balance.Total += 200
	next, _, err := BeginCompatRequest(ctx, req)
	require.NoError(t, err)
	assert.EqualValues(t, 250000, next.CanvasTerms.Data.Estimate.Usage.VideoWithInput)
	assert.EqualValues(t, 700, next.CanvasTerms.Data.Estimate.Points)
	require.NoError(t, next.Finish("failed", 502, "", "", nil))
	after, _, err := CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, balance, after)
}
