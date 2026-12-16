package model

import (
	"context"
	"fmt"
	"gorm.io/gorm"
	"slices"
	"time"
)

// ActivityView 展示当前规则与实际已预留、已发放及参与数据。
type ActivityView struct {
	Activity
	Runtime                                     string
	Paid, Reserved, Released, People, Remaining int64
}

// ActivityList 一次聚合各活动预算。普通用户只看可展示且本人符合范围的配置。
func ActivityList(ctx context.Context, userID int) ([]ActivityView, error) {
	return activityListAt(DB.WithContext(ctx), userID, 0, time.Now().Unix())
}

// activityListAt 复用调用方事务与同一时刻的会员、受众和预算，activityID 为零时返回全部。
func activityListAt(db *gorm.DB, userID int, activityID, now int64) ([]ActivityView, error) {
	var c OperationConfig
	if err := db.First(&c).Error; err != nil {
		return nil, err
	}
	var user User
	if userID != 0 {
		if err := db.First(&user, userID).Error; err != nil {
			return nil, err
		}
	}
	var rows []Activity
	activities, rewards := db.Model(&Activity{}), db.Model(&Reward{})
	if activityID != 0 {
		activities = activities.Where("id=?", activityID)
		rewards = rewards.Where("activity_id=?", activityID)
	}
	// 同优先级时，用户端展示顺序与签到引擎一致。管理端继续优先列出新活动。
	order := "id DESC"
	if userID != 0 {
		order = "id ASC"
	}
	if err := activities.Order(order).Find(&rows).Error; err != nil {
		return nil, err
	}
	type totals struct{ ActivityID, People, Paid, Reserved, Released int64 }
	var sums []totals
	if err := rewards.Select(`activity_id,COUNT(DISTINCT user_id) AS people,
 SUM(CASE WHEN status='paid' THEN amount ELSE 0 END) AS paid,
 SUM(CASE WHEN status IN ('expired','cancelled') THEN amount ELSE 0 END) AS released,
 SUM(CASE WHEN status NOT IN ('expired','cancelled','paid') THEN amount ELSE 0 END) AS reserved`).Group("activity_id").Scan(&sums).Error; err != nil {
		return nil, err
	}
	byID := map[int64]totals{}
	for _, row := range sums {
		byID[row.ActivityID] = row
	}
	out := []ActivityView{}
	var member *UserMembership
	for _, a := range rows {
		r := a.Rule.Data
		if userID != 0 {
			eligible, err := segmentMatches(db, r.SegmentID, user.Id, now)
			if err != nil {
				return nil, err
			}
			if !eligible {
				continue
			}
			a.Rule.Data.SegmentID = 0
			if r.MemberOnly {
				if member == nil {
					current, err := memberAt(db, userID, now)
					if err != nil {
						return nil, err
					}
					member = &current
				}
				if !slices.Contains(member.Terms.Data.Activities, a.Code) {
					continue
				}
			}
			if r.Kind == "member_return" {
				eligible, err := recalledMember(db, userID, now, r.InactiveDays)
				if err != nil {
					return nil, err
				}
				if !eligible {
					continue
				}
			}
			if !r.Visible || r.Kind == "welcome" && user.Id <= c.HistoricalID || !slices.Contains([]string{"published", "ended"}, a.Status) || ((r.Kind == "targeted" || r.Audience == "users") && !slices.Contains(r.Users, user.Id)) || r.Audience == "roles" && !slices.Contains(r.Roles, user.Role) || r.Audience == "new" && user.Id <= c.HistoricalID || r.Audience == "old" && user.Id > c.HistoricalID {
				continue
			}
			a.Proposal.Data = nil
			a.Rule.Data.Users = nil
			a.Rule.Data.Roles = nil
			a.CreateBy = ""
			a.UpdateBy = ""
		}
		t := byID[a.ID]
		out = append(out, ActivityView{Activity: a, Runtime: a.Runtime(c.Settings.Data, now), Paid: t.Paid, Reserved: t.Reserved, Released: t.Released, People: t.People, Remaining: r.Budget - t.Paid - t.Reserved})
	}
	slices.SortStableFunc(out, func(a, b ActivityView) int { return b.Rule.Data.Priority - a.Rule.Data.Priority })
	return out, nil
}

// OperationStats 概览按默认业务日汇总真实用户、任务及资产数据。
type OperationStats struct {
	Users, Active, Activities, Running, Paused, Participants, Today, Granted, Consumed, Expired, Reserved, Paid, Budget, Reviews, Failed, Risks int64
}

