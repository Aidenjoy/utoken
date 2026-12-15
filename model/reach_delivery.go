package model

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// reachEvent 记录发生时的版位、分群和活动，不用编辑后的配置回填历史。
type reachEvent struct {
	PointAudit
	EventKey                        string `gorm:"size:64;uniqueIndex:uk_reach_event_record_event_key"`
	UserID                          int    `gorm:"index:idx_reach_event_record_user_id_content_id;index:idx_reach_event_record_user_id_visit"`
	ContentID                       int64  `gorm:"index:idx_reach_event_record_user_id_content_id"`
	ActivityID, SegmentID, Revision int64
	Action                          string `gorm:"size:12;index:idx_reach_event_record_action_event_time"`
	EventTime                       int64  `gorm:"index:idx_reach_event_record_action_event_time"`
	Page                            string `gorm:"size:16"`
	Position                        string `gorm:"size:16"`
	Visit                           string `gorm:"size:60;index:idx_reach_event_record_user_id_visit"`
	ViewTime                        int64
	IsExclusive                     int8
	WindowHours                     int
}

func (reachEvent) TableName() string { return "reach_event_record" }

// ReachSignal 只传访问上下文和服务器签发的凭据，不接受用户身份或转化数值。
type ReachSignal struct {
	ID                           int64 `json:",string"`
	Revision                     int64
	Page, Trigger, Visit, Ticket string
}

func (c reachContent) eligible(tx *gorm.DB, p ReachPolicy, uid int, now int64) bool {
	s := c.Spec.Data
	if !p.Enabled || c.Status != "published" || !s.Enabled || now < s.Start || s.End > 0 && now >= s.End {
		return false
	}
	var active bool
	switch c.Kind {
	case "banner":
		active = p.Banner
	case "popup":
		active = p.Popup
	case "notice":
		active = p.Notice
		if s.Category == "maintenance" || s.Category == "incident" {
			active = p.Service
		}
	case "campaign":
		active = p.Campaign
	}
	if !active {
		return false
	}
	if s.SegmentID == 0 {
		return true
	}
	ok, err := segmentMatches(tx, s.SegmentID, uid, now)
	return err == nil && ok
}

func (c reachContent) matchesPage(page string) bool {
	if c.Kind == "campaign" {
		return page == "campaign"
	}
	p := c.Spec.Data.Page
	return slices.Contains(reachPages, page) && (p == "all" || p == page || page == "home" && p == "director")
}

func (e ReachEntry) signed(uid int, page, visit, ms string) string {
	return ms + "." + accountDigest("reach-v1", strconv.Itoa(uid), fmt.Sprint(e.ID), fmt.Sprint(e.Revision), page, visit, ms)
}

func (c reachContent) deliver(uid int, page, visit string, now time.Time) ReachEntry {
	e := c.entry()
	e.Spec.SegmentID = 0
	if codePattern.MatchString(visit) {
		e.Ticket = e.signed(uid, page, visit, strconv.FormatInt(now.UnixMilli(), 10))
	}
	return e
}

func reachCandidates(tx *gorm.DB, p ReachPolicy, uid int, page, trigger string, now time.Time) ([]reachContent, error) {
	var rows []reachContent
	query := tx.Where("status=? AND kind<>?", "published", "campaign")
	if trigger != "" {
		query = query.Where("kind=?", "popup")
	}
	if err := query.Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	selected := rows[:0]
	for _, c := range rows {
		if !c.matchesPage(page) || trigger != "" && c.Spec.Data.Trigger != trigger || !c.eligible(tx, p, uid, now.Unix()) {
			continue
		}
		selected = append(selected, c)
	}
	slices.SortStableFunc(selected, func(a, b reachContent) int {
		x, y := a.Spec.Data, b.Spec.Data
		pinnedA, pinnedB := a.Kind == "notice" && x.Pinned, b.Kind == "notice" && y.Pinned
		if pinnedA && !pinnedB {
			return -1
		}
		if pinnedB && !pinnedA {
			return 1
		}
		if x.Priority != y.Priority {
			return y.Priority - x.Priority
		}
		return x.Sort - y.Sort
	})
	return selected, nil
}

