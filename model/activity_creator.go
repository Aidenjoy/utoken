package model

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

// creatorFact 的 objectID 是稳定幂等键，proofID 绑定这一次审核的作品批次、模板版本或参赛记录。
// 关闭期间保留首次事实，但不产生奖励快照。
func creatorFact(tx *gorm.DB, c *OperationConfig, uid int, kind string, objectID int64, model string, proofID int64) error {
	if !slices.Contains([]string{"work_publish", "work_quality", "work_feature", "template_publish", "template_quality", "template_use", "contest_join", "creator_growth"}, kind) || objectID <= 0 || proofID <= 0 {
		return ErrOperation
	}
	p, err := communityPolicy(tx)
	if err != nil {
		return err
	}
	cfg := *c
	enabled := p.Enabled && p.Rewards
	if strings.HasPrefix(kind, "template_") {
		enabled = enabled && p.Templates
	}
	cfg.Settings.Data.Enabled = cfg.Settings.Data.Enabled && enabled && communityAllowed(tx, uid)
	return captureActivity(tx, &cfg, ActivityFact{Kind: kind, Source: "creator", UserID: uid, Object: fmt.Sprint(objectID), BusinessID: int(proofID), Model: model, At: time.Now()}, &ActivityEvent{})
}

// creatorEligible 在推进与发放两处复查资格，已入账奖励不由内容操作自动冲销。
func creatorEligible(tx *gorm.DB, e ActivityEvent) bool {
	p, err := communityPolicy(tx)
	if err != nil || !p.Enabled || !p.Rewards || !communityAllowed(tx, e.UserID) {
		return false
	}
	id, err := strconv.ParseInt(e.Object, 10, 64)
	if err != nil || id <= 0 || e.BusinessID <= 0 {
		return false
	}
	proof := int64(e.BusinessID)
	switch e.Kind {
	case "work_publish", "work_feature", "work_quality":
		w, err := communityWork(tx, 0, id)
		if err != nil || w.UserID != e.UserID || !w.Reviewed || w.Model != e.Model {
			return false
		}
		if w.PublicationID != proof {
			// 旧格式仅记录作品 ID。存在多次投稿时无法证明原批次，拒绝自动发放。
			var submissions int64
			if proof != id || tx.Model(&communityLog{}).Where("user_id=? AND action='submit' AND object_id=?", e.UserID, id).Count(&submissions).Error != nil || submissions != 1 {
				return false
			}
		}
		return (e.Kind != "work_feature" || w.Featured) && (e.Kind != "work_quality" || w.Quality)
	case "creator_growth":
		profile, err := creatorRecord(tx, e.UserID)
		return err == nil && profile.Honor != "" && profile.Honor == e.Model
	case "template_use", "template_publish", "template_quality":
		var m marketTemplate
		if !p.Templates {
			return false
		}
		if e.Kind == "template_use" {
			var u marketUsage
			if tx.First(&u, id).Error != nil || u.AuthorID != e.UserID || u.UserID == u.AuthorID || !communityAllowed(tx, u.UserID) || communityBlocked(tx, u.UserID, u.AuthorID) {
				return false
			}
			id = u.MarketTemplateID
		}
		if tx.First(&m, id).Error != nil || m.UserID != e.UserID || !m.Approved || !marketReadable(tx, e.UserID, m) {
			return false
		}
		// 一次有效使用在结算时已有独立凭据。优质和首次发布须仍为同一审核版本。
		return e.Kind == "template_use" || (m.Version == proof || proof == id && m.Version == 1) && (e.Kind != "template_quality" || m.Quality)
	case "contest_join", "contest_win":
		if !p.Contests {
			return false
		}
		var entry contestEntry
		q := tx.Where("user_id=?", e.UserID)
		if e.Kind == "contest_join" {
			q = q.Where("contest_id=?", id)
			if proof != id {
				q = q.Where("id=?", proof)
			} else {
				q = q.Order("create_time, id")
			}
		} else {
			q = q.Where("id=?", id)
		}
		if q.First(&entry).Error != nil || entry.WithdrawalLogID != nil {
			return false
		}
		w, err := communityWork(tx, 0, entry.WorkID)
		if err != nil || !w.Reviewed || w.UserID != e.UserID || w.PublicationID != entry.PublicationID || w.Digest != entry.Digest || e.Kind == "contest_join" && w.Model != e.Model {
			return false
		}
		var contest contestInfo
		return tx.First(&contest, entry.ContestID).Error == nil && (contest.Status == "published" || contest.Status == "ended")
	}
	return false
}

// reserveContestPrize 在比赛单奖项保存点内，固定资格版本、核对当前预算，并交由统一 worker 发放。
func reserveContestPrize(tx *gorm.DB, c *OperationConfig, uid int, entryID, activityID, revision int64) (Reward, error) {
	var w Reward
	var a Activity
	var v ActivityVersion
	u, identityErr := operationSubject(tx, uid)
	s := c.Settings.Data
	now := time.Now()
	if tx.First(&a, activityID).Error != nil || tx.Where("activity_id=? AND revision=?", activityID, revision).First(&v).Error != nil || identityErr != nil {
		return w, ErrOperation
	}
	r := v.Rule.Data
	// 步骤1：恢复预算或延长现行活动，不得绕过比赛获批时的活动期限。
	original := Activity{Status: v.Status, Rule: v.Rule}
	if original.Runtime(s, now.Unix()) != "running" || a.Runtime(s, now.Unix()) != "running" || a.Rule.Data.Kind != "contest_win" {
		return w, ErrOperation
	}
	if r.Kind != "contest_win" || r.Category != "creator" || r.Mode != "auto" || slices.Contains(s.Blacklist, uid) || !r.matchEvent(ActivityFact{Source: "creator", Kind: "contest_win", ActivityID: activityID}, u, u.ID > c.HistoricalID) {
		return w, ErrOperation
	}
	// 步骤2：同一投稿只生成一次获奖凭据，预算不足由外层保存点回滚。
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
