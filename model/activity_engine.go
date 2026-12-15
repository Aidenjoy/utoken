package model

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"slices"
	"strings"
	"time"
)

// ActivityFact 由服务端业务构造。用户接口只允许签到与指定福利参与。
type ActivityFact struct {
	firstCanvas, firstCreator            bool
	PaidAmount                           int64
	HasBonus, FirstRecharge, FirstMember bool
	BusinessID                           int
	UserID                               int
	Kind, Source, Object, Model          string
	At                                   time.Time
	LastLogin                            int64
	ActivityID                           int64
}

// matchEvent 使用事件发生时用户与规则属性。首次原站注册不参与判断。
func (r ActivityRule) matchEvent(f ActivityFact, u User, newUser bool) bool {
	if r.Source != "" && r.Source != f.Source || r.Model != "" && r.Model != f.Model {
		return false
	}
	if r.Audience == "new" && !newUser || r.Audience == "old" && newUser || r.Audience == "roles" && !slices.Contains(r.Roles, u.Role) || (r.Kind == "targeted" || r.Audience == "users") && !slices.Contains(r.Users, u.Id) {
		return false
	}
	if f.Source == "creator" {
		switch f.Kind {
		case "work_publish":
			return r.Kind == "work_first" && f.firstCreator || r.Kind == "creator_total"
		case "template_publish":
			return r.Kind == "template_first" && f.firstCreator
		case "contest_win":
			return r.Kind == "contest_win" && f.ActivityID > 0
		default:
			return r.Kind == f.Kind && r.Category == "creator"
		}
	}
	if f.Source == "commerce" && (f.PaidAmount < r.Threshold || f.HasBonus && !r.Stack) {
		return false
	}
	switch r.Kind {
	case "canvas_first":
		return f.Source == "canvas" && f.Kind == canvasSuccess && f.firstCanvas
	case "workflow_first":
		return f.Source == "canvas" && f.Kind == workflowSuccess && f.firstCanvas
	case "canvas_daily", "canvas_total", "canvas_model", "canvas_streak":
		return f.Source == "canvas" && f.Kind == canvasSuccess
	case "order":
		return f.Source == "commerce" && f.Kind == "ORDER_PAID"
	case "first_order":
		return f.Source == "commerce" && f.Kind == "FIRST_ORDER_PAID"
	case "recharge", "first_recharge":
		return f.Source == "commerce" && f.Kind == "RECHARGE_COMPLETED" && (r.Kind == "recharge" || f.FirstRecharge)
	case "member_start":
		return f.Source == "commerce" && f.Kind == "MEMBERSHIP_ACTIVATED" && f.FirstMember
	case "member_renew":
		return f.Source == "commerce" && f.Kind == "MEMBERSHIP_RENEWED"
	case "login", "member_return":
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
	case "creation", "model", "creative_streak":
		return f.Kind == "IMAGE_GENERATION_SUCCESS" || f.Kind == "VIDEO_GENERATION_SUCCESS"
	}
	return false
}

