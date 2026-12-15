package model

import (
	"context"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

// MarketQuery 以作者、类型、模板 ID、视图和页码筛选。不得传入模拟访问者身份。
type MarketQuery struct {
	View     string `form:"view"`
	Page     int    `form:"page"`
	Creator  int    `form:"creator"`
	Category string `form:"category"`
	Template int64  `form:"template"`
}

// MarketRow 仅本人草稿列表包含可修订的来源编号，公开列表使用安全字段。
type MarketRow struct {
	MarketCard
	Source   string `json:",omitempty"`
	SourceID int64  `json:",string,omitempty"`
	Estimate *int64 `json:",omitempty"`
}

// MarketPage 每页至多二十条可见模板。
type MarketPage struct {
	Rows                             []MarketRow
	Total                            int64
	Boards, Publishing, Interactions bool
}

// visibleTemplates 在分页前过滤停用、下架、互相屏蔽、会员访问范围。
func visibleTemplates(db *gorm.DB, uid int) (*gorm.DB, error) {
	member, err := memberAt(db, uid, time.Now().Unix())
	if err != nil {
		return nil, err
	}
	const author = "market_template_info.user_id"
	q := withoutBlocks(activeCreators(db.Model(&marketTemplate{}), author), author, uid).Where("status=? AND deleted=0", "published")
	if member.ID == 0 {
		q = q.Where("(user_id=? OR is_member_only=?)", uid, false)
	}
	return q, nil
}

// MarketList 管理端限已提交的内容，作者列表不构成查看他人私有模板的通道。
func MarketList(ctx context.Context, uid int, in MarketQuery, admin bool) (MarketPage, error) {
	out := MarketPage{Rows: []MarketRow{}}
	if in.Page < 0 || in.Page > 1000000 || in.Template < 0 || in.Creator < 0 {
		return out, ErrOperation
	}
	db := DB.WithContext(ctx)
	q := db.Model(&marketTemplate{})
	if admin {
		q = q.Where("status IN ?", []string{"submitted", "published", "hidden"})
	} else {
		p, err := marketAccess(db, uid)
		if err != nil {
			return out, err
		}
		out.Boards, out.Publishing, out.Interactions = p.Boards, p.Publishing, p.Interactions
		switch in.View {
		case "mine":
			q = q.Where("user_id=? AND deleted=0", uid)
		case "", "top", "favorites":
			q, err = visibleTemplates(db, uid)
			if err != nil {
				return out, err
			}
			if in.View == "favorites" {
				if !p.Interactions {
					return out, ErrOperation
				}
				q = q.Where("id IN (?)", db.Model(&marketFavorite{}).Select("market_template_id").Where("user_id=?", uid))
			}
			if in.View == "top" {
				if !p.Boards {
					return out, ErrOperation
				}
				q = q.Where("EXISTS (SELECT 1 FROM market_usage_record u WHERE u.market_template_id=market_template_info.id)").Order("(SELECT COUNT(*) FROM market_usage_record u WHERE u.market_template_id=market_template_info.id) DESC")
			}
		default:
			return out, ErrOperation
		}
	}
	if in.Template > 0 {
		q = q.Where("id=?", in.Template)
	}
	if in.Creator > 0 {
		q = q.Where("user_id=?", in.Creator)
	}
	if in.Category != "" {
		q = q.Where("category=?", in.Category)
	}
	if err := q.Count(&out.Total).Error; err != nil {
		return out, err
	}
	var rows []marketTemplate
	if err := q.Order("id DESC").Offset(in.Page * 20).Limit(20).Find(&rows).Error; err != nil {
		return out, err
	}
	if in.Template > 0 && len(rows) == 0 {
		return out, ErrOperation
	}
	for _, m := range rows {
		item := MarketRow{MarketCard: m.card()}
		if in.View == "mine" && !admin {
			source, id, _ := strings.Cut(m.SourceKey, "/")
			item.Source = source
			item.SourceID, _ = strconv.ParseInt(id, 10, 64)
		}
		if !validMarketCover(db, m.UserID, item.CoverID) {
			item.CoverID = 0
		}
		var n int64
		if err := db.Model(&marketFavorite{}).Where("market_template_id=? AND user_id=?", m.ID, uid).Count(&n).Error; err != nil {
			return out, err
		}
		item.Favorite = n > 0
		if err := db.Model(&marketUsage{}).Where("market_template_id=?", m.ID).Count(&item.Uses).Error; err != nil {
			return out, err
		}
		if in.Template != 0 && !admin {
			if estimate, err := marketEstimate(db, uid, item.Nodes); err == nil {
				item.Estimate = &estimate
			}
		}
		out.Rows = append(out.Rows, item)
	}
	return out, nil
}

// MarketSources 从最近的可验证结果分页选择，未满足结算条件的工作流整组排除。
func MarketSources(ctx context.Context, uid int, q MarketQuery) (CommunityPage[MarketSource], error) {
	out := CommunityPage[MarketSource]{Rows: []MarketSource{}}
	db := DB.WithContext(ctx)
	if _, err := marketAccess(db, uid); err != nil || q.Page < 0 || q.Page > 1000000 {
		return out, ErrOperation
	}
	var source *gorm.DB
	switch q.View {
	case "canvas":
		source = db.Model(&CanvasRun{}).Where("user_id=? AND deleted=0", uid)
	case "director", "workbench":
		source = db.Model(&ConsumeOrder{}).Where("user_id=? AND business=? AND status=? AND deleted=0", uid, q.View, "settled")
	default:
		return out, ErrOperation
	}
	if err := source.Count(&out.Total).Error; err != nil {
		return out, err
	}
	var ids []int64
	if err := source.Order("id DESC").Offset(q.Page*20).Limit(20).Pluck("id", &ids).Error; err != nil {
		return out, err
	}
	for _, id := range ids {
		s, err := marketSource(db, uid, q.View, id)
		if err == nil {
			out.Rows = append(out.Rows, s)
		}
	}
	return out, nil
}

// MarketWorkspace 返回复制者的独立副本和版本，当前不可见模板不会泄露详情。
type MarketWorkspace struct {
	ID                int64 `json:",string"`
	TemplateID        int64 `json:",string"`
	Revision, Version int64
	MarketSpec
}

// reusableProjects 仅返回本人可用的副本，供列表、编辑及执行共用。新版发布不能复活后审被驳回的旧稿。
func reusableProjects(db *gorm.DB, uid int) (*gorm.DB, error) {
	if _, err := marketAccess(db, uid); err != nil {
		return nil, err
	}
	visible, err := visibleTemplates(db, uid)
	if err != nil {
		return nil, err
	}
	// 每次 save 在同一事务中递增一次 Version 并追加一条快照。
	// 用审核时累计的保存次数匹配旧版，无需按数据库方言读取 JSON 或改写历史副本。
	version := db.Table("market_template_snapshot AS saved").Select("COUNT(*)").
		Where("saved.market_template_id=approval.market_template_id AND saved.action='save' AND saved.revision<approval.revision")
	approved := db.Table("market_template_snapshot AS approval").Select("1").
		Where("approval.market_template_id=market_project_info.market_template_id AND approval.action='approve' AND approval.deleted=0").
		Where("market_project_info.version=(?)", version)
	visible = visible.Select("1").Where("market_template_info.id=market_project_info.market_template_id").
		Where("(market_template_info.version=market_project_info.version OR EXISTS (?))", approved)
	return db.Model(&marketProject{}).Where("user_id=? AND deleted=0 AND EXISTS (?)", uid, visible), nil
}

// MarketProjects 只按当前登录用户查询，副本不得变成绕开作者屏蔽的访问路径。
func MarketProjects(ctx context.Context, uid int, page int) (CommunityPage[MarketWorkspace], error) {
	out := CommunityPage[MarketWorkspace]{Rows: []MarketWorkspace{}}
	if page < 0 || page > 1000000 {
		return out, ErrOperation
	}
	q, err := reusableProjects(DB.WithContext(ctx), uid)
	if err != nil {
		return out, err
	}
	if err := q.Count(&out.Total).Error; err != nil {
		return out, err
	}
	var projects []marketProject
	if err := q.Order("id DESC").Limit(20).Offset(page * 20).Find(&projects).Error; err != nil {
		return out, err
	}
	for _, p := range projects {
		out.Rows = append(out.Rows, p.view())
	}
	return out, nil
}

func (p marketProject) view() MarketWorkspace {
	return MarketWorkspace{ID: p.ID, TemplateID: p.MarketTemplateID, Revision: p.Revision, Version: p.Version, MarketSpec: p.Spec.Data}
}
