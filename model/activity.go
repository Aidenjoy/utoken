package model

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrCheckInLimit       = errors.New("本次未签到，活动预算不足或已达参与上限")
	ErrCheckInUnavailable = errors.New("本次未签到，请检查今日签到状态、参与资格及同类活动的优先级和叠加规则")
	ErrOperation          = errors.New("操作无效、权限不足或规则条件不满足")
	ErrRevision           = errors.New("版本已变更，请刷新后核对")
	ErrBudget             = errors.New("预算不足或低于已有占用")
	Categories            = []string{"new", "login", "creation", "invite", "client", "benefit", "holiday", "model", "membership", "payment", "creator", "redeem", "canvas"}
	ActivityKinds         = []string{"welcome", "login", "checkin", "streak", "benefit", "targeted", "return", "first_image", "first_video", "image", "video", "creation", "model", "invitation", "voucher", "bulk", "creative_streak", "order", "first_order", "recharge", "first_recharge", "member_start", "member_renew", "member_return",
		"canvas_first", "workflow_first", "canvas_daily", "canvas_streak", "canvas_total", "canvas_model", "client_first", "client_streak", "client_invite",
		"work_first", "work_quality", "work_feature", "creator_total", "template_first", "template_quality", "template_use", "contest_join", "contest_win", "creator_growth"}
	codePattern = regexp.MustCompile("^[a-zA-Z0-9_-]{1,60}$")
)

// OperationSettings 保存运行策略，空分类白名单等于全部关闭。
type OperationSettings struct {
	Enabled, DefaultVisible                                           bool
	Categories                                                        []string
	Zone                                                              string
	Budget, DailyBudget, UserDaily, UserTotal                         int64
	SweepSeconds, BatchSize, RetrySeconds, Attempts, UserRate, IPRate int
	Blacklist                                                         []int
}

// ActivityRule 是唯一可执行的活动及任务配置，不接受脚本。
type ActivityRule struct {
	SegmentID                                                                              int64 `json:",string,omitempty"`
	PointScope                                                                             string
	MemberOnly                                                                             bool
	Threshold                                                                              int64
	RegisteredFrom, RegisteredUntil, ActiveFrom, ActiveUntil                               int64
	CreatedKind                                                                            string
	FriendPoints, InviteDaily, InviteTotal, CodeUses                                       int64
	BindDays                                                                               int
	Trigger, TaskCode, Tiers                                                               string
	Name, Category, Kind, Description, Cover, Instructions, Position, Zone                 string
	Priority                                                                               int
	Enabled, Visible, Stack, Repeat                                                        bool
	Start, End                                                                             int64
	Audience                                                                               string
	Users, Roles                                                                           []int
	Model, Source                                                                          string
	InactiveDays                                                                           int
	Task, TaskDescription, Period                                                          string
	Target                                                                                 int
	Amount                                                                                 int64
	Expiry, Mode                                                                           string
	Days, ClaimDays                                                                        int
	ExpireAt                                                                               int64
	Daily, Weekly, Monthly, Total, Participants, UserDaily, UserTotal, DailyBudget, Budget int64
}

// ConfigJSON 使用项目 JSON 包存储带类型的配置快照。
type ConfigJSON[T any] struct{ Data T }

// Value 将配置序列化为跨库 TEXT。
func (c ConfigJSON[T]) Value() (driver.Value, error) {
	b, e := common.Marshal(c.Data)
	return string(b), e
}

// Scan 从 SQL 驱动读取文本，解析失败禁止继续结算。
func (c *ConfigJSON[T]) Scan(v any) error {
	switch x := v.(type) {
	case string:
		return common.UnmarshalJsonStr(x, &c.Data)
	case []byte:
		return common.Unmarshal(x, &c.Data)
	}
	return ErrOperation
}

