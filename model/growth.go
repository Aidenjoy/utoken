package model

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Invitation 固定双方、绑定版本和到期时间，用户一生最多一条入站关系。
type Invitation struct {
	PointAudit
	ActivityID                      int64 `json:",string" gorm:"index:idx_invitation_rel_activity_id"`
	Revision                        int64
	InviterID                       int    `gorm:"index:idx_invitation_rel_inviter_id"`
	UserID                          int    `gorm:"uniqueIndex:uk_invitation_rel_user_id"`
	Status, Day                     string `gorm:"size:16"`
	Deadline, NextCheck, Expected   int64
	InviterRewardID, FriendRewardID int64 `json:",string"`
}

func (Invitation) TableName() string { return "invitation_rel" }

// validateGrowth 新活动必须设置个人上限和预算，客户端身份未接入时禁止发布。
func (r ActivityRule) validateGrowth() error {
	switch r.Kind {
	case "canvas_daily":
		if r.Period != "daily" {
			return ErrOperation
		}
	case "canvas_total":
		if r.Period != "cumulative" {
			return ErrOperation
		}
	case "canvas_streak":
		_, _, err := r.canvasMilestone(0)
		return err
	}
	if !slices.Contains([]string{"invitation", "client_invite", "voucher", "bulk", "creative_streak"}, r.Kind) {
		return nil
	}
	if r.UserTotal < r.Amount || r.Source != "" && r.Kind != "client_invite" || r.Model != "" || r.Category == "payment" {
		return ErrOperation
	}
	switch r.Kind {
	case "invitation", "client_invite":
		if r.Kind == "invitation" && r.Category != "invite" || r.BindDays < 1 || r.BindDays > 36500 || !validLimits(r.FriendPoints, r.InviteDaily, r.InviteTotal) || r.InviteDaily < 1 || r.InviteTotal < 1 || !slices.Contains([]string{"login", "first_creation", "task"}, r.Trigger) || r.Trigger == "task" && !codePattern.MatchString(r.TaskCode) || r.FriendPoints > r.UserTotal {
			return ErrOperation
		}
		if _, err := r.inviteAmount(0); err != nil {
			return err
		}
	case "voucher":
		if r.Category != "redeem" || r.End == 0 || r.CodeUses < 1 || !validLimits(r.CodeUses) || r.Total < 1 || r.Mode != "auto" {
			return ErrOperation
		}
	case "bulk":
		if !validLimits(r.RegisteredFrom, r.RegisteredUntil, r.ActiveFrom, r.ActiveUntil) || !slices.Contains([]string{"", "image", "video"}, r.CreatedKind) {
			return ErrOperation
		}
		if r.Category != "benefit" || r.Mode != "auto" || r.Period != "once" {
			return ErrOperation
		}
	case "creative_streak":
		if r.Category != "creation" || r.Target < 2 {
			return ErrOperation
		}
		return nil
	}
	if r.Target != 1 || r.Kind != "bulk" && (r.Period != "cumulative" || !r.Repeat) {
		return ErrOperation
	}
	return nil
}

// inviteAmount 第 N 位有效好友额外叠加该档一次，档位按升序填写。
func (r ActivityRule) inviteAmount(n int64) (int64, error) {
	amount := r.Amount
	var prev int64
	if r.Tiers == "" {
		return amount, nil
	}
	for _, tier := range strings.Split(r.Tiers, ",") {
		a, b, _ := strings.Cut(tier, ":")
		k, e := strconv.ParseInt(a, 10, 64)
		bonus, x := strconv.ParseInt(b, 10, 64)
		if e != nil || x != nil || k <= prev || k > r.InviteTotal || bonus < 1 || bonus > r.UserTotal-r.Amount {
			return 0, ErrOperation
		}
		if k == n {
			amount += bonus
		}
		prev = k
	}
	return amount, nil
}

