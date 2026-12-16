package model

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// UserSegment 已发布规则只可暂停、恢复或归档，避免已审批的投放更换受众。
type UserSegment struct {
	PointAudit
	Name        string `gorm:"size:160;not null"`
	Mode        string `gorm:"size:16;not null"`
	Status      string `gorm:"size:16;not null;index:idx_user_segment_info_status"`
	Revision    int64
	Rule        ConfigJSON[SegmentRule] `gorm:"type:text;not null"`
	FrozenAt    int64
	FrozenCount int
}

// TableName 固定分群主表。
func (UserSegment) TableName() string { return "user_segment_info" }

// SegmentVersion 每次状态迁移保留完整规则，实际固定名单仅在首次发布时生成一次。
type SegmentVersion struct {
	PointAudit
	UserSegmentID int64                   `json:",string" gorm:"uniqueIndex:uk_user_segment_snapshot_user_segment_id_revision"`
	Revision      int64                   `gorm:"uniqueIndex:uk_user_segment_snapshot_user_segment_id_revision"`
	Config        ConfigJSON[UserSegment] `gorm:"type:text;not null"`
}

// TableName 固定分群版本表。
func (SegmentVersion) TableName() string { return "user_segment_snapshot" }

// SegmentMember 只引用本地用户 ID，避免复制用户资料和财务信息。
type SegmentMember struct {
	PointAudit
	UserSegmentID int64 `json:",string" gorm:"uniqueIndex:uk_user_segment_rel_user_segment_id_user_id"`
	UserID        int   `gorm:"uniqueIndex:uk_user_segment_rel_user_segment_id_user_id"`
}

// TableName 固定静态名单关系表。
func (SegmentMember) TableName() string { return "user_segment_rel" }

// InitSegments 增量迁移，无默认发布记录。
func InitSegments() error {
	return DB.AutoMigrate(&UserSegment{}, &SegmentVersion{}, &SegmentMember{})
}

// SegmentCommand 状态、快照及发布范围由服务端决定。
type SegmentCommand struct {
	ID                int64 `json:",string"`
	Revision          int64
	Name, Mode        string
	Rule              SegmentRule
	RequestID, Reason string
	Confirm           bool
}

// SegmentView 对外仅公开运营配置，省略审计字段。名单提取结果由专门操作填充。
type SegmentView struct {
	ActivitySafe       bool
	ID                 int64 `json:",string"`
	Name, Mode, Status string
	Revision, FrozenAt int64
	FrozenCount        int
	Rule               *SegmentRule `json:",omitempty"`
	SegmentAudience
}

func (s UserSegment) activitySafe() bool {
	return s.Mode == "fixed" || s.Rule.Data.EligibleID == 0 && s.Rule.Data.Participated == nil
}

// view 投放下拉选项无需显式用户名单。
func (s UserSegment) view(summary bool) SegmentView {
	out := SegmentView{ActivitySafe: s.activitySafe(), ID: s.ID, Name: s.Name, Mode: s.Mode, Status: s.Status, Revision: s.Revision, FrozenAt: s.FrozenAt, FrozenCount: s.FrozenCount}
	if !summary {
		out.Rule = &s.Rule.Data
	}
	return out
}

// SegmentList 可复用的分群选项。
type SegmentList struct {
	Rows []SegmentView
}

// ListSegments 投放选项只需要名称与 ID，不返回条件和名单。
func ListSegments(ctx context.Context, published bool) (SegmentList, error) {
	out := SegmentList{Rows: []SegmentView{}}
	var rows []UserSegment
	q := DB.WithContext(ctx).Where("deleted=0").Order("id DESC")
	if published {
		q = q.Select("id", "name", "mode", "status", "revision").Where("status=?", "published")
	}
	err := q.Find(&rows).Error
	for _, s := range rows {
		out.Rows = append(out.Rows, s.view(published))
	}
	return out, err
}

// segmentExists 用于发布校验；零值是显式不限分群，失效 ID 不退化为全量。
func segmentExists(tx *gorm.DB, id int64) bool {
	if id == 0 {
		return true
	}
	var n int64
	return id > 0 && tx.Model(&UserSegment{}).Where("id=? AND status=? AND deleted=0", id, "published").Count(&n).Error == nil && n == 1
}

// segmentMatches 内容和消息共用实时鉴权。即使是固定名单，也不会向已停用、删除的用户投放。
func segmentMatches(tx *gorm.DB, id int64, uid int, now int64) (bool, error) {
	if id == 0 {
		return true, nil
	}
	if uid <= 0 || id < 0 {
		return false, nil
	}
	var s UserSegment
	if err := tx.Where("id=? AND status=? AND deleted=0", id, "published").Limit(1).Find(&s).Error; err != nil || s.ID == 0 {
		return false, err
	}
	out, err := s.audience(tx, uid, now, false)
	return out.Count == 1, err
}

