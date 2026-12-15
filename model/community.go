package model

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CommunityPolicy 所有入口默认关闭，发布免审名单只允许超管设置。
type CommunityPolicy struct {
	Enabled, Publishing, Comments, Interactions, Templates, Contests, Boards, Rewards, Notifications, Recommendations bool
	Week, Month, Popular, Leaders                                                                                     bool
	Review                                                                                                            string
	PublishLimit, CommentLimit                                                                                        int
	Exempt                                                                                                            []int
	Categories, Tags                                                                                                  []string
}

// communitySettings 在首次启动时创建一个关闭的策略，不自动公开历史作品。
type communitySettings struct {
	PointAudit
	Scope    string `gorm:"size:16;uniqueIndex:uk_community_config_scope"`
	Revision int64
	Policy   ConfigJSON[CommunityPolicy] `gorm:"type:text"`
}

func (communitySettings) TableName() string { return "community_config" }

// CommunityWork 只保留作者主动提交的文案与生成结果标识，无私有项目列或外部地址。
type CommunityWork struct {
	PointAudit
	UserID                                           int    `gorm:"index:idx_community_work_info_user_id;uniqueIndex:uk_community_work_info_user_id_digest"`
	Digest                                           string `gorm:"size:64;uniqueIndex:uk_community_work_info_user_id_digest"`
	SourceID                                         int64
	Source, Kind, Origin                             string `gorm:"size:16"`
	ResultIndex                                      int
	Title                                            string               `gorm:"size:120"`
	Description, Prompt                              string               `gorm:"type:text"`
	Model                                            string               `gorm:"size:128"`
	Category                                         string               `gorm:"size:32"`
	Tags                                             ConfigJSON[[]string] `gorm:"type:text"`
	TemplateID, PublicationID, Revision, PublishedAt int64
	Status                                           string `gorm:"size:16;index:idx_community_work_info_status"`
	Reviewed                                         bool   `gorm:"column:is_reviewed"`
	Featured                                         bool   `gorm:"column:is_featured"`
	Recommended                                      bool   `gorm:"column:is_recommended"`
	Quality                                          bool   `gorm:"column:is_quality"`
	Reason                                           string `gorm:"size:500"`
}

func (CommunityWork) TableName() string { return "community_work_info" }

// communityMedia 作品图像、视频、封面分块保存，避免单个数据库包过大。
type communityMedia struct {
	PointAudit
	CommunityWorkID int64  `gorm:"uniqueIndex:uk_community_media_info_community_work_id_part"`
	Part            int    `gorm:"uniqueIndex:uk_community_media_info_community_work_id_part"`
	Mime            string `gorm:"size:32"`
	Data            []byte
}

func (communityMedia) TableName() string { return "community_media_info" }

// creatorProfile 与登录资料隔离，头像只保存用户主动公开的像素。
type creatorProfile struct {
	PointAudit
	UserID     int    `gorm:"uniqueIndex:uk_creator_profile_info_user_id"`
	Nickname   string `gorm:"size:40"`
	Bio        string `gorm:"size:300"`
	Honor      string `gorm:"size:60"`
	Restricted bool   `gorm:"column:is_restricted"`
	AvatarSize int64  `gorm:"->;-:migration" json:"-"`
	Avatar     []byte `json:"-"`
}

func (creatorProfile) TableName() string { return "creator_profile_info" }

// communityRelation 唯一自然键维持点赞、收藏、关注和屏蔽的当前状态。
type communityRelation struct {
	PointAudit
	UserID   int    `gorm:"uniqueIndex:uk_community_rel_user_id_kind_target_id"`
	Kind     string `gorm:"size:16;uniqueIndex:uk_community_rel_user_id_kind_target_id;index:idx_community_rel_kind_target_id"`
	TargetID int64  `gorm:"uniqueIndex:uk_community_rel_user_id_kind_target_id;index:idx_community_rel_kind_target_id"`
	OwnerID  int
	Active   bool `gorm:"column:is_active"`
}

func (communityRelation) TableName() string { return "community_rel" }

// communityComment 回复仅能关联当前作品下可见的父评论。
type communityComment struct {
	PointAudit
	UserID             int   `gorm:"index:idx_community_comment_info_user_id"`
	CommunityWorkID    int64 `gorm:"index:idx_community_comment_info_community_work_id"`
	ParentID, Revision int64
	Body               string `gorm:"type:text"`
	Status             string `gorm:"size:16"`
	Reviewed           bool   `gorm:"column:is_reviewed"`
	Reason             string `gorm:"size:500"`
}

