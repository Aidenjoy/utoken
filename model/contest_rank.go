package model

import (
	"context"
	"slices"
	"strconv"
	"time"

	"gorm.io/gorm"
)

// ContestRow 仅展示允许访问的作品信息；评委和作者账号均不向他人透露。
type ContestRow struct {
	ID                    int64 `json:",string"`
	WorkID                int64 `json:",string"`
	Title, Kind           string
	UserID                int `json:"-"`
	Place                 int
	Votes, Reviews, Total int64
	Mine, Voted, Scored   bool
	Excluded              bool
	Jury                  []ContestReview `gorm:"-" json:",omitempty"`
	Award, RewardState    string
	RewardID              int64 `json:",string"`
}

// ContestReview 评审截止后仅供运营复核。依照比赛维度顺序保存原始分。
type ContestReview struct {
	JudgeID  int
	Scores   []int
	Weighted int64
}

// ContestPage 列表返回比赛摘要，单场详情带符合可见条件的参赛作品和排序。
type ContestPage struct {
	Rows  []ContestView
	Items []ContestRow
}

// rankedEntries 有效票与评分按已启用、未限制账号聚合，使用整数万分制计分。
func rankedEntries(tx *gorm.DB, c contestInfo, settings OperationSettings) ([]ContestRow, error) {
	var rows []ContestRow
	// 步骤1：取得统一榜单候选。个人屏蔽只在出参时过滤，不能改变其他人的名次。
	q := contestEntries(tx, 0, c.ID)
	if len(settings.Blacklist) > 0 {
		q = q.Where("e.user_id NOT IN ?", settings.Blacklist)
	}
	if err := q.Select("e.id,e.work_id,e.user_id,community_work_info.title,community_work_info.kind").Order("e.create_time,e.id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	type total struct {
		ContestEntryID int64
		Count, Sum     int64
	}
	votes := activeCreators(tx.Model(&contestVote{}), "contest_vote_record.user_id").Where("contest_id=?", c.ID)
	scores := activeCreators(tx.Model(&contestScore{}), "contest_score_record.user_id").Where("contest_id=?", c.ID)
	if len(settings.Blacklist) > 0 {
		votes = votes.Where("user_id NOT IN ?", settings.Blacklist)
		scores = scores.Where("user_id NOT IN ?", settings.Blacklist)
	}
	var ballot, jury []total
	if err := votes.Select("contest_entry_id,COUNT(*) AS count").Group("contest_entry_id").Scan(&ballot).Error; err != nil {
		return nil, err
	}
	if err := scores.Select("contest_entry_id,COUNT(*) AS count,SUM(weighted) AS sum").Group("contest_entry_id").Scan(&jury).Error; err != nil {
		return nil, err
	}
	ballotByID := map[int64]int64{}
	juryByID := map[int64]total{}
	for _, v := range ballot {
		ballotByID[v.ContestEntryID] = v.Count
	}
	for _, s := range jury {
		juryByID[s.ContestEntryID] = s
	}
	// 步骤2：仅对有效投稿计算最高票。限制异常数据库计数，避免乘法溢出。
	var high int64
	for i := range rows {
		rows[i].Votes = ballotByID[rows[i].ID]
		high = max(high, rows[i].Votes)
	}
	if high > 900000000000000 {
		return nil, ErrOperation
	}
	for i := range rows {
		row := &rows[i]
		if high > 0 {
			row.Total = row.Votes * int64(c.Rule.Data.VoteWeight) * 100 / high
		}
		score := juryByID[row.ID]
		row.Reviews = score.Count
		if score.Count > 0 {
			row.Total += score.Sum / score.Count
		}
	}
	// 步骤3：先比总分，再比票数，仍同分保留投稿时间和雪花号顺序。
	slices.SortStableFunc(rows, func(a, b ContestRow) int {
		if a.Total > b.Total || a.Total == b.Total && a.Votes > b.Votes {
			return -1
		}
		if a.Total == b.Total && a.Votes == b.Votes {
			return 0
		}
		return 1
	})
	for i := range rows {
		rows[i].Place = i + 1
	}
	return rows, nil
}

