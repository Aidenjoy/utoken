package model

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"gorm.io/gorm"
)

// InsightFilter 限制报表的维度和跨度。日期为北京时间自然日，右端包含当天。
type InsightFilter struct {
	Section  string `form:"section"`
	From     string `form:"from"`
	To       string `form:"to"`
	User     int    `form:"user"`
	Activity int64  `form:"activity"`
	Model    string `form:"model"`
	Business string `form:"business"`
	Page     int    `form:"page"`
}

func (f InsightFilter) Allowed(role int) bool {
	if role == 10 || role == 100 {
		return true
	}
	return role == 5 && f.User == 0 && (f.Section == "audience" || f.Section == "community" || f.Section == "activity" || f.Section == "creation")
}

// 整数与 ID 按十进制文本返回。禁止把客户端提供的列名或表达式传给查询。
type InsightTable struct {
	Title   string
	Columns []string
	Rows    [][]string
}
type insightReader struct {
	db              *gorm.DB
	start, end, now time.Time
	f               InsightFilter
	tables          []InsightTable
	err             error
}

func (r *insightReader) read(title string, columns []string, q *gorm.DB) {
	if r.err != nil {
		return
	}
	rows, err := q.Limit(100).Rows()
	if err != nil {
		r.err = err
		return
	}
	defer rows.Close()
	table := InsightTable{Title: title, Columns: columns, Rows: [][]string{}}
	values := make([]sql.NullString, len(columns))
	dest := make([]any, len(columns))
	for i := range dest {
		dest[i] = &values[i]
	}
	for rows.Next() {
		if r.err = rows.Scan(dest...); r.err != nil {
			return
		}
		line := make([]string, len(columns))
		for i, v := range values {
			if v.Valid {
				line[i] = v.String
			} else {
				line[i] = "—"
			}
		}
		table.Rows = append(table.Rows, line)
	}
	r.err = rows.Err()
	r.tables = append(r.tables, table)
}

func (r *insightReader) period(table string) *gorm.DB {
	return r.db.Table(table).Where("create_time>=? AND create_time<?", r.start.Local(), r.end.Local())
}

// 限制后台统计对在线连接池的占用，排队时间计入同一超时。
var reportSlots = make(chan struct{}, 2)