// CaptureActivity 固化当时命中的版本。可信事件键复用业务对象，不能由外部指定奖励。
func CaptureActivity(ctx context.Context, f ActivityFact) (ActivityEvent, error) {
	var event ActivityEvent
	if f.Source == "creator" || f.Source == "commerce" || f.Source == "client" || f.Source == "canvas" || f.Kind == canvasSuccess || f.Kind == workflowSuccess || f.UserID <= 0 || f.Object == "" || f.At.IsZero() {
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
	key := fmt.Sprintf("%s:%d:%s", f.Kind, f.UserID, f.Object)
	found := tx.Where("event_key=?", key).Limit(1).Find(event)
	if found.Error != nil || found.RowsAffected != 0 {
		return found.Error
	}
	var user User
	if err := tx.Where("status=1").First(&user, f.UserID).Error; err != nil {
		return err
	}
	*event = ActivityEvent{PointAudit: pointAudit("system"), EventKey: key, BusinessID: f.BusinessID, UserID: user.Id, Kind: f.Kind, Source: f.Source, Object: f.Object, Model: f.Model, OccurredAt: f.At.UnixMilli(), Status: "done"}
	// 步骤1：开关关闭的事实也记为终态，重新开启不能追发。
	if !s.Enabled || slices.Contains(s.Blacklist, user.Id) {
		return tx.Create(event).Error
	}
	if f.Source == "creator" || f.Source == "canvas" {
		// 包括未命中活动、类别关闭期间的成功事实，防止重复领取首次奖励。
		var prior ActivityEvent
		if err := tx.Select("id").Where("user_id=? AND kind=? AND source=?", user.Id, f.Kind, f.Source).Limit(1).Find(&prior).Error; err != nil {
			return err
		}
		f.firstCanvas = prior.ID == 0
		f.firstCreator = prior.ID == 0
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
			// 注册首登仍来自会话。保留原事件的 signup/活动ID，仅用于限定新人活动。
			if strings.HasPrefix(e.Source, "signup/") {
				f.Source = "session"
			}
			if err := matchVersions(tx, c, f, User{Id: e.UserID, Role: e.LocalRole}, &e); err != nil {
				return err
			}
		}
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

// advanceTask 依据业务日推进连续或周期任务，达标时用相同事务预留资格。
func advanceTask(tx *gorm.DB, s OperationSettings, a Activity, v ActivityVersion, e ActivityEvent) (bool, error) {
	r := v.Rule.Data
	if e.Source == "creator" && !creatorEligible(tx, e) {
		return false, nil
	}
	if r.Category == "client" || e.Source == "client" || r.Category == "canvas" && e.Source != "canvas" {
		return false, nil
	}
	loc, err := time.LoadLocation(r.Zone)
	if err != nil {
		return false, err
	}
	at := time.UnixMilli(e.OccurredAt).In(loc)
	// 会员权益按事件发生时判断。发起邀请的人需具备会员资格，受邀人不受此限制。
	var member UserMembership
	if r.MemberOnly && !(r.Kind == "invitation" && e.Source == "growth" && strings.HasPrefix(e.Object, "friend_")) {
		member, err = memberAt(lockForUpdate(tx), e.UserID, at.Unix())
		if err != nil {
			return false, err
		}
		if !slices.Contains(member.Terms.Data.Activities, a.Code) {
			return false, nil
		}
	}
	day, week, month, period := dayPeriod(at, r.Period)
	var prev Participation
	q := tx.Where("activity_id=? AND user_id=?", a.ID, e.UserID)
	if err := q.Order("id DESC").Limit(1).Find(&prev).Error; err != nil {
		return false, err
	}
	if prev.ID != 0 && prev.Day > day {
		return false, nil
	}
	if (r.Kind == "canvas_total" || r.Kind == "creator_total") && !r.Repeat && prev.Progress >= r.Target {
		// 一次性累计任务已完成，后续创作不得冲掉福利卡上的领取凭据。
		return false, nil
	}
	if prev.Day == day && (r.Kind == "canvas_streak" || r.Kind == "canvas_daily" && prev.Progress >= r.Target) {
		// 同日的新节点可以触发其他活动，不能被前一个节点已经拿到的奖励拦截。
		return false, nil
	}
	if prev.Day == day && slices.Contains([]string{"checkin", "streak", "login", "creative_streak"}, r.Kind) {
		return prev.Status != "progress" && prev.Status != "limited", nil
	}
	if slices.Contains([]string{"first_image", "first_video", "welcome", "canvas_first", "workflow_first", "canvas_model"}, r.Kind) {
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
	if r.Kind == "canvas_streak" {
		amount, _, err = r.canvasMilestone(progress)
		if err != nil {
			return false, err
		}
	}
	if progress < r.Target && (r.Kind != "canvas_streak" || amount == 0) {
		if err := member.markUsed(tx); err != nil {
			return false, err
		}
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
	if err := member.markUsed(tx); err != nil {
		return false, err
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

// CaptureDirectorResults 从持久化的完成记录补采，不修改原有生成请求与结果提交事务。
func CaptureDirectorResults(ctx context.Context) error {
	db := DB.WithContext(ctx)
	var c OperationConfig
	if err := db.First(&c).Error; err != nil {
		return err
	}
	if !c.Settings.Data.Enabled {
		return nil
	}
	for _, kind := range []string{"IMAGE_GENERATION_SUCCESS", "VIDEO_GENERATION_SUCCESS"} {
		table, url := "director_image_generations", "image_url"
		if kind == "VIDEO_GENERATION_SUCCESS" {
			table, url = "director_video_generations", "video_url"
		}
		var rows []struct {
			ID, UserID  int
			Model       string
			CompletedAt int64
		}
		// 表名与列名均为服务端固定枚举；按完成时间恢复丢失的唤醒。
		err := db.Table(table+" AS g").Joins("JOIN users u ON u.id=g.user_id AND u.deleted_at IS NULL AND u.status=1").Select("g.id,g.user_id,g.model,g.completed_at").
			Where("g.status=? AND g.completed_at>=? AND TRIM(g."+url+")<>''", DirectorGenStatusSuccess, c.CreateTime.Unix()).
			Where("NOT EXISTS (SELECT 1 FROM activity_event_record e WHERE e.kind=? AND e.business_id=g.id)", kind).
			Order("g.completed_at,g.id").Limit(c.Settings.Data.BatchSize).Find(&rows).Error
		if err != nil {
			return err
		}
		for _, row := range rows {
			_, err := CaptureActivity(ctx, ActivityFact{UserID: row.UserID, Source: "director", Kind: kind, Model: row.Model, Object: fmt.Sprint(row.ID), BusinessID: row.ID, At: time.Unix(row.CompletedAt, 0)})
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// matchVersions 对延迟采集的事件也按发生时刻查找生效版本，禁止关闭期间事实在重启后补发。
func matchVersions(tx *gorm.DB, c *OperationConfig, f ActivityFact, user User, event *ActivityEvent) error {
	s := c.Settings.Data
	var acts []Activity
	q := tx.Where("status=?", "published")
	if f.ActivityID != 0 {
		q = q.Where("id=?", f.ActivityID)
	}
	if err := q.Order("id").Find(&acts).Error; err != nil {
		return err
	}
	priority := make(map[int64]int)
	// 步骤2：查询当前版本生效时间，拒绝发生在版本生效之前的事实。
	for _, a := range acts {
		var v ActivityVersion
		if err := tx.Where("activity_id=? AND effective_at<=?", a.ID, event.OccurredAt).Order("revision DESC").Limit(1).Find(&v).Error; err != nil {
			return err
		}
		if v.ID == 0 || v.Status != "published" {
			continue
		}
		a.Rule = v.Rule
		r := v.Rule.Data
		// 独立注册可锁定一项关联新人活动，其他登录事件保持原规则。
		if r.Kind == "welcome" && strings.HasPrefix(event.Source, "signup/") && event.Source != "signup/"+fmt.Sprint(a.ID) {
			continue
		}
		if event.OccurredAt < c.Opened.Data[r.Category] {
			continue
		}
		if a.Runtime(s, f.At.Unix()) != "running" || !r.matchEvent(f, user, user.Id > c.HistoricalID) {
			continue
		}
		if r.Kind == "member_return" {
			ok, err := recalledMember(tx, user.Id, f.At.Unix(), r.InactiveDays)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
		}
		if r.MemberOnly {
			m, err := memberAt(tx, user.Id, f.At.Unix())
			if err != nil {
				return err
			}
			if !slices.Contains(m.Terms.Data.Activities, a.Code) {
				continue
			}
		}
		if r.Kind == "first_image" || r.Kind == "first_video" {
			var previous int64
			var entity any = &DirectorImageGeneration{}
			resultColumn := "image_url"
			if r.Kind == "first_video" {
				entity = &DirectorVideoGeneration{}
				resultColumn = "video_url"
			}
			if err := tx.Model(entity).Where("TRIM("+resultColumn+")<>'' AND user_id=? AND status=? AND (completed_at<? OR (completed_at=? AND id<?))", user.Id, DirectorGenStatusSuccess, f.At.Unix(), f.At.Unix(), f.BusinessID).Count(&previous).Error; err != nil {
				return err
			}
			if previous > 0 {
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

// EnqueueLogin 登录路径只追加一次事实，避免等待预算锁。匹配和发放由持久任务执行。
func EnqueueLogin(ctx context.Context, u *User, at time.Time) error {
	event := ActivityEvent{PointAudit: pointAudit("system"), Kind: "USER_LOGIN", Source: "session", UserID: u.Id, LocalRole: u.Role, PreviousLogin: u.LastLoginAt, OccurredAt: at.UnixMilli(), Object: fmt.Sprint(at.UnixNano()), Status: "pending"}
	event.EventKey = fmt.Sprintf("%s:%d:%s", event.Kind, u.Id, event.Object)
	db := DB.WithContext(ctx)
	err := db.Create(&event).Error
	if err != nil && ctx.Err() == nil {
		// 超时可能发生在提交之后，按原事件键核实，不能覆盖已完成状态。
		var n int64
		if db.Model(&ActivityEvent{}).Where("event_key=?", event.EventKey).Count(&n).Error == nil && n == 1 {
			return nil
		}
	}
	return err
}
