package model

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ReachPolicy 服务类公告与推广公告分别控制，窗口只作用于新的点击。
type ReachPolicy struct {
	Enabled, Banner, Popup, Notice, Service, Campaign, Analytics bool
	WindowHours                                                  int
}

// ReachBlock 是受限的专题组件，不执行任意标记或脚本。
type ReachBlock struct{ Kind, Title, Body, Image, Button, Target string }

// ReachSpec 在四类投放间复用有效期、位置、分群和活动关联。
type ReachSpec struct {
	Title, Subtitle, Image, MobileImage, Body, Button, Target    string
	Page, Position, Category, Trigger, Importance, Theme, Layout string
	SegmentID                                                    int64 `json:",string"`
	ActivityID                                                   int64 `json:",string"`
	Start, End                                                   int64
	Priority, Sort, Daily, Total, Interval                       int
	Enabled, Pinned, Repeat, Exclusive                           bool
	Blocks                                                       []ReachBlock
}

type reachConfig struct {
	PointAudit
	Scope    string `gorm:"size:16;uniqueIndex:uk_reach_config_scope"`
	Revision int64
	Policy   ConfigJSON[ReachPolicy] `gorm:"type:text"`
}

func (reachConfig) TableName() string { return "reach_config" }

type reachContent struct {
	PointAudit
	Slug     string `gorm:"size:60;uniqueIndex:uk_reach_content_info_slug"`
	Kind     string `gorm:"size:16"`
	Status   string `gorm:"size:16;index:idx_reach_content_info_status"`
	Revision int64
	Spec     ConfigJSON[ReachSpec] `gorm:"type:text"`
}

func (reachContent) TableName() string { return "reach_content_info" }

type reachSnapshot struct {
	PointAudit
	ContentID int64                  `gorm:"uniqueIndex:uk_reach_content_snapshot_content_id_revision"`
	Revision  int64                  `gorm:"uniqueIndex:uk_reach_content_snapshot_content_id_revision"`
	Status    string                 `gorm:"size:16"`
	Entry     ConfigJSON[ReachEntry] `gorm:"type:text"`
}

func (reachSnapshot) TableName() string { return "reach_content_snapshot" }

// ReachEntry 不返回操作者、名单和内部审计字段。
type ReachEntry struct {
	ID                 int64 `json:",string"`
	Slug, Kind, Status string
	Revision           int64
	Spec               ReachSpec
	Read, Analytics    bool
	Ticket             string   `json:",omitempty"`
	Benefit            *Benefit `json:",omitempty"`
}

func (c reachContent) entry() ReachEntry {
	return ReachEntry{ID: c.ID, Slug: c.Slug, Kind: c.Kind, Status: c.Status, Revision: c.Revision, Spec: c.Spec.Data}
}

// ReachChange 携带操作所依据的版本、确认和审计信息。
type ReachChange struct {
	ReachEntry
	Policy                   ReachPolicy
	RequestID, Reason, Image string
	Confirm                  bool
}

// ReachList 同时返回独立投放策略与管理列表。
type ReachList struct {
	Revision int64
	Policy   ReachPolicy
	Rows     []ReachEntry
}

// InitReach 只在首次初始化时创建关闭的策略，升级不得覆盖已审批设置。
func InitReach() error {
	if err := DB.AutoMigrate(&reachConfig{}, &reachContent{}, &reachSnapshot{}, &reachImage{}, &reachEvent{}); err != nil {
		return err
	}
	cfg := reachConfig{PointAudit: pointAudit("system"), Scope: "global", Revision: 1, Policy: ConfigJSON[ReachPolicy]{Data: ReachPolicy{WindowHours: 24}}}
	return DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&cfg).Error
}

// ReachAdmin 返回管理视图，不签发用户曝光票据。
func ReachAdmin(ctx context.Context) (ReachList, error) {
	db := DB.WithContext(ctx)
	var cfg reachConfig
	var list ReachList
	if err := db.First(&cfg).Error; err != nil {
		return list, err
	}
	list = ReachList{Revision: cfg.Revision, Policy: cfg.Policy.Data, Rows: []ReachEntry{}}
	var rows []reachContent
	if err := db.Order("id DESC").Find(&rows).Error; err != nil {
		return list, err
	}
	for _, r := range rows {
		list.Rows = append(list.Rows, r.entry())
	}
	return list, nil
}

