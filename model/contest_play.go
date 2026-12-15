package model

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// stage 业务时段均按左闭右开区间推导，投票和评审可同时进行。
func (c contestInfo) stage(now int64) string {
	if c.Status != "published" {
		return c.Status
	}
	r := c.Rule.Data
	vote, review := now >= r.VoteStart && now < r.VoteEnd, now >= r.ReviewStart && now < r.ReviewEnd
	switch {
	case now < r.Start:
		return "published"
	case now < r.End:
		return "submission"
	case vote && review:
		return "both"
	case vote:
		return "voting"
	case review:
		return "review"
	case now >= r.AnnounceAt:
		return "awaiting"
	default:
		return "scheduled"
	}
}

// contestViewer 保存每次访问实时核对的身份，管理员也须遵守比赛开关和资格。
type contestViewer struct {
	ID, Role int
	Joined   int64
	Policy   CommunityPolicy
}

func contestAccess(tx *gorm.DB, uid int) (contestViewer, error) {
	p, err := communityPolicy(tx)
	var u User
	if err != nil || !p.Enabled || !p.Contests || uid <= 0 || !communityAllowed(tx, uid) || tx.Select("id,role,created_at").First(&u, uid).Error != nil {
		return contestViewer{}, ErrOperation
	}
	return contestViewer{ID: uid, Role: u.Role, Joined: u.CreatedAt, Policy: p}, nil
}

// eligible 指定评委不能投稿。已投稿者不能以管理员身份补评，投票者需在投票开始前已注册。
func (c contestInfo) eligible(tx *gorm.DB, v contestViewer, now int64) (ContestView, error) {
	r := c.Rule.Data
	view := ContestView{ID: c.ID, Revision: c.Revision, Status: c.Status, State: c.stage(now), Rule: r, Ranked: v.Policy.Boards}
	if c.Status != "published" {
		return view, nil
	}
	var entered int64
	if err := tx.Model(&contestEntry{}).Where("contest_id=? AND user_id=?", c.ID, v.ID).Count(&entered).Error; err != nil {
		return view, err
	}
	assigned := slices.Contains(r.Judges, v.ID)
	judge := assigned || r.VoteWeight < 100 && len(r.Judges) == 0 && slices.Contains([]int{common.RoleAdminUser, common.RoleRootUser}, v.Role)
	if judge && now >= r.ReviewStart && now < r.ReviewEnd && entered == 0 {
		// 升降权不得让同一账号同时参与投票和评分。
		var votes int64
		if err := tx.Model(&contestVote{}).Where("contest_id=? AND user_id=?", c.ID, v.ID).Count(&votes).Error; err != nil {
			return view, err
		}
		view.CanScore = votes == 0
	}
	if !assigned && now >= r.Start && now < r.End && entered < int64(r.Entries) {
		ok, err := segmentMatches(tx, r.SegmentID, v.ID, now)
		if err != nil {
			return view, err
		}
		if ok && len(r.Judges) > 0 {
			var blocked int64
			err := tx.Model(&communityRelation{}).Where("kind=? AND is_active=?", "block", true).
				Where("(user_id=? AND target_id IN ?) OR (user_id IN ? AND target_id=?)", v.ID, r.Judges, r.Judges, v.ID).Count(&blocked).Error
			if err != nil {
				return view, err
			}
			ok = blocked == 0 && !contestConflict(tx, v.ID, r.Judges)
		}
		view.CanEnter = ok
	}
	if !judge && now >= r.VoteStart && now < r.VoteEnd && v.Joined > 0 && v.Joined < r.VoteStart {
		var n, scores int64
		if err := tx.Model(&contestVote{}).Where("contest_id=? AND user_id=? AND day=?", c.ID, v.ID, contestDay(now)).Count(&n).Error; err != nil {
			return view, err
		}
		if err := tx.Model(&contestScore{}).Where("contest_id=? AND user_id=?", c.ID, v.ID).Count(&scores).Error; err != nil {
			return view, err
		}
		view.CanVote = scores == 0 && n < int64(r.DailyVotes)
	}
	return view, nil
}

// contestConflict 直接邀请双方不能相互评分或投票。数据库查询失败时也拒绝。
func contestConflict(tx *gorm.DB, uid int, others []int) bool {
	var count int64
	err := tx.Model(&Invitation{}).
		Where("(inviter_id=? AND user_id IN ?) OR (inviter_id IN ? AND user_id=?)", uid, others, others, uid).Count(&count).Error
	return err != nil || count > 0
}

