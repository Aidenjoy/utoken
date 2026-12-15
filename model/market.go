package model

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// MarketNode 只保留由可信订单生成的模型、数量和依赖，公开提示词须由作者另行填写。
type MarketNode struct {
	Key, After, Code, Model, Capability, CanvasMode, Spec, Unit string
	UseParentText                                               bool
	Quantity                                                    int64
	Prompt, Hint                                                string
}

// MarketSpec 禁止引用外部文件、任意脚本或私有配置。封面须指向同一作者的公开作品。
type MarketSpec struct {
	Title, Description, Category string
	CoverID                      int64 `json:",string"`
	Nodes                        []MarketNode
}

// marketTemplate 每个创作来源只允许创建一个模板，版本变化不改变稳定 ID。
type marketTemplate struct {
	PointAudit
	UserID            int    `gorm:"uniqueIndex:uk_market_template_info_user_id_source_key"`
	SourceKey         string `gorm:"size:80;uniqueIndex:uk_market_template_info_user_id_source_key"`
	Category          string `gorm:"size:24"`
	Status            string `gorm:"size:16;index:idx_market_template_info_status"`
	Revision, Version int64
	MemberOnly        bool                   `gorm:"column:is_member_only"`
	Approved          bool                   `gorm:"column:is_approved"`
	Quality           bool                   `gorm:"column:is_quality"`
	Spec              ConfigJSON[MarketSpec] `gorm:"type:text"`
}

func (marketTemplate) TableName() string { return "market_template_info" }

// marketVersion 投稿、修订和治理状态同事务追加快照，旧版本永不通过用户公开接口读取。
type marketVersion struct {
	PointAudit
	MarketTemplateID int64                  `gorm:"uniqueIndex:uk_market_template_snapshot_market_template_id_revision"`
	Revision         int64                  `gorm:"uniqueIndex:uk_market_template_snapshot_market_template_id_revision"`
	Action, Status   string                 `gorm:"size:24"`
	Detail           ConfigJSON[MarketCard] `gorm:"type:text"`
}

func (marketVersion) TableName() string { return "market_template_snapshot" }

// marketFavorite 按用户和模板唯一收藏，取消时移除关系。
type marketFavorite struct {
	PointAudit
	UserID           int   `gorm:"uniqueIndex:uk_market_favorite_rel_user_id_market_template_id"`
	MarketTemplateID int64 `gorm:"uniqueIndex:uk_market_favorite_rel_user_id_market_template_id"`
}

func (marketFavorite) TableName() string { return "market_favorite_rel" }

// marketProject 私有副本独立保存当时的节点和用户改写参数，不保存上传媒体。
type marketProject struct {
	PointAudit
	UserID            int    `gorm:"uniqueIndex:uk_market_project_info_user_id_request_key"`
	RequestKey        string `gorm:"size:60;uniqueIndex:uk_market_project_info_user_id_request_key"`
	MarketTemplateID  int64
	Revision, Version int64
	Spec              ConfigJSON[MarketSpec] `gorm:"type:text"`
}

func (marketProject) TableName() string { return "market_project_info" }

// marketExecution 绑定实际受理的画布运行，崩溃后从未检查的执行继续核实。
type marketExecution struct {
	PointAudit
	CanvasRunID                                int64 `gorm:"uniqueIndex:uk_market_execution_record_canvas_run_id"`
	MarketProjectID, MarketTemplateID, Version int64
	UserID                                     int
	CheckedAt                                  int64 `gorm:"index:idx_market_execution_record_checked_at"`
}

func (marketExecution) TableName() string { return "market_execution_record" }

// marketUsage 每个不同使用者针对同一个模板最多贡献一次可信有效使用。
type marketUsage struct {
	PointAudit
	MarketTemplateID int64 `gorm:"uniqueIndex:uk_market_usage_record_market_template_id_user_id"`
	UserID           int   `gorm:"uniqueIndex:uk_market_usage_record_market_template_id_user_id"`
	AuthorID         int   `gorm:"index:idx_market_usage_record_author_id"`
	CanvasRunID      int64 `gorm:"uniqueIndex:uk_market_usage_record_canvas_run_id"`
}

func (marketUsage) TableName() string { return "market_usage_record" }

// InitMarket 仅增量迁移模板域，不触碰已有项目和历史订单。
func InitMarket() error {
	return DB.AutoMigrate(&marketTemplate{}, &marketVersion{}, &marketFavorite{}, &marketProject{}, &marketExecution{}, &marketUsage{})
}

// MarketCard 公开卡片不包含原始项目、支付、凭证或未勾选的提示词。
type MarketCard struct {
	ID                                      int64 `json:",string"`
	UserID                                  int
	Revision, Version, Uses                 int64
	Status                                  string
	Approved, Quality, MemberOnly, Favorite bool
	MarketSpec
}

