package model

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// CommunityPage 统一社区列表，页码从零开始。
type CommunityPage[T any] struct {
	Rows  []T
	Total int64
}

// Creator 仅提供选择公开的社区身份，后台不从用户账户取邮箱或原站账号。
type Creator struct {
	UserID                        int
	Nickname, Bio, Avatar, Honor  string
	Followers, Following, Likes   int64
	Followed, Blocked, Restricted bool
}

// CommunityAccess 公共读取不含免审名单。
type CommunityAccess struct {
	Revision   int64
	Policy     CommunityPolicy
	Me         Creator
	Restricted bool
}

// WorkCard 快照输出不带私有项目、源图、订单、模型密钥与审核人。
type WorkCard struct {
	ID                                                                        int64 `json:",string"`
	TemplateID                                                                int64 `json:",string"`
	Revision, Created                                                         int64
	UserID                                                                    int
	Title, Description, Category, Prompt, Kind, Origin, Model, Status, Reason string
	Tags                                                                      []string
	HasTemplate, Featured, Recommended, Reviewed, Quality, Liked, Saved       bool
	Likes, Saves, Comments                                                    int64
	Author                                                                    Creator
}

// CommentCard 只返回可见回复，不包含父评论的历史副本。
type CommentCard struct {
	ID                   int64 `json:",string"`
	WorkID               int64 `json:",string"`
	ParentID             int64 `json:",string"`
	UserID               int
	Body, Status, Reason string
	Revision, Created    int64
	Reviewed             bool
	Author               Creator
}

// CaseCard 仅对申诉人和运营角色返回。
type CaseCard struct {
	ID                                 int64 `json:",string"`
	TargetID                           int64 `json:",string"`
	UserID                             int
	Target, Kind, Body, Status, Reason string
	Created                            int64
}

// creatorView 仅使用独立社区资料表，使用关系表实时计算去重数量。
func creatorView(tx *gorm.DB, viewer, uid int, details bool) (Creator, error) {
	out := Creator{UserID: uid, Nickname: fmt.Sprintf("创作者 %d", uid)}
	var profile creatorProfile
	if err := tx.Select("user_id,nickname,bio,honor,is_restricted,update_time,LENGTH(avatar) AS avatar_size").Where("user_id=?", uid).Limit(1).Find(&profile).Error; err != nil {
		return out, err
	}
	if profile.UserID != 0 {
		out.Nickname, out.Bio, out.Honor, out.Restricted = profile.Nickname, profile.Bio, profile.Honor, profile.Restricted
		if profile.AvatarSize > 0 {
			out.Avatar = fmt.Sprintf("/api/community/avatar/%d?v=%d", uid, profile.UpdateTime.UnixMilli())
		}
	}
	if !details {
		return out, nil
	}
	if viewer != uid {
		var rel []communityRelation
		if err := tx.Where("user_id=? AND target_id=? AND is_active=? AND kind IN ?", viewer, uid, true, []string{"follow", "block"}).Find(&rel).Error; err != nil {
			return out, err
		}
		for _, r := range rel {
			out.Followed = out.Followed || r.Kind == "follow"
			out.Blocked = out.Blocked || r.Kind == "block"
		}
	}
	if err := activeCreators(tx.Model(&communityRelation{}), "community_rel.user_id").Where("kind='follow' AND target_id=? AND is_active=?", uid, true).Count(&out.Followers).Error; err != nil {
		return out, err
	}
	if err := activeCreators(tx.Model(&communityRelation{}), "community_rel.owner_id").Where("kind='follow' AND user_id=? AND is_active=?", uid, true).Count(&out.Following).Error; err != nil {
		return out, err
	}
	err := activeCreators(tx.Model(&communityRelation{}), "community_rel.user_id").Where("kind='like' AND owner_id=? AND is_active=? AND target_id IN (?)", uid, true, publishedWorks(tx, viewer).Select("id")).Count(&out.Likes).Error
	return out, err
}

// visibleComments 根评论下架或双方屏蔽后，整个回复链同时不可见。
func visibleComments(tx *gorm.DB, viewer int) *gorm.DB {
	const author = "community_comment_info.user_id"
	parents := withoutBlocks(activeCreators(tx.Model(&communityComment{}), "community_comment_info.user_id"), author, viewer).Select("id").Where("status='published' AND parent_id=0")
	return withoutBlocks(activeCreators(tx.Model(&communityComment{}), author), author, viewer).Where("status='published' AND (parent_id=0 OR parent_id IN (?))", parents)
}

