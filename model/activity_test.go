package model

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// activityFixture 创建真实配置、操作人与隔离用户。
func activityFixture(t *testing.T) (*User, *User, OperationSettings) {
	ledgerDB(t)
	require.NoError(t, InitOperations())
	// 回环 MySQL 用例共享测试库，归档上一用例的活动以隔离跨用例签到与预算。
	if os.Getenv("YH_TEST_MYSQL_PASSWORD") != "" {
		require.NoError(t, DB.Model(&Activity{}).Where("status <> ?", "archived").Update("status", "archived").Error)
	}
	root := &User{Username: fmt.Sprint("root", time.Now().UnixNano()), Role: 100}
	require.NoError(t, root.Insert())
	user := &User{Username: root.Username + "u"}
	require.NoError(t, user.Insert())
	var c OperationConfig
	require.NoError(t, DB.First(&c).Error)
	s := c.Settings.Data
	s.Enabled = true
	s.Budget = 100000
	s.Categories = Categories
	require.NoError(t, ChangePolicy(context.Background(), root, "settings", PolicyChange{Settings: s, Revision: c.Revision, RequestID: root.Username, Reason: "test"}))
	return root, user, s
}

// activityDraft 返回每日签到配置，用例可按需求调整。
func activityDraft() ActivityChange {
	code := fmt.Sprint("a", time.Now().UnixNano())
	return ActivityChange{Code: code, Action: "create", Reason: "test", RequestID: code, Rule: ActivityRule{Name: "test", Category: "login", Kind: "checkin", Zone: "Asia/Shanghai", Period: "daily", Target: 1, Amount: 20, Budget: 100, Audience: "all", Mode: "auto", Expiry: "days", Days: 7, Repeat: true, Enabled: true, Visible: true}}
}

// TestActivityLifecycle 验证权限、并发编辑、时间边界和管理状态。
func TestActivityLifecycle(t *testing.T) {
	root, u, s := activityFixture(t)
	ctx := context.Background()
	in := activityDraft()
	in.Rule.Start = 10
	in.Rule.End = 20
	_, err := ChangeActivity(ctx, u, in)
	require.ErrorIs(t, err, ErrOperation)
	in.Rule.Amount = 0
	_, err = ChangeActivity(ctx, root, in)
	require.ErrorIs(t, err, ErrOperation)
	in.Rule.Amount = 20
	a, err := ChangeActivity(ctx, root, in)
	require.NoError(t, err)
	for _, action := range []string{"publish", "pause", "resume", "end", "archive"} {
		in.ID = a.ID
		in.Revision = a.Revision
		in.Action = action
		in.RequestID = in.Code + action
		a, err = ChangeActivity(ctx, root, in)
		require.NoError(t, err)
		_, err = ChangeActivity(ctx, root, in)
		require.ErrorIs(t, err, ErrRevision)
		if action == "publish" {
			assert.Equal(t, "scheduled", a.Runtime(s, 9))
			assert.Equal(t, "running", a.Runtime(s, 10))
			assert.Equal(t, "ended", a.Runtime(s, 20))
			s.Categories = nil
			assert.Equal(t, "closed", a.Runtime(s, 11))
		}
	}
	assert.Equal(t, "archived", a.Status)
	var count int64
	require.NoError(t, DB.Model(&OperationAudit{}).Where("object=?", fmt.Sprint("activity/", a.ID)).Count(&count).Error)
	assert.EqualValues(t, 6, count)
}

// publishRule 使用与 HTTP 相同的管理入口创建并发布测试活动。
func publishRule(t *testing.T, root *User, in ActivityChange) Activity {
	ctx := context.Background()
	a, e := ChangeActivity(ctx, root, in)
	require.NoError(t, e)
	in.ID = a.ID
	in.Revision = a.Revision
	in.Action = "publish"
	in.RequestID += "p"
	a, e = ChangeActivity(ctx, root, in)
	require.NoError(t, e)
	return a
}

