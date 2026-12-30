package model

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// canvasLedgerFixture 为每次验收提供独立 SQLite 文件和可控业务时间，不读外部测试库。
func canvasLedgerFixture(t *testing.T) (int, *time.Time) {
	t.Helper()
	t.Setenv("YH_TEST_MYSQL_PASSWORD", "")
	ledgerDB(t)
	now := time.Date(2026, 12, 21, 23, 59, 59, 0, billingZone)
	DB = DB.Session(&gorm.Session{NowFunc: func() time.Time { return now }})
	require.NoError(t, InitCanvasMembership())
	user := User{Username: "point_owner"}
	require.NoError(t, user.Insert())
	return user.Id, &now
}

// TestCanvasBatchLocksPriceAndDiscount 验证赠礼改价、两类购买批次及旧批次补齐折扣。
func TestCanvasBatchLocksPriceAndDiscount(t *testing.T) {
	uid, now := canvasLedgerFixture(t)
	admin := User{Username: "price_editor", Role: common.RoleAdminUser}
	require.NoError(t, admin.Insert())
	require.NoError(t, grantCanvasGift(DB, uid, true, *now))
	pricing := defaultCanvasPricing()
	for _, value := range []string{"", "0", "-0.01", "0.000000004"} {
		pricing.FreeUnitPrice = value
		_, err := SaveCanvasPricing(t.Context(), admin.Id, pricing)
		require.ErrorIs(t, err, ErrPointInput)
	}
	pricing.FreeUnitPrice = "0.035000005"
	saved, err := SaveCanvasPricing(t.Context(), admin.Id, pricing)
	require.NoError(t, err)
	require.Equal(t, "0.03500001", saved.FreeUnitPrice)
	require.NoError(t, grantCanvasGift(DB, uid, false, *now))
	for _, cmd := range []PointCommand{
		{Source: "member", Amount: 30, PriceCents: 135, PricePoints: 30},
		{Source: "recharge", Amount: 30, PriceRatio: "1/30"},
	} {
		cmd.Action, cmd.Canvas, cmd.RequestKey, cmd.ExpiresAt = "grant", true, cmd.Source, now.Add(time.Hour).Unix()
		_, err := ApplyPoints(t.Context(), uid, uid, cmd)
		require.NoError(t, err)
	}
	for pass := range 2 {
		var batches []PointBatch
		require.NoError(t, DB.Where("user_id=?", uid).Order("id").Find(&batches).Error)
		require.Len(t, batches, 4)
		for i, want := range [][2]string{
			{"0.03200000", "0.64000000"},
			{"0.03500001", "0.70000020"},
			{"0.04500000", "0.90000000"},
			{"0.03333333", "0.66666660"},
		} {
			assert.Equal(t, want[0], batches[i].UnitPrice)
			assert.Equal(t, want[1], batches[i].Discount)
		}
		if pass == 0 {
			// 旧赠礼只缺折扣，不得按现价重算。旧购买批次则同时缺少单价和折扣。
			require.NoError(t, DB.Model(&PointBatch{}).Where("user_id=?", uid).UpdateColumn("discount", nil).Error)
			require.NoError(t, DB.Model(&PointBatch{}).Where("user_id=? AND source='member'", uid).UpdateColumn("unit_price", "").Error)
			require.NoError(t, InitCanvasMembership())
			require.NoError(t, InitCanvasMembership())
		}
	}
}

func TestCanvasIgnoresInactiveBatchWithRemainingPoints(t *testing.T) {
	uid, now := canvasLedgerFixture(t)
	require.NoError(t, grantCanvasGift(DB, uid, true, *now))
	for _, status := range []string{"cleared", "expired"} {
		require.NoError(t, DB.Model(&PointBatch{}).Where("user_id=?", uid).UpdateColumn("status", status).Error)
		batches, err := CanvasBatches(DB, uid)
		require.NoError(t, err)
		require.Empty(t, batches)
		page, err := CanvasAccountEntries(t.Context(), uid, false, CanvasAdminFilter{Page: 1, PageSize: 20})
		require.NoError(t, err)
		require.Len(t, page.Items, 1)
		require.Equal(t, status, page.Items[0].Status)
		require.Zero(t, *page.Items[0].Remaining)
	}
}

