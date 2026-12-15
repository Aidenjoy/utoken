package model

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestGrowthInvite 绑定依据为真实持久登录，拒绝历史、反向与自邀，重放不会重复入账。
func TestGrowthInvite(t *testing.T) {
	root, u, _ := activityFixture(t)
	old := common.CryptoSecret
	common.CryptoSecret = "fixture"
	t.Cleanup(func() { common.CryptoSecret = old })
	ctx := t.Context()
	in := activityDraft()
	r := &in.Rule
	r.Kind = "invitation"
	r.Category = "invite"
	r.Period = "cumulative"
	r.Trigger = "login"
	r.InviteDaily = 2
	r.InviteTotal = 3
	r.BindDays = 1
	r.FriendPoints = 5
	r.Tiers = "1:8"
	r.UserTotal = 50
	a := publishRule(t, root, in)
	code := InviteToken(a.ID, root.Id)
	require.ErrorIs(t, BindInvite(ctx, u.Id, code), ErrOperation)
	require.NoError(t, EnqueueLogin(ctx, u, time.Now()))
	require.ErrorIs(t, BindInvite(ctx, u.Id, InviteToken(a.ID, u.Id)), ErrOperation)
	require.NoError(t, BindInvite(ctx, u.Id, code))
	require.NoError(t, BindInvite(ctx, u.Id, code))
	require.ErrorIs(t, BindInvite(ctx, root.Id, InviteToken(a.ID, u.Id)), ErrOperation)
	for range 2 {
		require.NoError(t, RunGrowth(ctx))
		require.NoError(t, RunActivityBatch(ctx))
	}
	for uid, expected := range map[int]int64{root.Id: 28, u.Id: 5} {
		w, err := UserWallet(ctx, uid)
		require.NoError(t, err)
		assert.Equal(t, expected, w.Balance)
	}
}

// TestGrowthRedemption 两个独立用户竞争仅够一份的预算。无论谁成功，使用次数与账本都一致。
func TestGrowthRedemption(t *testing.T) {
	ctx := t.Context()
	if raw := os.Getenv("YH_REDEEM"); raw != "" {
		ledgerDB(t)
		var in GrowthCommand
		require.NoError(t, common.UnmarshalJsonStr(raw, &in))
		uid, err := strconv.Atoi(os.Getenv("YH_REDEEM_USER"))
		require.NoError(t, err)
		_, err = Redeem(ctx, uid, in, false)
		if err != nil {
			require.ErrorIs(t, err, ErrBudget)
		}

		return
	}
	root, u, _ := activityFixture(t)
	in := activityDraft()
	r := &in.Rule
	r.Kind = "voucher"
	r.Category = "redeem"
	r.Period = "cumulative"
	r.End = time.Now().Unix() + 3600
	r.CodeUses = 2
	r.Total = 2
	r.UserTotal = 40
	r.Budget = 20
	a := publishRule(t, root, in)
	cmd := GrowthCommand{ID: a.ID, Revision: a.Revision, Confirm: true, Reason: "test", Count: 1, RequestID: a.Code + "issue"}
	_, err := ManageVouchers(ctx, u, "issue", cmd)
	require.ErrorIs(t, err, ErrOperation)
	codes, err := ManageVouchers(ctx, root, "issue", cmd)
	require.NoError(t, err)
	cmd.Code = codes[0]
	cmd.RequestID = "redeem"
	var v Voucher
	require.NoError(t, DB.Where("activity_id=?", a.ID).First(&v).Error)
	change := GrowthCommand{ID: v.ID, Confirm: true, Reason: "test", RequestID: a.Code + "block"}
	_, err = ManageVouchers(ctx, root, "block", change)
	require.NoError(t, err)
	_, err = Redeem(ctx, u.Id, cmd, false)
	require.ErrorIs(t, err, ErrOperation)
	change.RequestID += "on"
	_, err = ManageVouchers(ctx, root, "allow", change)
	require.NoError(t, err)
	require.NoError(t, DB.Callback().Create().Before("gorm:create").Register("growth:fail", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*Redemption); ok {
			tx.AddError(ErrDatabase)
		}
	}))
	_, err = Redeem(ctx, u.Id, cmd, false)
	require.ErrorIs(t, err, ErrDatabase)
	require.NoError(t, DB.Callback().Create().Remove("growth:fail"))
	w, err := UserWallet(ctx, u.Id)
	require.NoError(t, err)
	assert.Zero(t, w.Balance)
	if os.Getenv("YH_TEST_MYSQL_PASSWORD") != "" {
		var children []*exec.Cmd
		for i, uid := range []int{u.Id, root.Id} {

			raw, e := common.Marshal(cmd)
			require.NoError(t, e)
			child := exec.Command(os.Args[0], "-test.run=^TestGrowthRedemption$")
			child.Env = append(os.Environ(), fmt.Sprint("YH_CHILD=", 91+i), "YH_REDEEM="+string(raw), fmt.Sprint("YH_REDEEM_USER=", uid))
			child.Stdout = os.Stdout
			child.Stderr = os.Stderr
			require.NoError(t, child.Start())
			children = append(children, child)
		}
		for _, child := range children {
			require.NoError(t, child.Wait())
		}
	} else {
		ch := make(chan error, 2)
		for _, uid := range []int{root.Id, u.Id} {
			go func() { _, e := Redeem(ctx, uid, cmd, false); ch <- e }()
		}
		x, y := <-ch, <-ch
		if x != nil {
			x, y = y, x
		}
		require.NoError(t, x)
		require.ErrorIs(t, y, ErrBudget)
	}
	var list []Redemption
	require.NoError(t, DB.Where("activity_id=?", a.ID).Find(&list).Error)
	require.Len(t, list, 1)
	winner := list[0]
	again, err := Redeem(ctx, winner.UserID, cmd, false)
	require.NoError(t, err)
	assert.Equal(t, winner.ID, again.ID)
	require.NoError(t, DB.First(&v, v.ID).Error)
	assert.EqualValues(t, 1, v.Used)
	w, err = UserWallet(ctx, winner.UserID)
	require.NoError(t, err)
	assert.EqualValues(t, 20, w.Balance)
}