var reachSlug = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,59}$")
var reachColor = regexp.MustCompile("^#[0-9a-fA-F]{6}$")
var reachPath = regexp.MustCompile("^/(community|templates|contests|canvas|messages|profile|rewards|campaign/[a-z0-9][a-z0-9-]{0,59}|director(/(assets|settings|(drama|ecommerce|ad|daily)(/[0-9]+(/episode/[0-9]+)?)?))?|try-on/(model-studio|free|multi|duo)|viral-hero/(hero-design|hero-set|detail-page|detail-images)|viral-design/(fashion|merchandise|food|packaging))$")
var communityLink = regexp.MustCompile(`^/(community\?(work=w|creator=|contest=c)|templates\?(template=t|creator=)|contests\?contest=c)[1-9][0-9]{0,18}$`)
var reachPages = []string{"home", "canvas", "director", "tryon", "hero", "design", "rewards", "member"}

// validReachTarget 仅放行内部已知路径，拒绝编码绕过、协议相对地址与嵌套跳转。
func validReachTarget(raw string) bool {
	if len(raw) > 200 || strings.ContainsAny(raw, "%#\\") {
		return false
	}
	path, query, has := strings.Cut(raw, "?")
	if !reachPath.MatchString(path) {
		return false
	}
	if !has {
		return true
	}
	if communityLink.MatchString(raw) {
		return true
	}
	if path != "/rewards" {
		return false
	}
	params, err := url.ParseQuery(query)
	return err == nil && query == "tab="+params.Get("tab") && slices.Contains([]string{"history", "ledger", "orders", "membership", "payments", "recharge"}, params.Get("tab"))
}

func reachText(s string, n int) bool {
	return utf8.RuneCountInString(s) <= n && !strings.ContainsAny(s, "<>\x00\r") && utf8.ValidString(s)
}

func (s ReachSpec) images() []string {
	out := []string{s.Image, s.MobileImage}
	for _, b := range s.Blocks {
		out = append(out, b.Image)
	}
	return out
}

// validateReach 保存时校验输入和图片归属，发布之前再次核实关联对象。
func validateReach(tx *gorm.DB, e ReachEntry, release bool) error {
	s := e.Spec
	if !reachSlug.MatchString(e.Slug) || strings.TrimSpace(s.Title) == "" || !reachText(s.Title, 120) || !reachText(s.Subtitle, 240) || !reachText(s.Body, 6000) || !reachText(s.Button, 60) || s.Target != "" && !validReachTarget(s.Target) {
		return ErrOperation
	}
	if s.Start < 0 || s.End < 0 || s.Start > 253402300799 || s.End > 253402300799 || s.End != 0 && s.End <= s.Start || s.SegmentID < 0 || s.ActivityID < 0 || s.Priority < -1000000 || s.Priority > 1000000 || s.Sort < -1000000 || s.Sort > 1000000 {
		return ErrOperation
	}
	if s.Page != "all" && !slices.Contains(reachPages, s.Page) && !(e.Kind == "campaign" && (s.Page == "campaign" || s.Page == "")) || !slices.Contains([]string{"top", "bottom", ""}, s.Position) {
		return ErrOperation
	}
	if s.Theme != "" && !reachColor.MatchString(s.Theme) || !slices.Contains([]string{"", "wide", "compact"}, s.Layout) {
		return ErrOperation
	}
	for _, v := range []string{s.Trigger, s.Category, s.Importance} {
		if v != "" && !codePattern.MatchString(v) {
			return ErrOperation
		}
	}
	switch e.Kind {
	case "banner":
	case "notice":
		if !slices.Contains([]string{"maintenance", "update", "activity", "model", "incident"}, s.Category) || !slices.Contains([]string{"normal", "important", "urgent"}, s.Importance) {
			return ErrOperation
		}
	case "popup":
		if !slices.Contains([]string{"welcome", "newcomer", "holiday", "bonus", "model", "member", "return"}, s.Category) || !slices.Contains([]string{"enter", "idle", "scroll"}, s.Trigger) || s.Daily < 1 || s.Daily > 100 || s.Total < 1 || s.Total > 100000 || s.Interval < 60 || s.Interval > 31536000 {
			return ErrOperation
		}
	case "campaign":
		if release && (s.ActivityID == 0 || len(s.Blocks) == 0) {
			return ErrOperation
		}
	default:
		return ErrOperation
	}
	if len(s.Blocks) > 30 || e.Kind != "campaign" && len(s.Blocks) != 0 {
		return ErrOperation
	}
	for _, b := range s.Blocks {
		if !slices.Contains([]string{"hero", "intro", "countdown", "rules", "checkin", "tasks", "reward", "claim", "redeem", "invite", "model", "member", "faq", "link"}, b.Kind) || !reachText(b.Title, 120) || !reachText(b.Body, 6000) || !reachText(b.Button, 60) || b.Target != "" && !validReachTarget(b.Target) || release && b.Kind == "link" && b.Target == "" {
			return ErrOperation
		}
	}
	raw, err := common.Marshal(s)
	if err != nil || len(raw) > 48000 {
		return ErrOperation
	}
	for _, p := range s.images() {
		if p == "" {
			continue
		}
		key := strings.TrimPrefix(p, reachImagePrefix)
		var count int64
		if key == p || !reachHash.MatchString(key) || tx.Model(&reachImage{}).Where("digest=?", key).Count(&count).Error != nil || count != 1 {
			return ErrOperation
		}
	}
	if release && s.SegmentID != 0 && !segmentExists(tx, s.SegmentID) {
		return ErrOperation
	}
	if s.ActivityID != 0 {
		var a Activity
		if tx.First(&a, s.ActivityID).Error != nil {
			return ErrOperation
		}
	}
	return nil
}

