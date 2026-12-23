package model

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"gorm.io/gorm"
)

// Wallet 保留全账户 Balance 与 Frozen，LegacyBalance 只计旧工作台可扣的批次余量。
type Wallet struct {
	PointSummary
	LegacyBalance int64 `json:",string"`
	Today, Soon   string
	Next          int64
	Open          bool
	Unconfigured  bool `json:"Unconfigured,omitempty"`
	Claims        int64
}

// UserWallet 先清算到期，再从同一快照读取全账本和旧工作台余额，运营开关只影响活动入口。
func UserWallet(ctx context.Context, uid int) (Wallet, error) {
	db := DB.WithContext(ctx)
	summary, err := AccountSummary(ctx, uid, uid)
	w := Wallet{PointSummary: summary}
	if err != nil {
		return w, err
	}
	// 汇总流水期间可能有新入账或冻结，按同一条查询取两种余额，避免跨时点显示。
	legacy := legacyPointBatches(db, uid).Select("COALESCE(SUM(remaining),0)")
	if err = db.Model(&PointAccount{}).Select("balance, frozen, (?) AS legacy_balance", legacy).
		Where("user_id=?", uid).Take(&w).Error; err != nil {
		return w, err
	}
	var cfg OperationConfig
	// 旧库可能只有积分账本。未配置运营策略时按默认业务时区读余额，不启用活动或写入策略。
	err = cfg.Load(db)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		w.Unconfigured = true
		cfg.Settings.Data.Zone = "Asia/Shanghai"
	} else if err != nil {
		return w, err
	}
	s := cfg.Settings.Data
	w.Open = s.Enabled && len(s.Categories) > 0
	loc, err := time.LoadLocation(s.Zone)
	if err != nil {
		return w, err
	}
	now := db.NowFunc().In(loc)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	if err = db.Model(&PointRecord{}).Select("COALESCE(SUM(delta),0)").Where("user_id=? AND action=? AND create_time>=?", uid, "grant", start.UTC()).Scan(&w.Today).Error; err != nil {
		return w, err
	}
	var expiry struct {
		Soon string
		Next int64
	}
	if err = db.Model(&PointBatch{}).Where("user_id=? AND deleted=0 AND expires_at>? AND remaining>0", uid, now.Unix()).Select("COALESCE(SUM(CASE WHEN expires_at<=? THEN remaining ELSE 0 END),0) AS soon, COALESCE(MIN(expires_at),0) AS next", now.AddDate(0, 0, 7).Unix()).Scan(&expiry).Error; err != nil {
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
	if err := c.Load(db); err != nil {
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
		if slices.Contains([]string{"checkin", "streak"}, a.Rule.Data.Kind) {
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
		if r.Kind == "streak" || r.Kind == "checkin" {
			if p.Day == day {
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
			if r.Kind == "streak" && r.Tiers != "" {
				// 预览使用下一档积分，避免中间档可领取时误报最终档预算不足。
				_, amount, err = r.checkInMilestone(b.Progress % r.Target)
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
		// 隐藏活动仍由提交事务复核，预览不能代替最终判定。
		if activityID == 0 && b.Runtime == "running" && (r.Kind == "checkin" || r.Kind == "streak") {
			stack, won := checkInWinners[r.Category]
			if won && (!stack || !r.Stack) {
				if b.Reason == "" {
					b.Reason = "exclusive"
				}
			} else {
				awarded := b.Reason == "checked" && p.Status != "progress" && p.Status != "limited"
				completes := b.Reason == "" && (r.Target == 1 || b.Progress == r.Target-1)
				if b.Reason == "" && r.Kind == "streak" && r.Tiers != "" {
					amount, _, err := r.checkInMilestone(b.Progress%r.Target + 1)
					if err != nil {
						return nil, err
					}
					completes = amount > 0
				}
				if awarded || completes {
					checkInWinners[r.Category] = r.Stack
				}
			}
		}
		out = append(out, b)
	}
	return out, nil
}

// StatementLine 展示批次原来源和已核对的旧充值实付分，不返回商户、请求键或审计字段。
type StatementLine struct {
	Source                              string
	PaidFen                             int64 `json:",string,omitempty"`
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
	if uid <= 0 || page < 1 || from < 0 || until < 0 || until != 0 && until <= from || !slices.Contains([]string{"", "grant", "debit", "refund", "expire", "freeze", "settle", "release", "upgrade"}, action) {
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
			q = q.Where("b.id IS NOT NULL")
		}
		if action != "" {
			q = q.Where("p.action=?", action)
		}
		q = q.Joins("LEFT JOIN point_batch_info b ON b.point_record_id=p.id AND b.user_id=p.user_id AND b.deleted=0").Joins("LEFT JOIN activity_reward_record w ON w.point_record_id=p.id AND w.user_id=p.user_id").Joins("LEFT JOIN activity_snapshot v ON v.activity_id=w.activity_id AND v.revision=w.revision")
		columns = "p.id,p.create_time,p.action,p.delta,p.balance,p.amount AS quantity,p.expires_at,b.remaining,b.source,v.rule"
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
	now := db.NowFunc().Unix()
	topup := make(map[int64]*StatementLine)
	var grants []int64
	for i := range result.Rows {
		line := &result.Rows[i]
		line.Name = line.Rule.Data.Name
		line.Reward = receipt(Reward{PointAudit: PointAudit{ID: line.RewardID}, Amount: line.Amount, Deadline: line.Deadline, ExpiresAt: line.ExpiresAt, Status: line.Status}, now)
		if line.Action == "grant" && line.Source == "topup" && line.ExpiresAt == 0 {
			topup[line.ID] = line
			grants = append(grants, line.ID)
		}
	}
	// 步骤3：仅按本页旧充值发放凭证批量对账。没有充值表或凭证不完整时不推算实付。
	if len(grants) == 0 || !db.Migrator().HasTable(&CompatWalletReceipt{}) || !db.Migrator().HasTable(&CompatWalletOrder{}) {
		return result, nil
	}
	var payments []struct {
		PointRecordID, OrderID, PaidFen     int64
		Merchant, OrderMerchant, RequestKey string
	}
	err := db.Table("point_topup_receipt_record AS r").
		Select("r.point_record_id,r.order_id,r.paid_fen,r.merchant,o.merchant AS order_merchant,p.request_key").
		Joins("JOIN point_topup_record o ON o.id=r.order_id AND o.deleted=0 AND o.money_fen=r.paid_fen").
		Joins("JOIN point_record p ON p.id=r.point_record_id AND p.user_id=o.user_id AND p.amount=o.amount AND p.delta=o.amount AND p.deleted=0").
		Where("o.user_id=? AND r.point_record_id IN ? AND r.deleted=0 AND r.paid_fen>0 AND r.provider_trade_no<>''", uid, grants).
		Scan(&payments).Error
	if err != nil {
		return result, err
	}
	for _, p := range payments {
		if p.Merchant != "" && p.Merchant == p.OrderMerchant && p.RequestKey == "epay_"+strconv.FormatInt(p.OrderID, 10) {
			topup[p.PointRecordID].PaidFen = p.PaidFen
		}
	}
	return result, nil
}