// ReachFeed 获取当前用户可见的页面内容及可触发的弹窗类型。
func ReachFeed(ctx context.Context, uid int, page, visit string) ([]ReachEntry, error) {
	out := []ReachEntry{}
	if !slices.Contains(reachPages, page) {
		return out, ErrOperation
	}
	tx := DB.WithContext(ctx)
	var cfg reachConfig
	if err := tx.First(&cfg).Error; err != nil {
		return out, err
	}
	if !cfg.Policy.Data.Enabled {
		return out, nil
	}
	now := time.Now()
	rows, err := reachCandidates(tx, cfg.Policy.Data, uid, page, "", now)
	if err != nil {
		return out, err
	}
	var notices []int64
	for _, c := range rows {
		if c.Kind == "notice" {
			notices = append(notices, c.ID)
		}
	}
	read := make(map[int64]int64)
	for batch := range slices.Chunk(notices, 300) {
		var seen []reachEvent
		if err := tx.Select("content_id, revision").Where("user_id=? AND action=? AND content_id IN ?", uid, "read", batch).Find(&seen).Error; err != nil {
			return nil, err
		}
		for _, e := range seen {
			read[e.ContentID] = max(read[e.ContentID], e.Revision)
		}
	}
	for _, c := range rows {
		entry := c.deliver(uid, page, visit, now)
		entry.Read = read[c.ID] == c.Revision
		entry.Analytics = cfg.Policy.Data.Analytics
		// 列表仅提示触发器。弹窗正文及凭据须经原子限频后领取。
		if c.Kind == "popup" {
			entry = ReachEntry{ID: c.ID, Revision: c.Revision, Kind: c.Kind, Spec: ReachSpec{Trigger: c.Spec.Data.Trigger}}
		}
		out = append(out, entry)
	}
	return out, nil
}

// ReachCampaign 先判专题受众，再按正式引擎查询活动与本人的领取状态。
func ReachCampaign(ctx context.Context, uid int, slug, visit string) (ReachEntry, error) {
	var c reachContent
	var cfg reachConfig
	db := DB.WithContext(ctx)
	now := time.Now()
	if !reachSlug.MatchString(slug) || db.First(&cfg).Error != nil || db.Where("kind=? AND slug=?", "campaign", slug).First(&c).Error != nil || !c.eligible(db, cfg.Policy.Data, uid, now.Unix()) {
		return ReachEntry{}, ErrOperation
	}
	e := c.deliver(uid, "campaign", visit, now)
	e.Analytics = cfg.Policy.Data.Analytics
	if e.Spec.ActivityID <= 0 {
		return ReachEntry{}, ErrOperation
	}
	benefits, err := benefitsAt(db, uid, e.Spec.ActivityID, now)
	if err != nil {
		return ReachEntry{}, err
	}
	for i := range benefits {
		if benefits[i].ID == e.Spec.ActivityID {
			e.Benefit = &benefits[i]
			break
		}
	}
	return e, nil
}

func (in ReachSignal) event(uid int, c reachContent, action string, p ReachPolicy, now time.Time) reachEvent {
	s := c.Spec.Data
	key := fmt.Sprintf("%d:%d:%d:%s", uid, c.ID, c.Revision, action)
	if action != "read" {
		key += ":" + in.Page + ":" + in.Visit
	}
	e := reachEvent{PointAudit: pointAudit(strconv.Itoa(uid)), UserID: uid, ContentID: c.ID, ActivityID: s.ActivityID, SegmentID: s.SegmentID, Revision: c.Revision, Page: in.Page, Visit: in.Visit, Position: s.Position, Action: action, EventKey: fmt.Sprintf("%x", sha256.Sum256([]byte(key))), EventTime: now.UnixMilli(), WindowHours: p.WindowHours}
	if c.Kind == "campaign" {
		e.Position = "campaign"
	}
	if s.Exclusive {
		e.IsExclusive = 1
	}
	return e
}

