package model

import (
	"context"
	"slices"
	"time"

	"gorm.io/gorm"
)

// Wallet 在本地用户余额上附加业务日统计、未来七日到期金额与活动入口状态。
type Wallet struct {
	PointSummary
	Today, Soon string
	Frozen      int64 `json:",string"`
	Next        int64
	Open        bool
	Claims      int64
}

// UserWallet 先通过现有账本清算到期，运营开关只影响活动入口。
func UserWallet(ctx context.Context, uid int) (Wallet, error) {
	db := DB.WithContext(ctx)
	summary, err := AccountSummary(ctx, uid, uid)
	w := Wallet{PointSummary: summary}
	if err != nil {
		return w, err
	}
	if billingReady.Load() {
		if err = db.Model(&ConsumeOrder{}).Select("COALESCE(SUM(points),0)").Where("user_id=? AND status NOT IN ?", uid, []string{"settled", "refunded"}).Scan(&w.Frozen).Error; err != nil {
			return w, err
		}
	}
	if commerceDB.Load() == DB {
		var held int64
		if err = db.Model(&PaymentRefund{}).Where("user_id=? AND status=?", uid, "refunding").Select("COALESCE(SUM(held),0)").Scan(&held).Error; err != nil {
			return w, err
		}
		if held > int64(1<<63-1)-w.Frozen {
			return w, ErrPointBalance
		}
		w.Frozen += held
	}
	var cfg OperationConfig
	if err = db.First(&cfg).Error; err != nil {
		return w, err
	}
	s := cfg.Settings.Data
	w.Open = s.Enabled && len(s.Categories) > 0
	loc, err := time.LoadLocation(s.Zone)
	if err != nil {
		return w, err
	}
	now := time.Now().In(loc)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	if err = db.Model(&PointRecord{}).Select("COALESCE(SUM(delta),0)").Where("user_id=? AND action=? AND create_time>=?", uid, "grant", start.UTC()).Scan(&w.Today).Error; err != nil {
		return w, err
	}
	var expiry struct {
		Soon string
		Next int64
	}
	if err = db.Model(&PointBatch{}).Where("user_id=? AND expires_at>? AND remaining>0", uid, now.Unix()).Select("COALESCE(SUM(CASE WHEN expires_at<=? THEN remaining ELSE 0 END),0) AS soon, COALESCE(MIN(expires_at),0) AS next", now.AddDate(0, 0, 7).Unix()).Scan(&expiry).Error; err != nil {
		return w, err
	}
	w.Soon, w.Next = expiry.Soon, expiry.Next
	err = db.Model(&Reward{}).Where("user_id=? AND status=? AND (deadline=0 OR deadline>?) AND (expires_at=0 OR expires_at>?)", uid, "claim", now.Unix(), now.Unix()).Count(&w.Claims).Error
	return w, err
}

// Benefit 以活动业务日展示本人的周期进度、签到日历与最近资格。
type Benefit struct {
	ID                     int64 `json:",string"`
	Rule                   ActivityRule
	Remaining              int64
	Runtime, Reason, Today string
	Progress, Streak       int
	Calendar               []string
	Last                   *Receipt
}

// Receipt 只展示领取所需的历史资格，不向用户公开重试和审计信息。
type Receipt struct {
	ID                          int64 `json:",string"`
	Amount, Deadline, ExpiresAt int64
	Status                      string
}

// receipt 按最早截止时间显示已失效的待处理资格，实际结算仍由事务校验。
func receipt(w Reward, now int64) *Receipt {
	if w.ID == 0 {
		return nil
	}
	if w.Status != "paid" && w.Status != "cancelled" && (w.Deadline > 0 && w.Deadline <= now || w.ExpiresAt > 0 && w.ExpiresAt <= now) {
		w.Status = "expired"
	}
	return &Receipt{w.ID, w.Amount, w.Deadline, w.ExpiresAt, w.Status}
}

// Benefits 读取可展示的活动，按引擎相同口径预检预算；该读操作不预留资格。
func Benefits(ctx context.Context, uid int) ([]Benefit, error) {
	return benefitsAt(DB.WithContext(ctx), uid, 0, time.Now())
}

