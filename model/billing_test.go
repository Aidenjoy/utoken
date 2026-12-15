package model

import (
	"crypto/sha256"
	"fmt"
	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"testing"
	"time"
)

// TestBillingUnits 覆盖计价边界、套餐完整性与不支持的计费单位。
func TestBillingUnits(t *testing.T) {
	p := ModelPrice{Capability: "video", Spec: "720p", Maximum: 10, Unit: "second", Price: 50, Cost: 9}
	amount, cost, err := p.Calculate(5)
	require.NoError(t, err)
	assert.EqualValues(t, 250, amount)
	assert.EqualValues(t, 45, cost)
	for _, n := range []int64{-1, 0, 11, 1 << 62} {
		_, _, err = p.Calculate(n)
		require.ErrorIs(t, err, ErrBilling)
	}
	p.Price = 1 << 62
	_, _, err = p.Calculate(5)
	require.ErrorIs(t, err, ErrBilling)
	p.Price = 10
	for _, unit := range []string{"package", "image", "token"} {
		p.Unit = unit
		_, _, err = p.Calculate(5)
		require.ErrorIs(t, err, ErrBilling)
	}
}

// billingFixture 在独立库注册仅限测试用户的已核验回环凭证及计价版本。
func billingFixture(t *testing.T) (*User, *User, BillingChange) {
	root, u, _ := activityFixture(t)
	prev := common.CryptoSecret
	common.CryptoSecret = "test-only"
	t.Cleanup(func() { common.CryptoSecret = prev; billingReady.Store(false) })
	require.NoError(t, InitBilling())
	t.Setenv("CREATIVE_MODEL_ALLOWED_HOSTS", "127.0.0.1")
	key := "platform-test-only"
	base := "http://127.0.0.1:39555"
	t.Setenv("YH_PLATFORM_BINDINGS", fmt.Sprintf("test|%s|%x", base, sha256.Sum256([]byte(key))))
	ctx := t.Context()
	var cfg BillingConfig
	require.NoError(t, DB.First(&cfg).Error)
	code := fmt.Sprintf("m%d", u.Id)
	in := BillingChange{Reason: "test", Confirm: true, RequestID: code + "policy", Revision: cfg.Revision, Policy: BillingPolicy{Enabled: true, Image: true, Director: true, Legacy: true, Default: "legacy", DailyCost: 100000, UserJobs: 3, MaxPoints: 500, UserPoints: 500, DailyPoints: 100000, Users: []int{u.Id, root.Id}}}
	require.NoError(t, SaveBilling(ctx, root, "policy", in))
	in.Revision = 0
	in.Key = key
	in.RequestID = code + "service"
	in.Service = PlatformService{Code: code, Name: code, Account: "test", BaseURL: base, Status: "on", DailyCost: 100, Jobs: 3}
	in.Service.Models.Data = []string{code}
	require.ErrorIs(t, SaveBilling(ctx, u, "service", in), ErrOperation)
	require.NoError(t, SaveBilling(ctx, root, "service", in))
	in.Key = ""
	in.RequestID = code + "price"
	in.Price = ModelPrice{Code: code, Service: code, Model: code, Spec: "1024x1024", Unit: "image", Capability: "image", Status: "on", Price: 20, Maximum: 1, Cost: 10, DailyCost: 10, Jobs: 2}
	require.NoError(t, SaveBilling(ctx, root, "price", in))
	return root, u, in
}