// eligibleGrowth 参与时重新核对状态、名单及实时开关。
func eligibleGrowth(tx *gorm.DB, c *OperationConfig, a Activity, uid int) bool {
	r := a.Rule.Data
	if r.MemberOnly {
		m, err := memberAt(tx, uid, time.Now().Unix())
		if err != nil || !slices.Contains(m.Terms.Data.Activities, a.Code) {
			return false
		}
	}
	var u User
	if uid < 1 || a.Runtime(c.Settings.Data, time.Now().Unix()) != "running" || !r.Visible || slices.Contains(c.Settings.Data.Blacklist, uid) || tx.Select("id", "role").Where("status=1").First(&u, uid).Error != nil {
		return false
	}
	switch r.Audience {
	case "new":
		return uid > c.HistoricalID
	case "old":
		return uid <= c.HistoricalID
	case "roles":
		return slices.Contains(r.Roles, u.Role)
	case "users":
		return slices.Contains(r.Users, uid)
	}
	return r.Audience == "all"
}

// growthReward 调用同一任务引擎和预算锁。兑换与批量要求同步到账，失败回滚整个业务事务。
func growthReward(tx *gorm.DB, c *OperationConfig, a Activity, r ActivityRule, revision int64, uid int, key string, syncPay bool) (Reward, error) {
	var w Reward
	event := ActivityEvent{PointAudit: pointAudit("system"), Kind: r.Kind, Source: "growth", Object: key, EventKey: "growth:" + key, UserID: uid, OccurredAt: time.Now().UnixMilli(), Status: "done"}
	if err := tx.Create(&event).Error; err != nil {
		return w, err
	}
	v := ActivityVersion{Revision: revision}
	v.Rule.Data = r
	won, err := advanceTask(tx, c.Settings.Data, a, v, event)
	if err != nil {
		return w, err
	}
	if !won {
		return w, ErrBudget
	}
	var p Participation
	if err = tx.Where("event_id=?", event.ID).First(&p).Error; err != nil {
		return w, err
	}
	if err = tx.Where("participation_id=?", p.ID).First(&w).Error; err != nil || !syncPay {
		return w, err
	}
	source := "activity"
	if r.Kind == "voucher" {
		source = "voucher"
	}
	result, err := ledgerOn(tx).Apply(uid, uid, PointCommand{Action: "grant", Source: source, Scope: r.PointScope, Amount: w.Amount, ExpiresAt: w.ExpiresAt, RequestKey: fmt.Sprintf("reward_%d", w.ID)})
	if err != nil {
		return w, err
	}
	w.Status = "paid"
	w.PointRecordID = result.Entry.ID
	if err = tx.Save(&w).Error; err != nil {
		return w, err
	}
	return w, tx.Model(&p).Update("status", "paid").Error
}

// InviteToken 由服务器对活动和邀请人签名，活动关闭后即使签名正确也不能绑定。
func InviteToken(id int64, uid int) string {
	if common.CryptoSecret == "" {
		return ""
	}
	body := strconv.FormatInt(id, 36) + "-" + strconv.FormatInt(int64(uid), 36)
	m := hmac.New(sha256.New, []byte(common.CryptoSecret))
	m.Write([]byte("invitation/" + body))
	return body + "-" + hex.EncodeToString(m.Sum(nil)[:16])
}

// BindInvite 只认可活动开放后的首次本地登录，邀请人必须早于好友创建，因而无法成环。
func BindInvite(ctx context.Context, uid int, code string) error {
	return operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error { return bindInvitation(tx, c, uid, code) })
}