// TestGrowthBulk 按快照发放，暂停不会记账，失败重试后仍只有一笔流水。
func TestGrowthBulk(t *testing.T) {
	root, u, _ := activityFixture(t)
	ctx := t.Context()
	in := activityDraft()
	r := &in.Rule
	r.Kind = "bulk"
	r.Category = "benefit"
	r.Period = "once"
	r.UserTotal = 20
	r.Audience = "users"
	r.Users = []int{u.Id}
	a := publishRule(t, root, in)
	cmd := GrowthCommand{ID: a.ID, Revision: a.Revision, Confirm: true, Reason: "test", RequestID: a.Code + "queue"}
	out, err := ManageBenefits(ctx, root, "preview", cmd)
	require.NoError(t, err)
	require.Equal(t, []int{u.Id}, out.Users)
	cmd.Snapshot = out.Snapshot
	_, err = ManageBenefits(ctx, root, "queue", cmd)
	require.NoError(t, err)
	change := ActivityChange{ID: a.ID, Revision: a.Revision, Action: "pause", Reason: "test", RequestID: a.Code + "pause"}
	a, err = ChangeActivity(ctx, root, change)
	require.NoError(t, err)
	require.NoError(t, runBenefits(ctx))
	var item BenefitTask
	require.NoError(t, DB.Where("activity_id=?", a.ID).First(&item).Error)
	assert.Equal(t, "pending", item.Status)
	change.Action = "resume"
	change.Revision = a.Revision
	change.RequestID += "resume"
	a, err = ChangeActivity(ctx, root, change)
	require.NoError(t, err)
	require.NoError(t, DB.Callback().Create().Before("gorm:create").Register("growth:ledger", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*PointRecord); ok {
			tx.AddError(ErrDatabase)
		}
	}))
	require.NoError(t, runBenefits(ctx))
	require.NoError(t, DB.Callback().Create().Remove("growth:ledger"))
	require.NoError(t, DB.First(&item, item.ID).Error)
	assert.Equal(t, "failed", item.Status)
	cmd.RequestID += "retry"
	cmd.Revision = a.Revision
	_, err = ManageBenefits(ctx, root, "retry", cmd)
	require.NoError(t, err)
	require.NoError(t, runBenefits(ctx))
	require.NoError(t, runBenefits(ctx))
	w, err := UserWallet(ctx, u.Id)
	require.NoError(t, err)
	assert.EqualValues(t, 20, w.Balance)
	require.NoError(t, DB.First(&item, item.ID).Error)
	assert.Equal(t, "paid", item.Status)
}

