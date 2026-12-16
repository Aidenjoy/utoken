package model

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// ContestCriterion 指定评委在此维度打 0–100 分，所有维度的百分比与投票权重合计 100。
type ContestCriterion struct {
	Name   string
	Weight int
}

// ContestAward 只接受奖名、名额和奖励活动 ID。其余字段从审批时的活动版本读取。
type ContestAward struct {
	Name             string
	Places           int
	ActivityID       int64 `json:",string"`
	Revision, Points int64
	Expiry, Scope    string
	Days             int
	ExpireAt         int64
}

// ContestRule 发布后只允许暂停、恢复或取消，原规则不再编辑。
type ContestRule struct {
	MinReviews                                                         int
	Name, Description, Rules, Kind, Media, Model, Category             string
	CoverID                                                            int64 `json:",string"`
	SegmentID                                                          int64 `json:",string"`
	Start, End, VoteStart, VoteEnd, ReviewStart, ReviewEnd, AnnounceAt int64
	Entries, DailyVotes, VoteWeight                                    int
	Judges                                                             []int
	WithdrawOnJudgeBlock                                               bool
	Criteria                                                           []ContestCriterion
	Awards                                                             []ContestAward
	Budget                                                             int64
}

// contestInfo 比赛属性和当前审批版本。
type contestInfo struct {
	PointAudit
	Revision           int64
	Status             string `gorm:"size:20;index:idx_contest_info_status"`
	CoverPublicationID int64
	Rule               ConfigJSON[ContestRule] `gorm:"type:text"`
}

func (contestInfo) TableName() string { return "contest_info" }

// contestSnapshot 与主表及操作审计同事务保存每次变更。
type contestSnapshot struct {
	PointAudit
	ContestID          int64  `gorm:"uniqueIndex:uk_contest_snapshot_contest_id_revision"`
	Revision           int64  `gorm:"uniqueIndex:uk_contest_snapshot_contest_id_revision"`
	Status             string `gorm:"size:20"`
	CoverPublicationID int64
	Rule               ConfigJSON[ContestRule] `gorm:"type:text"`
}

func (contestSnapshot) TableName() string { return "contest_snapshot" }

// contestEntry 绑定发布批次与作品摘要，禁止撤回后以相同 ID 更换参赛内容。
type contestEntry struct {
	PointAudit
	ContestID       int64  `gorm:"uniqueIndex:uk_contest_entry_record_contest_id_work_id;uniqueIndex:uk_contest_entry_record_contest_id_digest;index:idx_contest_entry_record_contest_id_user_id"`
	WorkID          int64  `gorm:"uniqueIndex:uk_contest_entry_record_contest_id_work_id"`
	Digest          string `gorm:"size:64;uniqueIndex:uk_contest_entry_record_contest_id_digest"`
	UserID          int    `gorm:"index:idx_contest_entry_record_contest_id_user_id"`
	PublicationID   int64
	WithdrawalLogID *int64
}

func (contestEntry) TableName() string { return "contest_entry_record" }

// contestVote 一位用户对每件参赛作品全赛期最多一票，不支持撤票。
type contestVote struct {
	PointAudit
	ContestID      int64  `gorm:"index:idx_contest_vote_record_contest_id_user_id_day"`
	ContestEntryID int64  `gorm:"uniqueIndex:uk_contest_vote_record_contest_entry_id_user_id"`
	UserID         int    `gorm:"uniqueIndex:uk_contest_vote_record_contest_entry_id_user_id;index:idx_contest_vote_record_contest_id_user_id_day"`
	Day            string `gorm:"size:10;index:idx_contest_vote_record_contest_id_user_id_day"`
}

func (contestVote) TableName() string { return "contest_vote_record" }

// contestScore 存原始分及加权分，不允许重复打分或修改。
type contestScore struct {
	PointAudit
	ContestID      int64             `gorm:"index:idx_contest_score_record_contest_id"`
	ContestEntryID int64             `gorm:"uniqueIndex:uk_contest_score_record_contest_entry_id_user_id"`
	UserID         int               `gorm:"uniqueIndex:uk_contest_score_record_contest_entry_id_user_id"`
	Scores         ConfigJSON[[]int] `gorm:"type:text"`
	Weighted       int64
}

func (contestScore) TableName() string { return "contest_score_record" }