// freezeContest 结算后结果不可变。同一用户最多得一奖，纯投票赛零票不占奖项。
func freezeContest(tx *gorm.DB, c contestInfo, cfg *OperationConfig, actor int) error {
	rows, err := rankedEntries(tx, c, cfg.Settings.Data)
	if err != nil {
		return err
	}
	r := c.Rule.Data
	// 只使用赛前公布的最低有效评审数。旧赛制仍须全员评分。
	quorum := r.MinReviews
	if quorum == 0 {
		quorum = max(1, len(r.Judges))
	}
	winners := make(map[int]bool)
	awardIndex, remaining := 0, 0
	for _, row := range rows {
		if r.VoteWeight < 100 && row.Reviews < int64(quorum) {
			return ErrOperation
		}
		result := contestResult{PointAudit: pointAudit(strconv.Itoa(actor)), ContestID: c.ID, ContestEntryID: row.ID, Place: row.Place, Votes: row.Votes, Reviews: row.Reviews, Total: row.Total}
		if !winners[row.UserID] && awardIndex < len(r.Awards) && row.Total > 0 {
			if remaining == 0 {
				remaining = r.Awards[awardIndex].Places
			}
			result.Award.Data = r.Awards[awardIndex]
			winners[row.UserID] = true
			remaining--
			if remaining == 0 {
				awardIndex++
			}
		}
		if err := tx.Create(&result).Error; err != nil {
			return err
		}
	}
	return nil
}

// settle 锁榜与成功预留同事务。失败的单项按保存点回滚，管理员可恢复开关或预算后重试。
func (c *contestInfo) settle(tx *gorm.DB, cfg *OperationConfig, actor int, now int64, action string, out *ContestView) error {
	p, err := communityPolicy(tx)
	if err != nil || !p.Enabled || !p.Contests {
		return ErrOperation
	}
	// 步骤1：先锁定比赛结果。重试仅可访问锁定数据，绝不重排。
	if action == "settle" {
		if c.stage(now) != "awaiting" {
			return ErrOperation
		}
		if err := freezeContest(tx, *c, cfg, actor); err != nil {
			return err
		}
		c.Status = "ended"
	} else if c.Status != "ended" {
		return ErrOperation
	}
	var results []contestResult
	if err := tx.Where("contest_id=?", c.ID).Order("place").Find(&results).Error; err != nil {
		return err
	}
	// 步骤2：重查作品与账号有效性。未预留的资格不得在作品撤回后补发。
	attempted := false
	for _, result := range results {
		prize := result.Award.Data
		if prize.ActivityID == 0 {
			continue
		}
		var n int64
		if err := tx.Model(&contestPrize{}).Where("contest_result_id=?", result.ID).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			out.Reserved++
			continue
		}
		attempted = true
		var e contestEntry
		if err := tx.First(&e, result.ContestEntryID).Error; err != nil {
			return err
		}
		work, err := communityWork(tx, 0, e.WorkID)
		if err != nil || e.WithdrawalLogID != nil || !p.Rewards || !work.Reviewed || work.PublicationID != e.PublicationID || work.Digest != e.Digest || work.UserID != e.UserID {
			out.Pending++
			continue
		}
		// 步骤3：原活动引擎核验版本、资格和预算，通用 worker 负责实际到账及失败重试。
		if err := tx.Transaction(func(item *gorm.DB) error {
			w, err := reserveContestPrize(item, cfg, e.UserID, e.ID, prize.ActivityID, prize.Revision)
			if err != nil {
				return err
			}
			if w.ID <= 0 || w.Amount != prize.Points || w.UserID != e.UserID || w.ActivityID != prize.ActivityID || w.Revision != prize.Revision {
				return ErrOperation
			}
			return item.Create(&contestPrize{PointAudit: pointAudit(strconv.Itoa(actor)), ContestResultID: result.ID, RewardID: w.ID}).Error
		}); err != nil {
			out.Pending++
		} else {
			out.Reserved++
		}
	}
	if action == "award" && !attempted {
		return ErrOperation
	}
	return nil
}

