package model

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"gorm.io/gorm"
)

// ReachMetrics 用户数在每个分组及总计分别去重，积分使用整数序列化。
type ReachMetrics struct {
	Views, Viewers, Clicks, Clickers                                        int
	Participants, Completions, Recipients, Creators, Recharges, Memberships int
	Points                                                                  int64 `json:",string"`
	Budget                                                                  int64 `json:",string"`
	people                                                                  map[int]uint16
}

type ReachRow struct {
	ContentID             int64 `json:",string"`
	Revision              int64
	SegmentID             int64 `json:",string"`
	ActivityID            int64 `json:",string"`
	Page, Position, Title string
	ReachMetrics
}

type ReachReport struct {
	From, To string
	Total    ReachMetrics
	Rows     []*ReachRow
}

const (
	metricView uint16 = 1 << iota
	metricClick
	metricJoin
	metricDone
	metricPaid
	metricCreate
	metricRecharge
	metricMember
)

// add 按用户位集去重，同一用户的不同发奖额度仍逐笔累计。
func (m *ReachMetrics) add(uid int, kind uint16, value int64) {
	if m.people == nil {
		m.people = make(map[int]uint16)
	}
	first := m.people[uid]&kind == 0
	m.people[uid] |= kind
	switch kind {
	case metricView:
		m.Views++
		if first {
			m.Viewers++
		}
	case metricClick:
		m.Clicks++
		if first {
			m.Clickers++
		}
	case metricJoin:
		if first {
			m.Participants++
		}
	case metricDone:
		if first {
			m.Completions++
		}
		m.Budget += value
	case metricPaid:
		if first {
			m.Recipients++
		}
		m.Points += value
	case metricCreate:
		if first {
			m.Creators++
		}
	case metricRecharge:
		if first {
			m.Recharges++
		}
	case metricMember:
		if first {
			m.Memberships++
		}
	}
}

type reachClick struct {
	event reachEvent
	row   *ReachRow
}
type reachCohort struct {
	report *ReachReport
	clicks map[int][]reachClick
}

// convert 先按完整点击序列归因，再检查筛选条件，防止切换版位筛选时重复归因。
// 活动进度只与该活动的点击关联；创作、支付只归给最后一次点击。
func (c reachCohort) convert(uid int, activity, when int64, kind uint16, value int64) {
	clicks := c.clicks[uid]
	for i := len(clicks) - 1; i >= 0; i-- {
		click := clicks[i]
		e := click.event
		if e.EventTime > when || activity != 0 && e.ActivityID != activity {
			continue
		}
		if click.row != nil && when-e.EventTime < int64(e.WindowHours)*3600000 {
			click.row.add(uid, kind, value)
			c.report.Total.add(uid, kind, value)
		}
		return
	}
}

// outcomes 只读服务端完成事实，不将客户端事件、调账、沙箱支付或空结果计为转化。
func (c reachCohort) outcomes(tx *gorm.DB, ids []int, from, to time.Time) error {
	type participation struct {
		UserID                         int
		ActivityID, OccurredAt, Amount int64
		Status                         string
	}
	var activities []participation
	err := tx.Table("activity_progress_record AS p").
		Select("p.user_id,p.activity_id,e.occurred_at,r.amount,r.status").
		Joins("JOIN activity_event_record AS e ON e.id=p.event_id AND e.user_id=p.user_id").
		Joins("LEFT JOIN activity_reward_record AS r ON r.participation_id=p.id").
		Where("p.user_id IN ? AND e.occurred_at>=? AND e.occurred_at<? AND p.status<>?", ids, from.UnixMilli(), to.UnixMilli(), "limited").
		Scan(&activities).Error
	if err != nil {
		return err
	}
	for _, r := range activities {
		c.convert(r.UserID, r.ActivityID, r.OccurredAt, metricJoin, 0)
		if r.Status != "" {
			if r.Status == "cancelled" || r.Status == "expired" {
				r.Amount = 0
			}
			c.convert(r.UserID, r.ActivityID, r.OccurredAt, metricDone, r.Amount)
		}
	}
	var grants []struct {
		UserID             int
		ActivityID, Amount int64
		CreateTime         time.Time
	}
	err = tx.Table("activity_reward_record AS r").Select("r.user_id,r.activity_id,r.amount,p.create_time").
		Joins("JOIN point_record AS p ON p.id=r.point_record_id AND p.user_id=r.user_id").
		Where("r.user_id IN ? AND r.status=? AND p.action=? AND p.create_time>=? AND p.create_time<?", ids, "paid", "grant", from, to).Scan(&grants).Error
	if err != nil {
		return err
	}
	for _, g := range grants {
		c.convert(g.UserID, g.ActivityID, g.CreateTime.UnixMilli(), metricPaid, g.Amount)
	}
	for _, src := range []struct {
		table  any
		result string
	}{{&DirectorImageGeneration{}, "image_url"}, {&DirectorVideoGeneration{}, "video_url"}} {
		var created []struct {
			UserID      int
			CompletedAt int64
		}
		err = tx.Model(src.table).Select("user_id,completed_at").Where("user_id IN ? AND status=? AND completed_at>=? AND completed_at<? AND TRIM("+src.result+")<>''", ids, DirectorGenStatusSuccess, from.Unix(), to.Unix()).Scan(&created).Error
		if err != nil {
			return err
		}
		for _, r := range created {
			c.convert(r.UserID, 0, r.CompletedAt*1000, metricCreate, 0)
		}
	}
	var settled []struct {
		UserID     int
		CreateTime time.Time
	}
	err = tx.Table("consume_order_info AS o").Select("o.user_id,l.create_time").
		Joins("JOIN consume_order_log AS l ON l.consume_order_id=o.id AND l.status='settled'").
		Where("o.user_id IN ? AND o.business IN ? AND o.status='settled' AND o.issue NOT LIKE ? AND o.results NOT IN ? AND l.create_time>=? AND l.create_time<?", ids, []string{"canvas", "workbench"}, "reconciled%", []string{"", "null", "[]"}, from, to).Scan(&settled).Error
	if err != nil {
		return err
	}
	for _, r := range settled {
		c.convert(r.UserID, 0, r.CreateTime.UnixMilli(), metricCreate, 0)
	}
	var payments []PaymentOrder
	err = tx.Select("user_id,kind,paid_at").Where("user_id IN ? AND paid_at>=? AND paid_at<? AND amount>0 AND status='done' AND channel<>'' AND trade<>'' AND channel NOT IN ?", ids, from.Unix(), to.Unix(), []string{"admin", "sandbox"}).Find(&payments).Error
	if err != nil {
		return err
	}
	for _, r := range payments {
		switch r.Kind {
		case "recharge":
			c.convert(r.UserID, 0, r.PaidAt*1000, metricRecharge, 0)
		case "member":
			c.convert(r.UserID, 0, r.PaidAt*1000, metricMember, 0)
		}
	}
	return nil
}