// TestBillingCompetition 由两个进程代表不同用户竞争仅能覆盖一笔的模型成本预算。
func TestBillingCompetition(t *testing.T) {
	ctx := t.Context()
	if raw := os.Getenv("YH_BILL_REQUEST"); raw != "" {
		ledgerDB(t)
		billingReady.Store(true)
		common.CryptoSecret = "test-only"
		var req ConsumeRequest
		require.NoError(t, common.UnmarshalJsonStr(raw, &req))
		uid, err := strconv.Atoi(os.Getenv("YH_BILL_UID"))
		require.NoError(t, err)
		_, _, err = ReserveConsumption(ctx, uid, req, true)
		if err != nil {
			require.ErrorIs(t, err, ErrCapacity)
		}
		return
	}
	root, u, in := billingFixture(t)
	req := ConsumeRequest{RequestID: "buy", Prompt: "test", Quantity: 1, Code: in.Price.Code}
	_, _, err := ReserveConsumption(ctx, u.Id, req, false)
	require.ErrorIs(t, err, ErrPointBalance)
	ids := []int{root.Id, u.Id}
	requests := []ConsumeRequest{}
	for _, uid := range ids {
		_, err := ApplyPoints(ctx, uid, uid, PointCommand{Action: "grant", Amount: 30, RequestKey: "a"})
		require.NoError(t, err)
		offer, _, err := ReserveConsumption(ctx, uid, req, false)
		require.NoError(t, err)
		req.Quote = offer.Quote
		requests = append(requests, req)
	}
	if os.Getenv("YH_TEST_MYSQL_PASSWORD") != "" {
		var cmds []*exec.Cmd
		for i, uid := range ids {
			raw, err := common.Marshal(requests[i])
			require.NoError(t, err)
			cmd := exec.Command(os.Args[0], "-test.run=^TestBillingCompetition$")
			cmd.Env = append(os.Environ(), fmt.Sprint("YH_CHILD=", 70+i), "YH_BILL_REQUEST="+string(raw), fmt.Sprint("YH_BILL_UID=", uid))
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			require.NoError(t, cmd.Start())
			cmds = append(cmds, cmd)
		}
		for _, cmd := range cmds {
			require.NoError(t, cmd.Wait())
		}
	} else {
		ch := make(chan error, 2)
		for i, id := range ids {
			go func() { _, _, err := ReserveConsumption(ctx, id, requests[i], true); ch <- err }()
		}
		for range ids {
			if err := <-ch; err != nil {
				require.ErrorIs(t, err, ErrCapacity)
			}
		}
	}
	var orders []ConsumeOrder
	require.NoError(t, DB.Where("model=?", req.Code).Find(&orders).Error)
	require.Len(t, orders, 1)
	o := orders[0]
	assert.Equal(t, "queued", o.Status)
	_, same, err := ReserveConsumption(ctx, o.UserID, requests[slices.Index(ids, o.UserID)], true)
	require.NoError(t, err)
	assert.Equal(t, o.ID, same.ID)
	w, err := UserWallet(ctx, o.UserID)
	require.NoError(t, err)
	assert.EqualValues(t, 10, w.Balance)
	assert.Equal(t, "0", w.Consumed)
	require.NoError(t, billingTx(ctx, func(tx *gorm.DB, _ *BillingConfig) error { return o.finish(tx, false) }))
	require.ErrorIs(t, billingTx(ctx, func(tx *gorm.DB, _ *BillingConfig) error { return o.finish(tx, false) }), ErrPointConflict)
	w, err = UserWallet(ctx, o.UserID)
	require.NoError(t, err)
	assert.EqualValues(t, 30, w.Balance)
}