// contestResult 是只追加的锁榜记录。后续屏蔽和下架只影响可见性，不补位。
type contestResult struct {
	PointAudit
	ContestID             int64 `gorm:"uniqueIndex:uk_contest_result_snapshot_contest_id_place"`
	ContestEntryID        int64 `gorm:"uniqueIndex:uk_contest_result_snapshot_contest_entry_id"`
	Place                 int   `gorm:"uniqueIndex:uk_contest_result_snapshot_contest_id_place"`
	Votes, Reviews, Total int64
	Award                 ConfigJSON[ContestAward] `gorm:"type:text"`
}

func (contestResult) TableName() string { return "contest_result_snapshot" }

// contestPrize 将已预留的资格与不可变的获奖结果一一对应。
type contestPrize struct {
	PointAudit
	ContestResultID int64 `gorm:"uniqueIndex:uk_contest_prize_record_contest_result_id"`
	RewardID        int64 `gorm:"uniqueIndex:uk_contest_prize_record_reward_id"`
}

func (contestPrize) TableName() string { return "contest_prize_record" }

// InitContests 独立增量迁移比赛表，不创建默认比赛或活动。
func InitContests() error {
	return DB.AutoMigrate(&contestInfo{}, &contestSnapshot{}, &contestEntry{}, &contestVote{}, &contestScore{}, &contestResult{}, &contestPrize{})
}

// ContestCommand 所有身份及操作由登录态和路由决定，用户不能指定投票数、排名或奖项。
type ContestCommand struct {
	ID                int64 `json:",string"`
	WorkID            int64 `json:",string"`
	EntryID           int64 `json:",string"`
	Revision          int64
	Rule              ContestRule
	Scores            []int
	RequestID, Reason string
	Confirm           bool
}

// ContestView 管理和用户共用展示结构，用户侧剔除分群、评委名单和内部奖励活动编号。
type ContestView struct {
	ID                                  int64 `json:",string"`
	Revision                            int64
	Status, State                       string
	Rule                                ContestRule
	CanEnter, CanVote, CanScore, Ranked bool
	Reserved, Pending                   int
}

// contestPrizeCapacity 仅扣除已到账、不会再释放的占用。待处理资格和全局限制由实际预留再次复核。
func contestPrizeCapacity(tx *gorm.DB, a Activity) (int64, error) {
	r := a.Rule.Data
	if r.Amount <= 0 || r.UserTotal < r.Amount || r.UserDaily > 0 && r.UserDaily < r.Amount || r.DailyBudget > 0 && r.DailyBudget < r.Amount {
		return 0, ErrBudget
	}
	// Total 是单人累计次数。活动允许跨场重复获奖时，既有用户不再次占用独立人数名额。
	maxWins := r.Total
	if !r.Repeat || r.Period == "once" {
		maxWins = 1
	} else if maxWins == 0 {
		maxWins = math.MaxInt64
	}
	paid := tx.Model(&Reward{}).Where("activity_id=? AND status=?", a.ID, "paid").
		Select("user_id, COUNT(*) AS win_count, SUM(amount) AS user_points").Group("user_id")
	var usage struct{ Spent, Users, Repeatable int64 }
	err := tx.Table("(?) AS paid_users", paid).
		Select("COALESCE(SUM(user_points),0) AS spent, COUNT(*) AS users, COUNT(CASE WHEN win_count < ? AND user_points <= ? THEN 1 END) AS repeatable", maxWins, r.UserTotal-r.Amount).
		Scan(&usage).Error
	if err != nil {
		return 0, err
	}
	places := (r.Budget - usage.Spent) / r.Amount
	if r.Participants > 0 {
		// 本场每位作者最多一奖，不可把可重复获奖的一个账号当作多个名额。
		places = min(places, max(0, r.Participants-usage.Users)+usage.Repeatable)
	}
	return places, nil
}

