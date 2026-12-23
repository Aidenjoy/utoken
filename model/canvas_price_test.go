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

// TestCanvasPriceCalculation 看齐原表的计量列、8 位金额、正数半进位和同价批次利润。
func TestCanvasPriceCalculation(t *testing.T) {
	cfg := defaultCanvasPricing()
	free := PointBatch{Source: "login", Remaining: 100000}
	for _, tc := range []struct {
		model, spec string
		usage       CanvasUsage
		amount      string
		points      int64
	}{
		{"wan3.0-video", "720P", CanvasUsage{Output: 5}, "3.00000000", 94},
		{"happywan", "480p", CanvasUsage{Input: 3, Output: 5}, "2.40000000", 75},
		{"doubao-seedance-2.0", "4k", CanvasUsage{VideoWithInput: 1000000}, "16.00000000", 500},
		{"dreamina-seedance-2.0", "4k", CanvasUsage{VideoWithoutInput: 1000000}, "26.00000000", 813},
		{"gpt-6.3-astra", "", CanvasUsage{Input: 1000000, Output: 1000000, CacheRead: 1000000, CacheWrite: 1000000}, "249.66000000", 7802},
		{"doubao-seed-2.1-pro", "", CanvasUsage{CacheWrite: 1}, "0.00000002", 1},
		{"doubao-seedream-5-0-flash", "2K", CanvasUsage{Input: 3, Output: 2}, "0.24000000", 8},
	} {
		terms, err := cfg.estimate(CanvasEstimateRequest{Model: tc.model, Spec: tc.spec, Usage: tc.usage}, []PointBatch{free})
		require.NoError(t, err, tc.model)
		assert.Equal(t, tc.amount, terms.Estimate.Amount, tc.model)
		assert.Equal(t, tc.points, terms.Estimate.Points, tc.model)
	}
	input := CanvasEstimateRequest{Model: "wan3.0-video", Spec: "720p", Usage: CanvasUsage{Output: 5}}
	paid := PointBatch{Source: "recharge", Remaining: 100, PriceCents: 320, PricePoints: 100}
	terms, err := cfg.estimate(input, []PointBatch{paid})
	require.NoError(t, err)
	profit, err := terms.profit("0.25")
	require.NoError(t, err)
	assert.Equal(t, "2.75000000", profit)
	free.Remaining = 20
	terms, err = cfg.estimate(input, []PointBatch{free, paid})
	require.NoError(t, err)
	profit, err = terms.profit("0.25")
	require.NoError(t, err)
	assert.Equal(t, "2.11800000", profit)
	_, err = terms.profit("")
	require.ErrorIs(t, err, ErrPointInput)
	paid.PriceCents = 321
	terms, err = cfg.estimate(input, []PointBatch{free, paid})
	require.NoError(t, err)
	// 20×0.032 后剩余 2.36 元。按 0.0321 元/分扣 74 分，利润扣除渠道成本。
	assert.EqualValues(t, 94, terms.Estimate.Points)
	profit, err = terms.profit("0.25")
	require.NoError(t, err)
	assert.Equal(t, "2.12540000", profit)
	input.Usage.Output = math.MaxInt64
	_, err = cfg.estimate(input, []PointBatch{free})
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
	for i, n := range []int64{3, 97} {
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
	assert.EqualValues(t, 7, frozen.Estimate.Points)
	details, total, err := CanvasDetails(ctx, user.Id, CanvasDetailQuery{Tab: "spent", TaskType: "image"})
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	assert.Equal(t, first.PublicID(), details[0].TaskID)
	assert.Equal(t, "3", details[0].Points)
	assert.Equal(t, "4", details[1].Points)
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
	require.NoError(t, first.Finish("success", 200, "application/json", "", nil))
	settled, err := ReadCanvasCharge(ctx, user.Id, first.ID)
	require.NoError(t, err)
	assert.EqualValues(t, 7, settled.ChargedPoints)
	assert.Equal(t, "settled", settled.Status)
	require.NoError(t, DB.Model(&PointBatch{}).Where("user_id=?", user.Id).Update("expires_at", 1).Error)
	require.NoError(t, second.Finish("failed", 400, "", "", nil))
	require.Error(t, second.Finish("failed", 400, "", "", nil))
	refunded, err := ReadCanvasCharge(ctx, user.Id, second.ID)
	require.NoError(t, err)
	assert.Equal(t, "refunded", refunded.Status)
	assert.EqualValues(t, 23, refunded.ReturnedPoints)
	balance, err := ApplyPoints(ctx, user.Id, user.Id, PointCommand{Action: "balance"})
	require.NoError(t, err)
	assert.Zero(t, balance.Frozen)
	assert.Zero(t, balance.Balance)
}

// TestCanvasPriceLastBatch 首批余款小于半分仍按金额转入下一批，最少一分约束只应用于整笔。
func TestCanvasPriceLastBatch(t *testing.T) {
	cfg := defaultCanvasPricing()
	in := CanvasEstimateRequest{Model: "doubao-seedream-5-5", Usage: CanvasUsage{Output: 1}}
	// 单张 0.23 元，首批 2 分共 0.22 元，剩余 0.01 元用不同的末批单价结算。
	first := PointBatch{Source: "member", Remaining: 2, PriceCents: 22, PricePoints: 2}
	for _, tc := range []struct {
		cents, available, want int64
		enough                 bool
	}{
		{10, 100, 12, true},
		{10, 9, 12, false},
		{200, 100, 3, true},
		{300, 100, 2, true},
	} {
		last := PointBatch{Source: "recharge", Remaining: tc.available, PriceCents: tc.cents, PricePoints: 100}
		terms, err := cfg.estimate(in, []PointBatch{first, last})
		require.NoError(t, err)
		assert.Equal(t, tc.want, terms.Estimate.Points)
		assert.Equal(t, tc.enough, terms.Estimate.Sufficient)
	}
	// 极小单价造成总积分超过 int64 上限时，必须拒绝而不能产生负扣费。
	cfg.FreeUnitPrice = "0.0000000000000000000001"
	_, err := cfg.estimate(in, []PointBatch{{Source: "login", Remaining: math.MaxInt64}})
	require.ErrorIs(t, err, ErrPointInput)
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
	require.ErrorIs(t, err, ErrCanvasPending)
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
	assert.EqualValues(t, 94, charge.ReturnedPoints)
	balance, err := ApplyPoints(ctx, u.Id, u.Id, PointCommand{Action: "balance"})
	require.NoError(t, err)
	assert.EqualValues(t, 100, balance.Balance)
	assert.Zero(t, balance.Frozen)
	in.Meter = nil
	in.RequestHash = "legacy"
	legacy, _, err := BeginCompatRequest(ctx, in)
	require.NoError(t, err)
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
	// 步骤1：未提供有效上限时禁止受理，不允许用时长推算实际 token。
	for _, invalid := range []string{"", "-1", "0", "1073741824", "invalid"} {
		t.Setenv("CANVAS_VIDEO_MAX_TOKENS", invalid)
		_, _, err := BeginCompatRequest(ctx, req)
		require.ErrorIs(t, err, ErrCanvasPending)
	}
	t.Setenv("CANVAS_VIDEO_MAX_TOKENS", "100000")
	require.NoError(t, grantCanvasGift(DB, uid, false, *now))
	for _, g := range []PointCommand{
		{Source: "member", RequestKey: "restricted", Amount: 200, PriceCents: 100, PricePoints: 200, CanvasModels: []string{"wan3.0-video"}},
		{Source: "member", RequestKey: "eligible", Amount: 30, PriceCents: 120, PricePoints: 30, CanvasModels: []string{video}},
		{Source: "recharge", RequestKey: "pack", Amount: 180, PriceCents: 360, PricePoints: 180},
	} {
		g.Canvas, g.Action, g.ExpiresAt = true, "grant", now.Add(time.Hour).Unix()
		_, err := ApplyPoints(ctx, uid, uid, g)
		require.NoError(t, err)
	}
	// 步骤2：4.60 元依次抵扣免费 20×0.032、会员 30×0.04、充值 138×0.02。限制模型的 200 分保持不动。
	quote, err := QuoteCanvasPoints(ctx, uid, CanvasEstimateRequest{Model: video, Spec: "720p", Usage: CanvasUsage{VideoWithoutInput: 100000}})
	require.NoError(t, err)
	assert.EqualValues(t, 188, quote.Points)
	row, created, err := BeginCompatRequest(ctx, req)
	require.NoError(t, err)
	require.True(t, created)
	assert.Equal(t, quote, row.CanvasTerms.Data.Estimate)
	require.NoError(t, row.Finish("accepted", 200, "application/json", "video-task", nil))
	balance, _, err := CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, CanvasBalance{Total: 242, Member: 200, Recharge: 42}, balance)
	// 步骤3：受理后改价、调整消费顺序、重启并改冻额上限，不得影响原任务。
	cfg := defaultCanvasPricing()
	cfg.FreeUnitPrice = "0.01"
	for i := range cfg.Items {
		if cfg.Items[i].Model == video {
			cfg.Items[i].Multiplier = "2"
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
	_, err = loaded.CompleteVideo(ctx, body, &CanvasUsage{VideoWithoutInput: 100001})
	require.ErrorIs(t, err, ErrPointConflict)
	_, err = loaded.CompleteVideo(ctx, body, &CanvasUsage{VideoWithInput: 30000})
	require.ErrorIs(t, err, ErrPointConflict)
	held, err := ReadCanvasCharge(ctx, uid, row.ID)
	require.NoError(t, err)
	assert.Equal(t, "review", held.Status)
	assert.Nil(t, held.Actual)
	// 步骤4：1.38 元按原价扣 20 免费和 18.5 舍入后的 19 会员分，退 11 会员及 138 充值分。
	_, err = loaded.CompleteVideo(ctx, body, &CanvasUsage{VideoWithoutInput: 30000})
	require.NoError(t, err)
	_, err = loaded.CompleteVideo(ctx, body, &CanvasUsage{VideoWithoutInput: 60000})
	require.NoError(t, err)
	final, err := ReadCanvasCharge(ctx, uid, row.ID)
	require.NoError(t, err)
	assert.Equal(t, quote, final.Estimate)
	require.NotNil(t, final.Actual)
	assert.EqualValues(t, 30000, final.Actual.Usage.VideoWithoutInput)
	assert.Equal(t, "1.38000000", final.Actual.Amount)
	assert.EqualValues(t, 39, final.Actual.Points)
	assert.EqualValues(t, 39, final.ChargedPoints)
	assert.EqualValues(t, 149, final.ReturnedPoints)
	assert.Equal(t, "partial", final.Status)
	balance, _, err = CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, CanvasBalance{Total: 391, Member: 211, Recharge: 180}, balance)
	saved, err := ReadCompatRequest(ctx, uid, req.TokenID, row.ID)
	require.NoError(t, err)
	profit, err := saved.CanvasTerms.Data.profit("0.1")
	require.NoError(t, err)
	assert.Equal(t, "0.66000000", profit)
	// 新请求改用含视频列 28×2×0.01，按照新顺序从充值分扣 28 分。
	req.RequestHash = "with_input"
	req.Meter = &CanvasUsage{Output: 5, VideoWithInput: 1}
	next, _, err := BeginCompatRequest(ctx, req)
	require.NoError(t, err)
	assert.EqualValues(t, 10000, next.CanvasTerms.Data.Estimate.Usage.VideoWithInput)
	assert.EqualValues(t, 28, next.CanvasTerms.Data.Estimate.Points)
	require.NoError(t, next.Finish("failed", 502, "", "", nil))
	after, _, err := CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, balance, after)
}