// OperationConfig 单例策略及历史用户边界，所有运营事务按此行排序。
type OperationConfig struct {
	PointAudit
	Scope        string `gorm:"size:24;uniqueIndex:uk_operation_config_scope"`
	Revision     int64
	HistoricalID int
	Opened       ConfigJSON[map[string]int64]  `gorm:"type:text" json:"-"`
	Settings     ConfigJSON[OperationSettings] `gorm:"type:text"`
	NextSweep    int64
}

// Activity 当前版本指针及持久化管理状态。
type Activity struct {
	Proposal ConfigJSON[*ActivityRule] `gorm:"type:text"`
	PointAudit
	Code     string `gorm:"size:64;uniqueIndex:uk_activity_info_code"`
	Revision int64
	Status   string                   `gorm:"size:16"`
	Rule     ConfigJSON[ActivityRule] `gorm:"type:text"`
}

// ActivityVersion 记录每次配置和管理状态变化。
type ActivityVersion struct {
	PointAudit
	ActivityID  int64                    `json:",string" gorm:"uniqueIndex:uk_activity_snapshot_activity_id_revision"`
	Revision    int64                    `gorm:"uniqueIndex:uk_activity_snapshot_activity_id_revision"`
	Status      string                   `gorm:"size:16"`
	Rule        ConfigJSON[ActivityRule] `gorm:"type:text"`
	EffectiveAt int64
}

// ActivityEvent 保存可信事实、发生时命中的规则及重试进度。
type ActivityEvent struct {
	BusinessID int `gorm:"index:idx_activity_event_record_business_id"`
	PointAudit
	EventKey      string `gorm:"size:160;uniqueIndex:uk_activity_event_record_event_key"`
	UserID        int    `gorm:"index:idx_activity_event_record_user_id"`
	Kind          string `gorm:"size:48;index:idx_activity_event_record_kind_occurred_at"`
	Source        string `gorm:"size:48"`
	Object, Model string `gorm:"size:160"`
	OccurredAt    int64  `gorm:"index:idx_activity_event_record_kind_occurred_at"`
	PreviousLogin int64
	LocalRole     int
	Snapshots     ConfigJSON[[]int64] `gorm:"type:text" json:"-"`
	Status        string              `gorm:"size:16;index:idx_activity_event_record_status_next_retry"`
	Attempts      int
	NextRetry     int64  `gorm:"index:idx_activity_event_record_status_next_retry"`
	Failure       string `gorm:"size:200"`
}

// Participation 每个事件每个活动最多推进一次，保留进度历史。
type Participation struct {
	PointAudit
	ActivityID       int64 `json:",string" gorm:"uniqueIndex:uk_activity_progress_record_activity_id_event_id;index:idx_activity_progress_record_activity_id_user_id"`
	EventID          int64 `json:",string" gorm:"uniqueIndex:uk_activity_progress_record_activity_id_event_id"`
	UserID           int   `gorm:"index:idx_activity_progress_record_activity_id_user_id"`
	Revision         int64
	Period, Day      string `gorm:"size:32"`
	Progress, Target int
	Status           string `gorm:"size:24"`
}

// Reward 保存不可替换的奖励资格，待处理与失败记录继续占用预算。
type Reward struct {
	PointAudit
	UserID                      int   `gorm:"index:idx_activity_reward_record_user_id"`
	ActivityID                  int64 `json:",string" gorm:"index:idx_activity_reward_record_activity_id"`
	ParticipationID             int64 `json:",string" gorm:"uniqueIndex:uk_activity_reward_record_participation_id"`
	Revision                    int64
	Amount, Deadline, ExpiresAt int64
	Day, GlobalDay, Week, Month string `gorm:"size:16"`
	Status                      string `gorm:"size:24;index:idx_activity_reward_record_status"`
	PointRecordID               int64  `json:",string"`
	Attempts                    int
	NextRetry                   int64
	Failure                     string `gorm:"size:200"`
}

// OperationRisk 记录频率与名单拒绝，IP 仅保存摘要。
type OperationRisk struct {
	PointAudit
	UserID int
	IPHash string `gorm:"size:64;index:idx_operation_risk_record_ip_hash"`
	Reason string `gorm:"size:64"`
}