// validate 检查完整的时间线、评分权重、参赛限制和只读奖励来源。
func (r *ContestRule) validate(tx *gorm.DB, release bool) error {
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" || !communityText(r.Name, 100) || !communityText(r.Description, 1200) || !communityText(r.Rules, 3000) || strings.TrimSpace(r.Rules) == "" || !communityText(r.Category, 32) || !communityText(r.Model, 128) {
		return ErrOperation
	}
	if !slices.Contains([]string{"image", "video", "model", "holiday", "commerce", "workflow"}, r.Kind) || !slices.Contains([]string{"image", "video", "any"}, r.Media) {
		return ErrOperation
	}
	if (r.Kind == "image" || r.Kind == "video") && r.Kind != r.Media || r.Kind == "model" && r.Model == "" || r.Model != "" && !modelPattern.MatchString(r.Model) {
		return ErrOperation
	}
	if r.Entries < 1 || r.Entries > 100 || r.VoteWeight < 0 || r.VoteWeight > 100 || r.DailyVotes < 0 || r.DailyVotes > 1000 || len(r.Criteria) > 10 || len(r.Judges) > 50 || len(r.Awards) > 20 {
		return ErrOperation
	}
	if r.Start <= 0 || r.End <= r.Start || r.End > r.AnnounceAt || r.AnnounceAt > 253402300799 || r.CoverID < 0 || r.SegmentID < 0 {
		return ErrOperation
	}
	if r.VoteWeight > 0 && (r.DailyVotes == 0 || r.VoteStart < r.End || r.VoteEnd <= r.VoteStart || r.AnnounceAt < r.VoteEnd) {
		return ErrOperation
	}
	if r.VoteWeight < 100 && (r.ReviewStart < r.End || r.ReviewEnd <= r.ReviewStart || r.AnnounceAt < r.ReviewEnd) {
		return ErrOperation
	}
	if r.MinReviews < 0 || r.MinReviews > len(r.Judges) {
		return ErrOperation
	}
	if r.WithdrawOnJudgeBlock && len(r.Judges) == 0 {
		return ErrOperation
	}
	if r.VoteWeight == 0 {
		r.DailyVotes, r.VoteStart, r.VoteEnd = 0, 0, 0
	}
	if r.VoteWeight == 100 {
		r.ReviewStart, r.ReviewEnd = 0, 0
		if len(r.Judges) != 0 {
			return ErrOperation
		}
	}
	total := r.VoteWeight
	dimensions := map[string]bool{}
	for _, item := range r.Criteria {
		if item.Weight < 1 || item.Weight > 100 || strings.TrimSpace(item.Name) == "" || !communityText(item.Name, 40) || dimensions[strings.TrimSpace(item.Name)] {
			return ErrOperation
		}
		dimensions[strings.TrimSpace(item.Name)] = true
		total += item.Weight
	}
	if total != 100 {
		return ErrOperation
	}
	for i, uid := range r.Judges {
		if uid <= 0 || slices.Contains(r.Judges[:i], uid) || !communityAllowed(tx, uid) {
			return ErrOperation
		}
	}
	if r.SegmentID != 0 {
		var seg UserSegment
		if tx.Where("status=? AND mode=? AND deleted=0", "published", "fixed").First(&seg, r.SegmentID).Error != nil {
			return ErrOperation
		}
	}
	if !validLimits(r.Budget) {
		return ErrBudget
	}
	var required int64
	names := map[string]bool{}
	remainingPlaces := map[int64]int64{}
	for i, slot := range r.Awards {
		slot.Name = strings.TrimSpace(slot.Name)
		if slot.Name == "" || names[slot.Name] || !communityText(slot.Name, 60) || slot.Places < 1 || slot.Places > 100 || slot.ActivityID <= 0 {
			return ErrOperation
		}
		names[slot.Name] = true
		var a Activity
		if err := tx.First(&a, slot.ActivityID).Error; err != nil {
			return err
		}
		rule := a.Rule.Data
		if a.Status != "published" || rule.Kind != "contest_win" || rule.Category != "creator" || rule.Mode != "auto" || rule.Target != 1 || rule.Amount <= 0 || rule.MemberOnly || rule.Audience != "all" {
			return ErrOperation
		}
		if release && (!rule.Enabled || slot.Revision != a.Revision || rule.Start > r.AnnounceAt || rule.End != 0 && rule.End <= r.AnnounceAt || rule.Expiry == "date" && rule.ExpireAt <= r.AnnounceAt) {
			return ErrRevision
		}
		places, seen := remainingPlaces[a.ID]
		if !seen {
			var err error
			places, err = contestPrizeCapacity(tx, a)
			if err != nil {
				return err
			}
		}
		if rule.Amount > (r.Budget-required)/int64(slot.Places) || int64(slot.Places) > places {
			return ErrBudget
		}
		required += rule.Amount * int64(slot.Places)
		remainingPlaces[a.ID] = places - int64(slot.Places)
		r.Awards[i] = ContestAward{Name: slot.Name, Places: slot.Places, ActivityID: a.ID, Revision: a.Revision, Points: rule.Amount, Expiry: rule.Expiry, Days: rule.Days, ExpireAt: rule.ExpireAt, Scope: rule.PointScope}
	}
	if len(r.Awards) == 0 && r.Budget != 0 {
		return ErrBudget
	}
	return nil
}