// TestCanvasGiftDays 验证注册、首登幂等，开关、到期边界与同日关闭再打开不补发。
func TestCanvasGiftDays(t *testing.T) {
	uid, now := canvasLedgerFixture(t)
	ctx := t.Context()
	admin := User{Username: "point_admin", Role: common.RoleAdminUser}
	require.NoError(t, admin.Insert())
	require.NoError(t, grantCanvasGift(DB, uid, true, *now))
	require.NoError(t, grantCanvasGift(DB, uid, true, *now))
	done := make(chan error, 2)
	for range 2 {
		go func() { done <- grantCanvasGift(DB, uid, false, *now) }()
	}
	require.NoError(t, <-done)
	require.NoError(t, <-done)
	balance, order, err := CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, CanvasBalance{Total: 100, Free: 100}, balance)
	assert.Equal(t, []string{"free", "member", "recharge"}, order)
	items, n, err := CanvasDetails(ctx, uid, CanvasDetailQuery{Tab: "earned", From: now.Unix(), Until: now.Unix() + 1})
	require.NoError(t, err)
	require.Len(t, items, 2)
	assert.EqualValues(t, 2, n)
	assert.Equal(t, "login", items[0].Source)
	assert.Equal(t, now.Unix()+1, items[0].ExpiresAt)
	assert.Equal(t, "register", items[1].Source)
	assert.Equal(t, now.AddDate(0, 0, 31).Unix(), items[1].ExpiresAt)
	registerEnd := items[1].ExpiresAt
	*now = now.Add(time.Second)
	cfg, err := ReadCanvasBenefits(DB)
	require.NoError(t, err)
	cfg.RegisterEnabled, cfg.LoginEnabled = false, false
	require.NoError(t, SaveCanvasBenefits(ctx, admin.Id, cfg))
	require.NoError(t, grantCanvasGift(DB, uid, false, *now))
	require.NoError(t, grantCanvasGift(DB, admin.Id, true, *now))
	balance, _, err = CanvasBalanceFor(ctx, admin.Id)
	require.NoError(t, err)
	assert.Zero(t, balance.Total)
	cfg.Revision++
	cfg.RegisterEnabled, cfg.LoginEnabled = true, true
	cfg.RegisterDays, cfg.RegisterPoints, cfg.LoginPoints = 2, 50, 25
	require.NoError(t, SaveCanvasBenefits(ctx, admin.Id, cfg))
	require.NoError(t, grantCanvasGift(DB, uid, false, *now))
	balance, _, err = CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.EqualValues(t, 80, balance.Total)
	*now = now.AddDate(0, 0, 1)
	require.NoError(t, grantCanvasGift(DB, uid, false, *now))
	balance, _, err = CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.EqualValues(t, 105, balance.Total)
	*now = time.Unix(registerEnd, 0).In(billingZone)
	balance, _, err = CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Zero(t, balance.Total)
	var expired int64
	require.NoError(t, DB.Model(&PointRecord{}).Where("user_id=? AND action=?", uid, "expire").Count(&expired).Error)
	assert.EqualValues(t, 3, expired)
}