// OperationSweep 保存每轮清算执行结果。
type OperationSweep struct {
	PointAudit
	Processed, Failed int
	Status            string `gorm:"size:16"`
}

// TableName 固定设置表。
func (OperationConfig) TableName() string { return "operation_config" }

// TableName 固定活动表。
func (Activity) TableName() string { return "activity_info" }

// TableName 固定快照表。
func (ActivityVersion) TableName() string { return "activity_snapshot" }

// TableName 固定事件表。
func (ActivityEvent) TableName() string { return "activity_event_record" }

// TableName 固定进度表。
func (Participation) TableName() string { return "activity_progress_record" }

// TableName 固定奖励表。
func (Reward) TableName() string { return "activity_reward_record" }

// TableName 固定风控表。
func (OperationRisk) TableName() string { return "operation_risk_record" }

// TableName 固定清算表。
func (OperationSweep) TableName() string { return "operation_sweep_log" }

// InitOperations 只初始化一次历史边界与默认关闭策略，重启不覆盖运营配置。
func InitOperations() error {
	if err := DB.AutoMigrate(&OperationConfig{}, &Activity{}, &ActivityVersion{}, &ActivityEvent{}, &Participation{}, &Reward{}, &OperationRisk{}, &OperationAudit{}, &OperationSweep{}, &Invitation{}, &Voucher{}, &Redemption{}, &BenefitTask{}); err != nil {
		return err
	}
	cfg := OperationConfig{PointAudit: pointAudit("system"), Scope: "global", Revision: 1}
	if err := DB.Unscoped().Model(&User{}).Select("COALESCE(MAX(id),0)").Scan(&cfg.HistoricalID).Error; err != nil {
		return err
	}
	cfg.Settings.Data = OperationSettings{Zone: "Asia/Shanghai", BatchSize: 50, RetrySeconds: 30, Attempts: 5, UserRate: 30, IPRate: 300}
	return DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&cfg).Error
}

// operationTx 第一次读之前获取配置锁，避免 MySQL 可重复读事务看到旧预算。
func operationTx(ctx context.Context, fn func(*gorm.DB, *OperationConfig) error) error {
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
			if err := tx.Model(&OperationConfig{}).Where("scope=?", "global").UpdateColumn("revision", gorm.Expr("revision")).Error; err != nil {
				return err
			}
		}
		var cfg OperationConfig
		if err := lockForUpdate(tx).Where("scope=?", "global").First(&cfg).Error; err != nil {
			return err
		}
		return fn(tx, &cfg)
	})
}

// Runtime 仅推导运行状态，展示标记不参与发奖判定。
func (a Activity) Runtime(s OperationSettings, now int64) string {
	r := a.Rule.Data
	if a.Status != "published" {
		return a.Status
	}
	if r.End != 0 && now >= r.End {
		return "ended"
	}
	if r.Category == "client" || !s.Enabled || !slices.Contains(s.Categories, r.Category) || !r.Enabled {
		return "closed"
	}
	if now < r.Start {
		return "scheduled"
	}
	return "running"
}

// validLimits 校验非负并限制在浏览器可精确表达的整数范围内。
func validLimits(values ...int64) bool {
	for _, v := range values {
		if v < 0 || v > 9007199254740991 {
			return false
		}
	}
	return true
}