// SegmentAudience 运营预览只返回数量，管理员申请用于活动的名单才返回用户编号。
type SegmentAudience struct {
	Count int64
	Users []int `json:",omitempty"`
}

// PreviewSegment 根据草稿条件实时测算，不写入任何业务表。
func PreviewSegment(ctx context.Context, in SegmentCommand) (SegmentAudience, error) {
	var out SegmentAudience
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := in.Rule.validate(tx); err != nil {
			return err
		}
		s := UserSegment{Mode: "dynamic"}
		s.Rule.Data = in.Rule
		var err error
		out, err = s.audience(tx, 0, time.Now().Unix(), false)
		return err
	})
	return out, err
}

// ChangeSegment 在运营事务中复核权限和版本，名单、快照与审计一起提交。
func ChangeSegment(ctx context.Context, actor *User, action string, in SegmentCommand) (SegmentView, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Reason = strings.TrimSpace(in.Reason)
	if !in.Confirm || !codePattern.MatchString(in.RequestID) || in.Reason == "" || len(in.Reason) > 500 || in.ID < 0 || (action == "create") != (in.ID == 0) {
		return SegmentView{}, ErrOperation
	}
	var result SegmentView
	err := operationTx(ctx, func(tx *gorm.DB, _ *OperationConfig) error {
		minRole := common.RoleAdminUser
		if slices.Contains([]string{"create", "edit", "submit"}, action) {
			minRole = common.RoleOperator
		}
		if err := operationActor(tx, actor, minRole); err != nil {
			return err
		}
		by := strconv.Itoa(actor.Id)
		var s UserSegment
		if in.ID != 0 {
			if err := tx.Where("deleted=0").First(&s, in.ID).Error; err != nil {
				return err
			}
		}
		if in.Revision != s.Revision {
			return ErrRevision
		}
		old := s
		now := time.Now().Unix()
		switch action {
		case "create", "edit":
			if in.ID != 0 && s.Status != "draft" || in.Name == "" || len(in.Name) > 160 || !slices.Contains([]string{"dynamic", "fixed"}, in.Mode) {
				return ErrOperation
			}
			if err := in.Rule.validate(tx); err != nil {
				return err
			}
			if s.ID == 0 {
				s.PointAudit = pointAudit(by)
			}
			s.Name, s.Mode, s.Status, s.Rule.Data = in.Name, in.Mode, "draft", in.Rule
		case "users":
			if s.Status != "published" {
				return ErrOperation
			}
			out, err := s.audience(tx, 0, now, true)
			if err != nil {
				return err
			}
			result = s.view(true)
			result.SegmentAudience = out
			// 审计记录提取版本与数量，避免在通用日志中复制名单。
			return auditOperation(tx, actor, "segment_users", fmt.Sprintf("segment/%d", s.ID), in.Reason, in.RequestID, s.Revision, out.Count)
		default:
			transitions := map[string]map[string]string{
				"submit": {"draft": "submitted"}, "reject": {"submitted": "draft"}, "publish": {"submitted": "published"},
				"pause": {"published": "paused"}, "resume": {"paused": "published"}, "archive": {"draft": "archived", "paused": "archived"},
			}
			next := transitions[action][s.Status]
			if next == "" {
				return ErrOperation
			}
			if action == "publish" {
				if err := s.Rule.Data.validate(tx); err != nil {
					return err
				}
				if s.Mode == "fixed" {
					out, err := s.audience(tx, 0, now, true)
					if err != nil {
						return err
					}
					if out.Count == 0 {
						return ErrOperation
					}
					members := make([]SegmentMember, 0, len(out.Users))
					for _, uid := range out.Users {
						members = append(members, SegmentMember{PointAudit: pointAudit(by), UserSegmentID: s.ID, UserID: uid})
					}
					if err := tx.CreateInBatches(&members, 100).Error; err != nil {
						return err
					}
					s.FrozenAt, s.FrozenCount = now, len(members)
				}
			}
			s.Status = next
		}
		s.Revision++
		s.UpdateBy = by
		if s.Revision == 1 {
			if err := tx.Create(&s).Error; err != nil {
				return err
			}
		} else if err := tx.Save(&s).Error; err != nil {
			return err
		}
		version := SegmentVersion{PointAudit: pointAudit(by), UserSegmentID: s.ID, Revision: s.Revision}
		version.Config.Data = s
		if err := tx.Create(&version).Error; err != nil {
			return err
		}
		result = s.view(false)
		return auditOperation(tx, actor, "segment_"+action, fmt.Sprintf("segment/%d", s.ID), in.Reason, in.RequestID, old, s)
	})
	return result, err
}