// ReadInsights 只读可信业务表，不触发账户初始化、过期或订单恢复。
func ReadInsights(ctx context.Context, f InsightFilter) ([]InsightTable, error) {
	now := time.Now()
	today := now.In(billingZone).Format(time.DateOnly)
	if f.To == "" {
		f.To = today
	}
	end, err := time.ParseInLocation(time.DateOnly, f.To, billingZone)
	if err != nil || f.To > today {
		return nil, ErrOperation
	}
	if f.From == "" {
		f.From = end.AddDate(0, 0, -6).Format(time.DateOnly)
	}
	start, err := time.ParseInLocation(time.DateOnly, f.From, billingZone)
	if err != nil || start.After(end) || end.Sub(start) > 30*24*time.Hour || start.Unix() < 0 || len(f.Business) > 24 || len(f.Model) > 128 || f.User < 0 || f.Activity < 0 || f.Page < 0 || f.Page > 1000000 {
		return nil, ErrOperation
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	select {
	case reportSlots <- struct{}{}:
		defer func() { <-reportSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	r := insightReader{db: DB.WithContext(ctx), start: start, end: end.AddDate(0, 0, 1), now: now, f: f}
	switch f.Section {
	case "audience":
		r.audience()
	case "creation":
		r.creation()
	case "activity":
		r.activity()
	case "community":
		r.community()
	case "sales":
		r.sales()
	case "points":
		r.points()
	case "audit":
		r.audit()
	case "costs":
		r.costs()
	case "health":
		r.health()
	default:
		return nil, ErrOperation
	}
	if r.err != nil {
		return nil, r.err
	}
	return r.tables, nil
}

func (r *insightReader) audience() {
	start, end := r.start.Unix(), r.end.Unix()
	users := r.db.Model(&User{}).Where("created_at<?", end)
	r.read("Audience", []string{"Registered", "New users", "Dormant now"}, users.Select("COUNT(*), COUNT(CASE WHEN created_at>=? THEN 1 END), COUNT(CASE WHEN created_at<? AND COALESCE(last_login_at,0)<? THEN 1 END)", start, r.now.Unix()-30*86400, r.now.Unix()-30*86400))
	arrivals := InsightTable{Title: "Daily registrations", Columns: []string{"Day", "New users"}}
	var buckets []string
	var bounds []any
	for at := start; at < end; at += 86400 {
		buckets = append(buckets, "COUNT(CASE WHEN created_at>=? AND created_at<? THEN 1 END)")
		bounds = append(bounds, at, at+86400)
	}
	r.read(arrivals.Title, buckets, r.db.Model(&User{}).Where("created_at>=? AND created_at<?", start, end).Select(strings.Join(buckets, ","), bounds...))
	if r.err != nil {
		return
	}
	for i, v := range r.tables[len(r.tables)-1].Rows[0] {
		arrivals.Rows = append(arrivals.Rows, []string{r.start.AddDate(0, 0, i).Format(time.DateOnly), v})
	}
	r.tables[len(r.tables)-1] = arrivals
	login := func(from, to int64) *gorm.DB {
		return r.db.Model(&ActivityEvent{}).Where("kind=? AND occurred_at>=? AND occurred_at<?", "USER_LOGIN", from*1000, to*1000)
	}
	day := end - 86400
	r.read("Login activity", []string{"DAU", "WAU", "MAU"}, login(end-30*86400, end).Select("COUNT(DISTINCT CASE WHEN occurred_at>=? THEN user_id END),COUNT(DISTINCT CASE WHEN occurred_at>=? THEN user_id END),COUNT(DISTINCT user_id)", day*1000, (end-7*86400)*1000))
	current := login(day, end).Select("user_id")
	r.read("Next day retention", []string{"Previous registrations", "Retained registrations"}, r.db.Model(&User{}).Where("created_at>=? AND created_at<?", day-86400, day).Select("COUNT(*),COUNT(CASE WHEN id IN (?) THEN 1 END)", current))
	r.read("Repeat logins", []string{"Previous active", "Retained active"}, login(day-86400, day).Select("COUNT(DISTINCT user_id),COUNT(DISTINCT CASE WHEN user_id IN (?) THEN user_id END)", current))
	r.read("Returning", []string{"Returning users"}, login(start, end).Where("previous_login>0 AND occurred_at>=previous_login*1000+2592000000").Select("COUNT(DISTINCT user_id)"))
	r.read("Invitations", []string{"Invited users"}, r.period("invitation_rel").Select("COUNT(DISTINCT user_id)"))
	r.read("Membership", []string{"Current members"}, r.db.Model(&UserMembership{}).Where("status='active' AND starts_at<=? AND ends_at>?", r.now.Unix(), r.now.Unix()).Select("COUNT(DISTINCT user_id)"))
	paid := r.db.Model(&PaymentOrder{}).Where("paid_at>=? AND paid_at<? AND channel<>'admin'", start, end)
	r.read("Payments", []string{"Paying users"}, paid.Session(&gorm.Session{}).Select("COUNT(DISTINCT user_id)"))
	cohort := r.db.Model(&User{}).Where("created_at>=? AND created_at<?", start, end)
	r.read("Registration funnel", []string{"New users", "First creation", "First payment"}, cohort.Select(`COUNT(*),COUNT(CASE WHEN
 id IN (SELECT user_id FROM director_image_generations WHERE status='success' AND image_url<>'' AND completed_at>0 AND completed_at<?)
 OR id IN (SELECT user_id FROM director_video_generations WHERE status='success' AND video_url<>'' AND completed_at>0 AND completed_at<?)
 OR id IN (SELECT user_id FROM consume_order_info WHERE status='settled' AND update_time<?) THEN 1 END),
 COUNT(CASE WHEN id IN (?) THEN 1 END)`, end, end, r.end.Local(), paid.Select("user_id")))
}

func (r *insightReader) orders() *gorm.DB {
	q := r.db.Model(&ConsumeOrder{}).Where("day>=? AND day<=?", r.f.From, r.f.To)
	if r.f.User > 0 {
		q = q.Where("user_id=?", r.f.User)
	}
	if r.f.Model != "" {
		q = q.Where("model=?", r.f.Model)
	}
	if r.f.Business != "" {
		q = q.Where("business=?", r.f.Business)
	}
	return q
}

func (r *insightReader) creation() {
	r.read("Platform orders", []string{"Business", "Model", "Capability", "Users", "Calls", "Settled calls", "Refunded calls", "Settled quantity"}, r.orders().Select("business,model,capability,COUNT(DISTINCT user_id),COUNT(*),COUNT(CASE WHEN status='settled' THEN 1 END),COUNT(CASE WHEN status='refunded' THEN 1 END),SUM(CASE WHEN status='settled' THEN quantity ELSE 0 END)").Group("business,model,capability").Order("COUNT(*) DESC,business,model,capability"))
	r.read("Orders by business", []string{"Business", "Users", "Calls"}, r.orders().Select("business,COUNT(DISTINCT user_id),COUNT(*)").Group("business").Order("business"))
	r.read("Orders by model", []string{"Model", "Users", "Calls"}, r.orders().Select("model,COUNT(DISTINCT user_id),COUNT(*)").Group("model").Order("COUNT(*) DESC,model"))
	r.read("Unsettled and refunded", []string{"Status", "Calls"}, r.orders().Where("status<>'settled'").Select("status,COUNT(*)").Group("status").Order("status"))
	r.read("Failure categories", []string{"Reason", "Calls"}, r.orders().Where("status<>'settled'").Select("CASE WHEN issue IN ('expired before dispatch','submission interrupted','reconciliation required','acceptance unknown','upstream rejected or failed','result exceeds storage limit','missing or out of range token usage','cancelled before dispatch') THEN issue ELSE 'other' END AS failure_group, COUNT(*)").Group("failure_group").Order("failure_group"))
	if r.f.Business == "" || r.f.Business == "director" {
		for _, item := range []struct{ table, field, title string }{{"director_image_generations", "image_url", "Director images"}, {"director_video_generations", "video_url", "Director videos"}} {
			q := r.db.Table(item.table).Where("status='success' AND "+item.field+"<>'' AND completed_at>=? AND completed_at<?", r.start.Unix(), r.end.Unix())
			if r.f.Model != "" {
				q = q.Where("model=?", r.f.Model)
			}
			if r.f.User > 0 {
				q = q.Where("user_id=?", r.f.User)
			}
			r.read(item.title, []string{"Model", "Users", "Outputs", "Average seconds"}, q.Select("model,COUNT(DISTINCT user_id),COUNT(*),AVG(CASE WHEN created_at>0 AND completed_at>=created_at THEN completed_at-created_at END)").Group("model").Order("COUNT(*) DESC,model"))
		}
	}
	if r.f.Model == "" && (r.f.Business == "" || r.f.Business == "canvas") {
		q := r.period("canvas_run_record")
		if r.f.User > 0 {
			q = q.Where("user_id=?", r.f.User)
		}
		r.read("Canvas runs", []string{"Users", "Workflows"}, q.Select("COUNT(DISTINCT user_id),COUNT(*)"))
	}
}

func (r *insightReader) activity() {
	q := r.db.Table("activity_progress_record p").Joins("LEFT JOIN activity_reward_record w ON w.participation_id=p.id").Where("p.create_time>=? AND p.create_time<?", r.start.Local(), r.end.Local())
	if r.f.Activity > 0 {
		q = q.Where("p.activity_id=?", r.f.Activity)
	}
	r.read("Participation funnel", []string{"Activity ID", "Participants", "Completed users", "Rewarded users", "Paid points", "Committed budget"}, q.Select(`p.activity_id,COUNT(DISTINCT p.user_id),COUNT(DISTINCT CASE WHEN p.progress>=p.target THEN p.user_id END),COUNT(DISTINCT CASE WHEN w.status='paid' THEN w.user_id END),SUM(CASE WHEN w.status='paid' THEN w.amount ELSE 0 END),SUM(CASE WHEN w.status NOT IN ('cancelled','expired') THEN w.amount ELSE 0 END)`).Group("p.activity_id").Order("COUNT(*) DESC,p.activity_id"))
}

func (r *insightReader) community() {
	r.read("Public works", []string{"Works", "Creators"}, activeCreators(r.period("community_work_info"), "community_work_info.user_id").Where("status='published' AND deleted=0").Select("COUNT(*),COUNT(DISTINCT user_id)"))
	r.read("Public templates", []string{"Templates", "Authors"}, activeCreators(r.period("market_template_info"), "market_template_info.user_id").Where("status='published' AND deleted=0").Select("COUNT(*),COUNT(DISTINCT user_id)"))
	r.read("Verified template uses", []string{"Uses", "Users"}, r.period("market_usage_record").Select("COUNT(*),COUNT(DISTINCT user_id)"))
	r.read("Contest submissions", []string{"Entries", "Participants"}, r.period("contest_entry_record").Select("COUNT(*),COUNT(DISTINCT user_id)"))
	r.read("Community interactions", []string{"Kind", "Interactions", "Users"}, r.period("community_rel").Where("is_active=?", true).Select("kind,COUNT(*),COUNT(DISTINCT user_id)").Group("kind").Order("kind"))
	r.read("Creator rewards", []string{"Rewarded users", "Paid points"}, r.db.Table("activity_reward_record w").Joins("JOIN activity_progress_record p ON p.id=w.participation_id JOIN activity_event_record e ON e.id=p.event_id JOIN point_record l ON l.id=w.point_record_id").Where("w.status='paid' AND e.source='creator' AND l.create_time>=? AND l.create_time<?", r.start.Local(), r.end.Local()).Select("COUNT(DISTINCT w.user_id),COALESCE(SUM(l.delta),0)"))
	r.read("Comments", []string{"Comments", "Users"}, r.period("community_comment_info").Select("COUNT(*),COUNT(DISTINCT user_id)"))
}