// OpenReachPopup 对同一用户串行判断互斥、次数和最近一次展示，先持久化再返回内容。
func OpenReachPopup(ctx context.Context, uid int, in ReachSignal) (*ReachEntry, error) {
	if !codePattern.MatchString(in.Visit) || !slices.Contains(reachPages, in.Page) || !slices.Contains([]string{"enter", "idle", "scroll"}, in.Trigger) {
		return nil, ErrOperation
	}
	var result *ReachEntry
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
			if err := tx.Model(&reachConfig{}).Where("scope=?", "global").UpdateColumn("revision", gorm.Expr("revision")).Error; err != nil {
				return err
			}
		} else {
			var u User
			if err := lockForUpdate(tx).Select("id").First(&u, uid).Error; err != nil {
				return err
			}
		}
		var cfg reachConfig
		if err := tx.First(&cfg).Error; err != nil {
			return err
		}
		p := cfg.Policy.Data
		if !p.Enabled || !p.Popup {
			return nil
		}
		var history []reachEvent
		if err := tx.Where("user_id=? AND visit=? AND action IN ?", uid, in.Visit, []string{"open", "close"}).Find(&history).Error; err != nil {
			return err
		}
		opened, closed := 0, 0
		for _, ev := range history {
			if ev.IsExclusive != 0 {
				return nil
			}
			if ev.Action == "open" {
				opened++
			} else {
				closed++
			}
		}
		if opened > closed {
			return nil
		}
		now := time.Now()
		rows, err := reachCandidates(tx, p, uid, in.Page, in.Trigger, now)
		if err != nil {
			return err
		}
		local := now.In(time.FixedZone("CST", 8*3600))
		start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location()).UnixMilli()
		for _, c := range rows {
			s := c.Spec.Data
			if s.Exclusive && opened > 0 {
				continue
			}
			var freq struct{ Total, Today, Last, Closed, Seen int64 }
			if err := tx.Model(&reachEvent{}).Where("user_id=? AND content_id=? AND action IN ?", uid, c.ID, []string{"open", "close"}).
				Select("COUNT(CASE WHEN action='open' THEN 1 END) AS total,COUNT(CASE WHEN action='open' AND event_time>=? THEN 1 END) AS today, COALESCE(MAX(CASE WHEN action='open' THEN event_time END),0) AS last,COUNT(CASE WHEN action='close' THEN 1 END) AS closed,COUNT(CASE WHEN visit=? THEN 1 END) AS seen", start, in.Visit).Scan(&freq).Error; err != nil {
				return err
			}
			if freq.Seen > 0 || freq.Total >= int64(s.Total) || freq.Today >= int64(s.Daily) || now.UnixMilli()-freq.Last < int64(s.Interval)*1000 || !s.Repeat && freq.Closed > 0 {
				continue
			}
			ev := in.event(uid, c, "open", p, now)
			if err := tx.Create(&ev).Error; err != nil {
				return err
			}
			e := c.deliver(uid, in.Page, in.Visit, now)
			e.Analytics = p.Analytics
			result = &e
			break
		}
		return nil
	})
	return result, err
}

// clickable 避免没有任何跳转或业务操作的纯文字展示产生点击。
func (c reachContent) clickable() bool {
	if c.Kind != "campaign" {
		return c.Spec.Data.Target != ""
	}
	for _, b := range c.Spec.Data.Blocks {
		switch b.Kind {
		case "hero", "faq", "link":
			if b.Target != "" {
				return true
			}
		case "checkin", "claim", "model", "member", "invite", "redeem":
			return true
		}
	}
	return false
}

// TrackReach 仅允许有效投放凭据记录；不产生业务事件或积分资格。
func TrackReach(ctx context.Context, uid int, action string, in ReachSignal) error {
	if in.ID <= 0 || !codePattern.MatchString(in.Visit) || !slices.Contains([]string{"view", "click", "read", "close"}, action) {
		return ErrOperation
	}
	now := time.Now()
	stamp, _, ok := strings.Cut(in.Ticket, ".")
	issued, err := strconv.ParseInt(stamp, 10, 64)
	age := now.UnixMilli() - issued
	if !ok || err != nil || issued <= 0 || age < 0 || age > 3600000 || action == "view" && age < 1000 {
		return ErrOperation
	}
	db := DB.WithContext(ctx)
	var c reachContent
	var cfg reachConfig
	if db.First(&cfg).Error != nil || db.First(&c, in.ID).Error != nil || in.Revision != c.Revision || !c.matchesPage(in.Page) || !hmac.Equal([]byte(in.Ticket), []byte(c.entry().signed(uid, in.Page, in.Visit, stamp))) || !c.eligible(db, cfg.Policy.Data, uid, now.Unix()) {
		return ErrOperation
	}
	if action == "read" && c.Kind != "notice" || action == "close" && c.Kind != "popup" {
		return ErrOperation
	}
	ev := in.event(uid, c, action, cfg.Policy.Data, now)
	if action == "view" {
		ev.ViewTime = ev.EventTime
	}
	if c.Kind == "popup" || action == "click" {
		required := "open"
		if action == "click" {
			required = "view"
		}
		var prior reachEvent
		if db.Select("event_time").Where("event_key=?", in.event(uid, c, required, cfg.Policy.Data, now).EventKey).First(&prior).Error != nil {
			return ErrOperation
		}
		if action == "click" {
			if !c.clickable() || prior.EventTime > ev.EventTime || ev.EventTime-prior.EventTime > 3600000 {
				return ErrOperation
			}
			ev.ViewTime = prior.EventTime
		}
	}
	if (action == "view" || action == "click") && !cfg.Policy.Data.Analytics {
		return ErrOperation
	}
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&ev).Error
}