func workView(tx *gorm.DB, w CommunityWork, viewer int, admin bool, p CommunityPolicy) (WorkCard, error) {
	card := WorkCard{ID: w.ID, Revision: w.Revision, Created: w.CreateTime.Unix(), UserID: w.UserID, Title: w.Title, Description: w.Description, Prompt: w.Prompt, Category: w.Category, Tags: w.Tags.Data, Kind: w.Kind, Origin: w.Origin, Model: w.Model, Status: w.Status, Featured: w.Featured, Recommended: w.Recommended, Reviewed: w.Reviewed, Quality: w.Quality}
	if admin || viewer == w.UserID {
		card.Reason = w.Reason
		card.HasTemplate = w.TemplateID > 0
	}
	if !admin && !p.Recommendations {
		card.Featured = false
		card.Recommended = false
	}
	if w.TemplateID > 0 && (admin || p.Templates && marketVisible(tx, viewer, w.TemplateID)) {
		card.TemplateID = w.TemplateID
	}
	var err error
	if card.Author, err = creatorView(tx, viewer, w.UserID, false); err != nil {
		return card, err
	}
	if p.Interactions || admin {
		var rows []struct {
			Kind    string
			N, Mine int64
		}
		err = activeCreators(tx.Model(&communityRelation{}), "community_rel.user_id").Select("kind,COUNT(*) AS n, SUM(CASE WHEN user_id=? THEN 1 ELSE 0 END) AS mine", viewer).Where("is_active=? AND target_id=? AND kind IN ?", true, w.ID, []string{"like", "savepoint"}).Group("kind").Scan(&rows).Error
		if err != nil {
			return card, err
		}
		for _, r := range rows {
			if r.Kind == "like" {
				card.Likes, card.Liked = r.N, r.Mine > 0
			} else {
				card.Saves, card.Saved = r.N, r.Mine > 0
			}
		}
	}
	if p.Comments || admin {
		err = visibleComments(tx, viewer).Where("community_work_id=?", w.ID).Count(&card.Comments).Error
	}
	return card, err
}

// workList 在 SQL 分页前限制作者、屏蔽、状态和比赛范围。榜单只看当前生效的服务端点赞。
func workList(db *gorm.DB, uid int, admin bool, p CommunityPolicy, f CommunityQuery) (CommunityPage[WorkCard], error) {
	out := CommunityPage[WorkCard]{Rows: []WorkCard{}}
	q := publishedWorks(db, uid)
	if admin {
		q = db.Model(&CommunityWork{}).Where("status NOT IN ?", []string{"deleted", "draft", "withdrawn"})
		if f.ID > 0 {
			q = q.Where("id=?", f.ID)
		}
		if f.Status != "" {
			q = q.Where("status=?", f.Status)
		}
	} else if f.Sort == "mine" {
		q = db.Model(&CommunityWork{}).Where("user_id=? AND status<>'deleted'", uid)
	}
	if f.User > 0 {
		q = q.Where("user_id=?", f.User)
	}
	if f.Contest != 0 {
		ids, err := contestWorkIDs(db, uid, f.Contest)
		if err != nil {
			return out, err
		}
		q = q.Where("id IN ?", ids)
	}
	if f.Kind != "" {
		q = q.Where("kind=?", f.Kind)
	}
	if f.Category != "" {
		q = q.Where("category=?", f.Category)
	}
	if f.Tag != "" {
		if strings.ContainsAny(f.Tag, "%_\\") || !communityText(f.Tag, 32) {
			return out, ErrOperation
		}
		tag, err := common.Marshal(f.Tag)
		if err != nil {
			return out, err
		}
		q = q.Where("tags LIKE ?", "%"+string(tag)+"%")
	}
	if f.Q != "" {
		v := "%" + f.Q + "%"
		q = q.Where("title LIKE ? OR description LIKE ? OR model LIKE ?", v, v, v)
	}
	switch f.Sort {
	case "", "latest", "mine":
	case "featured", "recommended":
		if !p.Recommendations {
			return out, ErrOperation
		}
		if f.Sort == "featured" {
			q = q.Where("is_featured=?", true)
		} else {
			q = q.Where("is_recommended=?", true)
		}
	case "saved":
		if !p.Interactions {
			return out, ErrOperation
		}
		q = q.Where("id IN (?)", db.Model(&communityRelation{}).Select("target_id").Where("user_id=? AND kind='savepoint' AND is_active=?", uid, true))
	case "popular", "week", "month":
		if !p.Boards || f.Sort == "popular" && !p.Popular || f.Sort == "week" && !p.Week || f.Sort == "month" && !p.Month {
			return out, ErrOperation
		}
		likes := activeCreators(db.Model(&communityRelation{}), "community_rel.user_id").Select("COUNT(*)").Where("kind='like' AND is_active=? AND target_id=community_work_info.id", true)
		if f.Sort != "popular" {
			days := 7
			if f.Sort == "month" {
				days = 30
			}
			likes = likes.Where("create_time>=?", time.Now().AddDate(0, 0, -days))
		}
		q = q.Select("community_work_info.*, (?) AS popularity", likes).Order("popularity DESC")
	default:
		return out, ErrOperation
	}
	var rows []CommunityWork
	if err := q.Session(&gorm.Session{}).Select("id").Count(&out.Total).Error; err != nil {
		return out, err
	}
	if err := q.Order("published_at DESC, id DESC").Offset(f.Page * 20).Limit(20).Find(&rows).Error; err != nil {
		return out, err
	}
	for _, row := range rows {
		card, err := workView(db, row, uid, admin, p)
		if err != nil {
			return out, err
		}
		out.Rows = append(out.Rows, card)
	}
	return out, nil
}