func (m marketTemplate) card() MarketCard {
	return MarketCard{ID: m.ID, UserID: m.UserID, Revision: m.Revision, Version: m.Version, Status: m.Status, Approved: m.Approved, Quality: m.Quality, MemberOnly: m.MemberOnly, MarketSpec: m.Spec.Data}
}

// MarketChange 仅接受白名单化的模板操作参数，审核结论、来源归属均由服务器确定。
type MarketChange struct {
	ID                                     int64 `json:",string"`
	SourceID                               int64 `json:",string"`
	Revision                               int64
	Source, RequestID, Reason              string
	Confirm, MemberOnly, Favorite, Quality bool
	MarketSpec
}

// marketAccess 同时检查社区总开关、业务开关及用户权限。
func marketAccess(tx *gorm.DB, uid int) (CommunityPolicy, error) {
	p, err := communityPolicy(tx)
	if err != nil || !p.Enabled || !p.Templates || uid <= 0 || !communityAllowed(tx, uid) {
		return p, ErrOperation
	}
	return p, nil
}

// marketReadable 屏蔽和下架即时作用于详情、收藏、榜单与已复制的项目。
func marketReadable(tx *gorm.DB, uid int, m marketTemplate) bool {
	if m.Status != "published" || !communityAllowed(tx, m.UserID) || communityBlocked(tx, uid, m.UserID) {
		return false
	}
	if m.MemberOnly && uid != m.UserID {
		member, err := memberAt(tx, uid, time.Now().Unix())
		if err != nil || member.ID == 0 {
			return false
		}
	}
	return true
}

// marketVisible 给作品关联等场景提供独立可见性检查，封面在输出时另行过滤。
func marketVisible(tx *gorm.DB, viewer int, id int64) bool {
	if _, err := marketAccess(tx, viewer); err != nil || id <= 0 {
		return false
	}
	var m marketTemplate
	return tx.Where("deleted=0").First(&m, id).Error == nil && marketReadable(tx, viewer, m)
}

// marketOwned 发布者只能关联本人可公开的模板。
func marketOwned(tx *gorm.DB, uid int, id int64) bool {
	var m marketTemplate
	return marketVisible(tx, uid, id) && tx.Select("user_id").First(&m, id).Error == nil && m.UserID == uid
}

// marketStats 公开数按当前发布状态，使用次数和转化用户按历史有效使用事实计算。
func marketStats(tx *gorm.DB) (published, uses, uniqueUsers int64, err error) {
	if err = activeCreators(tx.Model(&marketTemplate{}), "market_template_info.user_id").Where("status=? AND deleted=0", "published").Count(&published).Error; err != nil {
		return
	}
	if err = tx.Model(&marketUsage{}).Count(&uses).Error; err != nil {
		return
	}
	err = tx.Model(&marketUsage{}).Distinct("user_id").Count(&uniqueUsers).Error
	return
}