// TestActivityReservation 多连接同时争抢单份预算，同一事件重放不得重复推进。
func TestActivityReservation(t *testing.T) {
	if raw := os.Getenv("YH_EVENT_ID"); raw != "" {
		ledgerDB(t)
		id, err := strconv.ParseInt(raw, 10, 64)
		require.NoError(t, err)
		require.NoError(t, ProcessActivityEvent(context.Background(), id))
		return
	}
	root, u, _ := activityFixture(t)
	ctx := context.Background()
	in := activityDraft()
	in.Rule.Budget = 20
	in.Rule.Audience = "users"
	in.Rule.Users = []int{root.Id, u.Id}
	a := publishRule(t, root, in)
	var ids []int64
	for _, user := range []*User{u, root} {
		f := ActivityFact{UserID: user.Id, Kind: "USER_CHECK_IN", Object: in.Code, At: time.Now(), Source: "user"}
		e, err := CaptureActivity(ctx, f)
		require.NoError(t, err)
		duplicate, err := CaptureActivity(ctx, f)
		require.NoError(t, err)
		assert.Equal(t, e.ID, duplicate.ID)
		ids = append(ids, e.ID)
	}
	if os.Getenv("YH_TEST_MYSQL_PASSWORD") != "" {
		// 两个独立进程读取主进程已发布的版本并竞争最后一份预算。
		var children []*exec.Cmd
		for i, id := range ids {
			cmd := exec.Command(os.Args[0], "-test.run=^TestActivityReservation$")
			cmd.Env = append(os.Environ(), fmt.Sprint("YH_CHILD=", 30+i), fmt.Sprint("YH_EVENT_ID=", id))
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			require.NoError(t, cmd.Start())
			children = append(children, cmd)
		}
		for _, cmd := range children {
			require.NoError(t, cmd.Wait())
		}
		var reserved int64
		require.NoError(t, DB.Model(&Reward{}).Where("activity_id=?", a.ID).Count(&reserved).Error)
		assert.EqualValues(t, 1, reserved)
	}
	ch := make(chan error, 4)
	for _, id := range append(ids, ids...) {
		go func() { ch <- ProcessActivityEvent(ctx, id) }()
	}
	for range 4 {
		require.NoError(t, <-ch)
	}
	var count int64
	require.NoError(t, DB.Model(&Reward{}).Where("activity_id=?", a.ID).Count(&count).Error)
	assert.EqualValues(t, 1, count)
	require.NoError(t, DB.Model(&Participation{}).Where("activity_id=?", a.ID).Count(&count).Error)
	assert.EqualValues(t, 2, count)
}

// TestActivitySettlement 验证旧版本资格、三种领取路径、越权和发放失败补偿。
func TestActivitySettlement(t *testing.T) {
	root, u, _ := activityFixture(t)
	ctx := context.Background()
	for _, mode := range []string{"manual", "auto", "review"} {
		in := activityDraft()
		in.Rule.Mode = mode
		in.Rule.Audience = "users"
		in.Rule.Users = []int{u.Id}
		in.Rule.Stack = true
		a := publishRule(t, root, in)
		f := ActivityFact{UserID: u.Id, Kind: "USER_CHECK_IN", Source: "user", Object: in.Code, At: time.Now()}
		e, err := CaptureActivity(ctx, f)
		require.NoError(t, err)
		in.Rule.Amount = 50
		in.Action = "edit"
		in.ID = a.ID
		in.Revision = a.Revision
		in.RequestID += "edit"
		_, err = ChangeActivity(ctx, root, in)
		require.NoError(t, err)
		require.NoError(t, ProcessActivityEvent(ctx, e.ID))
		var w Reward
		require.NoError(t, DB.Where("activity_id=?", a.ID).First(&w).Error)
		assert.EqualValues(t, 20, w.Amount)
		decision := RewardDecision{ID: w.ID, Action: "claim", RequestID: in.Code + "pay", Reason: "test"}
		var actor *User
		switch mode {
		case "manual":
			_, err = SettleReward(ctx, root, decision)
			require.ErrorIs(t, err, ErrOperation)
			actor = u
		case "review":
			decision.Action = "approve"
			actor = root
		case "auto":
			decision.Action = "worker"
			pointsReady = false
			bad, x := SettleReward(ctx, nil, decision)
			pointsReady = true
			require.Error(t, x)
			assert.Equal(t, "failed", bad.Status)
			decision.Action = "retry"
			actor = root
		}
		paid, err := SettleReward(ctx, actor, decision)
		require.NoError(t, err)
		assert.Equal(t, "paid", paid.Status)
		_, err = SettleReward(ctx, actor, decision)
		require.ErrorIs(t, err, ErrOperation)
	}
	res, err := ApplyPoints(ctx, u.Id, u.Id, PointCommand{Action: "balance"})
	require.NoError(t, err)
	assert.EqualValues(t, 60, res.Balance)
}