// benefitsAt 在当前事务内按福利中心口径预检；指定活动时仅查询该活动及本人的相关进度。
func benefitsAt(db *gorm.DB, uid int, activityID int64, now time.Time) ([]Benefit, error) {
	var c OperationConfig
	if err := db.First(&c).Error; err != nil {
		return nil, err
	}
	s := c.Settings.Data
	out := []Benefit{}
	if !s.Enabled {
		return out, nil
	}
	list, err := activityListAt(db, uid, activityID, now.Unix())
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return out, nil
	}
	gl, err := time.LoadLocation(s.Zone)
	if err != nil {
		return nil, err
	}
	// 步骤1：在个人记录内选择各任务最后一次推进和最近签到日，避免按历史总量加载。
	progress, grants := db.Model(&Participation{}), db.Model(&Reward{})
	if activityID != 0 {
		progress = progress.Where("activity_id=?", activityID)
		grants = grants.Where("activity_id=?", activityID)
	}
	var latest []Participation
	if err = db.Where("id IN (?)", progress.Select("MAX(id)").Where("user_id=?", uid).Group("activity_id")).Find(&latest).Error; err != nil {
		return nil, err
	}
	byActivity := map[int64]Participation{}
	for _, p := range latest {
		byActivity[p.ActivityID] = p
	}
	var rewards []Reward
	if err = db.Where("id IN (?)", grants.Select("MAX(id)").Where("user_id=?", uid).Group("activity_id")).Find(&rewards).Error; err != nil {
		return nil, err
	}
	byParticipation := map[int64]Reward{}
	for _, w := range rewards {
		byParticipation[w.ParticipationID] = w
	}
	var signIDs []int64
	for _, a := range list {
		if slices.Contains([]string{"checkin", "streak", "canvas_streak"}, a.Rule.Data.Kind) {
			signIDs = append(signIDs, a.ID)
		}
	}
	var days []Participation
	if len(signIDs) > 0 {
		if err = db.Select("DISTINCT activity_id,day").Where("user_id=? AND activity_id IN ?", uid, signIDs).Order("day DESC").Find(&days).Error; err != nil {
			return nil, err
		}
	}
	calendar := map[int64][]string{}
	for _, p := range days {
		calendar[p.ActivityID] = append(calendar[p.ActivityID], p.Day)
	}
	var totals rewardTotals
	checkInWinners := map[string]bool{}
	// 步骤2：只把当前周期的完成状态绑定到任务卡，旧资格始终保留在历史列表。
	for _, a := range list {
		r := a.Rule.Data
		if !slices.Contains(s.Categories, r.Category) {
			continue
		}
		loc, err := time.LoadLocation(r.Zone)
		if err != nil {
			return nil, err
		}
		at := now.In(loc)
		day, week, month, period := dayPeriod(at, r.Period)
		p := byActivity[a.ID]
		b := Benefit{ID: a.ID, Rule: r, Remaining: a.Remaining, Runtime: a.Runtime, Today: day}
		if p.Period == period && p.ID != 0 {
			b.Progress = p.Progress
			b.Last = receipt(byParticipation[p.ID], now.Unix())
		}
		if r.Kind == "streak" || r.Kind == "checkin" || r.Kind == "canvas_streak" {
			if p.Day == day && r.Kind != "canvas_streak" {
				b.Reason = "checked"
			}
			if p.Day != day && p.Day != at.AddDate(0, 0, -1).Format("2006-01-02") && r.Period == "continuous" {
				b.Progress = 0
				b.Last = nil
			}
			// 里程碑达标后任务进度重置，但连续自然日仍需跨周期累计。
			date := at
			if p.Day != day {
				date = at.AddDate(0, 0, -1)
			}
			start := at.AddDate(0, 0, -6).Format("2006-01-02")
			for _, d := range calendar[a.ID] {
				if d >= start {
					b.Calendar = append(b.Calendar, d)
				}
				if d == date.Format("2006-01-02") {
					b.Streak++
					date = date.AddDate(0, 0, -1)
				} else if d < start {
					break
				}
			}
		}
		if slices.Contains(s.Blacklist, uid) {
			b.Reason = "ineligible"
		}
		if r.Expiry == "date" && r.ExpireAt <= now.Unix() {
			b.Reason = "expired"
		}
		// 当天尝试因预算被拦截时，不能只显示已签到而掩盖未发奖原因。
		limitedToday := b.Reason == "checked" && p.Status == "limited"
		if b.Runtime == "running" && (b.Reason == "" || limitedToday) {
			amount := r.Amount
			if r.Kind == "canvas_streak" && r.Tiers != "" {
				// 预览使用下一档积分，避免中间档可领取时误报最终档预算不足。
				_, amount, err = r.canvasMilestone(b.Progress % r.Target)
				if err != nil {
					return nil, err
				}
			}
			b.Reason, err = rewardLimit(db, s, r, r, &totals, Reward{ActivityID: a.ID, UserID: uid, Day: day, Week: week, Month: month, GlobalDay: now.In(gl).Format("2006-01-02"), Amount: amount})
			if err != nil {
				return nil, err
			}
		}
		if limitedToday && b.Reason == "" {
			b.Reason = "limit"
		}
		// 福利列表按引擎顺序提示同类互斥。只推进进度、不生成奖励资格的任务不占互斥位。
		// 单项专题和隐藏活动仍由提交事务复核，预览不能代替最终判定。
		if activityID == 0 && b.Runtime == "running" && (r.Kind == "checkin" || r.Kind == "streak") {
			stack, won := checkInWinners[r.Category]
			if won && (!stack || !r.Stack) {
				if b.Reason == "" {
					b.Reason = "exclusive"
				}
			} else {
				awarded := b.Reason == "checked" && p.Status != "progress" && p.Status != "limited"
				completes := b.Reason == "" && (r.Target == 1 || b.Progress == r.Target-1)
				if awarded || completes {
					checkInWinners[r.Category] = r.Stack
				}
			}
		}
		out = append(out, b)
	}
	return out, nil
}