// ReachFilter 筛选条件只作用于已归因结果，时间按业务日期解析。
type ReachFilter struct {
	From     string `form:"from"`
	To       string `form:"to"`
	Page     string `form:"page"`
	Position string `form:"position"`
	Activity string `form:"activity"`
	Segment  string `form:"segment"`
}

// ReachAnalytics 以北京时间查询至多 31 日的曝光及点击，按点击当时的窗口追踪后续转化。
func ReachAnalytics(ctx context.Context, q ReachFilter) (ReachReport, error) {
	loc := time.FixedZone("CST", 8*3600)
	today := time.Now().In(loc)
	out := ReachReport{Rows: []*ReachRow{}, From: q.From, To: q.To}
	if out.To == "" {
		out.To = today.Format(time.DateOnly)
	}
	if out.From == "" {
		out.From = out.To
	}
	from, err := time.ParseInLocation(time.DateOnly, out.From, loc)
	if err != nil {
		return out, ErrOperation
	}
	end, err := time.ParseInLocation(time.DateOnly, out.To, loc)
	if err != nil || end.Before(from) || end.Sub(from) > 30*24*time.Hour || from.Year() < 2024 || end.Year() > 9998 {
		return out, ErrOperation
	}
	end = end.AddDate(0, 0, 1)
	until := end.Add(721 * time.Hour)
	if until.After(today) {
		until = today.Add(time.Second)
	}
	page, pos, activity, segment := q.Page, q.Position, q.Activity, q.Segment
	if page != "" && page != "campaign" && !slices.Contains(reachPages, page) || !slices.Contains([]string{"", "top", "bottom", "campaign"}, pos) {
		return out, ErrOperation
	}
	for _, id := range []string{activity, segment} {
		if id != "" {
			if n, err := strconv.ParseInt(id, 10, 64); err != nil || n < 0 {
				return out, ErrOperation
			}
		}
	}
	db := DB.WithContext(ctx)
	var events []reachEvent
	err = db.Where("(action=? AND event_time>=? AND event_time<?) OR (action=? AND event_time>=? AND event_time<?)", "view", from.UnixMilli(), end.UnixMilli(), "click", from.UnixMilli(), until.UnixMilli()).Order("event_time,id").Limit(100001).Find(&events).Error
	if err != nil {
		return out, err
	}
	if len(events) > 100000 {
		return out, ErrOperation
	}
	cohort := reachCohort{report: &out, clicks: make(map[int][]reachClick)}
	rows := make(map[string]*ReachRow)
	var ids []int
	for _, e := range events {
		var r *ReachRow
		if e.ViewTime >= from.UnixMilli() && e.ViewTime < end.UnixMilli() && (page == "" || page == e.Page) && (pos == "" || pos == e.Position) && (activity == "" || activity == fmt.Sprint(e.ActivityID)) && (segment == "" || segment == fmt.Sprint(e.SegmentID)) {
			key := fmt.Sprintf("%d/%d/%s", e.ContentID, e.Revision, e.Page)
			r = rows[key]
			if r == nil {
				var version reachSnapshot
				if err := db.Where("content_id=? AND revision=?", e.ContentID, e.Revision).First(&version).Error; err != nil {
					return out, err
				}
				r = &ReachRow{ContentID: e.ContentID, Revision: e.Revision, Page: e.Page, Position: e.Position, SegmentID: e.SegmentID, ActivityID: e.ActivityID, Title: version.Entry.Data.Spec.Title}
				rows[key] = r
				out.Rows = append(out.Rows, r)
			}
			kind := metricView
			if e.Action == "click" {
				kind = metricClick
				if _, ok := cohort.clicks[e.UserID]; !ok {
					ids = append(ids, e.UserID)
				}
			}
			r.add(e.UserID, kind, 0)
			out.Total.add(e.UserID, kind, 0)
		}
		if e.Action == "click" && (r != nil || len(cohort.clicks[e.UserID]) > 0) {
			cohort.clicks[e.UserID] = append(cohort.clicks[e.UserID], reachClick{e, r})
		}
	}
	for batch := range slices.Chunk(ids, 300) {
		if err := cohort.outcomes(db, batch, from, until); err != nil {
			return out, err
		}
	}
	return out, nil
}