// TestActivitySweep 重启后配置保留，多次唤醒只产生一条过期流水。
func TestActivitySweep(t *testing.T) {
	t.Setenv("YH_TEST_MYSQL_PASSWORD", "")
	root, u, s := activityFixture(t)
	ctx := context.Background()
	s.SweepSeconds = 10
	require.NoError(t, ChangePolicy(ctx, root, "settings", PolicyChange{Settings: s, Revision: 2, Reason: "test", RequestID: "sweep"}))
	_, err := ApplyPoints(ctx, u.Id, u.Id, PointCommand{Action: "grant", Amount: 5, ExpiresAt: time.Now().Unix() + 60, RequestKey: "s"})
	require.NoError(t, err)
	require.NoError(t, DB.Model(&PointBatch{}).Where("user_id=?", u.Id).Update("expires_at", 1).Error)
	require.NoError(t, InitOperations())
	require.NoError(t, SweepPoints(ctx))
	require.NoError(t, SweepPoints(ctx))
	var a PointAccount
	require.NoError(t, DB.First(&a).Error)
	assert.Zero(t, a.Balance)
	var n int64
	require.NoError(t, DB.Model(&PointRecord{}).Where("action=?", "expire").Count(&n).Error)
	assert.EqualValues(t, 1, n)
}

// TestActivityLoginFacts 覆盖历史用户边界、回归天数、每日首次和重启恢复。
func TestActivityLoginFacts(t *testing.T) {
	t.Setenv("YH_TEST_MYSQL_PASSWORD", "")
	ledgerDB(t)
	old := &User{Username: "historical", Role: 100}
	require.NoError(t, old.Insert())
	require.NoError(t, InitOperations())
	u := &User{Username: "new"}
	require.NoError(t, u.Insert())
	ctx := context.Background()
	var cfg OperationConfig
	require.NoError(t, DB.First(&cfg).Error)
	s := cfg.Settings.Data
	s.Enabled = true
	s.Categories = []string{"login"}
	s.Budget = 500
	require.NoError(t, ChangePolicy(ctx, old, "settings", PolicyChange{Revision: 1, Settings: s, Reason: "test", RequestID: "enable"}))
	for _, kind := range []string{"welcome", "return", "login"} {
		in := activityDraft()
		in.Rule.Kind = kind
		in.Rule.Stack = true
		in.Rule.InactiveDays = 7
		if kind == "welcome" {
			in.Rule.Period = "once"
		}
		publishRule(t, old, in)
	}
	now := time.Now().Add(time.Second)
	require.NoError(t, EnqueueLogin(ctx, old, now))
	require.NoError(t, EnqueueLogin(ctx, u, now))
	require.NoError(t, EnqueueLogin(ctx, u, now.Add(time.Millisecond)))
	old.LastLoginAt = now.Unix() - 8*86400
	require.NoError(t, EnqueueLogin(ctx, old, now.Add(time.Millisecond)))
	require.NoError(t, InitOperations())
	require.NoError(t, RunActivityBatch(ctx))
	for _, account := range []*User{old, u} {
		result, err := ApplyPoints(ctx, account.Id, account.Id, PointCommand{Action: "history"})
		require.NoError(t, err)
		assert.EqualValues(t, 40, result.Balance)
	}
}

