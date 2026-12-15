package model

import (
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"
)

// creatorFact 只能由审核、有效复用或比赛事务产生。关闭期间保留首次事实，不补发。
func creatorFact(tx *gorm.DB, c *OperationConfig, uid int, kind string, objectID int64, model string) error {
	if !slices.Contains([]string{"work_publish", "work_quality", "work_feature", "template_publish", "template_quality", "template_use", "contest_join", "creator_growth"}, kind) || objectID <= 0 {
		return ErrOperation
	}
	p, err := communityPolicy(tx)
	if err != nil {
		return err
	}
	cfg := *c
	cfg.Settings.Data.Enabled = cfg.Settings.Data.Enabled && p.Enabled && p.Rewards && communityAllowed(tx, uid)
	return captureActivity(tx, &cfg, ActivityFact{Kind: kind, Source: "creator", UserID: uid, Object: fmt.Sprint(objectID), BusinessID: int(objectID), Model: model, At: time.Now()}, &ActivityEvent{})
}

// creatorEligible 在推进与发放两处复查资格，已入账奖励不由内容操作自动冲销。
func creatorEligible(tx *gorm.DB, e ActivityEvent) bool {
	p, err := communityPolicy(tx)
	if err != nil || !p.Enabled || !p.Rewards || !communityAllowed(tx, e.UserID) {
		return false
	}
	id := int64(e.BusinessID)
	switch e.Kind {
	case "work_publish", "work_feature", "work_quality":
		w, err := communityWork(tx, 0, id)
		return err == nil && w.UserID == e.UserID && w.Reviewed && (e.Kind != "work_feature" || w.Featured) && (e.Kind != "work_quality" || w.Quality)
	case "creator_growth":
		profile, err := creatorRecord(tx, e.UserID)
		return err == nil && profile.Honor != "" && profile.Honor == e.Model
	case "template_use", "template_publish", "template_quality":
		if e.Kind == "template_use" {
			var u marketUsage
			if tx.First(&u, id).Error != nil || u.AuthorID != e.UserID || u.UserID == u.AuthorID || !communityAllowed(tx, u.UserID) || communityBlocked(tx, u.UserID, u.AuthorID) {
				return false
			}
			id = u.MarketTemplateID
		}
		var m marketTemplate
		return p.Templates && marketOwned(tx, e.UserID, id) && (e.Kind != "template_quality" || tx.First(&m, id).Error == nil && m.Quality)
	case "contest_join", "contest_win":
		var rows []contestEntry
		q := tx.Where("user_id=?", e.UserID)
		if e.Kind == "contest_win" {
			q = q.Where("id=?", id)
		} else {
			q = q.Where("contest_id=?", id)
		}
		if !p.Contests || q.Find(&rows).Error != nil {
			return false
		}
		for _, row := range rows {
			var contest contestInfo
			w, err := communityWork(tx, 0, row.WorkID)
			if err == nil && w.Reviewed && w.PublicationID == row.PublicationID && w.UserID == e.UserID && tx.First(&contest, row.ContestID).Error == nil && (contest.Status == "published" || contest.Status == "ended") {
				return true
			}
		}
	}
	return false
}

// reserveContestPrize 在比赛单奖项保存点内，固定资格版本、核对当前预算，并交由统一 worker 发放。
func reserveContestPrize(tx *gorm.DB, c *OperationConfig, uid int, entryID, activityID, revision int64) (Reward, error) {
	var w Reward
	var a Activity
	var v ActivityVersion
	var u User
	s := c.Settings.Data
	now := time.Now()
	if tx.First(&a, activityID).Error != nil || tx.Where("activity_id=? AND revision=?", activityID, revision).First(&v).Error != nil || tx.First(&u, uid).Error != nil {
		return w, ErrOperation
	}
	r := v.Rule.Data
	if v.Status != "published" || a.Runtime(s, now.Unix()) != "running" || a.Rule.Data.Kind != "contest_win" || r.Kind != "contest_win" || r.Category != "creator" || r.Mode != "auto" || slices.Contains(s.Blacklist, uid) || !r.matchEvent(ActivityFact{Source: "creator", Kind: "contest_win", ActivityID: activityID}, u, u.Id > c.HistoricalID) {
		return w, ErrOperation
	}
	key := fmt.Sprintf("contest_win:%d", entryID)
	var e ActivityEvent
	if err := tx.Where("event_key=?", key).Limit(1).Find(&e).Error; err != nil {
		return w, err
	}
	if e.ID == 0 {
		e = ActivityEvent{PointAudit: pointAudit("system"), EventKey: key, BusinessID: int(entryID), UserID: uid, Kind: "contest_win", Source: "creator", Object: fmt.Sprint(entryID), OccurredAt: now.UnixMilli(), Status: "done", Snapshots: ConfigJSON[[]int64]{Data: []int64{v.ID}}}
		if err := tx.Create(&e).Error; err != nil {
			return w, err
		}
		ok, err := advanceTask(tx, s, a, v, e)
		if err != nil {
			return w, err
		}
		if !ok {
			return w, ErrBudget
		}
	}
	err := tx.Where("participation_id IN (?) AND user_id=? AND activity_id=? AND revision=?", tx.Model(&Participation{}).Select("id").Where("event_id=?", e.ID), uid, activityID, revision).First(&w).Error
	return w, err
}
