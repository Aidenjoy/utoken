package model

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/QuantumNous/new-api/internal/operation"
	"gorm.io/gorm"
	"slices"
	"time"
)

// ActivityFact 由服务端业务构造。用户接口只允许签到与指定福利参与。
type ActivityFact struct {
	BusinessID                  int
	UserID                      int
	Kind, Source, Object, Model string
	At                          time.Time
	LastLogin                   int64
	ActivityID                  int64
}

// matchEvent 使用事件发生时用户与规则属性。首次原站注册不参与判断。
func (r ActivityRule) matchEvent(f ActivityFact, u operation.Subject, newUser bool) bool {
	if r.Source != "" && r.Source != f.Source || r.Model != "" && r.Model != f.Model {
		return false
	}
	if r.Audience == "new" && !newUser || r.Audience == "old" && newUser || r.Audience == "roles" && !slices.Contains(r.Roles, u.Role) || (r.Kind == "targeted" || r.Audience == "users") && !slices.Contains(r.Users, u.ID) {
		return false
	}
	switch r.Kind {
	case "login":
		return f.Kind == "USER_LOGIN"
	case "welcome":
		return f.Kind == "USER_LOGIN" && newUser && f.LastLogin == 0
	case "return":
		return f.Kind == "USER_LOGIN" && f.LastLogin > 0 && f.At.Unix()-f.LastLogin >= int64(r.InactiveDays)*86400
	case "streak", "checkin":
		return f.Kind == "USER_CHECK_IN"
	case "targeted", "benefit":
		return f.Kind == "ACTIVITY_MANUAL_CLAIM" && f.ActivityID != 0
	case "first_image", "image":
		return f.Kind == "IMAGE_GENERATION_SUCCESS"
	case "first_video", "video":
		return f.Kind == "VIDEO_GENERATION_SUCCESS"
	case "creation", "model", "first_creation":
		return slices.Contains(creationEvents, f.Kind)
	}
	return false
}

// CaptureActivity 固化当时命中的版本。可信事件键复用业务对象，不能由外部指定奖励。
func CaptureActivity(ctx context.Context, f ActivityFact) (ActivityEvent, error) {
	var event ActivityEvent
	if f.Source == "canvas" || f.Source == "workbench" || f.UserID <= 0 || f.Object == "" || f.At.IsZero() {
		return event, ErrOperation
	}
	err := operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
		return captureActivity(tx, c, f, &event)
	})
	return event, err
}

// captureActivity 在运营锁内按业务唯一键保存事件和生效版本，允许画布节点和工作流同事务入库。
func captureActivity(tx *gorm.DB, c *OperationConfig, f ActivityFact, event *ActivityEvent) error {
	s := c.Settings.Data
	key := operation.EventV1{UserID: f.UserID, Kind: f.Kind, Source: f.Source, Object: f.Object, At: f.At}.Key()
	found := tx.Where("event_key=?", key).Limit(1).Find(event)
	if found.Error != nil || found.RowsAffected != 0 {
		return found.Error
	}
	user, err := operationSubject(tx, f.UserID)
	if err != nil {
		return err
	}
	if user.Status != 1 {
		return gorm.ErrRecordNotFound
	}
	*event = ActivityEvent{PointAudit: pointAudit("system"), EventKey: key, BusinessID: f.BusinessID, UserID: user.ID, Kind: f.Kind, Source: f.Source, Object: f.Object, Model: f.Model, OccurredAt: f.At.UnixMilli(), Status: "done"}
	// 步骤1：开关关闭的事实也记为终态，重新开启不能追发。
	if !s.Enabled || slices.Contains(s.Blacklist, user.ID) {
		return tx.Create(event).Error
	}
	if err := matchVersions(tx, c, f, user, event); err != nil {
		return err
	}
	if len(event.Snapshots.Data) > 0 {
		event.Status = "pending"
	}
	return tx.Create(event).Error
}