// TestBillingRecovery 确认失败取消、批次过期、价格变更、停用和重复结算不会破坏余额。
func TestBillingRecovery(t *testing.T) {
	root, u, in := billingFixture(t)
	ctx := t.Context()
	_, err := ApplyPoints(ctx, u.Id, u.Id, PointCommand{Action: "grant", RequestKey: "g", Amount: 100, ExpiresAt: time.Now().Unix() + 500})
	require.NoError(t, err)
	req := ConsumeRequest{Code: in.Price.Code, Quantity: 1, Prompt: "test", RequestID: "case1"}
	offer, _, err := ReserveConsumption(ctx, u.Id, req, false)
	require.NoError(t, err)
	req.Quote = offer.Quote
	_, o, err := ReserveConsumption(ctx, u.Id, req, true)
	require.NoError(t, err)
	d := OrderDecision{ID: o.ID, RequestID: in.Price.Code + "cancel", Reason: "cancel", Confirm: true}
	require.ErrorIs(t, DecideOrder(ctx, root, "cancel", d), ErrOperation)
	require.NoError(t, DecideOrder(ctx, u, "cancel", d))
	req.RequestID = "case2"
	offer, _, err = ReserveConsumption(ctx, u.Id, req, false)
	require.NoError(t, err)
	req.Quote = offer.Quote
	in.Price.Price = 30
	in.Revision = 1
	in.RequestID += "new"
	require.NoError(t, SaveBilling(ctx, root, "price", in))
	_, _, err = ReserveConsumption(ctx, u.Id, req, true)
	require.ErrorIs(t, err, ErrQuote)
	offer, _, err = ReserveConsumption(ctx, u.Id, req, false)
	require.NoError(t, err)
	req.Quote = offer.Quote
	_, o, err = ReserveConsumption(ctx, u.Id, req, true)
	require.NoError(t, err)
	require.NoError(t, DB.Model(&PointBatch{}).Where("user_id=?", u.Id).Update("expires_at", 1).Error)
	require.NoError(t, InitBilling())
	job, err := ClaimConsumption(ctx)
	require.NoError(t, err)
	require.Equal(t, o.ID, job.ID)
	require.NoError(t, RecordConsumption(ctx, job, "unknown", "", nil))
	_, err = ClaimConsumption(ctx)
	require.NoError(t, err)
	d.ID = o.ID
	d.RequestID = in.Price.Code + "return"
	d.Evidence = "invoice123"
	require.NoError(t, DecideOrder(ctx, root, "refund", d))
	require.ErrorIs(t, DecideOrder(ctx, root, "refund", d), ErrOperation)
	w, err := UserWallet(ctx, u.Id)
	require.NoError(t, err)
	assert.Zero(t, w.Balance)
	var done ConsumeOrder
	require.NoError(t, DB.First(&done, o.ID).Error)
	assert.Equal(t, "refunded", done.Status)
	assert.Zero(t, done.Returned)
}

// TestBillingConcurrentFreeze 两个有效报价同时抢同一批次，只能产生一次冻结和结算。
func TestBillingConcurrentFreeze(t *testing.T) {
	root, u, in := billingFixture(t)
	ctx := t.Context()
	in.Price.DailyCost = 100
	in.Revision = 1
	in.RequestID += "limit"
	require.NoError(t, SaveBilling(ctx, root, "price", in))
	_, err := ApplyPoints(ctx, u.Id, u.Id, PointCommand{Action: "grant", Amount: 30, RequestKey: "start"})
	require.NoError(t, err)
	var requests []ConsumeRequest
	for _, id := range []string{"one", "two"} {
		req := ConsumeRequest{RequestID: id, Prompt: "test", Quantity: 1, Code: in.Price.Code}
		offer, _, err := ReserveConsumption(ctx, u.Id, req, false)
		require.NoError(t, err)
		req.Quote = offer.Quote
		requests = append(requests, req)
	}
	results := make(chan error, 2)
	for _, req := range requests {
		go func() { _, _, err := ReserveConsumption(ctx, u.Id, req, true); results <- err }()
	}
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	require.NoError(t, a)
	require.ErrorIs(t, b, ErrPointBalance)
	job, err := ClaimConsumption(ctx)
	require.NoError(t, err)
	require.Equal(t, u.Id, job.UserID)
	require.NoError(t, RecordConsumption(ctx, job, "unknown", "", nil))
	d := OrderDecision{ID: job.ID, RequestID: in.Price.Code + "manual", Evidence: "invoice123", Reason: "verified", Confirm: true}
	require.NoError(t, DecideOrder(ctx, root, "settle", d))
	d.RequestID += "again"
	require.ErrorIs(t, DecideOrder(ctx, root, "settle", d), ErrOperation)
	actual := int64(9)
	d.Actual = &actual
	require.NoError(t, DecideOrder(ctx, root, "cost", d))
	d.RequestID += "cost"
	require.ErrorIs(t, DecideOrder(ctx, root, "cost", d), ErrOperation)
	w, err := UserWallet(ctx, u.Id)
	require.NoError(t, err)
	assert.EqualValues(t, 10, w.Balance)
	assert.Zero(t, w.Frozen)
}