// TestCanvasPointAllocation 覆盖跨类、同日排序、自定义消费顺序、失败部分冲正及明细分页。
func TestCanvasPointAllocation(t *testing.T) {
	uid, now := canvasLedgerFixture(t)
	ctx := t.Context()
	other := User{Username: "another_user"}
	require.NoError(t, other.Insert())
	_, err := ApplyPoints(ctx, uid, uid, PointCommand{Action: "grant", RequestKey: "historical", Amount: 500})
	require.NoError(t, err)
	require.NoError(t, grantCanvasGift(DB, uid, true, *now))
	require.NoError(t, grantCanvasGift(DB, uid, false, *now))
	for _, c := range []struct {
		source, key   string
		points, hours int64
	}{
		{"member", "member", 50, 100}, {"recharge", "first", 20, 46}, {"recharge", "second", 30, 25}, {"recharge", "third", 10, 22},
	} {
		_, err = ApplyPoints(ctx, uid, uid, PointCommand{Canvas: true, Action: "grant", Source: c.source, RequestKey: c.key,
			Amount: c.points, PricePoints: c.points, PriceCents: 100, ExpiresAt: now.Add(time.Duration(c.hours) * time.Hour).Unix()})
		require.NoError(t, err)
	}
	balance, _, err := CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, CanvasBalance{Total: 210, Free: 100, Member: 50, Recharge: 60}, balance)
	batches, err := CanvasBatches(DB, uid)
	require.NoError(t, err)
	var order []int64
	for _, b := range batches {
		order = append(order, b.Remaining)
	}
	require.Equal(t, []int64{20, 80, 50, 10, 30, 20}, order)

	// 旧账和新账只允许消耗本范围批次。
	_, err = ApplyPoints(ctx, uid, uid, PointCommand{Action: "debit", Amount: 501, RequestKey: "old_debit"})
	require.ErrorIs(t, err, ErrPointBalance)
	cmd := PointCommand{Canvas: true, Action: "freeze", Amount: 211, RequestKey: "canvas_hold_1", TaskType: "video", TaskID: "shot1", Model: "wan3.0-video", Project: "样片", Detail: "720p · 5秒"}
	_, err = ApplyPoints(ctx, uid, uid, cmd)
	require.ErrorIs(t, err, ErrPointBalance)
	cmd.Amount = 110
	first, err := ApplyPoints(ctx, uid, uid, cmd)
	require.NoError(t, err)
	same, err := ApplyPoints(ctx, uid, uid, cmd)
	require.NoError(t, err)
	assert.Equal(t, first.Entry.ID, same.Entry.ID)
	require.ErrorIs(t, SetCanvasOrder(ctx, uid, []string{"free", "free", "recharge"}), ErrPointInput)
	require.NoError(t, SetCanvasOrder(ctx, uid, []string{"recharge", "member", "free"}))
	cmd.TaskID, cmd.RequestKey, cmd.Amount = "shot2", "canvas_hold_2", 15
	second, err := ApplyPoints(ctx, uid, uid, cmd)
	require.NoError(t, err)
	balance, _, err = CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, CanvasBalance{Total: 85, Member: 40, Recharge: 45}, balance)
	require.NoError(t, SetCanvasOrder(ctx, uid, []string{"free", "member", "recharge"}))

	// 零点后第一镜头失败，20 登录分虽已冲正但不得恢复为可用余额。第二镜头只退结算差额。
	*now = now.Add(time.Second)
	require.NoError(t, InitPoints())
	require.NoError(t, InitCanvasMembership())
	refund := PointCommand{Canvas: true, Action: "release", RequestKey: "canvas_release_1", DebitRecordID: first.Entry.ID}
	_, err = ApplyPoints(ctx, other.Id, other.Id, refund)
	require.ErrorIs(t, err, ErrPointInput)
	released, err := ApplyPoints(ctx, uid, uid, refund)
	require.NoError(t, err)
	assert.EqualValues(t, 90, released.Entry.Delta)
	_, err = ApplyPoints(ctx, uid, uid, refund)
	require.NoError(t, err)
	refund.RequestKey = "canvas_release_again"
	_, err = ApplyPoints(ctx, uid, uid, refund)
	require.ErrorIs(t, err, ErrPointConflict)
	_, err = ApplyPoints(ctx, uid, uid, PointCommand{Canvas: true, Action: "settle", Amount: 11, RequestKey: "canvas_settle_2", DebitRecordID: second.Entry.ID})
	require.NoError(t, err)
	balance, preference, err := CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, []string{"free", "member", "recharge"}, preference)
	assert.Equal(t, CanvasBalance{Total: 179, Free: 80, Member: 50, Recharge: 49}, balance)
	p := CanvasDetailQuery{Tab: "spent", TaskType: "video", Model: cmd.Model, From: now.Unix(), Until: now.Unix() + 1, Page: 2, PageSize: 2}
	rows, n, err := CanvasDetails(ctx, uid, p)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.EqualValues(t, 4, n)
	p.PageSize = 0
	all, n, err := CanvasDetails(ctx, uid, p)
	require.NoError(t, err)
	require.Len(t, all, 4)
	assert.EqualValues(t, 4, n)
	assert.Equal(t, rows, all[2:])
	assert.Equal(t, "4", all[0].Points)
	assert.Equal(t, "refund", all[1].Action)
	assert.Equal(t, "20", all[1].Points)
	assert.Equal(t, now.Unix(), all[1].ExpiresAt)
	assert.Equal(t, "shot1", all[1].TaskID)
	assert.Equal(t, strconv.FormatInt(first.Entry.ID, 10), all[1].OriginalID)
	expired, count, err := CanvasDetails(ctx, uid, CanvasDetailQuery{Tab: "expired", Source: "login", From: now.Unix(), Until: now.Unix() + 1})
	require.NoError(t, err)
	require.Len(t, expired, 1)
	assert.EqualValues(t, 1, count)
	assert.Equal(t, all[1].BatchID, expired[0].BatchID)
	assert.Equal(t, "每日登录", expired[0].Detail)
	assert.Equal(t, "20", expired[0].OriginalPoints)
	assert.Equal(t, "20", expired[0].Points)
	assert.Equal(t, now.Unix(), expired[0].Time)
	empty, n, err := CanvasDetails(ctx, other.Id, p)
	require.NoError(t, err)
	assert.Empty(t, empty)
	assert.Zero(t, n)
	p.Model = "other"
	empty, _, err = CanvasDetails(ctx, uid, p)
	require.NoError(t, err)
	assert.Empty(t, empty)
}