// contestDay 使用固定的北京时间，避免服务器和浏览器本地时区影响每日上限。
func contestDay(now int64) string {
	return time.Unix(now, 0).In(time.FixedZone("CST", 8*3600)).Format(time.DateOnly)
}

// accepts 来源、类型、模型和类别均取自服务端已审核快照。
func (r ContestRule) accepts(tx *gorm.DB, w CommunityWork) bool {
	if !w.Reviewed || w.PublicationID <= 0 || w.Digest == "" || r.Media != "any" && r.Media != w.Kind || r.Model != "" && r.Model != w.Model || r.Category != "" && r.Category != w.Category {
		return false
	}
	if r.Kind != "workflow" {
		return true
	}
	// 不能只凭某一成功节点参加工作流赛。核对所属执行及其所有订单，不要求开启画布奖励。
	if w.Origin != "canvas" || w.Source != "order" || w.SourceID <= 0 {
		return false
	}
	var run CanvasRun
	err := tx.Joins("JOIN canvas_node_record AS n ON n.canvas_run_id=canvas_run_record.id AND n.user_id=canvas_run_record.user_id").
		Where("n.consume_order_id=? AND n.user_id=? AND n.deleted=0 AND canvas_run_record.deleted=0", w.SourceID, w.UserID).First(&run).Error
	if err != nil || run.Count <= 0 {
		return false
	}
	var completed int64
	err = tx.Table("canvas_node_record AS n").Joins("JOIN consume_order_info AS o ON o.id=n.consume_order_id AND o.user_id=n.user_id").
		Where("n.canvas_run_id=? AND n.user_id=? AND n.deleted=0 AND o.deleted=0", run.ID, w.UserID).
		Where("o.business='canvas' AND o.status='settled' AND o.issue NOT LIKE ? AND TRIM(o.results) NOT IN ?", "reconciled%", []string{"", "null", "[]"}).Count(&completed).Error
	return err == nil && completed == int64(run.Count)
}

// PlayContest 操作与管理端锁榜共用串行化入口，窗口关闭后无法补投或改分。
func PlayContest(ctx context.Context, uid int, action string, in ContestCommand) (bool, error) {
	if !in.Confirm || in.ID <= 0 {
		return false, ErrOperation
	}
	err := operationTx(ctx, func(tx *gorm.DB, cfg *OperationConfig) error {
		// 步骤1：复核当前社区策略、登录状态、比赛状态与用户风控。
		v, err := contestAccess(tx, uid)
		if err != nil || slices.Contains(cfg.Settings.Data.Blacklist, uid) {
			return ErrOperation
		}
		var c contestInfo
		if tx.Where("status=?", "published").First(&c, in.ID).Error != nil || c.Revision != in.Revision {
			return ErrRevision
		}
		now := time.Now().Unix()
		view, err := c.eligible(tx, v, now)
		if err != nil {
			return err
		}
		who := strconv.Itoa(uid)
		// 步骤2：投稿复用作品审核，作品身份和原始结果摘要均在每场比赛内唯一。
		if action == "enter" {
			if !view.CanEnter || in.WorkID <= 0 {
				return ErrOperation
			}
			work, err := communityWork(tx, uid, in.WorkID)
			if err != nil || work.UserID != uid || !view.Rule.accepts(tx, work) {
				return ErrOperation
			}
			entry := contestEntry{PointAudit: pointAudit(who), ContestID: c.ID, WorkID: work.ID, Digest: work.Digest, UserID: uid, PublicationID: work.PublicationID}
			if tx.Create(&entry).Error != nil {
				return ErrOperation
			}
			// 同一人多次投稿只产生一个参赛事件，不使用投票数直接发奖。
			return creatorFact(tx, cfg, uid, "contest_join", c.ID, work.Model, entry.ID)
		}
		// 步骤3：投票和打分只认可同一场比赛的原发布批次，禁止自评与自投。
		var entry contestEntry
		if in.EntryID <= 0 || tx.Where("contest_id=? AND withdrawal_log_id IS NULL", c.ID).First(&entry, in.EntryID).Error != nil || entry.UserID == uid || contestConflict(tx, uid, []int{entry.UserID}) {
			return ErrOperation
		}
		work, err := communityWork(tx, uid, entry.WorkID)
		if err != nil || work.PublicationID != entry.PublicationID || work.Digest != entry.Digest || work.UserID != entry.UserID || !work.Reviewed {
			return ErrOperation
		}
		switch action {
		case "vote":
			if !view.CanVote {
				return ErrOperation
			}
			if tx.Create(&contestVote{PointAudit: pointAudit(who), ContestID: c.ID, ContestEntryID: entry.ID, UserID: uid, Day: contestDay(now)}).Error != nil {
				return ErrOperation
			}
		case "score":
			if !view.CanScore || len(in.Scores) != len(view.Rule.Criteria) {
				return ErrOperation
			}
			var weighted int64
			for i, n := range in.Scores {
				if n < 0 || n > 100 {
					return ErrOperation
				}
				weighted += int64(n * view.Rule.Criteria[i].Weight)
			}
			if tx.Create(&contestScore{PointAudit: pointAudit(who), ContestID: c.ID, ContestEntryID: entry.ID, UserID: uid, Weighted: weighted, Scores: ConfigJSON[[]int]{Data: in.Scores}}).Error != nil {
				return ErrOperation
			}
		default:
			return ErrOperation
		}
		return nil
	})
	return err == nil, err
}