// bindInvitation 在调用方事务内验证签名、活动窗口和首登资格，绑定成功才允许提交注册。
func bindInvitation(tx *gorm.DB, c *OperationConfig, uid int, code string) error {
	parts := strings.Split(code, "-")
	if len(parts) != 3 {
		return ErrOperation
	}
	id, _ := strconv.ParseInt(parts[0], 36, 64)
	sender, _ := strconv.ParseInt(parts[1], 36, 32)
	if sender <= 0 || int(sender) >= uid || id <= 0 || !hmac.Equal([]byte(code), []byte(InviteToken(id, int(sender)))) {
		return ErrOperation
	}
	var old Invitation
	if err := tx.Where("user_id=?", uid).Limit(1).Find(&old).Error; err != nil {
		return err
	}
	if old.ID != 0 {
		if old.ActivityID == id && old.InviterID == int(sender) {
			return nil
		}
		return ErrOperation
	}
	var a Activity
	if uid <= c.HistoricalID || tx.First(&a, id).Error != nil || a.Rule.Data.Kind != "invitation" || !eligibleGrowth(tx, c, a, int(sender)) || slices.Contains(c.Settings.Data.Blacklist, uid) {
		return ErrOperation
	}
	r := a.Rule.Data
	var login ActivityEvent
	if tx.Where("user_id=? AND kind=?", uid, "USER_LOGIN").Order("occurred_at").First(&login).Error != nil || login.PreviousLogin != 0 || login.OccurredAt < c.Opened.Data["invite"] {
		return ErrOperation
	}
	var v ActivityVersion
	if tx.Where("activity_id=? AND effective_at<=?", id, login.OccurredAt).Order("revision DESC").First(&v).Error != nil || v.Status != "published" || !v.Rule.Data.Visible || !v.Rule.Data.Enabled || login.OccurredAt/1000 < v.Rule.Data.Start || v.Rule.Data.End > 0 && login.OccurredAt/1000 >= v.Rule.Data.End {
		return ErrOperation
	}
	zone, _ := time.LoadLocation(r.Zone)
	now := time.Now().In(zone)
	deadline := time.UnixMilli(login.OccurredAt).In(zone).AddDate(0, 0, r.BindDays).Unix()
	if r.End > 0 {
		deadline = min(deadline, r.End)
	}
	if deadline <= now.Unix() {
		return ErrOperation
	}
	day := now.Format("2006-01-02")
	var total, today int64
	q := tx.Model(&Invitation{}).Where("activity_id=? AND inviter_id=?", id, sender)
	if q.Count(&total).Error != nil || q.Where("day=?", day).Count(&today).Error != nil || total >= r.InviteTotal || today >= r.InviteDaily {
		return ErrOperation
	}
	rel := Invitation{PointAudit: pointAudit("system"), UserID: uid, InviterID: int(sender), ActivityID: id, Revision: a.Revision, Deadline: deadline, Status: "pending", Expected: r.Amount, Day: day}
	return tx.Create(&rel).Error
}