// ChangeContest 复用全局运营锁，管理动作只允许在指定阶段提交。
func ChangeContest(ctx context.Context, actor *User, action string, in ContestCommand) (ContestView, error) {
	var out ContestView
	if !in.Confirm || !codePattern.MatchString(in.RequestID) || strings.TrimSpace(in.Reason) == "" || !communityText(in.Reason, 500) || in.ID < 0 || (action == "create") != (in.ID == 0) {
		return out, ErrOperation
	}
	err := operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
		// 步骤1：重新验证角色及操作目标，不能由前端菜单决定权限。
		minRole := common.RoleAdminUser
		if slices.Contains([]string{"create", "edit", "submit"}, action) {
			minRole = common.RoleOperator
		}
		if err := operationActor(tx, actor, minRole); err != nil {
			return err
		}
		who := strconv.Itoa(actor.Id)
		var contest contestInfo
		if in.ID != 0 {
			if err := tx.First(&contest, in.ID).Error; err != nil {
				return err
			}
			if contest.Revision != in.Revision {
				return ErrRevision
			}
		}
		before := contest
		now := time.Now().Unix()
		// 步骤2：已发布的规则禁止原地改写，任何改变必须重新建赛。
		switch action {
		case "create", "edit":
			if action == "create" {
				contest = contestInfo{PointAudit: pointAudit(who), Status: "draft"}
			} else if contest.Status != "draft" {
				return ErrOperation
			}
			if err := in.Rule.validate(tx, false); err != nil {
				return err
			}
			contest.Rule.Data = in.Rule
			contest.CoverPublicationID = 0
			if in.Rule.CoverID != 0 {
				work, err := communityWork(tx, actor.Id, in.Rule.CoverID)
				if err != nil || !work.Reviewed || work.PublicationID <= 0 {
					return ErrOperation
				}
				contest.CoverPublicationID = work.PublicationID
			}
		case "settle", "award":
			if err := contest.settle(tx, c, actor.Id, now, action, &out); err != nil {
				return err
			}
		default:
			next := map[string]map[string]string{
				"submit": {"draft": "submitted"}, "reject": {"submitted": "draft"}, "publish": {"submitted": "published"}, "pause": {"published": "paused"}, "resume": {"paused": "published"}, "cancel": {"draft": "cancelled", "submitted": "cancelled", "published": "cancelled", "paused": "cancelled"},
			}[action][contest.Status]
			if next == "" {
				return ErrOperation
			}
			if action == "submit" || action == "publish" {
				if err := contest.Rule.Data.validate(tx, true); err != nil {
					return err
				}
				if contest.Rule.Data.End <= now {
					return ErrOperation
				}
				if contest.Rule.Data.CoverID != 0 {
					w, err := communityWork(tx, actor.Id, contest.Rule.Data.CoverID)
					if err != nil || !w.Reviewed || w.PublicationID != contest.CoverPublicationID {
						return ErrOperation
					}
				}
			}
			contest.Status = next
		}
		// 步骤3：当前版本、历史快照及审批审计同事务保存。
		contest.Revision++
		contest.UpdateBy = who
		if action == "create" {
			if err := tx.Create(&contest).Error; err != nil {
				return err
			}
		} else if err := tx.Save(&contest).Error; err != nil {
			return err
		}
		snap := contestSnapshot{PointAudit: pointAudit(who), ContestID: contest.ID, Revision: contest.Revision, Status: contest.Status, Rule: contest.Rule, CoverPublicationID: contest.CoverPublicationID}
		if err := tx.Create(&snap).Error; err != nil {
			return err
		}
		out.ID, out.Revision, out.Status, out.State, out.Rule = contest.ID, contest.Revision, contest.Status, contest.stage(now), contest.Rule.Data
		return auditOperation(tx, actor, "contest_"+action, fmt.Sprintf("contest/%d", contest.ID), in.Reason, in.RequestID, before, out)
	})
	return out, err
}