// contestEntries 只关联当前仍公开、审核通过且发布批次未变的作品。先过滤权限再返回作品信息。
func contestEntries(tx *gorm.DB, viewer int, contestID int64) *gorm.DB {
	return publishedWorks(tx, viewer).Joins("JOIN contest_entry_record AS e ON e.work_id=community_work_info.id AND e.publication_id=community_work_info.publication_id AND e.user_id=community_work_info.user_id AND e.digest=community_work_info.digest").
		Where("e.contest_id=? AND e.withdrawal_log_id IS NULL AND community_work_info.is_reviewed=?", contestID, true)
}

// contestWorkIDs 供作品广场筛选，关闭、暂停和已取消的比赛不再产生公开条目。
func contestWorkIDs(tx *gorm.DB, viewer int, contestID int64) ([]int64, error) {
	if _, err := contestAccess(tx, viewer); err != nil {
		return nil, err
	}
	var count int64
	if contestID <= 0 || tx.Model(&contestInfo{}).Where("id=? AND status IN ?", contestID, []string{"published", "ended"}).Count(&count).Error != nil || count != 1 {
		return nil, ErrOperation
	}
	var ids []int64
	err := contestEntries(tx, viewer, contestID).Pluck("e.work_id", &ids).Error
	return ids, err
}

// contestParticipants 统计公开中和已结束的比赛中曾投稿的独立用户，取消的比赛不计。
func contestParticipants(tx *gorm.DB) (int64, error) {
	var n int64
	err := tx.Model(&contestEntry{}).Where("contest_id IN (?)", tx.Model(&contestInfo{}).Select("id").Where("status IN ?", []string{"published", "ended"})).Distinct("user_id").Count(&n).Error
	return n, err
}

// withdrawUnscoredEntries 仅处理作者主动屏蔽指定评委的场次。屏蔽和退赛凭证同事务落库，
// 不返还名额，不因解除屏蔽而恢复，也不能借屏蔽已评分的评委移除低分。
func withdrawUnscoredEntries(tx *gorm.DB, author, judge int, logID, now int64) error {
	entered := tx.Model(&contestEntry{}).Select("contest_id").Where("user_id=? AND withdrawal_log_id IS NULL", author)
	var contests []contestInfo
	if err := tx.Select("id", "rule").Where("status IN ? AND id IN (?)", []string{"published", "paused"}, entered).Find(&contests).Error; err != nil {
		return err
	}
	var ids []int64
	for _, c := range contests {
		r := c.Rule.Data
		if r.WithdrawOnJudgeBlock && now < r.ReviewEnd && slices.Contains(r.Judges, judge) {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	scored := tx.Model(&contestScore{}).Select("contest_entry_id").Where("contest_id IN ? AND user_id=?", ids, judge)
	return tx.Model(&contestEntry{}).Where("user_id=? AND contest_id IN ? AND withdrawal_log_id IS NULL", author, ids).
		Where("id NOT IN (?)", scored).Update("withdrawal_log_id", logID).Error
}