// TestCanvasPointExpiredHistory 直接打开过期页按原批时间清算，按实际分录分页并排除旧钱包。
func TestCanvasPointExpiredHistory(t *testing.T) {
	uid, now := canvasLedgerFixture(t)
	ctx := t.Context()
	start := now.Unix()
	require.NoError(t, grantCanvasGift(DB, uid, true, *now))
	require.NoError(t, grantCanvasGift(DB, uid, false, *now))
	_, err := ApplyPoints(ctx, uid, uid, PointCommand{Action: "grant", Amount: 200, ExpiresAt: start + 1, RequestKey: "legacy"})
	require.NoError(t, err)
	hold, err := ApplyPoints(ctx, uid, uid, PointCommand{Canvas: true, Action: "freeze", Amount: 12, RequestKey: "canvas_hold", TaskID: "task", TaskType: "image", Model: "x"})
	require.NoError(t, err)
	*now = now.AddDate(0, 0, 32)
	// 延迟清算后登录余量 8 分过期，退回时另有原冻结中的 12 分已失效。
	rows, n, err := CanvasDetails(ctx, uid, CanvasDetailQuery{Tab: "expired", Page: 2, PageSize: 1})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.EqualValues(t, 2, n)
	assert.Equal(t, "8", rows[0].Points)
	assert.Equal(t, start+1, rows[0].Time)
	assert.Equal(t, start, rows[0].EffectiveAt)
	cmd := PointCommand{Canvas: true, Action: "release", RequestKey: "release", DebitRecordID: hold.Entry.ID}
	for range 2 {
		_, err = ApplyPoints(ctx, uid, uid, cmd)
		require.NoError(t, err)
	}
	rows, n, err = CanvasDetails(ctx, uid, CanvasDetailQuery{Tab: "expired", Source: "login"})
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.EqualValues(t, 2, n)
	assert.NotEqual(t, rows[0].ID, rows[1].ID)
	assert.Equal(t, rows[0].BatchID, rows[1].BatchID)
	assert.Equal(t, "12", rows[0].Points)
	assert.Equal(t, "8", rows[1].Points)
	assert.Equal(t, "20", rows[0].OriginalPoints)
	all, err := ApplyPoints(ctx, uid, uid, PointCommand{Action: "balance"})
	require.NoError(t, err)
	assert.Zero(t, all.Balance)
	assert.Zero(t, all.Frozen)
}