// readCreators 创作者榜以有效公开作品当前获赞人数排序。
func readCreators(db *gorm.DB, uid int, admin bool, resource string, f CommunityQuery) (CommunityPage[Creator], error) {
	out := CommunityPage[Creator]{Rows: []Creator{}}
	var ids []int
	switch resource {
	case "creators":
		if !admin {
			return out, ErrOperation
		}
		q := db.Model(&User{})
		if f.User > 0 {
			q = q.Where("id=?", f.User)
		}
		if err := q.Count(&out.Total).Error; err != nil {
			return out, err
		}
		if err := q.Order("id").Limit(20).Offset(f.Page*20).Pluck("id", &ids).Error; err != nil {
			return out, err
		}
	case "blocks":
		if err := db.Model(&communityRelation{}).Where("user_id=? AND kind='block' AND is_active=?", uid, true).Pluck("owner_id", &ids).Error; err != nil {
			return out, err
		}
	case "leaders":
		var leaders []struct{ OwnerID int }
		err := activeCreators(db.Model(&communityRelation{}), "community_rel.user_id").Select("owner_id,COUNT(DISTINCT user_id) AS supporters").Where("kind='like' AND is_active=? AND target_id IN (?)", true, publishedWorks(db, uid).Select("id")).Group("owner_id").Order("supporters DESC,owner_id").Limit(50).Scan(&leaders).Error
		if err != nil {
			return out, err
		}
		for _, leader := range leaders {
			ids = append(ids, leader.OwnerID)
		}
	}
	for _, id := range ids {
		if resource == "blocks" {
			out.Rows = append(out.Rows, Creator{UserID: id, Nickname: fmt.Sprintf("创作者 %d", id), Blocked: true})
			continue
		}
		row, err := creatorView(db, uid, id, true)
		if err != nil {
			return out, err
		}
		out.Rows = append(out.Rows, row)
	}
	if !admin {
		out.Total = int64(len(out.Rows))
	}
	return out, nil
}

func commentList(db *gorm.DB, uid int, admin bool, p CommunityPolicy, f CommunityQuery) (CommunityPage[CommentCard], error) {
	out := CommunityPage[CommentCard]{Rows: []CommentCard{}}
	q := db.Model(&communityComment{}).Where("status<>'deleted'")
	if admin {
		if f.ID > 0 {
			q = q.Where("id=?", f.ID)
		}
		if f.Status != "" {
			q = q.Where("status=?", f.Status)
		}
	} else if f.Mine {
		q = q.Where("user_id=?", uid)
	} else {
		if !p.Comments {
			return out, ErrOperation
		}
		if _, err := communityWork(db, uid, f.Work); err != nil {
			return out, err
		}
		q = visibleComments(db, uid).Where("community_work_id=?", f.Work)
	}
	if err := q.Count(&out.Total).Error; err != nil {
		return out, err
	}
	var rows []communityComment
	if err := q.Order("id DESC").Limit(20).Offset(f.Page * 20).Find(&rows).Error; err != nil {
		return out, err
	}
	for _, r := range rows {
		author, err := creatorView(db, uid, r.UserID, false)
		if err != nil {
			return out, err
		}
		card := CommentCard{ID: r.ID, WorkID: r.CommunityWorkID, ParentID: r.ParentID, Body: r.Body, Status: r.Status, Reviewed: r.Reviewed, Created: r.CreateTime.Unix(), Revision: r.Revision, UserID: r.UserID, Author: author}
		if admin || uid == r.UserID {
			card.Reason = r.Reason
		}
		out.Rows = append(out.Rows, card)
	}
	return out, nil
}