// CheckRisk 将每次用户主动操作按分钟计入本地用户和来源两个维度，拒绝也留痕。
func CheckRisk(ctx context.Context, user int, ip string) error {
	denied := false
	err := operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
		s := c.Settings.Data
		rec := OperationRisk{PointAudit: pointAudit("system"), UserID: user, IPHash: fmt.Sprintf("%x", sha256.Sum256([]byte(ip)))}
		var u, n int64
		since := time.Now().Add(-time.Minute)
		if e := tx.Model(&OperationRisk{}).Where("user_id=? AND create_time>=?", user, since).Count(&u).Error; e != nil {
			return e
		}
		if e := tx.Model(&OperationRisk{}).Where("ip_hash=? AND create_time>=?", rec.IPHash, since).Count(&n).Error; e != nil {
			return e
		}
		switch {
		case slices.Contains(s.Blacklist, user):
			rec.Reason = "blacklist"
		case u >= int64(s.UserRate):
			rec.Reason = "user_rate"
		case n >= int64(s.IPRate):
			rec.Reason = "ip_rate"
		}
		denied = rec.Reason != ""
		return tx.Create(&rec).Error
	})
	if err == nil && denied {
		return ErrOperation
	}
	return err
}

// dayPeriod 业务日期按本地日历计算，跨 DST 不用固定 24 小时推算前一天。
func dayPeriod(at time.Time, period string) (string, string, string, string) {
	day := at.Format("2006-01-02")
	year, w := at.ISOWeek()
	week := fmt.Sprintf("%04d-W%02d", year, w)
	month := day[:7]
	return day, week, month, map[string]string{"daily": day, "weekly": week, "monthly": month}[period]
}

// ProcessActivityEvent 在一个事务内推进全部命中任务，重复处理已完成事件无副作用。
func ProcessActivityEvent(ctx context.Context, id int64) error {
	err := operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
		var e ActivityEvent
		if err := tx.First(&e, id).Error; err != nil {
			return err
		}
		if e.Status != "pending" {
			return nil
		}
		if e.Kind == "USER_LOGIN" && len(e.Snapshots.Data) == 0 && c.Settings.Data.Enabled {
			f := ActivityFact{UserID: e.UserID, Kind: e.Kind, Source: e.Source, LastLogin: e.PreviousLogin, At: time.UnixMilli(e.OccurredAt)}
			if err := matchVersions(tx, c, f, operation.Subject{ID: e.UserID, Role: e.LocalRole}, &e); err != nil {
				return err
			}
		}
		return applyActivitySnapshots(tx, c, e)
	})
	if err != nil {
		retryErr := operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
			var e ActivityEvent
			if x := tx.First(&e, id).Error; x != nil || e.Status == "done" {
				return x
			}
			e.Attempts++
			e.Failure = "event processing failed"
			e.NextRetry = time.Now().Unix() + int64(c.Settings.Data.RetrySeconds)
			if e.Attempts >= c.Settings.Data.Attempts {
				e.Status = "failed"
			}
			return tx.Save(&e).Error
		})
		return errors.Join(err, retryErr)
	}
	return nil
}