// processInvite 仅以可信登录、首个落库作品或指定任务资格为证据，双方奖励共同预留。
func processInvite(ctx context.Context, id int64) error {
	return operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
		var rel Invitation
		if err := tx.First(&rel, id).Error; err != nil || rel.Status != "pending" {
			return err
		}
		now := time.Now().Unix()
		if now >= rel.Deadline {
			return tx.Model(&rel).Update("status", "expired").Error
		}
		var a Activity
		if err := tx.First(&a, rel.ActivityID).Error; err != nil {
			return err
		}
		deferCheck := func() error {
			return tx.Model(&rel).Update("next_check", now+int64(c.Settings.Data.RetrySeconds)).Error
		}
		if !eligibleGrowth(tx, c, a, rel.InviterID) || slices.Contains(c.Settings.Data.Blacklist, rel.UserID) {
			return deferCheck()
		}
		var user User
		if tx.Where("status=1").First(&user, rel.UserID).Error != nil {
			return deferCheck()
		}
		var version ActivityVersion
		if err := tx.Where("activity_id=? AND revision=?", a.ID, rel.Revision).First(&version).Error; err != nil {
			return err
		}
		r := version.Rule.Data
		switch r.Trigger {
		case "first_creation":
			var first ActivityEvent
			if err := tx.Where("user_id=? AND kind IN ? AND source=?", rel.UserID, []string{"IMAGE_GENERATION_SUCCESS", "VIDEO_GENERATION_SUCCESS"}, "director").Order("occurred_at").Limit(1).Find(&first).Error; err != nil {
				return err
			}
			if first.ID == 0 || first.OccurredAt/1000 < rel.CreateTime.Unix() {
				return deferCheck()
			}
		case "task":
			var n int64
			if err := tx.Model(&Reward{}).Where("user_id=? AND status='paid' AND create_time>=? AND activity_id IN (?)", rel.UserID, rel.CreateTime, tx.Model(&Activity{}).Select("id").Where("code=? AND id<>?", r.TaskCode, a.ID)).Count(&n).Error; err != nil {
				return err
			}
			if n == 0 {
				return deferCheck()
			}
		case "login":
		default:
			return ErrOperation
		}
		var n int64
		if err := tx.Model(&Invitation{}).Where("activity_id=? AND inviter_id=? AND status='valid'", a.ID, rel.InviterID).Count(&n).Error; err != nil {
			return err
		}
		amount, err := r.inviteAmount(n + 1)
		if err != nil {
			return err
		}
		r.Amount = amount
		err = tx.Transaction(func(db *gorm.DB) error {
			w, err := growthReward(db, c, a, r, rel.Revision, rel.InviterID, fmt.Sprint("sender_", id), false)
			if err != nil {
				return err
			}
			rel.InviterRewardID = w.ID
			rel.Expected = amount
			if r.FriendPoints > 0 {
				r.Amount = r.FriendPoints
				w, err = growthReward(db, c, a, r, rel.Revision, rel.UserID, fmt.Sprint("friend_", id), false)
				if err != nil {
					return err
				}
				rel.FriendRewardID = w.ID
			}
			rel.Status = "valid"
			return db.Save(&rel).Error
		})
		if err == ErrBudget {
			return deferCheck()
		}
		return err
	})
}

// RunGrowth 从持久关系恢复未完成的验证，开关和名单在处理前复核。
func RunGrowth(ctx context.Context) error {
	var ids []int64
	if err := DB.WithContext(ctx).Model(&Invitation{}).Where("status='pending' AND next_check<=?", time.Now().Unix()).Order("next_check,id").Limit(50).Pluck("id", &ids).Error; err != nil {
		return err
	}
	for _, id := range ids {
		if err := processInvite(ctx, id); err != nil {
			common.SysError(fmt.Sprintf("invite check failed id=%d", id))
		}
	}
	return runBenefits(ctx)
}

// NewGrowthAudit 为脱敏风控事实分配审计字段。
func NewGrowthAudit() PointAudit { return pointAudit("system") }