func caseList(db *gorm.DB, uid int, admin bool, f CommunityQuery) (CommunityPage[CaseCard], error) {
	out := CommunityPage[CaseCard]{Rows: []CaseCard{}}
	q := db.Model(&communityCase{})
	if !admin {
		q = q.Where("user_id=?", uid)
	}
	if f.Status != "" {
		q = q.Where("status=?", f.Status)
	}
	if err := q.Count(&out.Total).Error; err != nil {
		return out, err
	}
	var rows []communityCase
	if err := q.Order("id DESC").Limit(20).Offset(f.Page * 20).Find(&rows).Error; err != nil {
		return out, err
	}
	for _, r := range rows {
		out.Rows = append(out.Rows, CaseCard{ID: r.ID, Target: r.Target, TargetID: r.TargetID, Kind: r.Kind, Created: r.CreateTime.Unix(), Status: r.Status, Body: r.Body, Reason: r.Reason, UserID: r.UserID})
	}
	return out, nil
}

// CommunityRead 普通用户与后台使用独立路由。配置关闭时只暴露开关本身。
func CommunityRead(ctx context.Context, uid int, admin bool, resource string, f CommunityQuery) (any, error) {
	if f.Page < 0 || f.Page > 100000 || f.User < 0 || len(f.Q) > 240 {
		return nil, ErrOperation
	}
	db := DB.WithContext(ctx)
	var settings communitySettings
	if err := db.First(&settings).Error; err != nil {
		return nil, err
	}
	p := settings.Policy.Data
	if !admin && !p.Enabled {
		if resource == "config" {
			return CommunityAccess{}, nil
		}
		return nil, ErrOperation
	}
	restricted := !communityAllowed(db, uid)
	if !admin && restricted && resource != "config" && resource != "blocks" && resource != "cases" && !(resource == "comments" && f.Mine) && !(resource == "works" && f.Sort == "mine") && resource != "work" {
		return nil, ErrOperation
	}
	switch resource {
	case "config":
		if !admin {
			p.Exempt = []int{}
		}
		row, err := creatorView(db, uid, uid, true)
		return CommunityAccess{Revision: settings.Revision, Policy: p, Me: row, Restricted: restricted}, err
	case "sources":
		return CommunitySources(ctx, uid, f)
	case "creator":
		if !communityAllowed(db, f.User) || communityBlocked(db, uid, f.User) {
			return nil, ErrOperation
		}
		return creatorView(db, uid, f.User, true)
	case "blocks", "leaders", "creators":
		if resource == "leaders" && (!p.Boards || !p.Leaders) {
			return nil, ErrOperation
		}
		return readCreators(db, uid, admin, resource, f)
	case "works":
		return workList(db, uid, admin, p, f)
	case "work":
		var w CommunityWork
		if f.ID <= 0 || db.Where("status<>'deleted'").First(&w, f.ID).Error != nil {
			return nil, ErrOperation
		}
		if !admin && w.UserID != uid && (restricted || w.Status != "published" || !communityAllowed(db, w.UserID) || communityBlocked(db, uid, w.UserID)) {
			return nil, ErrOperation
		}
		return workView(db, w, uid, admin, p)
	case "comments":
		return commentList(db, uid, admin, p, f)
	case "cases":
		return caseList(db, uid, admin, f)
	case "stats":
		if admin {
			return communityStats(db)
		}
	}
	return nil, ErrOperation
}

// CommunityStats 聚合已审核业务与活动账本，浏览和点击不算创作。
type CommunityStats struct {
	Works, Creators, Templates, Uses, Participants, Reviewed, Approved, Converted int64
	Points                                                                        int64 `json:",string"`
}

func communityStats(db *gorm.DB) (CommunityStats, error) {
	var out CommunityStats
	if err := publishedWorks(db, 0).Count(&out.Works).Error; err != nil {
		return out, err
	}
	if err := publishedWorks(db, 0).Where("published_at>=?", time.Now().AddDate(0, 0, -30).Unix()).Distinct("user_id").Count(&out.Creators).Error; err != nil {
		return out, err
	}
	var err error
	if out.Templates, out.Uses, out.Converted, err = marketStats(db); err != nil {
		return out, err
	}
	if out.Participants, err = contestParticipants(db); err != nil {
		return out, err
	}
	if err = db.Model(&communityLog{}).Where("action IN ?", []string{"work_approve", "comment_approve"}).Count(&out.Approved).Error; err != nil {
		return out, err
	}
	if err = db.Model(&communityLog{}).Where("action IN ?", []string{"work_approve", "comment_approve", "work_reject", "comment_reject"}).Count(&out.Reviewed).Error; err != nil {
		return out, err
	}
	err = db.Table("activity_reward_record AS r").Joins("JOIN activity_progress_record AS p ON p.id=r.participation_id JOIN activity_event_record AS e ON e.id=p.event_id").Where("r.status='paid' AND e.source='creator'").Select("COALESCE(SUM(r.amount),0)").Scan(&out.Points).Error
	return out, err
}