// Validate 只允许有实际执行路径的规则，草稿同样不得保存无效配置。
func (r ActivityRule) Validate() error {
	if r.SegmentID < 0 || r.SegmentID != 0 && (r.Category == "client" || slices.Contains([]string{"invitation", "voucher", "bulk", "contest_win"}, r.Kind)) {
		return ErrOperation
	}
	if !validPointScope(r.PointScope) || strings.TrimSpace(r.Name) == "" || len(r.Name) > 180 || !slices.Contains(Categories, r.Category) || !slices.Contains(ActivityKinds, r.Kind) || r.Zone == "" {
		return ErrOperation
	}
	if err := r.validateGrowth(); err != nil {
		return err
	}
	if _, err := time.LoadLocation(r.Zone); err != nil {
		return ErrOperation
	}
	if !validLimits(r.Amount, r.Daily, r.Weekly, r.Monthly, r.Total, r.Participants, r.UserDaily, r.UserTotal, r.DailyBudget, r.Budget, r.Start, r.End, r.ExpireAt) || r.Amount == 0 || r.Budget < r.Amount || r.End != 0 && r.End <= r.Start || r.End > 253402300799 || r.Start > 253402300799 {
		return ErrOperation
	}
	if !slices.Contains([]string{"all", "new", "old", "users", "roles"}, r.Audience) || ((r.Audience == "users" || r.Kind == "targeted") && len(r.Users) == 0) || r.Audience == "roles" && len(r.Roles) == 0 {
		return ErrOperation
	}
	for _, role := range r.Roles {
		if !slices.Contains([]int{1, 5, 10, 100}, role) {
			return ErrOperation
		}
	}
	for _, id := range r.Users {
		if id <= 0 {
			return ErrOperation
		}
	}
	if (r.Kind == "return" || r.Kind == "member_return") && (r.InactiveDays <= 0 || r.InactiveDays > 36500) || r.Kind == "model" && strings.TrimSpace(r.Model) == "" {
		return ErrOperation
	}
	source := "director"
	switch r.Kind {
	case "work_first", "work_quality", "work_feature", "creator_total", "template_first", "template_quality", "template_use", "contest_join", "contest_win", "creator_growth":
		source = "creator"
		if r.Category != "creator" || r.UserTotal < r.Amount || (r.Kind == "contest_win" && (r.Mode != "auto" || r.Target != 1 || r.Model != "" || r.Audience != "all" || r.MemberOnly)) || ((r.Kind == "work_first" || r.Kind == "template_first") && (r.Target != 1 || r.Period != "once")) || r.Kind == "creator_total" && r.Period != "once" {
			return ErrOperation
		}
	case "canvas_first", "workflow_first", "canvas_daily", "canvas_streak", "canvas_total", "canvas_model":
		source = "canvas"
	case "client_first", "client_streak", "client_invite":
		source = "client"
	case "order", "first_order", "recharge", "first_recharge", "member_start", "member_renew":
		source = "commerce"
		category := "payment"
		if r.Kind == "member_start" || r.Kind == "member_renew" {
			category = "membership"
		}
		if r.Category != category || r.Target != 1 || r.UserTotal < r.Amount || !validLimits(r.Threshold) {
			return ErrOperation
		}
	case "login", "welcome", "return", "member_return":
		source = "session"
	case "checkin", "streak", "benefit", "targeted":
		source = "user"
	}
	if source != "commerce" && r.Threshold != 0 || r.Kind == "member_return" && (r.MemberOnly || r.Category != "membership") || r.Kind == "bulk" && r.MemberOnly {
		return ErrOperation
	}
	if source == "canvas" || source == "client" {
		if r.Category != source || r.UserTotal < r.Amount || (r.Kind == "canvas_model" && strings.TrimSpace(r.Model) == "") {
			return ErrOperation
		}
	} else if r.Category == "canvas" || r.Category == "client" {
		return ErrOperation
	}
	if r.Source != "" && r.Source != source || r.Model != "" && source != "creator" && source != "director" && r.Kind != "canvas_model" || r.Priority < 0 || r.Priority > 1000000 || len(r.Model) > 128 || len(r.Description)+len(r.Instructions)+len(r.Cover)+len(r.Task)+len(r.TaskDescription)+len(r.Position) > 8000 || len(r.Users) > 1000 {
		return ErrOperation
	}
	if (r.Kind == "login" || r.Kind == "checkin") && r.Period == "daily" && r.Target != 1 {
		return ErrOperation
	}
	if !slices.Contains([]string{"once", "daily", "weekly", "monthly", "continuous", "cumulative", "limited"}, r.Period) || r.Target < 1 || r.Target > 1000000 || r.Period == "limited" && r.End == 0 {
		return ErrOperation
	}
	if slices.Contains([]string{"streak", "creative_streak", "canvas_streak", "client_streak"}, r.Kind) != (r.Period == "continuous") || r.Period == "continuous" && r.Target < 2 {
		return ErrOperation
	}
	if slices.Contains([]string{"welcome", "first_image", "first_video", "canvas_first", "workflow_first", "canvas_model", "client_first"}, r.Kind) && (r.Target != 1 || r.Period != "once") {
		return ErrOperation
	}
	if !slices.Contains([]string{"auto", "manual", "review"}, r.Mode) || r.ClaimDays < 0 || r.ClaimDays > 36500 {
		return ErrOperation
	}
	switch r.Expiry {
	case "permanent", "today":
	case "days":
		if r.Days < 1 || r.Days > 36500 {
			return ErrOperation
		}
	case "date":
		if r.ExpireAt <= r.Start || r.ExpireAt > 253402300799 {
			return ErrOperation
		}
	default:
		return ErrOperation
	}
	return nil
}