// GrowthSummary 按实际到账和已知采购账单分别统计，缺失成本保持空值。
func GrowthSummary(ctx context.Context, uid int, self bool) (map[string]any, error) {
	db := DB.WithContext(ctx)
	out := map[string]any{}
	q := db.Model(&Invitation{})
	if self {
		q = q.Where("inviter_id=?", uid)
	}
	var total, valid, paid int64
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}
	if err := q.Where("status='valid'").Count(&valid).Error; err != nil {
		return nil, err
	}
	senders := db.Model(&Invitation{}).Select("inviter_reward_id")
	friends := db.Model(&Invitation{}).Select("friend_reward_id")
	if self {
		senders = senders.Where("inviter_id=?", uid)
		friends = friends.Where("user_id=?", uid)
	}
	if err := db.Model(&Reward{}).Where("status='paid' AND (id IN (?) OR id IN (?))", senders, friends).Select("COALESCE(SUM(amount),0)").Scan(&paid).Error; err != nil {
		return nil, err
	}
	out["Invited"] = total
	out["Valid"] = valid
	out["Paid"] = paid
	if self {
		list, err := ActivityList(ctx, uid)
		if err != nil {
			return nil, err
		}
		var offers []map[string]any
		var cfg OperationConfig
		if err = db.First(&cfg).Error; err != nil {
			return nil, err
		}
		if !slices.Contains(cfg.Settings.Data.Blacklist, uid) {
			var active []Activity
			if err = db.Where("status='published'").Find(&active).Error; err != nil {
				return nil, err
			}
			for _, a := range active {
				if a.Rule.Data.Kind == "invitation" && a.Rule.Data.Visible && a.Runtime(cfg.Settings.Data, time.Now().Unix()) == "running" {
					out["Bind"] = true
					break
				}
			}
			for _, a := range list {
				r := a.Rule.Data
				if a.Runtime != "running" {
					continue
				}
				if r.Kind == "voucher" {
					out["Redeem"] = true
				}
				if r.Kind == "invitation" {
					var n int64
					if err = db.Model(&Invitation{}).Where("activity_id=? AND inviter_id=? AND status='valid'", a.ID, uid).Count(&n).Error; err != nil {
						return nil, err
					}
					offers = append(offers, map[string]any{"Name": r.Name, "Code": InviteToken(a.ID, uid), "Count": n, "Amount": r.Amount, "Friend": r.FriendPoints, "Tiers": r.Tiers, "Trigger": r.Trigger, "Days": r.BindDays, "Task": r.TaskCode})
				}
			}
		}
		var redeemed int64
		if err := db.Model(&Redemption{}).Where("user_id=?", uid).Limit(1).Count(&redeemed).Error; err != nil {
			return nil, err
		}
		out["Redeemed"] = redeemed
		out["Offers"] = offers
		return out, nil
	}
	for _, m := range []struct {
		k string
		q *gorm.DB
	}{
		{"Generated", db.Model(&Voucher{})}, {"Used", db.Model(&Redemption{})}, {"Rejected", db.Model(&OperationRisk{}).Where("reason='redeem_rejected'")}, {"Recipients", db.Model(&BenefitTask{}).Where("status='paid'").Distinct("user_id")}, {"Pending", db.Model(&BenefitTask{}).Where("status='pending'")}, {"Failed", db.Model(&BenefitTask{}).Where("status='failed'")},
	} {
		var count int64
		if err := m.q.Count(&count).Error; err != nil {
			return nil, err
		}
		out[m.k] = count
	}
	var amounts struct{ Granted, Reserved int64 }
	if err := db.Model(&Reward{}).Select("COALESCE(SUM(CASE WHEN status='paid' THEN amount ELSE 0 END),0) AS granted, COALESCE(SUM(amount),0) AS reserved").Where("status NOT IN ?", []string{"cancelled", "expired"}).Scan(&amounts).Error; err != nil {
		return nil, err
	}
	out["Granted"] = amounts.Granted
	out["Reserved"] = amounts.Reserved
	// 按实际发放关联的可信事件统计，避免活动后续调价或改名改变历史报表。
	var canvasPaid int64
	if err := db.Table("activity_reward_record AS w").
		Joins("JOIN activity_progress_record AS p ON p.id=w.participation_id").
		Joins("JOIN activity_event_record AS e ON e.id=p.event_id").
		Where("w.status=? AND e.source=?", "paid", "canvas").
		Select("COALESCE(SUM(w.amount),0)").Scan(&canvasPaid).Error; err != nil {
		return nil, err
	}
	out["CanvasPaid"] = canvasPaid
	var cfg OperationConfig
	if err := db.First(&cfg).Error; err != nil {
		return nil, err
	}
	out["Budget"] = cfg.Settings.Data.Budget
	if billingReady.Load() {
		var costs struct {
			Estimated, Consumed, Missing int64
			Actual                       *int64
		}
		if err := db.Model(&ConsumeOrder{}).Select("COALESCE(SUM(estimated),0) AS estimated, COALESCE(SUM(settled),0) AS consumed, SUM(actual) AS actual, COUNT(*)-COUNT(actual) AS missing").Scan(&costs).Error; err != nil {
			return nil, err
		}
		out["Estimated"] = costs.Estimated
		out["Actual"] = costs.Actual
		out["Consumed"] = costs.Consumed
		out["Missing"] = costs.Missing
	}
	return out, nil
}