func (communityComment) TableName() string { return "community_comment_info" }

// communityCase 举报与申诉均只保留对象标识，避免泄露已下架正文。
type communityCase struct {
	PointAudit
	UserID               int    `gorm:"index:idx_community_case_record_user_id"`
	Kind, Target, Status string `gorm:"size:16"`
	TargetID             int64
	Body                 string `gorm:"type:text"`
	Reason               string `gorm:"size:500"`
}

func (communityCase) TableName() string { return "community_case_record" }

// communityLog 状态流、用户幂等凭据与通知来源同事务写入，避免保存敏感文案。
type communityLog struct {
	PointAudit
	UserID      int    `gorm:"uniqueIndex:uk_community_log_user_id_request_id;index:idx_community_log_user_id_action"`
	RequestID   string `gorm:"size:60;uniqueIndex:uk_community_log_user_id_request_id"`
	Action      string `gorm:"size:32;index:idx_community_log_user_id_action"`
	ObjectID    int64
	Status      string `gorm:"size:24"`
	RecipientID int
	Fingerprint string `gorm:"size:64"`
}

func (communityLog) TableName() string { return "community_log" }

// InitCommunity 仅增量迁移独立表，不访问私人项目和模型服务。
func InitCommunity() error {
	if err := DB.AutoMigrate(&communitySettings{}, &creatorProfile{}, &CommunityWork{}, &communityMedia{}, &communityRelation{}, &communityComment{}, &communityCase{}, &communityLog{}); err != nil {
		return err
	}
	c := communitySettings{PointAudit: pointAudit("system"), Scope: "global", Revision: 1, Policy: ConfigJSON[CommunityPolicy]{Data: CommunityPolicy{Review: "pre", PublishLimit: 5, CommentLimit: 30, Categories: []string{}, Tags: []string{}, Exempt: []int{}}}}
	return DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&c).Error
}

// communityPolicy 从当前事务读取，开关失效时拒绝访问。
func communityPolicy(tx *gorm.DB) (CommunityPolicy, error) {
	var c communitySettings
	err := tx.Where("scope=?", "global").First(&c).Error
	return c.Policy.Data, err
}

// communityAllowed 同时验证账户与社区权限，适用于异步评奖等没有登录中间件的调用。
func communityAllowed(tx *gorm.DB, uid int) bool {
	var n int64
	return uid > 0 && activeCreators(tx.Model(&User{}), "users.id").Where("users.id=?", uid).Count(&n).Error == nil && n == 1
}

// activeCreators 限制查询主体，column 仅来自固定业务表名。
func activeCreators(q *gorm.DB, column string) *gorm.DB {
	return q.Where("EXISTS (SELECT 1 FROM users AS account WHERE account.id="+column+" AND account.status=? AND account.deleted_at IS NULL)", common.UserStatusEnabled).
		Where("NOT EXISTS (SELECT 1 FROM creator_profile_info AS restriction WHERE restriction.user_id="+column+" AND restriction.is_restricted=?)", true)
}

// withoutBlocks 双向屏蔽在分页和计数前生效，系统结算的 viewer=0 不代表匿名用户。
func withoutBlocks(q *gorm.DB, column string, viewer int) *gorm.DB {
	if viewer == 0 {
		return q
	}
	return q.Where("NOT EXISTS (SELECT 1 FROM community_rel AS blocked WHERE blocked.kind='block' AND blocked.is_active=? AND ((blocked.user_id=? AND blocked.target_id="+column+") OR (blocked.user_id="+column+" AND blocked.target_id=?)))", true, viewer, viewer)
}

func communityBlocked(tx *gorm.DB, a, b int) bool {
	if a == 0 || a == b {
		return false
	}
	var count int64
	return tx.Model(&communityRelation{}).Where("kind=? AND is_active=? AND ((user_id=? AND target_id=?) OR (user_id=? AND target_id=?))", "block", true, a, b, b, a).Count(&count).Error != nil || count != 0
}

// publishedWorks 普通读路径必须经过统一状态、用户权限及屏蔽过滤。
func publishedWorks(tx *gorm.DB, viewer int) *gorm.DB {
	const author = "community_work_info.user_id"
	return withoutBlocks(activeCreators(tx.Model(&CommunityWork{}), author), author, viewer).Where("community_work_info.status=?", "published")
}