// TestActivityStreakAndTargeting 同日只记一次，断签重置，指定用户不能由其他本地身份代领。
func TestActivityStreakAndTargeting(t *testing.T) {
	t.Setenv("YH_TEST_MYSQL_PASSWORD", "")
	root, u, _ := activityFixture(t)
	ctx := context.Background()
	in := activityDraft()
	in.Rule.Kind = "streak"
	in.Rule.Target = 2
	in.Rule.Period = "continuous"
	in.Rule.Zone = "America/New_York"
	a := publishRule(t, root, in)
	loc, err := time.LoadLocation(in.Rule.Zone)
	require.NoError(t, err)
	start := time.Date(time.Now().Year()+1, 3, 10, 23, 59, 0, 0, loc)
	for i, at := range []time.Time{start, start.Add(time.Second), start.AddDate(0, 0, 2), start.AddDate(0, 0, 2).Add(2 * time.Minute)} {
		e, x := CaptureActivity(ctx, ActivityFact{Kind: "USER_CHECK_IN", Object: fmt.Sprint(i), UserID: u.Id, At: at})
		require.NoError(t, x)
		require.NoError(t, ProcessActivityEvent(ctx, e.ID))
	}
	var ps []Participation
	require.NoError(t, DB.Where("activity_id=?", a.ID).Order("id").Find(&ps).Error)
	require.Len(t, ps, 3)
	assert.Equal(t, 1, ps[1].Progress)
	assert.Equal(t, 2, ps[2].Progress)
	in = activityDraft()
	in.Rule.Kind = "targeted"
	in.Rule.Users = []int{u.Id}
	in.Rule.Mode = "manual"
	a = publishRule(t, root, in)
	for _, id := range []int{root.Id, u.Id} {
		e, x := CaptureActivity(ctx, ActivityFact{Kind: "ACTIVITY_MANUAL_CLAIM", ActivityID: a.ID, Object: "join", UserID: id, At: start})
		require.NoError(t, x)
		if id == root.Id {
			assert.Equal(t, "done", e.Status)
		} else {
			assert.Equal(t, "pending", e.Status)
		}
	}
}

// TestActivityDirectorRecovery 只对持久化成功且包含媒体结果的任务推进进度。
func TestActivityDirectorRecovery(t *testing.T) {
	t.Setenv("YH_TEST_MYSQL_PASSWORD", "")
	root, u, _ := activityFixture(t)
	ctx := context.Background()
	require.NoError(t, DB.AutoMigrate(&DirectorImageGeneration{}, &DirectorVideoGeneration{}))
	in := activityDraft()
	in.Rule.Kind = "creation"
	in.Rule.Target = 2
	in.Rule.Period = "cumulative"
	publishRule(t, root, in)
	at := time.Now().Unix() + 2
	require.NoError(t, DB.Create(&DirectorVideoGeneration{UserID: u.Id, Status: "processing", CompletedAt: &at}).Error)
	require.NoError(t, DB.Create(&DirectorVideoGeneration{UserID: u.Id, Status: "success", CompletedAt: &at}).Error)
	require.NoError(t, DB.Create(&DirectorImageGeneration{UserID: u.Id, Status: "success", ImageURL: "test-image", CompletedAt: &at}).Error)
	require.NoError(t, CaptureDirectorResults(ctx))
	require.NoError(t, RunActivityBatch(ctx))
	var count int64
	require.NoError(t, DB.Model(&Reward{}).Count(&count).Error)
	assert.Zero(t, count)
	require.NoError(t, DB.Create(&DirectorVideoGeneration{UserID: u.Id, Status: "success", VideoURL: "test-video", CompletedAt: &at}).Error)
	require.NoError(t, CaptureDirectorResults(ctx))
	require.NoError(t, CaptureDirectorResults(ctx))
	require.NoError(t, RunActivityBatch(ctx))
	result, err := ApplyPoints(ctx, u.Id, u.Id, PointCommand{Action: "balance"})
	require.NoError(t, err)
	assert.EqualValues(t, 20, result.Balance)
}