// contestBoard 结束后只读锁榜快照，并按当前账号权限及原始发布批次过滤。
func contestBoard(tx *gorm.DB, c contestInfo, viewer contestViewer, admin bool, view *ContestView) ([]ContestRow, error) {
	var rows []ContestRow
	if c.Status == "ended" {
		var results []contestResult
		if err := tx.Where("contest_id=?", c.ID).Order("place").Find(&results).Error; err != nil {
			return nil, err
		}
		type proof struct {
			ContestResultID, RewardID int64
			Status                    string
		}
		var links []proof
		if err := tx.Table("contest_prize_record AS p").Select("p.contest_result_id,p.reward_id,r.status").
			Joins("JOIN contest_result_snapshot AS s ON s.id=p.contest_result_id").
			Joins("JOIN activity_reward_record AS r ON r.id=p.reward_id").Where("s.contest_id=?", c.ID).Scan(&links).Error; err != nil {
			return nil, err
		}
		byResult := map[int64]proof{}
		for _, p := range links {
			byResult[p.ContestResultID] = p
		}
		var current []ContestRow
		if err := contestEntries(tx, viewer.ID, c.ID).Select("e.id,e.work_id,e.user_id,community_work_info.title,community_work_info.kind").Scan(&current).Error; err != nil {
			return nil, err
		}
		visible := map[int64]ContestRow{}
		for _, w := range current {
			visible[w.ID] = w
		}
		for _, s := range results {
			row, ok := visible[s.ContestEntryID]
			if s.Award.Data.ActivityID != 0 {
				row.Award = s.Award.Data.Name
				if p, sent := byResult[s.ID]; sent {
					view.Reserved++
					if admin || row.UserID == viewer.ID {
						row.RewardID = p.RewardID
						row.RewardState = p.Status
					}
				} else {
					view.Pending++
					if admin || row.UserID == viewer.ID {
						row.RewardState = "pending"
					}
				}
			}
			if !ok {
				continue
			}
			row.Place, row.Total, row.Votes, row.Reviews = s.Place, s.Total, s.Votes, s.Reviews
			rows = append(rows, row)
		}
	} else {
		var cfg OperationConfig
		if err := tx.First(&cfg).Error; err != nil {
			return nil, err
		}
		ranked, err := rankedEntries(tx, c, cfg.Settings.Data)
		if err != nil {
			return nil, err
		}
		var allowed []int64
		if err := contestEntries(tx, viewer.ID, c.ID).Pluck("e.id", &allowed).Error; err != nil {
			return nil, err
		}
		ids := map[int64]bool{}
		for _, id := range allowed {
			ids[id] = true
		}
		for _, row := range ranked {
			if ids[row.ID] {
				rows = append(rows, row)
			}
		}
	}
	var votes []int64
	if err := tx.Model(&contestVote{}).Where("contest_id=? AND user_id=?", c.ID, viewer.ID).Pluck("contest_entry_id", &votes).Error; err != nil {
		return nil, err
	}
	reveal := admin && c.Rule.Data.ReviewEnd > 0 && time.Now().Unix() >= c.Rule.Data.ReviewEnd
	q := tx.Where("contest_id=?", c.ID)
	if !reveal {
		q = q.Where("user_id=?", viewer.ID)
	}
	var scores []contestScore
	if err := q.Order("id").Find(&scores).Error; err != nil {
		return nil, err
	}
	voted, scored := map[int64]bool{}, map[int64]bool{}
	for _, id := range votes {
		voted[id] = true
	}
	reviews := map[int64][]ContestReview{}
	for _, s := range scores {
		if s.UserID == viewer.ID {
			scored[s.ContestEntryID] = true
		}
		if reveal {
			reviews[s.ContestEntryID] = append(reviews[s.ContestEntryID], ContestReview{JudgeID: s.UserID, Scores: s.Scores.Data, Weighted: s.Weighted})
		}
	}
	excluded := map[int]bool{}
	if view.CanVote || view.CanScore {
		var links []Invitation
		if err := tx.Select("inviter_id,user_id").Where("inviter_id=? OR user_id=?", viewer.ID, viewer.ID).Find(&links).Error; err != nil {
			return nil, err
		}
		for _, pair := range links {
			excluded[pair.InviterID], excluded[pair.UserID] = true, true
		}
	}
	for i := range rows {
		row := &rows[i]
		row.Mine = row.UserID == viewer.ID
		row.Voted, row.Scored = voted[row.ID], scored[row.ID]
		row.Jury, row.Excluded = reviews[row.ID], excluded[row.UserID]
		if !admin && !view.Ranked {
			row.Votes, row.Reviews, row.Total, row.Place = 0, 0, 0, 0
			row.Award = ""
		}
	}
	if !admin && !view.Ranked {
		slices.SortFunc(rows, func(a, b ContestRow) int {
			if a.ID < b.ID {
				return -1
			}
			if a.ID > b.ID {
				return 1
			}
			return 0
		})
	}
	return rows, nil
}