// ActivityChange 只接收业务配置，拒绝客户端指定已发金额与管理状态。
type ActivityChange struct {
	ID                              int64 `json:",string"`
	Revision                        int64
	Code, Action, Reason, RequestID string
	Rule                            ActivityRule
}

// ChangeActivity 对管理操作使用版本比较，快照和审计随活动一起提交。
func ChangeActivity(ctx context.Context, actor *User, in ActivityChange) (Activity, error) {
	var a Activity
	err := operationTx(ctx, func(tx *gorm.DB, cfg *OperationConfig) error {
		if err := operationActor(tx, actor, 5); err != nil {
			return err
		}
		if strings.TrimSpace(in.Reason) == "" || len(in.Reason) > 500 || !codePattern.MatchString(in.RequestID) {
			return ErrOperation
		}
		if in.ID != 0 {
			if err := tx.First(&a, in.ID).Error; err != nil {
				return err
			}
			if a.Revision != in.Revision {
				return ErrRevision
			}
		}
		old := a
		if actor.Role == 5 && (a.ID != 0 && a.Status != "draft" && in.Action != "copy" && in.Action != "propose" || !slices.Contains([]string{"create", "copy", "edit", "submit", "propose"}, in.Action)) {
			return ErrOperation
		}
		switch in.Action {
		case "create", "copy":
			if !codePattern.MatchString(in.Code) || (in.Action == "create") != (in.ID == 0) {
				return ErrOperation
			}
			if in.Action == "copy" {
				in.Rule = a.Rule.Data
				in.Rule.Enabled = false
				in.Rule.Name += " (copy)"
			}
			a = Activity{PointAudit: pointAudit(strconv.Itoa(actor.Id)), Code: in.Code, Status: "draft"}
			a.Rule.Data = in.Rule
		case "propose":
			if a.Proposal.Data != nil || !slices.Contains([]string{"published", "paused"}, a.Status) || in.Rule.Kind != a.Rule.Data.Kind || in.Rule.Zone != a.Rule.Data.Zone {
				return ErrOperation
			}
			if err := in.Rule.Validate(); err != nil {
				return err
			}
			in.Rule.Enabled = a.Rule.Data.Enabled
			a.Proposal.Data = &in.Rule
		case "accept", "decline":
			if a.Proposal.Data == nil || !slices.Contains([]string{"published", "paused"}, a.Status) {
				return ErrOperation
			}
			if in.Action == "accept" {
				enabled := a.Rule.Data.Enabled
				a.Rule.Data = *a.Proposal.Data
				a.Rule.Data.Enabled = enabled
			}
			a.Proposal.Data = nil
		case "edit":
			if a.Proposal.Data != nil {
				return ErrOperation
			}
			if a.Status == "archived" || a.Status == "ended" || a.Status == "submitted" {
				return ErrOperation
			}
			if a.Status != "draft" && (a.Rule.Data.Kind != in.Rule.Kind || a.Rule.Data.Zone != in.Rule.Zone) {
				return ErrOperation
			}
			a.Rule.Data = in.Rule
		case "enable", "disable":
			a.Rule.Data.Enabled = in.Action == "enable"
		default:
			transitions := map[string]map[string]string{"submit": {"draft": "submitted"}, "reject": {"submitted": "draft"}, "publish": {"draft": "published", "submitted": "published"}, "pause": {"published": "paused"}, "resume": {"paused": "published"}, "end": {"published": "ended", "paused": "ended"}, "archive": {"draft": "archived", "ended": "archived"}}
			state := transitions[in.Action][a.Status]
			if state == "" {
				return ErrOperation
			}
			a.Status = state
		}
		// 设备授权只能证明用户登录，客户端活动只能保存草稿或归档。
		if a.Rule.Data.Category == "client" {
			if !slices.Contains([]string{"create", "edit", "copy", "archive"}, in.Action) {
				return ErrOperation
			}
			a.Rule.Data.Enabled, a.Rule.Data.Visible = false, false
		}
		if a.Rule.Data.Kind == "invitation" && a.Rule.Data.Trigger == "task" && (in.Action == "publish" || in.Action == "edit" || in.Action == "enable" || in.Action == "accept") {
			var target Activity
			if tx.Where("code=? AND status=?", a.Rule.Data.TaskCode, "published").First(&target).Error != nil || !slices.Contains([]string{"checkin", "streak", "creative_streak", "creation", "model", "image", "video", "first_image", "first_video"}, target.Rule.Data.Kind) {
				return ErrOperation
			}
		}
		if in.Action == "end" {
			a.Proposal.Data = nil
		}
		if a.ID == 0 || a.Status == "archived" && in.Action != "archive" || a.Status == "ended" && in.Action != "end" {
			return ErrOperation
		}
		if slices.Contains([]string{"create", "copy", "edit", "submit", "publish", "enable", "resume", "accept", "propose"}, in.Action) {
			id := a.Rule.Data.SegmentID
			if in.Action == "propose" {
				id = in.Rule.SegmentID
			}
			if id != 0 {
				var segment UserSegment
				// 禁止分群反查活动资格造成循环，参与条件不能因本次参与立即反转。
				if tx.Where("id=? AND status='published' AND deleted=0", id).First(&segment).Error != nil || !segment.activitySafe() {
					return ErrOperation
				}
			}
		}
		if err := a.Rule.Data.Validate(); err != nil {
			return err
		}
		if (in.Action == "publish" || in.Action == "enable" || in.Action == "resume" || in.Action == "accept" || in.Action == "edit") && a.Rule.Data.Expiry == "date" && a.Rule.Data.ExpireAt <= time.Now().Unix() {
			return ErrOperation
		}
		if in.Action == "edit" || in.Action == "accept" {
			var held int64
			if err := tx.Model(&Reward{}).Where("activity_id=? AND status NOT IN ?", a.ID, []string{"cancelled", "expired"}).Select("COALESCE(SUM(amount),0)").Scan(&held).Error; err != nil {
				return err
			}
			if held > a.Rule.Data.Budget {
				return ErrBudget
			}
		}
		a.Revision++
		a.UpdateBy = strconv.Itoa(actor.Id)
		if a.Revision == 1 {
			if err := tx.Create(&a).Error; err != nil {
				return err
			}
		} else if err := tx.Save(&a).Error; err != nil {
			return err
		}
		v := ActivityVersion{PointAudit: pointAudit(a.UpdateBy), ActivityID: a.ID, Revision: a.Revision, Status: a.Status, Rule: a.Rule, EffectiveAt: time.Now().UnixMilli()}
		if err := tx.Create(&v).Error; err != nil {
			return err
		}
		return auditOperation(tx, actor, in.Action, fmt.Sprint("activity/", a.ID), in.Reason, in.RequestID, old, a)
	})
	return a, err
}