// TestActivityProposal 运营只能申请，管理员复核后新金额才生效。审批不能覆盖期间的关闭指令。
func TestActivityProposal(t *testing.T) {
	root, u, _ := activityFixture(t)
	ctx := context.Background()
	require.NoError(t, ChangePolicy(ctx, root, "role", PolicyChange{UserID: u.Id, Role: 5, RequestID: root.Username + "grant", Reason: "test"}))
	in := activityDraft()
	a := publishRule(t, root, in)
	in.ID = a.ID
	in.Revision = a.Revision
	in.Rule.Amount = 50
	in.Action = "edit"
	in.RequestID += "proposal"
	_, err := ChangeActivity(ctx, u, in)
	require.ErrorIs(t, err, ErrOperation)
	in.Action = "propose"
	pending, err := ChangeActivity(ctx, u, in)
	require.NoError(t, err)
	assert.EqualValues(t, 20, pending.Rule.Data.Amount)
	in.Action = "disable"
	in.RequestID += "off"
	in.Revision = pending.Revision
	disabled, err := ChangeActivity(ctx, root, in)
	require.NoError(t, err)
	in.Action = "accept"
	in.RequestID += "ok"
	in.Revision = disabled.Revision
	accepted, err := ChangeActivity(ctx, root, in)
	require.NoError(t, err)
	assert.False(t, accepted.Rule.Data.Enabled)
	assert.EqualValues(t, 50, accepted.Rule.Data.Amount)
}

// TestActivityAuditRollback 审计失败不能留下人工发放或调额，原请求可以在修复后执行。
func TestActivityAuditRollback(t *testing.T) {
	root, u, _ := activityFixture(t)
	ctx := context.Background()
	require.NoError(t, DB.Callback().Create().Before("gorm:create").Register("test:audit_error", func(tx *gorm.DB) {
		if tx.Statement.Table == "operation_audit_log" {
			tx.AddError(ErrDatabase)
		}
	}))
	cmd := PointCommand{Action: "grant", RequestKey: "manual", Amount: 80}
	_, err := AdjustPoints(ctx, root, u.Id, cmd, "reason", true)
	require.ErrorIs(t, err, ErrDatabase)
	in := activityDraft()
	_, err = ChangeActivity(ctx, root, in)
	require.ErrorIs(t, err, ErrDatabase)
	require.NoError(t, DB.Callback().Create().Remove("test:audit_error"))
	var n int64
	require.NoError(t, DB.Model(&Activity{}).Where("code=?", in.Code).Count(&n).Error)
	assert.Zero(t, n)
	result, err := ApplyPoints(ctx, u.Id, u.Id, PointCommand{Action: "balance"})
	require.NoError(t, err)
	assert.Zero(t, result.Balance)
	for range 2 {
		_, err = AdjustPoints(ctx, root, u.Id, cmd, "reason", true)
		require.NoError(t, err)
	}
	summary, err := AccountSummary(ctx, u.Id, root.Id)
	require.NoError(t, err)
	assert.EqualValues(t, 80, summary.Balance)
	assert.Equal(t, "80", summary.Granted)
}