// SaveReach 所有上下架动作按操作台锁顺序执行，快照与审计同事务提交。
func SaveReach(ctx context.Context, actor *User, action string, in ReachChange) (any, error) {
	if !in.Confirm || strings.TrimSpace(in.Reason) == "" || !reachText(in.Reason, 500) || !codePattern.MatchString(in.RequestID) {
		return nil, ErrOperation
	}
	var result any
	err := operationTx(ctx, func(tx *gorm.DB, _ *OperationConfig) error {
		role := 10
		if slices.Contains([]string{"create", "edit", "copy", "submit"}, action) {
			role = 5
		}
		if action == "policy" {
			role = 100
		}
		if err := operationActor(tx, actor, role); err != nil {
			return err
		}
		who := strconv.Itoa(actor.Id)
		if action == "policy" {
			var cfg reachConfig
			if err := lockForUpdate(tx).First(&cfg).Error; err != nil {
				return err
			}
			if in.Revision != cfg.Revision {
				return ErrRevision
			}
			if in.Policy.WindowHours < 1 || in.Policy.WindowHours > 720 {
				return ErrOperation
			}
			old := cfg
			cfg.Revision++
			cfg.UpdateBy = who
			cfg.Policy.Data = in.Policy
			if err := tx.Save(&cfg).Error; err != nil {
				return err
			}
			result = true
			return auditOperation(tx, actor, "content_policy", "content/policy", in.Reason, in.RequestID, old, cfg)
		}
		var c reachContent
		var before ReachEntry
		if action != "create" {
			if in.ID <= 0 || lockForUpdate(tx).First(&c, in.ID).Error != nil {
				return ErrOperation
			}
			if in.Revision != c.Revision {
				return ErrRevision
			}
			before = c.entry()
		}
		switch action {
		case "create", "copy":
			if action == "create" {
				if in.ID != 0 {
					return ErrOperation
				}
				c.Kind = in.Kind
				c.Spec.Data = in.Spec
			} else {
				c.Spec.Data.Enabled = false
			}
			c.PointAudit = pointAudit(who)
			c.Status = "draft"
			c.Slug = in.Slug
			c.Revision = 0
		case "edit":
			if c.Status != "draft" && c.Status != "paused" {
				return ErrOperation
			}
			c.Slug = in.Slug
			c.Spec.Data = in.Spec
			c.Status = "draft"
		case "submit":
			if c.Status != "draft" {
				return ErrOperation
			}
			c.Status = "pending"
		case "publish", "reject":
			if c.Status != "pending" {
				return ErrOperation
			}
			c.Status = "published"
			if action == "reject" {
				c.Status = "draft"
			}
		case "pause":
			if c.Status != "published" {
				return ErrOperation
			}
			c.Status = "paused"
		case "resume":
			if c.Status != "paused" {
				return ErrOperation
			}
			c.Status = "published"
		case "archive":
			if c.Status == "archived" {
				return ErrOperation
			}
			c.Status = "archived"
		default:
			return ErrOperation
		}
		c.Revision++
		c.UpdateBy = who
		entry := c.entry()
		if action != "archive" && action != "pause" && action != "reject" {
			if err := validateReach(tx, entry, c.Status == "published" || c.Status == "pending"); err != nil {
				return err
			}
		}
		if c.Revision == 1 {
			if err := tx.Create(&c).Error; err != nil {
				return err
			}
		} else if err := tx.Save(&c).Error; err != nil {
			return err
		}
		snap := reachSnapshot{PointAudit: pointAudit(who), ContentID: c.ID, Revision: c.Revision, Status: c.Status, Entry: ConfigJSON[ReachEntry]{Data: entry}}
		if err := tx.Create(&snap).Error; err != nil {
			return err
		}
		result = entry
		return auditOperation(tx, actor, "content_"+action, fmt.Sprintf("content/%d", c.ID), in.Reason, in.RequestID, before, entry)
	})
	return result, err
}