// ReadContests 用户仅可读公开比赛。即使比赛结果已锁定也不能绕过屏蔽读取作品。
func ReadContests(ctx context.Context, uid int, id int64, admin bool) (ContestPage, error) {
	out := ContestPage{Rows: []ContestView{}, Items: []ContestRow{}}
	if id < 0 {
		return out, ErrOperation
	}
	tx := DB.WithContext(ctx)
	viewer, err := contestAccess(tx, uid)
	enabled := err == nil
	if !admin && !enabled {
		return out, ErrOperation
	}
	query := tx.Order("id DESC")
	if !admin {
		query = query.Where("status IN ?", []string{"published", "ended"})
	}
	if id > 0 {
		query = query.Where("id=?", id)
	}
	var contests []contestInfo
	if err := query.Find(&contests).Error; err != nil {
		return out, err
	}
	if id > 0 && len(contests) == 0 {
		return out, ErrOperation
	}
	now := time.Now().Unix()
	for _, c := range contests {
		v := ContestView{ID: c.ID, Revision: c.Revision, State: c.stage(now), Status: c.Status, Rule: c.Rule.Data}
		if v.Rule.CoverID > 0 {
			cover, err := communityWork(tx, uid, v.Rule.CoverID)
			if err != nil || !cover.Reviewed || cover.PublicationID != c.CoverPublicationID {
				v.Rule.CoverID = 0
			}
		}
		if id > 0 && enabled {
			eligible, err := c.eligible(tx, viewer, now)
			if err != nil {
				return out, err
			}
			v.CanVote, v.CanScore, v.CanEnter, v.Ranked = eligible.CanVote, eligible.CanScore, eligible.CanEnter, eligible.Ranked
			items, err := contestBoard(tx, c, viewer, admin, &v)
			if err != nil {
				return out, err
			}
			if len(items) > 0 {
				out.Items = items
			}
		}
		if !admin {
			v.Rule.SegmentID = 0
			if v.Rule.MinReviews == 0 && v.Rule.VoteWeight < 100 {
				v.Rule.MinReviews = max(1, len(v.Rule.Judges))
			}
			v.Rule.Judges = nil
			v.Pending, v.Reserved = 0, 0
			for i := range v.Rule.Awards {
				v.Rule.Awards[i].ActivityID = 0
				v.Rule.Awards[i].Revision = 0
			}
		}
		out.Rows = append(out.Rows, v)
	}
	return out, nil
}