func communityWork(tx *gorm.DB, viewer int, id int64) (CommunityWork, error) {
	var row CommunityWork
	p, err := communityPolicy(tx)
	if err != nil || !p.Enabled || id <= 0 || viewer != 0 && !communityAllowed(tx, viewer) {
		return row, ErrOperation
	}
	if err = publishedWorks(tx, viewer).First(&row, id).Error; err != nil {
		return CommunityWork{}, ErrOperation
	}
	return row, nil
}

var privateCommunityValue = regexp.MustCompile("(?i)(api[-_ ]?key|access[_-]?token|refresh[_-]?token|session(id)?[= :]|bearer[ ]|sk-[a-z0-9_-]{8,}|secret[ :=]|private key|data:|file:|javascript:|https?://|/users/|/home/|/var/|/tmp/|[a-z]:\\\\|[.][.]/|[a-z0-9_-]{60,})")

// communityText 拒绝富文本、常见凭证与私有地址；不从源订单拷贝提示词。
func communityText(s string, max int) bool {
	return reachText(s, max) && !privateCommunityValue.MatchString(s)
}

// CommunityChange 只接收发布意图，不信任用户自报的作者、审核状态、模型或结果地址。
type CommunityChange struct {
	ID                                                                    int64 `json:",string"`
	WorkID                                                                int64 `json:",string"`
	TemplateID                                                            int64 `json:",string"`
	ParentID                                                              int64 `json:",string"`
	SourceID                                                              int64 `json:",string"`
	Revision                                                              int64
	UserID, Index                                                         int
	PreviousRestricted                                                    *bool
	PreviousHonor                                                         *string
	Confirm, Active, RemoveAvatar, RemoveTemplate, Restricted             bool
	Title, Description, Category, Prompt, Source, Cover                   string
	Tags                                                                  []string
	Nickname, Bio, Avatar, Honor, Action, Reason, RequestID, Body, Target string
	Policy                                                                CommunityPolicy
}

// CommunityQuery 用户端筛选条件，身份取自认证上下文。
type CommunityQuery struct {
	Page     int    `form:"page"`
	User     int    `form:"user"`
	ID       int64  `form:"id"`
	Work     int64  `form:"work"`
	Contest  int64  `form:"contest"`
	Index    int    `form:"index"`
	Source   string `form:"source"`
	Mine     bool   `form:"mine"`
	Sort     string `form:"sort"`
	Status   string `form:"status"`
	Kind     string `form:"kind"`
	Q        string `form:"q"`
	Category string `form:"category"`
	Tag      string `form:"tag"`
}

// valid 只接受可执行的审核模式、时限与分类字典。
func (p CommunityPolicy) valid() bool {
	if !slices.Contains([]string{"pre", "post"}, p.Review) || p.PublishLimit < 1 || p.PublishLimit > 1000 || p.CommentLimit < 1 || p.CommentLimit > 1000 || len(p.Exempt) > 500 {
		return false
	}
	for _, uid := range p.Exempt {
		if uid <= 0 {
			return false
		}
	}
	for _, items := range [][]string{p.Categories, p.Tags} {
		if len(items) > 200 {
			return false
		}
		seen := map[string]bool{}
		for _, s := range items {
			if s == "" || s != strings.TrimSpace(s) || strings.ContainsAny(s, "%_\\\"") || !communityText(s, 32) || seen[s] {
				return false
			}
			seen[s] = true
		}
	}
	return true
}

// creatorRecord 仅持久化个人主动公开的资料，新用户默认使用本地编号。
func creatorRecord(tx *gorm.DB, uid int) (creatorProfile, error) {
	var row creatorProfile
	if uid <= 0 {
		return row, ErrOperation
	}
	if err := tx.Where("user_id=?", uid).Limit(1).Find(&row).Error; err != nil {
		return row, err
	}
	if row.ID == 0 {
		var n int64
		if tx.Model(&User{}).Where("id=?", uid).Count(&n).Error != nil || n != 1 {
			return row, ErrOperation
		}
		row = creatorProfile{PointAudit: pointAudit(strconv.Itoa(uid)), UserID: uid, Nickname: fmt.Sprintf("创作者 %d", uid)}
	}
	return row, nil
}

// communityRate 计入重复投稿和待审评论，按本地用户滚动一小时核算。
func communityRate(tx *gorm.DB, uid int, action string, limit int) error {
	var count int64
	if err := tx.Model(&communityLog{}).Where("user_id=? AND action=? AND create_time>=?", uid, action, time.Now().Add(-time.Hour)).Count(&count).Error; err != nil {
		return err
	}
	if count >= int64(limit) {
		return ErrOperation
	}
	return nil
}