// TestCanvasPointCompetition 同一批积分仅够一笔请求，旧接口不可用退款路径解开画布扣减。
func TestCanvasPointCompetition(t *testing.T) {
	uid, now := canvasLedgerFixture(t)
	ctx := t.Context()
	require.NoError(t, grantCanvasGift(DB, uid, true, *now))
	type outcome struct {
		result PointResult
		err    error
	}
	done := make(chan outcome, 2)
	for i := range 2 {
		go func() {
			key := fmt.Sprint("debit_", i)
			result, err := ApplyPoints(ctx, uid, uid, PointCommand{Action: "debit", Canvas: true, TaskID: key, TaskType: "image", Model: "test", RequestKey: key, Amount: 65})
			done <- outcome{result, err}
		}()
	}
	first, second := <-done, <-done
	if first.err != nil {
		first, second = second, first
	}
	require.NoError(t, first.err)
	require.ErrorIs(t, second.err, ErrPointBalance)
	refund := PointCommand{Action: "refund", RequestKey: "manual_return", DebitRecordID: first.result.Entry.ID}
	_, err := ApplyPoints(ctx, uid, uid, refund)
	require.ErrorIs(t, err, ErrPointInput)
	balance, _, err := CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.EqualValues(t, 15, balance.Total)
}

// TestCanvasGiftFailureIsolation 流水故障不影响建号，面板按原配置补发，跨日不恢复失效赠分。
func TestCanvasGiftFailureIsolation(t *testing.T) {
	uid, now := canvasLedgerFixture(t)
	ctx := t.Context()
	admin := User{Username: "gift_admin", Role: common.RoleAdminUser}
	require.NoError(t, admin.Insert())
	require.NoError(t, DB.Callback().Create().Before("gorm:create").Register("test:canvas_flow_failure", func(tx *gorm.DB) {
		if tx.Statement.Table == "point_flow" {
			tx.AddError(ErrDatabase)
		}
	}))
	user, err := CreateLocalAccount(ctx, "local_gift_failure", "demo-password")
	require.NoError(t, err)
	GrantCanvasLoginGift(user.Id)
	GrantCanvasLoginGift(uid)
	require.NoError(t, DB.Callback().Create().Remove("test:canvas_flow_failure"))
	verified, err := VerifyLocalAccount(ctx, user.Username, "demo-password")
	require.NoError(t, err)
	require.Equal(t, user.Id, verified.Id)
	before, err := ApplyPoints(ctx, user.Id, user.Id, PointCommand{Action: "balance"})
	require.NoError(t, err)
	require.Zero(t, before.Balance)
	cfg, err := ReadCanvasBenefits(DB)
	require.NoError(t, err)
	cfg.RegisterPoints, cfg.RegisterDays, cfg.LoginPoints = 200, 7, 5
	require.NoError(t, SaveCanvasBenefits(ctx, admin.Id, cfg))
	GrantCanvasLoginGift(user.Id)
	for range 2 {
		got, _, err := CanvasBalanceFor(ctx, user.Id)
		require.NoError(t, err)
		assert.EqualValues(t, 100, got.Free)
	}
	earned, n, err := CanvasDetails(ctx, user.Id, CanvasDetailQuery{Tab: "earned"})
	require.NoError(t, err)
	require.Len(t, earned, 2)
	assert.EqualValues(t, 2, n)
	assert.Equal(t, "login", earned[0].Source)
	assert.Equal(t, now.Unix()+1, earned[0].ExpiresAt)
	assert.Equal(t, "register", earned[1].Source)
	assert.Equal(t, now.AddDate(0, 0, 31).Unix(), earned[1].ExpiresAt)
	*now = now.Add(time.Second)
	got, _, err := CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Zero(t, got.Free)
	GrantCanvasLoginGift(uid)
	got, _, err = CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.EqualValues(t, 5, got.Free)
}