// Overview 所有积分指标均为本地积分，不代表原站模型费用。
func Overview(ctx context.Context) (OperationStats, error) {
	db := DB.WithContext(ctx)
	var s OperationStats
	var c OperationConfig
	if err := db.First(&c).Error; err != nil {
		return s, err
	}
	loc, err := time.LoadLocation(c.Settings.Data.Zone)
	if err != nil {
		return s, err
	}
	now := time.Now().In(loc)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	s.Budget = c.Settings.Data.Budget
	rows, err := ActivityList(ctx, 0)
	if err != nil {
		return s, err
	}
	for _, a := range rows {
		s.Activities++
		s.Reserved += a.Reserved
		s.Paid += a.Paid
		if a.Runtime == "running" {
			s.Running++
		}
		if a.Status == "paused" {
			s.Paused++
		}
	}
	for _, m := range []struct {
		q *gorm.DB
		n *int64
	}{
		{db.Model(&User{}), &s.Users}, {db.Model(&User{}).Where("last_login_at>=?", start.Unix()), &s.Active},
		{db.Model(&Participation{}).Where("create_time>=?", start).Distinct("user_id"), &s.Participants},
		{db.Model(&Reward{}).Where("status=?", "review"), &s.Reviews}, {db.Model(&Reward{}).Where("status=?", "failed"), &s.Failed},
		{db.Model(&OperationRisk{}).Where("reason<>''"), &s.Risks},
	} {
		if err := m.q.Count(m.n).Error; err != nil {
			return s, err
		}
	}
	for _, m := range []struct {
		action string
		value  *int64
		daily  bool
	}{{"grant", &s.Today, true}, {"grant", &s.Granted, false}, {"debit", &s.Consumed, false}, {"expire", &s.Expired, false}} {
		q := db.Model(&PointRecord{}).Where("action=?", m.action)
		if m.action == "debit" {
			if err := db.Model(&PointRecord{}).Where("action IN ?", []string{"settle", "debit"}).Select("COALESCE(SUM(amount),0)").Scan(m.value).Error; err != nil {
				return s, err
			}
			continue
		}
		if m.daily {
			q = q.Where("create_time>=?", start)
		}
		if err := q.Select("COALESCE(SUM(ABS(delta)),0)").Scan(m.value).Error; err != nil {
			return s, err
		}
	}
	return s, nil
}

// RetryEvent 将失败事件重新排队，保持既有版本快照不变。
func RetryEvent(ctx context.Context, actor *User, in RewardDecision) error {
	return operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
		if err := operationActor(tx, actor, 10); err != nil {
			return err
		}
		if in.Reason == "" || !codePattern.MatchString(in.RequestID) {
			return ErrOperation
		}
		row := tx.Model(&ActivityEvent{}).Where("id=? AND status=?", in.ID, "failed").Updates(map[string]any{"status": "pending", "next_retry": 0, "attempts": 0})
		if row.Error != nil || row.RowsAffected != 1 {
			return ErrOperation
		}
		return auditOperation(tx, actor, "retry", fmt.Sprint("event/", in.ID), in.Reason, in.RequestID, "failed", "pending")
	})
}

// PointSummary 输出可用余额与实际发生额，十进制字符串避免前端丢失整数精度。
type PointSummary struct {
	Balance                              int64 `json:",string"`
	Granted, Consumed, Expired, Refunded string
}

// AccountSummary 先清算到期，再按流水动作汇总指定本地用户的积分。
func AccountSummary(ctx context.Context, uid, actor int) (PointSummary, error) {
	result, err := ApplyPoints(ctx, uid, actor, PointCommand{Action: "balance"})
	summary := PointSummary{Balance: result.Balance, Granted: "0", Consumed: "0", Expired: "0", Refunded: "0"}
	if err != nil {
		return summary, err
	}
	var rows []struct{ Kind, Amount string }
	if err = DB.WithContext(ctx).Model(&PointRecord{}).Select("CASE WHEN action='settle' THEN 'debit' WHEN action='release' THEN 'refund' ELSE action END AS kind,SUM(CASE WHEN action='settle' THEN amount ELSE ABS(delta) END) AS amount").Where("user_id=?", uid).Group("kind").Scan(&rows).Error; err != nil {
		return summary, err
	}
	for _, r := range rows {
		switch r.Kind {
		case "grant":
			summary.Granted = r.Amount
		case "debit":
			summary.Consumed = r.Amount
		case "expire":
			summary.Expired = r.Amount
		case "refund":
			summary.Refunded = r.Amount
		}
	}
	return summary, nil
}