// TestGrowthWorkbench 图片报价绑定规格和每张原图，终态只保留结果及关联。
func TestGrowthWorkbench(t *testing.T) {
	root, u, in := billingFixture(t)
	ctx := t.Context()
	in.Policy.Workbench = true

	var cfg BillingConfig
	require.NoError(t, DB.First(&cfg).Error)
	in.Revision = cfg.Revision
	in.RequestID += "enable"
	require.NoError(t, SaveBilling(ctx, root, "policy", in))
	in.Price.Business = "workbench"
	in.Price.Code += "work"
	in.Revision = 0
	in.RequestID += "work"
	require.NoError(t, SaveBilling(ctx, root, "price", in))
	_, err := ApplyPoints(ctx, u.Id, u.Id, PointCommand{Action: "grant", Amount: 25, RequestKey: "init"})
	require.NoError(t, err)
	req := ConsumeRequest{Code: in.Price.Code, RequestID: "pic", Business: "workbench", Size: "1024x1024", Quantity: 1, Prompt: "test", Images: []string{"data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="}}
	offer, _, err := ReserveConsumption(ctx, u.Id, req, false)
	require.NoError(t, err)
	req.Quote = offer.Quote
	altered := req
	altered.Images = nil
	_, _, err = ReserveConsumption(ctx, u.Id, altered, true)
	require.ErrorIs(t, err, ErrQuote)
	_, o, err := ReserveConsumption(ctx, u.Id, req, true)
	require.NoError(t, err)
	job, err := ClaimConsumption(ctx)
	require.NoError(t, err)
	require.Equal(t, o.ID, job.ID)
	require.NoError(t, RecordConsumption(ctx, job, "success", "", []string{"https://media.invalid/result.png"}))
	var snapshot ImageInput
	require.NoError(t, DB.Where("consume_order_id=?", job.ID).First(&snapshot).Error)
	assert.Empty(t, snapshot.Payload)
	wallet, err := UserWallet(ctx, u.Id)
	require.NoError(t, err)
	assert.Zero(t, wallet.Frozen)
	assert.EqualValues(t, 5, wallet.Balance)
}

// TestGrowthRestrictions 历史用户、失效批次、未验证客户端及不可信任务不能获得资格。
func TestGrowthRestrictions(t *testing.T) {
	root, u, _ := activityFixture(t)
	ctx := t.Context()
	old := common.CryptoSecret
	common.CryptoSecret = "fixture"
	t.Cleanup(func() { common.CryptoSecret = old })
	in := activityDraft()
	in.Rule.Category = "client"
	_, err := ChangeActivity(ctx, root, in)
	require.ErrorIs(t, err, ErrOperation)
	r := &in.Rule
	r.Kind = "invitation"
	r.Category = "invite"
	r.Period = "cumulative"
	r.Trigger = "first_creation"
	r.InviteDaily = 2
	r.InviteTotal = 3
	r.BindDays = 1
	r.UserTotal = 50
	a := publishRule(t, root, in)
	oldUser := User{Username: in.Code + "old"}
	require.NoError(t, oldUser.Insert())
	oldUser.LastLoginAt = 1
	require.NoError(t, EnqueueLogin(ctx, &oldUser, time.Now()))
	require.ErrorIs(t, BindInvite(ctx, oldUser.Id, InviteToken(a.ID, root.Id)), ErrOperation)
	require.NoError(t, EnqueueLogin(ctx, u, time.Now()))
	require.NoError(t, BindInvite(ctx, u.Id, InviteToken(a.ID, root.Id)))
	var rel Invitation
	require.NoError(t, DB.Where("user_id=?", u.Id).First(&rel).Error)
	require.NoError(t, processInvite(ctx, rel.ID))
	require.NoError(t, DB.First(&rel, rel.ID).Error)
	assert.Equal(t, "pending", rel.Status)
	_, err = CaptureActivity(ctx, ActivityFact{Kind: "IMAGE_GENERATION_SUCCESS", Source: "director", BusinessID: 1, Object: "1", UserID: u.Id, At: time.Now()})
	require.NoError(t, err)
	require.NoError(t, processInvite(ctx, rel.ID))
	require.NoError(t, DB.First(&rel, rel.ID).Error)
	require.Equal(t, "valid", rel.Status)
	in = activityDraft()
	r = &in.Rule
	r.Kind = "voucher"
	r.Category = "redeem"
	r.Period = "cumulative"
	r.End = time.Now().Unix() - 1
	r.CodeUses = 1
	r.Total = 1
	r.UserTotal = 40
	v := publishRule(t, root, in)
	cmd := GrowthCommand{ID: v.ID, Revision: v.Revision, Confirm: true, Reason: "test", Count: 1, RequestID: v.Code + "expired"}
	codes, err := ManageVouchers(ctx, root, "issue", cmd)
	require.NoError(t, err)
	cmd.Code = codes[0]
	_, err = Redeem(ctx, u.Id, cmd, true)
	require.ErrorIs(t, err, ErrOperation)
	_, err = Redeem(ctx, u.Id, cmd, false)
	require.ErrorIs(t, err, ErrOperation)
}