// TestActivitySwitchAndRisk 验证运行与展示分离、关闭期间的事件不可追发，黑名单独立生效。
func TestActivitySwitchAndRisk(t *testing.T) {
	t.Setenv("YH_TEST_MYSQL_PASSWORD", "")
	root, u, s := activityFixture(t)
	ctx := context.Background()
	in := activityDraft()
	in.Rule.Visible = false
	a := publishRule(t, root, in)
	rows, err := ActivityList(ctx, u.Id)
	require.NoError(t, err)
	assert.Empty(t, rows)
	e, err := CaptureActivity(ctx, ActivityFact{UserID: u.Id, Kind: "USER_CHECK_IN", At: time.Now(), Object: "before"})
	require.NoError(t, err)
	require.Equal(t, "pending", e.Status)
	s.Enabled = false
	require.NoError(t, ChangePolicy(ctx, root, "settings", PolicyChange{Revision: 2, Settings: s, Reason: "test", RequestID: "off"}))
	require.NoError(t, ProcessActivityEvent(ctx, e.ID))
	var count int64
	require.NoError(t, DB.Model(&Reward{}).Where("activity_id=?", a.ID).Count(&count).Error)
	assert.Zero(t, count)
	s.Enabled = true
	s.Blacklist = []int{u.Id}
	require.NoError(t, ChangePolicy(ctx, root, "settings", PolicyChange{Revision: 3, Settings: s, Reason: "test", RequestID: "on"}))
	require.ErrorIs(t, CheckRisk(ctx, u.Id, "127.0.0.1"), ErrOperation)
	require.NoError(t, CheckRisk(ctx, root.Id, "127.0.0.1"))
	require.NoError(t, DB.Model(&OperationRisk{}).Where("reason=?", "blacklist").Count(&count).Error)
	assert.EqualValues(t, 1, count)
}

// TestActivityBenefits 验证可见性、资格隔离、版本保留、领取、日预算和历史对账。
func TestActivityBenefits(t *testing.T) {
	root, u, s := activityFixture(t)
	ctx := context.Background()
	in := activityDraft()
	in.Rule.Mode = "manual"
	in.Rule.DailyBudget = 20
	in.Rule.Position = "Featured"
	a := publishRule(t, root, in)
	event, err := CaptureActivity(ctx, ActivityFact{UserID: u.Id, Kind: "USER_CHECK_IN", Source: "user", Object: "calendar", At: time.Now()})
	require.NoError(t, err)
	require.NoError(t, ProcessActivityEvent(ctx, event.ID))
	cards, err := Benefits(ctx, u.Id)
	require.NoError(t, err)
	require.Len(t, cards, 1)
	card := cards[0]
	assert.Equal(t, "checked", card.Reason)
	assert.Contains(t, card.Calendar, card.Today)
	assert.Equal(t, "Featured", card.Rule.Position)
	require.NotNil(t, card.Last)
	assert.Equal(t, "claim", card.Last.Status)
	other, err := Benefits(ctx, root.Id)
	require.NoError(t, err)
	require.Len(t, other, 1)
	assert.Equal(t, "budget", other[0].Reason)
	assert.Nil(t, other[0].Last)
	in.ID, in.Revision, in.Action, in.RequestID = a.ID, a.Revision, "edit", in.Code+"hide"
	in.Rule.Visible = false
	in.Rule.Name = "changed"
	_, err = ChangeActivity(ctx, root, in)
	require.NoError(t, err)
	cards, err = Benefits(ctx, u.Id)
	require.NoError(t, err)
	assert.Empty(t, cards)
	s.Enabled = false
	var cfg OperationConfig
	require.NoError(t, DB.First(&cfg).Error)
	require.NoError(t, ChangePolicy(ctx, root, "settings", PolicyChange{Settings: s, Revision: cfg.Revision, RequestID: in.Code + "off", Reason: "test"}))
	_, err = SettleReward(ctx, u, RewardDecision{Action: "claim", ID: card.Last.ID})
	require.NoError(t, err)
	w, err := UserWallet(ctx, u.Id)
	require.NoError(t, err)
	assert.False(t, w.Open)
	assert.EqualValues(t, 20, w.Balance)
	assert.Equal(t, "20", w.Soon)
	for _, history := range []bool{true, false} {
		rows, err := UserStatement(ctx, u.Id, 1, history, false, "", 0, 0)
		require.NoError(t, err)
		require.Len(t, rows.Rows, 1)
		row := rows.Rows[0]
		assert.Equal(t, "test", row.Name)
		if history {
			require.NotNil(t, row.Reward)
			assert.Equal(t, "paid", row.Reward.Status)
		} else {
			assert.EqualValues(t, 20, row.Remaining)
			assert.Equal(t, card.Last.ExpiresAt, row.ExpiresAt)
		}
	}
}