// StatementLine 用原始版本名称标识来源，不返回配置名单、请求键或审计字段。
type StatementLine struct {
	OrderID                             int64 `json:",string" gorm:"column:payment_order_id"`
	Source, Scope                       string
	ID                                  int64 `json:",string"`
	CreateTime                          time.Time
	Rule                                ConfigJSON[ActivityRule] `json:"-"`
	Name, Action                        string
	ExpiresAt                           int64
	Delta, Balance, Remaining, Quantity int64 `json:",string"`
	Status                              string
	Progress, Target                    int
	RewardID                            int64 `json:"-"`
	Amount, Deadline                    int64 `json:"-"`
	Reward                              *Receipt
}

// Statement 以固定大小分页展示用户积分或参与历史。
type Statement struct {
	Rows  []StatementLine
	Total int64
}

// UserStatement 在会话用户范围内筛选，from 含起点，until 不含终点。
func UserStatement(ctx context.Context, uid, page int, history, batches bool, action string, from, until int64) (Statement, error) {
	var result Statement
	if uid <= 0 || page < 1 || from < 0 || until < 0 || until != 0 && until <= from || !slices.Contains([]string{"", "grant", "debit", "refund", "expire", "freeze", "settle", "release", "refund_hold"}, action) {
		return result, ErrOperation
	}
	db := DB.WithContext(ctx)
	// 步骤1：先限定个人流水或进度，资格必须同用户匹配。
	q := db.Table("activity_progress_record AS p").Where("p.user_id=?", uid)
	columns := "p.id,p.create_time,p.progress,p.target,p.status,w.id AS reward_id,w.amount,w.deadline,w.expires_at,v.rule"
	if history {
		q = q.Joins("LEFT JOIN activity_reward_record w ON w.participation_id=p.id AND w.user_id=p.user_id").Joins("JOIN activity_snapshot v ON v.activity_id=p.activity_id AND v.revision=p.revision")
	} else {
		if _, err := ApplyPoints(ctx, uid, uid, PointCommand{Action: "balance"}); err != nil {
			return result, err
		}
		q = db.Table("point_record AS p").Where("p.user_id=?", uid)
		if batches {
			action = "grant"
		}
		if action != "" {
			q = q.Where("p.action=?", action)
		}
		q = q.Joins("LEFT JOIN point_batch_info b ON b.point_record_id=p.id AND b.user_id=p.user_id").Joins("LEFT JOIN activity_reward_record w ON w.point_record_id=p.id AND w.user_id=p.user_id").Joins("LEFT JOIN activity_snapshot v ON v.activity_id=w.activity_id AND v.revision=w.revision")
		columns = "p.id,p.create_time,p.action,p.delta,p.balance,p.amount AS quantity,p.expires_at,b.remaining,b.source,b.scope,b.payment_order_id,v.rule"
	}
	if from > 0 {
		q = q.Where("p.create_time>=?", time.Unix(from, 0).UTC())
	}
	if until > 0 {
		q = q.Where("p.create_time<?", time.Unix(until, 0).UTC())
	}
	// 步骤2：快照只提取原名，待领取金额和有效期以实际资格为准。
	if err := q.Count(&result.Total).Error; err != nil {
		return result, err
	}
	if err := q.Select(columns).Order("p.id DESC").Limit(20).Offset((page - 1) * 20).Find(&result.Rows).Error; err != nil {
		return result, err
	}
	now := time.Now().Unix()
	for i := range result.Rows {
		line := &result.Rows[i]
		line.Name = line.Rule.Data.Name
		line.Reward = receipt(Reward{PointAudit: PointAudit{ID: line.RewardID}, Amount: line.Amount, Deadline: line.Deadline, ExpiresAt: line.ExpiresAt, Status: line.Status}, now)
	}
	return result, nil
}