// MarketWrite 在运营事务中串行核验提交版本、发布开关和审核角色，用户不能直接发布特权模板。
func MarketWrite(ctx context.Context, actor *User, action string, in MarketChange, admin bool) (MarketCard, error) {
	var out MarketCard
	if admin != slices.Contains([]string{"approve", "reject", "hide", "restore", "access", "quality"}, action) {
		return out, ErrOperation
	}
	err := operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
		// 步骤1、验证实时身份与来源。管理端即使关闭市场也可以处理违规内容。
		uid := actor.Id
		policy, err := communityPolicy(tx)
		if err != nil {
			return err
		}
		if admin {
			if err := operationActor(tx, actor, 10); err != nil {
				return err
			}
			if !in.Confirm || strings.TrimSpace(in.Reason) == "" || len(in.Reason) > 500 || !codePattern.MatchString(in.RequestID) {
				return ErrOperation
			}
		} else if _, err := marketAccess(tx, uid); err != nil {
			return err
		}
		var m marketTemplate
		if in.ID > 0 {
			if err := tx.Where("deleted=0").First(&m, in.ID).Error; err != nil {
				return err
			}
			if action == "favorite" && !policy.Interactions {
				return ErrOperation
			}
			if action == "favorite" {
				if !marketReadable(tx, uid, m) {
					return ErrOperation
				}
				out = m.card()
				out.Nodes = nil
				out.Favorite = in.Favorite
				if !in.Favorite {
					return tx.Where("user_id=? AND market_template_id=?", uid, m.ID).Delete(&marketFavorite{}).Error
				}
				return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&marketFavorite{PointAudit: pointAudit(strconv.Itoa(uid)), UserID: uid, MarketTemplateID: m.ID}).Error
			}
			if m.Revision != in.Revision || !admin && m.UserID != uid {
				return ErrRevision
			}
		} else if action != "save" || in.ID != 0 || in.Revision != 0 {
			return ErrOperation
		}
		// 步骤2、审核和作者操作共享不可跳过的状态机。编辑只影响新版本。
		before := m.card()
		who := strconv.Itoa(uid)
		switch action {
		case "save":
			if !policy.Publishing || !in.Confirm || !slices.Contains([]string{"", "draft", "rejected", "withdrawn"}, m.Status) {
				return ErrOperation
			}
			source, err := marketSource(tx, uid, in.Source, in.SourceID)
			if err != nil {
				return err
			}
			key := fmt.Sprintf("%s/%d", in.Source, in.SourceID)
			if m.ID == 0 {
				m = marketTemplate{PointAudit: pointAudit(who), UserID: uid, SourceKey: key}
			} else if key != m.SourceKey {
				return ErrOperation
			}
			spec, err := sanitizeMarketSpec(tx, uid, in.MarketSpec, source)
			if err != nil {
				return err
			}
			m.Version++
			m.Spec.Data = spec
			m.Category = spec.Category
			m.Status = "draft"
			m.Approved, m.Quality = false, false
		case "submit":
			if !policy.Publishing || m.Status != "draft" || !in.Confirm || policy.PublishLimit <= 0 {
				return ErrOperation
			}
			var sent int64
			if err := tx.Model(&marketVersion{}).Where("create_by=? AND action=? AND create_time>=?", who, "submit", time.Now().Add(-time.Hour)).Count(&sent).Error; err != nil {
				return err
			}
			if sent >= int64(policy.PublishLimit) {
				return ErrCapacity
			}
			m.Status = "submitted"
			if policy.Review == "post" || slices.Contains(policy.Exempt, uid) {
				m.Status = "published"
			}
		case "withdraw":
			if !slices.Contains([]string{"submitted", "published"}, m.Status) {
				return ErrOperation
			}
			m.Status = "withdrawn"
		case "archive":
			if m.Status == "archived" {
				return ErrOperation
			}
			m.Status = "archived"
		case "approve", "reject":
			if m.Status != "submitted" && (m.Status != "published" || m.Approved) || uid == m.UserID {
				return ErrOperation
			}
			if action == "approve" {
				m.Status = "published"
				m.Approved = true
				m.MemberOnly = in.MemberOnly
			} else {
				m.Status = "rejected"
			}
		case "hide":
			if m.Status != "published" {
				return ErrOperation
			}
			m.Status = "hidden"
		case "restore":
			if m.Status != "hidden" || uid == m.UserID {
				return ErrOperation
			}
			m.Status = "published"
		case "quality", "access":
			if m.Status != "published" || !m.Approved || m.UserID == uid {
				return ErrOperation
			}
			if action == "access" {
				m.MemberOnly = in.MemberOnly
			} else {
				m.Quality = in.Quality
			}
		default:
			return ErrOperation
		}
		// 步骤3、发布、恢复时复查模型和作品封面。任何历史授权都不会提升当前权限。
		if slices.Contains([]string{"submit", "approve", "restore"}, action) {
			if !communityAllowed(tx, m.UserID) || !validMarketCover(tx, m.UserID, m.Spec.Data.CoverID) {
				return ErrOperation
			}
			if _, err := marketEstimate(tx, m.UserID, m.Spec.Data.Nodes); err != nil {
				return err
			}
		}
		m.Revision++
		m.UpdateBy = who
		if before.ID == 0 {
			err = tx.Create(&m).Error
		} else {
			err = tx.Save(&m).Error
		}
		if err != nil {
			return err
		}
		out = m.card()
		snapshot := marketVersion{PointAudit: pointAudit(who), MarketTemplateID: m.ID, Revision: m.Revision, Status: m.Status, Action: action, Detail: ConfigJSON[MarketCard]{Data: out}}
		if err := tx.Create(&snapshot).Error; err != nil {
			return err
		}
		if admin {
			if err := auditOperation(tx, actor, "market_"+action, fmt.Sprintf("template/%d", m.ID), in.Reason, in.RequestID, before, out); err != nil {
				return err
			}
		}
		// 步骤4、只有独立审核通过、运营明确评优才形成奖励事实，发布和修改不以客户端为准。
		if policy.Enabled && policy.Templates && policy.Rewards {
			if action == "approve" {
				return creatorFact(tx, c, m.UserID, "template_publish", m.ID, m.Spec.Data.Nodes[0].Model)
			}
			if action == "quality" && m.Quality && !before.Quality {
				return creatorFact(tx, c, m.UserID, "template_quality", m.ID, m.Spec.Data.Nodes[0].Model)
			}
		}
		return nil
	})
	return out, err
}