// CheckInActivity 要求本次签到确实推进所点活动。保留全部命中版本的优先级和叠加规则，
// 不按客户端 ID 缩小候选集。互斥、已签到或资格变化时，不能只为另一张卡留下奖励。
func CheckInActivity(ctx context.Context, uid int, target int64) ([]Participation, error) {
	if uid <= 0 || target <= 0 {
		return nil, ErrOperation
	}
	var rows []Participation
	err := operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
		now := time.Now()
		f := ActivityFact{UserID: uid, Source: "user", Kind: "USER_CHECK_IN", Object: fmt.Sprint(now.UnixNano()), At: now}
		var event ActivityEvent
		if err := captureActivity(tx, c, f, &event); err != nil {
			return err
		}
		if event.Status != "pending" {
			return ErrCheckInUnavailable
		}
		if err := applyActivitySnapshots(tx, c, event); err != nil {
			return err
		}
		if err := tx.Where("event_id=? AND user_id=?", event.ID, uid).Find(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			if row.ActivityID == target {
				if row.Status == "limited" {
					return ErrCheckInLimit
				}
				return nil
			}
		}
		return ErrCheckInUnavailable
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// applyActivitySnapshots 在调用方的运营事务中依次推进已锁定的版本。
func applyActivitySnapshots(tx *gorm.DB, c *OperationConfig, e ActivityEvent) error {
	blocked := map[string]bool{}
	for _, snapshot := range e.Snapshots.Data {
		var v ActivityVersion
		if err := tx.First(&v, snapshot).Error; err != nil {
			return err
		}
		r := v.Rule.Data
		if stack, ok := blocked[r.Category]; ok && (!stack || !r.Stack) {
			continue
		}
		var a Activity
		if err := tx.First(&a, v.ActivityID).Error; err != nil {
			return err
		}
		s := c.Settings.Data
		if e.OccurredAt < c.Opened.Data[r.Category] || a.Runtime(s, time.Now().Unix()) != "running" || !slices.Contains(s.Categories, r.Category) || slices.Contains(s.Blacklist, e.UserID) {
			continue
		}
		won, err := advanceTask(tx, s, a, v, e)
		if err != nil {
			return err
		}
		if won {
			blocked[r.Category] = r.Stack
		}
	}
	e.Status = "done"
	e.Failure = ""
	return tx.Save(&e).Error
}

// advanceTask 依据业务日推进连续或周期任务，达标时用相同事务预留资格。
func advanceTask(tx *gorm.DB, s OperationSettings, a Activity, v ActivityVersion, e ActivityEvent) (bool, error) {
	r := v.Rule.Data
	loc, err := time.LoadLocation(r.Zone)
	if err != nil {
		return false, err
	}
	at := time.UnixMilli(e.OccurredAt).In(loc)
	day, week, month, period := dayPeriod(at, r.Period)
	var prev Participation
	q := tx.Where("activity_id=? AND user_id=?", a.ID, e.UserID)
	if err := q.Order("id DESC").Limit(1).Find(&prev).Error; err != nil {
		return false, err
	}
	if prev.ID != 0 && prev.Day > day {
		return false, nil
	}
	// 当日创作任务已完成后保留领取凭据，新创作可继续触发其他活动。
	if prev.Period == period && prev.Progress >= r.Target && r.Period == "daily" && slices.Contains(creationEvents, e.Kind) {
		return false, nil
	}
	if prev.Day == day && slices.Contains([]string{"checkin", "streak", "login"}, r.Kind) {
		return prev.Status != "progress" && prev.Status != "limited", nil
	}
	if slices.Contains([]string{"first_image", "first_video", "welcome", "first_creation"}, r.Kind) {
		if prev.ID != 0 {
			return false, nil
		}
	}
	progress := 1
	if prev.ID != 0 && prev.Period == period && prev.Progress < r.Target {
		if r.Period != "continuous" || prev.Day == at.AddDate(0, 0, -1).Format("2006-01-02") {
			progress += prev.Progress
		}
	}
	p := Participation{PointAudit: pointAudit("system"), ActivityID: a.ID, EventID: e.ID, UserID: e.UserID, Revision: v.Revision, Period: period, Day: day, Progress: progress, Target: r.Target, Status: "progress"}
	amount := r.Amount
	if r.Kind == "streak" {
		amount, _, err = r.checkInMilestone(progress)
		if err != nil {
			return false, err
		}
	}
	if progress < r.Target && (r.Kind != "streak" || amount == 0) {
		return false, tx.Create(&p).Error
	}
	gl, err := time.LoadLocation(s.Zone)
	if err != nil {
		return false, err
	}
	reward := Reward{PointAudit: pointAudit("system"), UserID: e.UserID, ActivityID: a.ID, Revision: v.Revision, ParticipationID: p.ID, Amount: amount, Day: day, Week: week, Month: month, GlobalDay: at.In(gl).Format("2006-01-02"), Status: map[string]string{"auto": "ready", "manual": "claim", "review": "review"}[r.Mode]}
	if r.ClaimDays > 0 {
		reward.Deadline = at.AddDate(0, 0, r.ClaimDays).Unix()
	}
	switch r.Expiry {
	case "today":
		reward.ExpiresAt = time.Date(at.Year(), at.Month(), at.Day()+1, 0, 0, 0, 0, loc).Unix()
	case "days":
		reward.ExpiresAt = at.AddDate(0, 0, r.Days).Unix()
	case "date":
		reward.ExpiresAt = r.ExpireAt
	}
	if reward.ExpiresAt != 0 && reward.ExpiresAt <= time.Now().Unix() {
		return false, nil
	}
	// 步骤2：历史版本决定金额，当前及历史两套上限均须满足。
	reason, err := rewardLimit(tx, s, a.Rule.Data, r, &rewardTotals{}, reward)
	if err != nil {
		return false, err
	}
	if reason != "" {
		p.Status = "limited"
		return false, tx.Create(&p).Error
	}
	p.Status = reward.Status
	if err := tx.Create(&p).Error; err != nil {
		return false, err
	}
	return true, tx.Create(&reward).Error
}

// rewardTotals 只在同一次用户页查询内复用。写侧每次预留均重新读取。
type rewardTotals struct {
	AllPoints, Today, Personal, PersonalToday int64
	loaded                                    bool
}

// rewardLimit 供用户预览及持锁的引擎执行共用，先做减法比较防止溢出。
func rewardLimit(tx *gorm.DB, s OperationSettings, current, r ActivityRule, g *rewardTotals, w Reward) (string, error) {
	if !g.loaded {
		q := tx.Model(&Reward{}).Where("status NOT IN ?", []string{"cancelled", "expired"})
		if err := q.Select(`COALESCE(SUM(amount),0) AS all_points,
 COALESCE(SUM(CASE WHEN global_day=? THEN amount ELSE 0 END),0) AS today,
 COALESCE(SUM(CASE WHEN user_id=? THEN amount ELSE 0 END),0) AS personal,
 COALESCE(SUM(CASE WHEN user_id=? AND global_day=? THEN amount ELSE 0 END),0) AS personal_today`, w.GlobalDay, w.UserID, w.UserID, w.GlobalDay).Scan(g).Error; err != nil {
			return "", err
		}
		g.loaded = true
	}
	fits := func(used, limit int64) bool { return limit == 0 || w.Amount <= limit-used }
	if s.Budget == 0 || !fits(g.AllPoints, s.Budget) || !fits(g.Today, s.DailyBudget) {
		return "budget", nil
	}
	if !fits(g.Personal, s.UserTotal) || !fits(g.PersonalToday, s.UserDaily) {
		return "limit", nil
	}
	var b struct{ Points, Today, Users int64 }
	if err := tx.Model(&Reward{}).Where("activity_id=? AND status NOT IN ?", w.ActivityID, []string{"cancelled", "expired"}).Select("COALESCE(SUM(amount),0) AS points, COALESCE(SUM(CASE WHEN day=? THEN amount ELSE 0 END),0) AS today,COUNT(DISTINCT user_id) AS users", w.Day).Scan(&b).Error; err != nil {
		return "", err
	}
	var u struct{ Points, Today, Times, Daily, Weekly, Monthly int64 }
	if err := tx.Model(&Reward{}).Where("activity_id=? AND user_id=? AND status NOT IN ?", w.ActivityID, w.UserID, []string{"cancelled", "expired"}).Select(`COALESCE(SUM(amount),0) AS points,COALESCE(SUM(CASE WHEN day=? THEN amount ELSE 0 END),0) AS today,COUNT(*) AS times,
 COUNT(CASE WHEN day=? THEN 1 END) AS daily,COUNT(CASE WHEN week=? THEN 1 END) AS weekly,COUNT(CASE WHEN month=? THEN 1 END) AS monthly`, w.Day, w.Day, w.Week, w.Month).Scan(&u).Error; err != nil {
		return "", err
	}
	for _, rule := range []ActivityRule{current, r} {
		if !fits(b.Points, rule.Budget) || !fits(b.Today, rule.DailyBudget) {
			return "budget", nil
		}
		if !fits(u.Points, rule.UserTotal) || !fits(u.Today, rule.UserDaily) || rule.Participants > 0 && u.Times == 0 && b.Users >= rule.Participants {
			return "limit", nil
		}
		if (!rule.Repeat || rule.Period == "once") && u.Times > 0 || rule.Total > 0 && u.Times >= rule.Total || rule.Daily > 0 && u.Daily >= rule.Daily || rule.Weekly > 0 && u.Weekly >= rule.Weekly || rule.Monthly > 0 && u.Monthly >= rule.Monthly {
			return "limit", nil
		}
		if rule.Period == "daily" && u.Daily > 0 || rule.Period == "weekly" && u.Weekly > 0 || rule.Period == "monthly" && u.Monthly > 0 {
			return "limit", nil
		}
	}
	return "", nil
}

// matchVersions 对延迟采集的事件也按发生时刻查找生效版本，禁止关闭期间事实在重启后补发。
func matchVersions(tx *gorm.DB, c *OperationConfig, f ActivityFact, user operation.Subject, event *ActivityEvent) error {
	s := c.Settings.Data
	// 先按事发时间取各活动的最大修订，再判断该修订的状态。提前过滤会越过暂停版本。
	latest := tx.Model(&ActivityVersion{}).Select("activity_id,MAX(revision) AS revision").Where("effective_at<=?", event.OccurredAt)
	if f.ActivityID != 0 {
		latest = latest.Where("activity_id=?", f.ActivityID)
	}
	latest = latest.Group("activity_id")
	var versions []struct {
		ActivityVersion
		Code string
	}
	if err := tx.Model(&ActivityVersion{}).Select("activity_snapshot.*,current_activity.code").
		Joins("JOIN (?) AS latest ON latest.activity_id=activity_snapshot.activity_id AND latest.revision=activity_snapshot.revision", latest).
		Joins("JOIN activity_info AS current_activity ON current_activity.id=activity_snapshot.activity_id").
		Where("current_activity.status=? AND activity_snapshot.status=?", "published", "published").
		Order("activity_snapshot.activity_id").Find(&versions).Error; err != nil {
		return err
	}
	priority := make(map[int64]int, len(versions))
	prior := make(map[string]bool)
	for _, v := range versions {
		a := Activity{Code: v.Code, Status: v.Status, Rule: v.Rule}
		r := v.Rule.Data
		if event.OccurredAt < c.Opened.Data[r.Category] {
			continue
		}
		if a.Runtime(s, f.At.Unix()) != "running" || !r.matchEvent(f, user, user.ID > c.HistoricalID) {
			continue
		}
		if r.Kind == "first_creation" || r.Kind == "first_image" || r.Kind == "first_video" {
			previous, cached := prior[r.Kind]
			if !cached {
				var err error
				previous, err = earlierCreation(tx, f, r.Kind)
				if err != nil {
					return err
				}
				prior[r.Kind] = previous
			}
			if previous {
				continue
			}
		}
		if v.EffectiveAt <= event.OccurredAt {
			priority[v.ID] = r.Priority
			event.Snapshots.Data = append(event.Snapshots.Data, v.ID)
		}
	}
	// 步骤3：互斥活动按事件发生时的版本优先级结算，同级保留活动 ID 顺序。
	slices.SortStableFunc(event.Snapshots.Data, func(a, b int64) int { return priority[b] - priority[a] })
	return nil
}