// TestCanvasPricedBatchExpiry 首批仍有效时，后续批次跨过到期日也须拒绝旧报价扣款。
func TestCanvasPricedBatchExpiry(t *testing.T) {
	uid, now := canvasLedgerFixture(t)
	ctx := t.Context()
	require.NoError(t, grantCanvasGift(DB, uid, true, *now))
	for i, expiry := range []time.Time{now.Add(time.Second), now.Add(time.Hour)} {
		_, err := ApplyPoints(ctx, uid, uid, PointCommand{Canvas: true, Action: "grant", RequestKey: fmt.Sprint("member_", i), Source: "member", Amount: 30, ExpiresAt: expiry.Unix(), PriceCents: 100, PricePoints: 30})
		require.NoError(t, err)
	}
	priced, err := CanvasBatches(DB, uid)
	require.NoError(t, err)
	require.Len(t, priced, 3)
	*now = now.Add(time.Second)
	_, err = ApplyPoints(ctx, uid, uid, PointCommand{Canvas: true, Action: "freeze", RequestKey: "canvas_stale", TaskType: "video", TaskID: "old", Model: "test", Amount: 90, PricedBatches: priced})
	require.ErrorIs(t, err, ErrPointConflict)
	got, _, err := CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, CanvasBalance{Total: 110, Free: 80, Member: 30}, got)
}

// TestCanvasPointLegacyQuote 旧钱包仍汇总全部批次，旧计费仅允许扣原来源，NULL 与空来源必须继续可用。
func TestCanvasPointLegacyQuote(t *testing.T) {
	t.Setenv("YH_TEST_MYSQL_PASSWORD", "")
	_, user, change := billingFixture(t)
	require.NoError(t, InitCanvasMembership())
	ctx := t.Context()
	uid := user.Id
	require.NoError(t, grantCanvasGift(DB, uid, true, DB.NowFunc()))
	wallet, err := UserWallet(ctx, uid)
	require.NoError(t, err)
	assert.EqualValues(t, 80, wallet.Balance)
	req := ConsumeRequest{RequestID: "legacy_buy", Prompt: "test", Quantity: 1, Code: change.Price.Code}
	_, _, err = ReserveConsumption(ctx, uid, req, false)
	require.ErrorIs(t, err, ErrPointBalance)
	for i, source := range []any{nil, ""} {
		rec, e := ApplyPoints(ctx, uid, uid, PointCommand{Action: "grant", Amount: 10, RequestKey: fmt.Sprint("legacy_", i)})
		require.NoError(t, e)
		require.NoError(t, DB.Model(&PointBatch{}).Where("point_record_id=?", rec.Entry.ID).UpdateColumn("source", source).Error)
	}
	offer, _, err := ReserveConsumption(ctx, uid, req, false)
	require.NoError(t, err)
	assert.EqualValues(t, 20, offer.Points)
	req.Quote = offer.Quote
	_, order, err := ReserveConsumption(ctx, uid, req, true)
	require.NoError(t, err)
	assert.EqualValues(t, 20, order.Points)
	got, _, err := CanvasBalanceFor(ctx, uid)
	require.NoError(t, err)
	assert.Equal(t, CanvasBalance{Total: 80, Free: 80}, got)
	wallet, err = UserWallet(ctx, uid)
	require.NoError(t, err)
	assert.EqualValues(t, 80, wallet.Balance)
	assert.EqualValues(t, 20, wallet.Frozen)
}