// operationActor 写入前用本地用户重新检查权限，不依赖 Cookie 内的角色。
func operationActor(tx *gorm.DB, actor *User, minRole int) error {
	var current User
	if actor.Id <= 0 {
		return ErrOperation
	}
	if err := lockForUpdate(tx).Select("id", "role", "status").First(&current, actor.Id).Error; err != nil {
		return err
	}
	if current.Status != common.UserStatusEnabled || !slices.Contains([]int{5, 10, 100}, current.Role) || current.Role < minRole {
		return ErrOperation
	}
	actor.Role = current.Role
	return nil
}

// PolicyChange 描述运维设置、角色调整或黑名单变更。
type PolicyChange struct {
	Revision          int64
	Settings          OperationSettings
	UserID, Role      int
	Reason, RequestID string
}

// ChangePolicy 在同一事务中校验角色、预算、设置版本并审计配置或授权。
func ChangePolicy(ctx context.Context, actor *User, action string, in PolicyChange) error {
	return operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
		minRole := 100
		if action == "risk" {
			minRole = 10
		}
		if err := operationActor(tx, actor, minRole); err != nil {
			return err
		}
		if strings.TrimSpace(in.Reason) == "" || len(in.Reason) > 500 || !codePattern.MatchString(in.RequestID) {
			return ErrOperation
		}
		if action == "role" {
			if in.UserID <= 0 || !slices.Contains([]int{1, 5, 10}, in.Role) {
				return ErrOperation
			}
			var user User
			if err := lockForUpdate(tx).First(&user, in.UserID).Error; err != nil {
				return err
			}
			if user.Role == 100 {
				return ErrOperation
			}
			if err := auditOperation(tx, actor, "role", fmt.Sprint("user/", user.Id), in.Reason, in.RequestID, user.Role, in.Role); err != nil {
				return err
			}
			return tx.Model(&user).Update("role", in.Role).Error
		}
		if c.Revision != in.Revision {
			return ErrRevision
		}
		old := c.Settings.Data
		s := in.Settings
		if action == "risk" {
			s = old
			s.Blacklist = in.Settings.Blacklist
			s.UserRate = in.Settings.UserRate
			s.IPRate = in.Settings.IPRate
		} else if action != "settings" {
			return ErrOperation
		}
		if _, err := time.LoadLocation(s.Zone); err != nil || s.Zone == "" {
			return ErrOperation
		}
		if !validLimits(s.Budget, s.DailyBudget, s.UserTotal, s.UserDaily) || s.Enabled && s.Budget == 0 || s.SweepSeconds < 0 || s.SweepSeconds > 86400 || s.BatchSize < 1 || s.BatchSize > 500 || s.RetrySeconds < 1 || s.RetrySeconds > 86400 || s.Attempts < 1 || s.Attempts > 100 || s.UserRate <= 0 || s.IPRate <= 0 {
			return ErrOperation
		}
		for _, cat := range s.Categories {
			if !slices.Contains(Categories, cat) {
				return ErrOperation
			}
		}
		for _, id := range s.Blacklist {
			if id <= 0 {
				return ErrOperation
			}
		}
		var held int64
		if err := tx.Model(&Reward{}).Where("status NOT IN ?", []string{"cancelled", "expired"}).Select("COALESCE(SUM(amount),0)").Scan(&held).Error; err != nil {
			return err
		}
		if s.Budget < held {
			return ErrBudget
		}
		if c.Opened.Data == nil {
			c.Opened.Data = make(map[string]int64)
		}
		for _, category := range s.Categories {
			if s.Enabled && (!old.Enabled || !slices.Contains(old.Categories, category)) {
				c.Opened.Data[category] = time.Now().UnixMilli()
			}
		}
		c.Settings.Data = s
		c.Revision++
		c.UpdateBy = strconv.Itoa(actor.Id)
		if old.SweepSeconds != s.SweepSeconds {
			c.NextSweep = 0
		}
		if err := tx.Save(c).Error; err != nil {
			return err
		}
		return auditOperation(tx, actor, action, "global", in.Reason, in.RequestID, old, s)
	})
}
