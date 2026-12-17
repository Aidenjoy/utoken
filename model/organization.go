package model

import (
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"

	"gorm.io/gorm"
)

// 企业（组织）状态
const (
	OrgStatusEnabled  = 1
	OrgStatusDisabled = 2
)

// 企业成员角色。
// 企业管理员不是系统角色（common.RoleXxx）：其权限仅在本企业范围内生效，
// 与系统管理员完全分离，系统管理员可代管所有企业。
const (
	OrgRoleAdmin  = "admin"
	OrgRoleMember = "member"
)

// 企业成员状态
const (
	OrgMemberStatusEnabled  = 1
	OrgMemberStatusDisabled = 2
)

// 企业响应缓存 TTL（秒）的默认值与上限
const (
	OrgCacheTTLDefault = 300
	OrgCacheTTLMax     = 86400
)

// DefaultUserGroup 是用户脱离企业后回落的系统默认分组，
// 与 User.Group 的 gorm 默认值保持一致。
const DefaultUserGroup = "default"

// orgMemberListLimit 是一次性拉取企业全部成员的上限，
// 供用量报表回填成员角色与子额度使用（成员列表接口本身走分页，不受此限）。
const orgMemberListLimit = 1000

var (
	ErrOrgNotFound               = errors.New("organization not found")
	ErrOrgDisabled               = errors.New("organization is disabled")
	ErrOrgNameTaken              = errors.New("organization name already exists")
	ErrOrgMemberNotFound         = errors.New("organization member not found")
	ErrOrgMemberDisabled         = errors.New("organization member is disabled")
	ErrOrgUserAlreadyInOrg       = errors.New("user already belongs to an organization")
	ErrOrgUserNotFound           = errors.New("organization owner user not found")
	ErrOrgQuotaInsufficient      = errors.New("organization quota insufficient")
	ErrOrgMemberQuotaExceeded    = errors.New("organization member quota limit exceeded")
	ErrOrgMemberQuotaExceedsPool = errors.New("member sub-quota commitments exceed organization pool balance")
	ErrOrgPoolBelowCommitments   = errors.New("organization pool balance below member sub-quota commitments")
	ErrOrgNotEmpty               = errors.New("organization still has members")
	ErrOrgNotifyTargetInvalid    = errors.New("invalid organization notify target")
	// ErrOrgMemberAgentBound 企业成员的代理商归属随企业，代理商不得单独邀请/改绑企业内用户。
	ErrOrgMemberAgentBound = errors.New("user belongs to an organization, agent binding follows the organization")
	// ErrOrgMemberIsAgent 代理商本人（agents.user_id 命中）不得加入企业，管理员身份更不行。
	// 企业折扣保存时整表覆盖全部成员的 users.model_discounts，而计费只认这一个字段：
	// 代理商一旦进了企业，自己的定价就会被企业折扣冲掉，两套折扣体系互相污染。
	ErrOrgMemberIsAgent = errors.New("an agent cannot be an organization member")
	// ErrOrgAgentSelfBind 企业不得绑定到其成员本人名下的代理商。SetOrganizationAgent 会把
	// 全部成员的 users.agent_id 刷成该代理商，绑到自己人头上会让代理商成为自己的成员，
	// 出现在自己的成员列表里并能给自己设折扣。
	ErrOrgAgentSelfBind = errors.New("organization cannot be bound to an agent who is its own member")
)

// Organization 企业（组织）。
// 企业持有统一额度池，成员消费从池中扣减并受成员子额度约束；
// Group 绑定用户分组决定计费倍率，成员加入企业时同步继承该分组。
// 布尔字段的默认值不写 gorm default:true（三库兼容），由 normalize 归一化。
type Organization struct {
	Id          int    `json:"id"`
	Name        string `json:"name" gorm:"uniqueIndex;size:128;not null"`
	DisplayName string `json:"display_name" gorm:"size:128"`
	Group       string `json:"group" gorm:"size:64"`
	Status      int    `json:"status" gorm:"type:int;default:1"`
	OwnerUserId int    `json:"owner_user_id" gorm:"type:int;index;default:0"`

	Quota     int64 `json:"quota" gorm:"type:bigint;default:0"`      // 企业额度池余额
	UsedQuota int64 `json:"used_quota" gorm:"type:bigint;default:0"` // 企业额度池累计消耗

	WarningThreshold int64  `json:"warning_threshold" gorm:"type:bigint;default:0"` // 企业级额度预警阈值（micro），0=关闭
	NotifyType       string `json:"notify_type" gorm:"size:32"`                     // 复用 dto.NotifyType*，空=未配置通知渠道
	NotifyTarget     string `json:"notify_target" gorm:"size:512"`                  // email 渠道为分号分隔邮箱列表，webhook 渠道为目标 URL
	DailyUsageAlert  int64  `json:"daily_usage_alert" gorm:"type:bigint;default:0"` // 日用量告警阈值（micro），0=关闭
	LastAlertAt      int64  `json:"last_alert_at" gorm:"bigint;default:0"`
	LastDailyAlertAt int64  `json:"last_daily_alert_at" gorm:"bigint;default:0"`

	CacheEnabled        bool `json:"cache_enabled" gorm:"type:bool"` // 企业级响应缓存开关
	CacheTTL            int  `json:"cache_ttl" gorm:"type:int;default:300"`
	AllowWalletFallback bool `json:"allow_wallet_fallback" gorm:"type:bool"` // 企业池不足时是否回落成员个人钱包
	HidePoolQuota       bool `json:"hide_pool_quota" gorm:"type:bool"`       // 对成员隐藏企业池余额
	// AgentId 是企业的代理商归属（agents 表主键），0=直销企业（超管开通）。
	// 绑定/解绑走 SetOrganizationAgent：成员 users.agent_id 随企业整体同步。
	AgentId int `json:"agent_id" gorm:"type:int;index;default:0"`
	// ModelDiscounts 企业级按模型折扣的落库文本（格式同 users.model_discounts），
	// 保存时整表覆盖全部成员个人折扣，新成员加入时继承；空串=未设置（原价）。
	ModelDiscounts string `json:"-" gorm:"type:text;column:model_discounts"`
	// DisablePersonalWallet 禁用成员个人账户：充值/兑换/订阅拦截、计费强制仅池。
	// 企业管理员的在线充值不受拦截且直入企业池（见 OrgWalletPolicy）。
	DisablePersonalWallet bool    `json:"disable_personal_wallet" gorm:"type:bool"`
	TokenRate             float64 `json:"token_rate" gorm:"default:0;column:token_rate"`               // 企业 token 消耗费率（=渠道采购折扣/客户期望折扣），0=未设置；保存时覆盖全部成员个人费率
	ExpectedDiscount      float64 `json:"expected_discount" gorm:"default:0;column:expected_discount"` // 客户期望折扣（费率分母），保存时覆盖全部成员
	PurchaseDiscount      float64 `json:"purchase_discount" gorm:"default:0;column:purchase_discount"` // 渠道采购折扣（费率分子），保存时覆盖全部成员

	CreatedAt int64 `json:"created_at" gorm:"autoCreateTime;column:created_at"`
	UpdatedAt int64 `json:"updated_at" gorm:"autoUpdateTime;column:updated_at"`

	// 列表/详情返回时回填，不落库
	AgentUsername    string             `json:"agent_username" gorm:"-"`  // 归属代理商的用户名，直销为空
	ModelDiscountMap map[string]float64 `json:"model_discounts" gorm:"-"` // 企业折扣的对象视图，永不为 nil
}

// syncResponseFields 把落库文本同步到 JSON 响应视图字段。凡是写出 Organization 之前都要调一次。
func (o *Organization) syncResponseFields() {
	o.ModelDiscountMap = FilterDiscountsToOnlineModels(common.ParseModelDiscounts(o.ModelDiscounts))
}

// StripInternalRateFields 隐藏企业内部费率建模三件套：token_rate（=期望折扣/采购折扣）、
// expected_discount（客户期望折扣）、purchase_discount（渠道采购成本折扣）。这三者由系统
// 管理员设置，反映运营商上游采购成本与费率口径；企业管理员与代理商均无权查看，否则可经
// 企业设置页或代理商企业列表 F12 反推成本与毛利。企业/代理商查看折扣一律走 model_discounts
// （售价侧，由 syncResponseFields 回填，不受此方法影响）。超管详情与列表
// （AdminGetOrganization / AdminGetAllOrganizations）不调用此方法，保留全部字段用于对账。
func (o *Organization) StripInternalRateFields() {
	o.TokenRate = 0
	o.ExpectedDiscount = 0
	o.PurchaseDiscount = 0
}

func (Organization) TableName() string {
	return "organizations"
}

// ParseOrgNotifyEmails 把 email 渠道的通知目标按分号拆成收件邮箱列表，
// 跳过空白项；邮箱格式校验由 ValidateOrgNotify 负责。
func ParseOrgNotifyEmails(target string) []string {
	parts := strings.Split(target, ";")
	emails := make([]string, 0, len(parts))
	for _, part := range parts {
		if addr := strings.TrimSpace(part); addr != "" {
			emails = append(emails, addr)
		}
	}
	return emails
}

// ValidateOrgNotify 成对校验通知渠道与通知目标：空渠道表示未配置（目标由调用方清空）；
// email 渠道目标为分号分隔的邮箱列表且至少一个；webhook 渠道目标为单个 http(s) URL。
// 校验不通过返回 ErrOrgNotifyTargetInvalid。
func ValidateOrgNotify(notifyType string, notifyTarget string) error {
	switch notifyType {
	case dto.NotifyTypeEmail:
		emails := ParseOrgNotifyEmails(notifyTarget)
		if len(emails) == 0 {
			return ErrOrgNotifyTargetInvalid
		}
		for _, addr := range emails {
			if common.Validate.Var(addr, "email") != nil {
				return ErrOrgNotifyTargetInvalid
			}
		}
	case dto.NotifyTypeWebhook:
		u, err := url.Parse(strings.TrimSpace(notifyTarget))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return ErrOrgNotifyTargetInvalid
		}
	}
	return nil
}

// OrgMember 企业成员。QuotaLimit 为成员子额度（0=不限），消费时累加 QuotaUsed。
type OrgMember struct {
	Id         int    `json:"id"`
	OrgId      int    `json:"org_id" gorm:"type:int;uniqueIndex:idx_org_user,priority:1;index"`
	UserId     int    `json:"user_id" gorm:"type:int;uniqueIndex:idx_org_user,priority:2;index"`
	OrgRole    string `json:"org_role" gorm:"size:16"`
	QuotaLimit int64  `json:"quota_limit" gorm:"type:bigint;default:0"`
	QuotaUsed  int64  `json:"quota_used" gorm:"type:bigint;default:0"`
	Status     int    `json:"status" gorm:"type:int;default:1"`
	// SubUser 标记成员账号由企业内新建（子账号），永远无个人钱包权限；
	// 既有用户拉入企业的成员为 false。存量数据无法回溯，一律按 false（既有用户）处理。
	SubUser  bool  `json:"sub_user" gorm:"type:bool"`
	JoinedAt int64 `json:"joined_at" gorm:"bigint;default:0"`
}

func (OrgMember) TableName() string {
	return "org_members"
}

// IsAdmin 是否为企业管理员（仅企业内语义，与系统角色无关）
func (m *OrgMember) IsAdmin() bool {
	return m != nil && m.OrgRole == OrgRoleAdmin
}

// IsEnabled 成员是否处于启用状态
func (m *OrgMember) IsEnabled() bool {
	return m != nil && m.Status == OrgMemberStatusEnabled
}

// RemainQuota 成员子额度剩余；QuotaLimit<=0 表示不限，返回 -1
func (m *OrgMember) RemainQuota() int64 {
	if m == nil || m.QuotaLimit <= 0 {
		return -1
	}
	remain := m.QuotaLimit - m.QuotaUsed
	if remain < 0 {
		return 0
	}
	return remain
}

// PromisedQuota 成员子额度对企业池的承诺量：上限剩余（收敛到 0）。
// 成员端展示的"剩余"必须由企业池兑付，因此全部成员的承诺总额不得超过池余额；
// QuotaLimit<=0（不限）不承诺具体数额，返回 0，其消费另受池自由余量约束。
func (m *OrgMember) PromisedQuota() int64 {
	if m == nil {
		return 0
	}
	return orgMemberPromisedFor(m.QuotaLimit, m.QuotaUsed)
}

// orgMemberPromisedFor 计算给定上限/已用量下的承诺量，0 上限视为不限（无承诺）
func orgMemberPromisedFor(quotaLimit int64, quotaUsed int64) int64 {
	if quotaLimit <= 0 {
		return 0
	}
	promised := quotaLimit - quotaUsed
	if promised < 0 {
		return 0
	}
	return promised
}

// OrgMemberDetail 成员列表展示用的联表结果
type OrgMemberDetail struct {
	OrgMember
	Username    string `json:"username" gorm:"column:username"`
	DisplayName string `json:"display_name" gorm:"column:display_name"`
	Email       string `json:"email" gorm:"column:email"`
	UserStatus  int    `json:"user_status" gorm:"column:user_status"`
	UserQuota   int64  `json:"user_quota" gorm:"column:user_quota"`
	UsedQuota   int64  `json:"used_quota" gorm:"column:used_quota"`
}

// NormalizeOrgName 归一化企业标识：去空白并转小写，作为全局唯一键
func NormalizeOrgName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// IsValidOrgName 企业标识只允许字母、数字、下划线与连字符，长度 2-64
func IsValidOrgName(name string) bool {
	if len(name) < 2 || len(name) > 64 {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '-':
		default:
			return false
		}
	}
	return true
}

// IsValidOrgRole 校验企业成员角色取值
func IsValidOrgRole(role string) bool {
	return role == OrgRoleAdmin || role == OrgRoleMember
}

// isAgentUserTx 判断该用户是否为代理商本人（agents.user_id 命中）。
// 无记录返回 false，查询错误原样上抛——资格判定不允许 fail-open，
// 否则一次数据库抖动就能把代理商塞进企业，把两套折扣搅在一起。
func isAgentUserTx(tx *gorm.DB, userId int) (bool, error) {
	if userId <= 0 {
		return false, nil
	}
	var count int64
	if err := tx.Model(&Agent{}).Where("user_id = ?", userId).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// IsAgentUser 判断用户是否为代理商本人，供 controller 在授予企业管理员前拦截存量脏数据。
func IsAgentUser(userId int) (bool, error) {
	return isAgentUserTx(DB, userId)
}

// isInAnyOrgTx 以 org_members 为准判断用户是否已属于任何企业。
func isInAnyOrgTx(tx *gorm.DB, userId int) (bool, error) {
	if userId <= 0 {
		return false, nil
	}
	var count int64
	if err := tx.Model(&OrgMember{}).Where("user_id = ?", userId).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// IsUserInAnyOrg 判断用户是否已属于任何企业。users.org_id 只是归属快照，
// 鉴权与计费一律以 org_members 为事实源，判定企业归属必须走本函数而不是读快照。
func IsUserInAnyOrg(userId int) (bool, error) {
	return isInAnyOrgTx(DB, userId)
}

// normalizeOrganization 归一化企业字段：状态、缓存 TTL、显示名兜底。
// 布尔字段的默认值由代码归一化而非 gorm default，保证三库行为一致。
func normalizeOrganization(org *Organization) {
	org.Name = NormalizeOrgName(org.Name)
	if org.DisplayName == "" {
		org.DisplayName = org.Name
	}
	if org.Status != OrgStatusDisabled {
		org.Status = OrgStatusEnabled
	}
	if org.CacheTTL <= 0 {
		org.CacheTTL = OrgCacheTTLDefault
	}
	if org.CacheTTL > OrgCacheTTLMax {
		org.CacheTTL = OrgCacheTTLMax
	}
	if org.WarningThreshold < 0 {
		org.WarningThreshold = 0
	}
	if org.DailyUsageAlert < 0 {
		org.DailyUsageAlert = 0
	}
	org.NotifyType = strings.TrimSpace(org.NotifyType)
	org.NotifyTarget = strings.TrimSpace(org.NotifyTarget)
	org.Group = strings.TrimSpace(org.Group)
	if org.Group == "" {
		org.Group = DefaultUserGroup
	}
}

// CreateOrganization 创建企业
func CreateOrganization(org *Organization) error {
	if org == nil {
		return errors.New("organization is nil")
	}
	normalizeOrganization(org)
	if !IsValidOrgName(org.Name) {
		return errors.New("invalid organization name")
	}
	var count int64
	if err := DB.Model(&Organization{}).Where("name = ?", org.Name).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrOrgNameTaken
	}
	return DB.Create(org).Error
}

// CreateOrganizationWithSetup 在单个事务里创建企业、写入初始额度池并（可选）
// 任命首位企业管理员。任一步失败整体回滚，避免留下"企业已创建但管理员缺失或
// 额度未到账"的半成品：调用方（管理员建企业）先前是先落库再校验管理员用户名，
// 用户名不存在时企业已经提交，重试即报标识被占用且列表多出无主企业。
// ownerUserId <= 0 表示暂不任命管理员；initialQuota < 0 视为非法参数。
func CreateOrganizationWithSetup(org *Organization, initialQuota int64, ownerUserId int) error {
	if org == nil {
		return errors.New("organization is nil")
	}
	normalizeOrganization(org)
	if !IsValidOrgName(org.Name) {
		return errors.New("invalid organization name")
	}
	if initialQuota < 0 {
		return errors.New("invalid initial organization quota")
	}
	org.Quota = initialQuota
	if ownerUserId > 0 {
		org.OwnerUserId = ownerUserId
	}
	if err := DB.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&Organization{}).Where("name = ?", org.Name).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrOrgNameTaken
		}
		if ownerUserId > 0 {
			// 先锁用户行再判资格：org_members 的唯一索引是 (org_id, user_id) 复合的，
			// 数据库层拦不住「同一人被并发邀请进两个不同企业」，只能靠行锁把同一个
			// 用户的入企操作串行化。SQLite 下 lockForUpdate 退化为普通查询，但它本身
			// 单写者，不构成额外风险。
			var owner User
			if err := lockForUpdate(tx).Select("id").Where("id = ?", ownerUserId).First(&owner).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrOrgUserNotFound
				}
				return err
			}
			isAgent, err := isAgentUserTx(tx, ownerUserId)
			if err != nil {
				return err
			}
			if isAgent {
				return ErrOrgMemberIsAgent
			}
			inOrg, err := isInAnyOrgTx(tx, ownerUserId)
			if err != nil {
				return err
			}
			if inOrg {
				return ErrOrgUserAlreadyInOrg
			}
		}
		if err := tx.Create(org).Error; err != nil {
			return err
		}
		if ownerUserId > 0 {
			member := &OrgMember{
				OrgId:    org.Id,
				UserId:   ownerUserId,
				OrgRole:  OrgRoleAdmin,
				Status:   OrgMemberStatusEnabled,
				JoinedAt: common.GetTimestamp(),
			}
			if err := tx.Create(member).Error; err != nil {
				return err
			}
			return tx.Model(&User{}).Where("id = ?", ownerUserId).
				Updates(map[string]interface{}{"org_id": org.Id, "group": org.Group}).Error
		}
		return nil
	}); err != nil {
		return err
	}
	if ownerUserId > 0 {
		// 新管理员的 org_id/group 已变更，清理用户缓存使其立即以企业管理员身份生效
		return invalidateOrgMembersUserCache(org.Id)
	}
	return nil
}

// GetOrganizationById 按 ID 读取企业，未找到返回 ErrOrgNotFound
func GetOrganizationById(id int) (*Organization, error) {
	if id <= 0 {
		return nil, ErrOrgNotFound
	}
	var org Organization
	if err := DB.Where("id = ?", id).First(&org).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrOrgNotFound
		}
		return nil, err
	}
	org.syncResponseFields()
	return &org, nil
}

// GetOrganizationByName 按唯一标识读取企业，未找到返回 ErrOrgNotFound
func GetOrganizationByName(name string) (*Organization, error) {
	name = NormalizeOrgName(name)
	if name == "" {
		return nil, ErrOrgNotFound
	}
	var org Organization
	if err := DB.Where("name = ?", name).First(&org).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrOrgNotFound
		}
		return nil, err
	}
	org.syncResponseFields()
	return &org, nil
}

// GetAllOrganizations 分页查询企业列表，keyword 匹配标识与显示名；
// agentId > 0 时只返回归属该代理商的企业（代理商自助端），= 0 不过滤。
// 返回前回填归属代理商用户名与折扣对象视图。
func GetAllOrganizations(keyword string, agentId int, startIdx int, num int) ([]*Organization, int64, error) {
	var orgs []*Organization
	var total int64
	query := DB.Model(&Organization{})
	if keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("name LIKE ? OR display_name LIKE ?", like, like)
	}
	if agentId > 0 {
		query = query.Where("agent_id = ?", agentId)
	}
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := query.Order("id desc").Limit(num).Offset(startIdx).Find(&orgs).Error; err != nil {
		return nil, 0, err
	}
	if err := attachOrgAgentUsernames(orgs); err != nil {
		return nil, 0, err
	}
	for _, org := range orgs {
		org.syncResponseFields()
	}
	return orgs, total, nil
}

// attachOrgAgentUsernames 为企业列表批量回填归属代理商用户名，避免 N+1。
func attachOrgAgentUsernames(orgs []*Organization) error {
	agentSet := make(map[int]struct{}, len(orgs))
	agentIds := make([]int, 0, len(orgs))
	for _, org := range orgs {
		if org.AgentId <= 0 {
			continue
		}
		if _, ok := agentSet[org.AgentId]; !ok {
			agentSet[org.AgentId] = struct{}{}
			agentIds = append(agentIds, org.AgentId)
		}
	}
	names, err := GetAgentUsernames(agentIds)
	if err != nil {
		return err
	}
	for _, org := range orgs {
		if org.AgentId > 0 {
			org.AgentUsername = names[org.AgentId]
		}
	}
	return nil
}

// UpdateOrganizationFields 按字段白名单更新企业信息
func UpdateOrganizationFields(id int, fields map[string]interface{}) error {
	if id <= 0 {
		return ErrOrgNotFound
	}
	if len(fields) == 0 {
		return nil
	}
	if err := DB.Model(&Organization{}).Where("id = ?", id).Updates(fields).Error; err != nil {
		return err
	}
	// 分组或状态变更会影响成员的计费与鉴权，清理成员的用户缓存
	return invalidateOrgMembersUserCache(id)
}

// UpdateOrganizationStatus 启用/禁用企业
func UpdateOrganizationStatus(id int, status int) error {
	if status != OrgStatusEnabled && status != OrgStatusDisabled {
		return errors.New("invalid organization status")
	}
	return UpdateOrganizationFields(id, map[string]interface{}{"status": status})
}

// RenameOrganization 变更企业唯一标识，重名（排除自身）返回 ErrOrgNameTaken。
// 成员、台账与密钥一律按 org_id 关联，标识只用于展示与建企业时的唯一性约束，
// 因此改名不影响归属与计费，无需同步成员。
func RenameOrganization(id int, name string) error {
	if id <= 0 {
		return ErrOrgNotFound
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if _, err := getOrganizationByIdTx(tx, id); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&Organization{}).Where("name = ? AND id <> ?", name, id).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrOrgNameTaken
		}
		return tx.Model(&Organization{}).Where("id = ?", id).Update("name", name).Error
	})
}

// UpdateOrganizationGroup 变更企业绑定的用户分组，并同步全部成员账号的分组。
// 分组决定计费倍率，只有系统管理员可以变更；不同步成员会导致新老成员倒率不一致。
func UpdateOrganizationGroup(orgId int, group string) error {
	if orgId <= 0 {
		return ErrOrgNotFound
	}
	group = strings.TrimSpace(group)
	if group == "" {
		group = DefaultUserGroup
	}
	if err := DB.Transaction(func(tx *gorm.DB) error {
		if _, err := getOrganizationByIdTx(tx, orgId); err != nil {
			return err
		}
		if err := tx.Model(&Organization{}).Where("id = ?", orgId).Update("group", group).Error; err != nil {
			return err
		}
		var userIds []int
		if err := tx.Model(&OrgMember{}).Where("org_id = ?", orgId).Pluck("user_id", &userIds).Error; err != nil {
			return err
		}
		if len(userIds) == 0 {
			return nil
		}
		return tx.Model(&User{}).Where("id IN ?", userIds).Update("group", group).Error
	}); err != nil {
		return err
	}
	return invalidateOrgMembersUserCache(orgId)
}

// SetOrganizationTokenRate 设置企业 token 消耗费率并覆盖全部成员的个人费率
// （最后设置即覆盖先前设置；0 表示清除，成员一并回到默认 1.0 倍）。
// 与分组同步同一模式：成员费率必须与企业一致，否则后加入或曾单独设置过的成员会与企业费率倒挂。
// 费率缓存是独立的进程内写穿缓存，事务提交后逐成员同步，计费读路径无需感知企业维度。
func SetOrganizationTokenRate(orgId int, rate, expected, purchase float64) error {
	if orgId <= 0 {
		return ErrOrgNotFound
	}
	fields := map[string]interface{}{
		"token_rate":        rate,
		"expected_discount": expected,
		"purchase_discount": purchase,
	}
	var userIds []int
	if err := DB.Transaction(func(tx *gorm.DB) error {
		if _, err := getOrganizationByIdTx(tx, orgId); err != nil {
			return err
		}
		if err := tx.Model(&Organization{}).Where("id = ?", orgId).
			Updates(fields).Error; err != nil {
			return err
		}
		if err := tx.Model(&OrgMember{}).Where("org_id = ?", orgId).
			Pluck("user_id", &userIds).Error; err != nil {
			return err
		}
		if len(userIds) == 0 {
			return nil
		}
		return tx.Model(&User{}).Where("id IN ?", userIds).Updates(fields).Error
	}); err != nil {
		return err
	}
	for _, userId := range userIds {
		updateUserTokenRateCache(userId, rate)
	}
	return nil
}

// SetOrganizationAgent 绑定（agentId>0）或解绑（agentId=0）企业的代理商归属，
// 成员 users.agent_id 随企业整体同步（企业归属优先：成员原属其他代理商时强制改绑）。
// 解绑或改绑时清零旧代理商授权清单内的折扣键（企业与成员同口径）：清单外的键
// 可能是超管或其他渠道设置的，不动。绑定时新代理商授权清单内的折扣键同样清零，
// 避免成员带着旧代理商的折扣直接享受新归属。事务提交后逐成员失效用户缓存，
// AllowedModels 白名单才能在下次缓存 miss 时按新归属重算。
func SetOrganizationAgent(orgId int, agentId int) error {
	if orgId <= 0 {
		return ErrOrgNotFound
	}
	if agentId < 0 {
		agentId = 0
	}
	var memberIds []int
	err := DB.Transaction(func(tx *gorm.DB) error {
		org, err := getOrganizationByIdTx(tx, orgId)
		if err != nil {
			return err
		}
		if org.AgentId == agentId {
			return nil
		}
		var oldFloorKeys, newFloorKeys []string
		if org.AgentId > 0 {
			oldFloorKeys, err = agentFloorModelKeysTx(tx, org.AgentId)
			if err != nil {
				return err
			}
		}
		if agentId > 0 {
			var agent Agent
			if err := tx.Where("id = ?", agentId).First(&agent).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrAgentNotFound
				}
				return err
			}
			if agent.Status != AgentStatusEnabled {
				return ErrAgentDisabled
			}
			// 不得把企业绑到其成员本人名下的代理商：下面会把全部成员的 agent_id 刷成
			// 该代理商，绑到自己人头上会让代理商成为自己的成员，出现在自己的成员列表里
			// 并能给自己设折扣。
			var selfMemberCount int64
			if err := tx.Model(&OrgMember{}).
				Where("org_id = ? AND user_id = ?", orgId, agent.UserId).Count(&selfMemberCount).Error; err != nil {
				return err
			}
			if selfMemberCount > 0 {
				return ErrOrgAgentSelfBind
			}
			newFloorKeys = floorKeysFromDiscounts(agent.ModelDiscounts)
		}
		if err := tx.Model(&Organization{}).Where("id = ?", orgId).
			Updates(map[string]interface{}{"agent_id": agentId, "model_discounts": ""}).Error; err != nil {
			return err
		}
		if err := tx.Model(&OrgMember{}).Where("org_id = ?", orgId).Pluck("user_id", &memberIds).Error; err != nil {
			return err
		}
		if len(memberIds) == 0 {
			return nil
		}
		if err := tx.Model(&User{}).Where("id IN ?", memberIds).Update("agent_id", agentId).Error; err != nil {
			return err
		}
		stripKeys := mergeFloorKeys(oldFloorKeys, newFloorKeys)
		if len(stripKeys) == 0 {
			return nil
		}
		return stripMemberDiscountKeysTx(tx, memberIds, stripKeys)
	})
	if err != nil {
		return err
	}
	for _, userId := range memberIds {
		if err := invalidateUserCache(userId); err != nil {
			common.SysLog(fmt.Sprintf("failed to invalidate user cache after org agent change (userId=%d): %s", userId, err.Error()))
		}
	}
	return nil
}

// SetOrganizationModelDiscounts 设置企业级按模型折扣并整表覆盖全部成员的个人折扣
// （与 SetOrganizationTokenRate 的覆盖式继承同模式）。discountsJSON 为空串表示清除
// （成员一并回到原价）。入参应已经过 common.NormalizeModelDiscounts 规范化并序列化；
// 代理商下限校验由 controller 层完成。事务提交后逐成员刷新折扣缓存字段
// （不整条失效，口径同 UpdateUserModelDiscounts）。
func SetOrganizationModelDiscounts(orgId int, discountsJSON string) error {
	if orgId <= 0 {
		return ErrOrgNotFound
	}
	var memberIds []int
	if err := DB.Transaction(func(tx *gorm.DB) error {
		if _, err := getOrganizationByIdTx(tx, orgId); err != nil {
			return err
		}
		if err := tx.Model(&Organization{}).Where("id = ?", orgId).
			Update("model_discounts", discountsJSON).Error; err != nil {
			return err
		}
		if err := tx.Model(&OrgMember{}).Where("org_id = ?", orgId).
			Pluck("user_id", &memberIds).Error; err != nil {
			return err
		}
		if len(memberIds) == 0 {
			return nil
		}
		return tx.Model(&User{}).Where("id IN ?", memberIds).
			Update("model_discounts", discountsJSON).Error
	}); err != nil {
		return err
	}
	for _, userId := range memberIds {
		if err := updateUserModelDiscountsCache(userId, discountsJSON); err != nil {
			common.SysLog(fmt.Sprintf("failed to refresh model discounts cache (userId=%d): %s", userId, err.Error()))
		}
	}
	return nil
}

// agentFloorModelKeysTx 读取代理商授权配置的模型键清单；代理商已删除时返回空（fail-open）。
func agentFloorModelKeysTx(tx *gorm.DB, agentId int) ([]string, error) {
	var agent Agent
	if err := tx.Select("model_discounts").Where("id = ?", agentId).First(&agent).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return floorKeysFromDiscounts(agent.ModelDiscounts), nil
}

// floorKeysFromDiscounts 提取折扣/授权配置 JSON 的键清单
func floorKeysFromDiscounts(discountsJSON string) []string {
	floors := common.ParseModelDiscounts(discountsJSON)
	keys := make([]string, 0, len(floors))
	for key := range floors {
		keys = append(keys, key)
	}
	return keys
}

// mergeFloorKeys 合并两组模型键并去重排序，保证清理口径稳定可重现
func mergeFloorKeys(groups ...[]string) []string {
	set := make(map[string]struct{})
	for _, group := range groups {
		for _, key := range group {
			set[key] = struct{}{}
		}
	}
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// stripMemberDiscountKeysTx 从成员个人折扣中删除指定模型键（含以这些键为前缀的
// 通配键，如授权 gpt-4o 时一并清掉 gpt-4o*），重写剩余折扣 JSON。
// 解绑/改绑时调用：折扣随归属失效，但只清授权清单内的键，清单外（超管直设等）不动。
func stripMemberDiscountKeysTx(tx *gorm.DB, userIds []int, floorKeys []string) error {
	if len(userIds) == 0 || len(floorKeys) == 0 {
		return nil
	}
	var users []User
	if err := tx.Select("id, model_discounts").Where("id IN ?", userIds).Find(&users).Error; err != nil {
		return err
	}
	for i := range users {
		discounts := common.ParseModelDiscounts(users[i].ModelDiscounts)
		if len(discounts) == 0 {
			continue
		}
		changed := false
		for key := range discounts {
			if discountKeyCoveredByFloors(key, floorKeys) {
				delete(discounts, key)
				changed = true
			}
		}
		if !changed {
			continue
		}
		payload, err := common.Marshal(discounts)
		if err != nil {
			return err
		}
		if err := tx.Model(&User{}).Where("id = ?", users[i].Id).
			Update("model_discounts", string(payload)).Error; err != nil {
			return err
		}
	}
	return nil
}

// discountKeyCoveredByFloors 判断折扣键是否落在授权清单内：
// 精确键直接匹配；通配键（seedance*）只要其前缀被某个授权键的前缀覆盖即算在内，
// 避免改绑后残留旧代理商授权范围内的通配折扣。
func discountKeyCoveredByFloors(key string, floorKeys []string) bool {
	keyPrefix := strings.TrimSuffix(key, "*")
	for _, floor := range floorKeys {
		floorPrefix := strings.TrimSuffix(floor, "*")
		if strings.HasPrefix(keyPrefix, floorPrefix) {
			return true
		}
	}
	return false
}

// DeleteOrganization 删除企业。仅允许删除已清空成员的企业，
// 避免批量解绑用户并重置其分组；调用方应先逐个移出成员。
func DeleteOrganization(orgId int) error {
	if orgId <= 0 {
		return ErrOrgNotFound
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if _, err := getOrganizationByIdTx(tx, orgId); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&OrgMember{}).Where("org_id = ?", orgId).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrOrgNotEmpty
		}
		return tx.Where("id = ?", orgId).Delete(&Organization{}).Error
	})
}

// IncreaseOrgQuota 调整企业额度池余额（管理员充值/调额），delta 可为负。
// 负向调额不得使余额为负，也不得低于成员子额度已承诺总额：
// 池余额低于承诺总额会让成员端展示的"剩余"变成池兑付不了的空头数字。
func IncreaseOrgQuota(orgId int, delta int64) error {
	if orgId <= 0 {
		return ErrOrgNotFound
	}
	if delta == 0 {
		return nil
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var org Organization
		if err := lockForUpdate(tx).Where("id = ?", orgId).First(&org).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrOrgNotFound
			}
			return err
		}
		newQuota := org.Quota + delta
		if newQuota < 0 {
			return ErrOrgQuotaInsufficient
		}
		if delta < 0 {
			promised, err := getOrgPromisedQuotaTx(tx, orgId, 0)
			if err != nil {
				return err
			}
			if newQuota < promised {
				return ErrOrgPoolBelowCommitments
			}
		}
		return tx.Model(&Organization{}).Where("id = ?", orgId).
			Update("quota", gorm.Expr("quota + ?", delta)).Error
	})
}

// GetOrgQuotaHeadroom 企业池当前还可承诺给成员子额度的余量（池余额-Σ承诺，收敛到 0），
// 供管理端展示"可分配上限"；成员子额度的新增/上调不得超过该余量。
func GetOrgQuotaHeadroom(orgId int) (int64, error) {
	org, err := GetOrganizationById(orgId)
	if err != nil {
		return 0, err
	}
	promised, err := getOrgPromisedQuotaTx(DB, orgId, 0)
	if err != nil {
		return 0, err
	}
	headroom := org.Quota - promised
	if headroom < 0 {
		return 0, nil
	}
	return headroom, nil
}

// ---------------------------------------------------------------------------
// 成员
// ---------------------------------------------------------------------------

// GetOrgMemberById 按主键读取成员
func GetOrgMemberById(id int) (*OrgMember, error) {
	if id <= 0 {
		return nil, ErrOrgMemberNotFound
	}
	var member OrgMember
	if err := DB.Where("id = ?", id).First(&member).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrOrgMemberNotFound
		}
		return nil, err
	}
	return &member, nil
}

// GetOrgMember 读取指定企业在指定用户上的成员记录
func GetOrgMember(orgId int, userId int) (*OrgMember, error) {
	if orgId <= 0 || userId <= 0 {
		return nil, ErrOrgMemberNotFound
	}
	var member OrgMember
	if err := DB.Where("org_id = ? AND user_id = ?", orgId, userId).First(&member).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrOrgMemberNotFound
		}
		return nil, err
	}
	return &member, nil
}

// GetOrgMemberByUserId 读取用户当前的成员记录（一个用户最多属于一个企业）
func GetOrgMemberByUserId(userId int) (*OrgMember, error) {
	if userId <= 0 {
		return nil, ErrOrgMemberNotFound
	}
	var member OrgMember
	if err := DB.Where("user_id = ?", userId).First(&member).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrOrgMemberNotFound
		}
		return nil, err
	}
	return &member, nil
}

// GetOrgMembers 分页查询企业成员，keyword 匹配用户名与显示名
func GetOrgMembers(orgId int, keyword string, startIdx int, num int) ([]*OrgMemberDetail, int64, error) {
	var details []*OrgMemberDetail
	var total int64
	countQuery := DB.Table("org_members").
		Joins("LEFT JOIN users ON users.id = org_members.user_id").
		Where("org_members.org_id = ?", orgId)
	query := DB.Table("org_members").
		Select("org_members.*, users.username AS username, users.display_name AS display_name, "+
			"users.email AS email, users.status AS user_status, users.quota AS user_quota, users.used_quota AS used_quota").
		Joins("LEFT JOIN users ON users.id = org_members.user_id").
		Where("org_members.org_id = ?", orgId)
	if keyword != "" {
		like := "%" + keyword + "%"
		cond := "users.username LIKE ? OR users.display_name LIKE ?"
		countQuery = countQuery.Where(cond, like, like)
		query = query.Where(cond, like, like)
	}
	if err := countQuery.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := query.Order("org_members.id desc").Limit(num).Offset(startIdx).Find(&details).Error; err != nil {
		return nil, 0, err
	}
	return details, total, nil
}

// CountOrgMembers 统计企业成员数量
func CountOrgMembers(orgId int) (int64, error) {
	var count int64
	err := DB.Model(&OrgMember{}).Where("org_id = ?", orgId).Count(&count).Error
	return count, err
}

// GetOrgMemberUserIds 返回企业全部成员的用户 ID（含停用成员），用于日志与密钥的归属过滤
func GetOrgMemberUserIds(orgId int) ([]int, error) {
	var ids []int
	err := DB.Model(&OrgMember{}).Where("org_id = ?", orgId).Pluck("user_id", &ids).Error
	return ids, err
}

// GetOrgAdminUserIds 返回企业全部启用状态的管理员用户 ID，用于告警通知兜底收件人
func GetOrgAdminUserIds(orgId int) ([]int, error) {
	var ids []int
	err := DB.Model(&OrgMember{}).
		Where("org_id = ? AND org_role = ? AND status = ?", orgId, OrgRoleAdmin, OrgMemberStatusEnabled).
		Pluck("user_id", &ids).Error
	return ids, err
}

// AddOrgMember 把既有用户加入企业：写成员记录，并让用户的归属字段整体随企业
// （org_id、分组、agent_id、model_discounts、token_rate 及其折扣分子分母）。
// 一个用户最多属于一个企业，已在任何企业内返回 ErrOrgUserAlreadyInOrg；
// 代理商本人不得加入企业，返回 ErrOrgMemberIsAgent。
func AddOrgMember(member *OrgMember) error {
	if member == nil || member.OrgId <= 0 || member.UserId <= 0 {
		return errors.New("invalid organization member")
	}
	if !IsValidOrgRole(member.OrgRole) {
		member.OrgRole = OrgRoleMember
	}
	if member.Status != OrgMemberStatusDisabled {
		member.Status = OrgMemberStatusEnabled
	}
	if member.QuotaLimit < 0 {
		member.QuotaLimit = 0
	}
	if member.JoinedAt == 0 {
		member.JoinedAt = common.GetTimestamp()
	}
	var orgRate float64
	err := DB.Transaction(func(tx *gorm.DB) error {
		var org Organization
		if err := lockForUpdate(tx).Where("id = ?", member.OrgId).First(&org).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrOrgNotFound
			}
			return err
		}
		if err := checkOrgQuotaCommitmentTx(tx, &org, 0, 0, member.PromisedQuota()); err != nil {
			return err
		}
		// 锁用户行再判资格：org_members 的唯一索引是 (org_id, user_id) 复合的，数据库层
		// 拦不住「同一人被并发邀请进两个不同企业」，只能靠行锁把同一个用户的入企操作串行化。
		var user User
		if err := lockForUpdate(tx).Select("id").Where("id = ?", member.UserId).First(&user).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("user not found")
			}
			return err
		}
		isAgent, err := isAgentUserTx(tx, member.UserId)
		if err != nil {
			return err
		}
		if isAgent {
			return ErrOrgMemberIsAgent
		}
		inOrg, err := isInAnyOrgTx(tx, member.UserId)
		if err != nil {
			return err
		}
		if inOrg {
			return ErrOrgUserAlreadyInOrg
		}
		if err := tx.Create(member).Error; err != nil {
			return err
		}
		// 归属字段无条件随企业：企业成员的可调模型、折扣与费率只由企业决定。
		// 旧写法是「企业有值才覆盖」，于是已绑定代理商 A 的用户加入直销企业后仍带着
		// agent_id=A 和 A 给的折扣——受 A 的白名单约束，企业却以为自己在管他。
		updates := map[string]interface{}{
			"org_id":            org.Id,
			"group":             org.Group,
			"agent_id":          org.AgentId,
			"model_discounts":   org.ModelDiscounts,
			"token_rate":        org.TokenRate,
			"expected_discount": org.ExpectedDiscount,
			"purchase_discount": org.PurchaseDiscount,
		}
		orgRate = org.TokenRate
		return tx.Model(&User{}).Where("id = ?", member.UserId).Updates(updates).Error
	})
	if err != nil {
		return err
	}
	// 费率缓存是进程内 map（多节点不互相同步，见 model/user_token_rate.go），直接置新值；
	// agent_id 与 model_discounts 落在 Redis 用户缓存里，整条失效重建才能同时刷新
	// AllowedModels 白名单与折扣快照。
	updateUserTokenRateCache(member.UserId, orgRate)
	return invalidateUserCache(member.UserId)
}

// CreateOrgMemberUser 在企业内新建成员账号：一个事务里创建用户并写入成员记录，
// 用户的分组与 org_id 直接取企业配置，避免中途失败留下无企业的孤儿账号。
//
// 两个不可越权的约束：
//   - 系统角色固定为 RoleCommonUser，企业管理员身份只体现在 org_members.org_role
//   - 个人钱包额度归零：成员只从企业额度池消费，不走注册赠送（AllowWalletFallback
//     开启时也不会因为赠送额度而意外回落）
func CreateOrgMemberUser(user *User, member *OrgMember) error {
	if user == nil || member == nil {
		return errors.New("invalid organization member user")
	}
	if !IsValidOrgRole(member.OrgRole) {
		member.OrgRole = OrgRoleMember
	}
	if member.Status != OrgMemberStatusDisabled {
		member.Status = OrgMemberStatusEnabled
	}
	if member.QuotaLimit < 0 {
		member.QuotaLimit = 0
	}
	if member.JoinedAt == 0 {
		member.JoinedAt = common.GetTimestamp()
	}
	user.Role = common.RoleCommonUser
	if err := DB.Transaction(func(tx *gorm.DB) error {
		var org Organization
		if err := lockForUpdate(tx).Where("id = ?", member.OrgId).First(&org).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrOrgNotFound
			}
			return err
		}
		if org.Status != OrgStatusEnabled {
			return ErrOrgDisabled
		}
		if err := checkOrgQuotaCommitmentTx(tx, &org, 0, 0, member.PromisedQuota()); err != nil {
			return err
		}
		user.OrgId = org.Id
		user.Group = org.Group
		// 企业内新建的账号直接以企业费率（含折扣分子分母）为默认费率
		user.TokenRate = org.TokenRate
		user.ExpectedDiscount = org.ExpectedDiscount
		user.PurchaseDiscount = org.PurchaseDiscount
		// 子账号继承企业级按模型折扣与代理商归属，且永远标记为企业内新建（无个人钱包权限）
		user.ModelDiscounts = org.ModelDiscounts
		user.AgentId = org.AgentId
		member.SubUser = true
		if err := user.InsertWithTx(tx, 0); err != nil {
			return err
		}
		if err := tx.Model(&User{}).Where("id = ?", user.Id).Update("quota", 0).Error; err != nil {
			return err
		}
		user.Quota = 0
		member.UserId = user.Id
		return tx.Create(member).Error
	}); err != nil {
		return err
	}
	user.FinishInsert(0)
	return nil
}

// UpdateOrgMemberFields 更新成员子额度/角色/状态
func UpdateOrgMemberFields(id int, fields map[string]interface{}) error {
	if id <= 0 {
		return ErrOrgMemberNotFound
	}
	if len(fields) == 0 {
		return nil
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		member, err := getOrgMemberByIdTx(tx, id)
		if err != nil {
			return err
		}
		if raw, ok := fields["quota_limit"]; ok {
			newLimit, ok := raw.(int64)
			if !ok {
				return errors.New("invalid quota_limit field type")
			}
			var org Organization
			if err := lockForUpdate(tx).Where("id = ?", member.OrgId).First(&org).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrOrgNotFound
				}
				return err
			}
			if err := checkOrgQuotaCommitmentTx(tx, &org, member.Id, member.PromisedQuota(), orgMemberPromisedFor(newLimit, member.QuotaUsed)); err != nil {
				return err
			}
		}
		if err := tx.Model(&OrgMember{}).Where("id = ?", id).Updates(fields).Error; err != nil {
			return err
		}
		return invalidateUserCacheTxSafe(member.UserId)
	})
}

// RemoveOrgMember 把用户移出企业：删除成员记录，并把加入时从企业继承的归属字段
// 全部清零——org_id 归零、分组回落系统默认组、agent_id 解绑、model_discounts 清空、
// token_rate 及其折扣分子分母归零。只解绑不删账号，用户的密钥与历史日志保留。
//
// 清零而不是保留：加入企业时旧的个人归属已被整体覆盖、无从还原，若退出时留着企业
// 下发的折扣与 agent_id，等于「退企即锁定企业折扣」——人走了还按企业价计费，并且
// 继续挂在原代理商名下（ListAgentMembers 按 users.agent_id 查），代理商仍能给他改价。
func RemoveOrgMember(orgId int, userId int) error {
	if orgId <= 0 || userId <= 0 {
		return ErrOrgMemberNotFound
	}
	if err := DB.Transaction(func(tx *gorm.DB) error {
		// 必须在事务内用 tx 查询：调用全局 DB 的 GetOrgMember 会另取一条连接，
		// 连接池耗尽时死锁，且读到的是事务外快照，破坏移出的原子性。
		var member OrgMember
		if err := tx.Where("org_id = ? AND user_id = ?", orgId, userId).First(&member).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrOrgMemberNotFound
			}
			return err
		}
		if err := tx.Where("id = ?", member.Id).Delete(&OrgMember{}).Error; err != nil {
			return err
		}
		if err := tx.Model(&User{}).Where("id = ? AND org_id = ?", userId, orgId).
			Updates(map[string]interface{}{
				"org_id":            0,
				"group":             DefaultUserGroup,
				"agent_id":          0,
				"model_discounts":   "",
				"token_rate":        0,
				"expected_discount": 0,
				"purchase_discount": 0,
			}).Error; err != nil {
			return err
		}
		return invalidateUserCacheTxSafe(userId)
	}); err != nil {
		return err
	}
	// 费率是进程内缓存，事务提交后单独置零；agent_id 与 model_discounts 在 Redis
	// 用户缓存里，已由上面的整条失效覆盖。
	updateUserTokenRateCache(userId, 0)
	return nil
}

// invalidateOrgMembersUserCache 清理企业全部成员的用户缓存（企业分组/状态变更后调用）
func invalidateOrgMembersUserCache(orgId int) error {
	ids, err := GetOrgMemberUserIds(orgId)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := invalidateUserCache(id); err != nil {
			common.SysLog(fmt.Sprintf("failed to invalidate user cache after org update (userId=%d): %s", id, err.Error()))
		}
	}
	return nil
}

// invalidateUserCacheTxSafe 清理单个用户缓存，失败只记日志不回滚事务
func invalidateUserCacheTxSafe(userId int) error {
	if userId <= 0 {
		return nil
	}
	if err := invalidateUserCache(userId); err != nil {
		common.SysLog(fmt.Sprintf("failed to invalidate user cache (userId=%d): %s", userId, err.Error()))
	}
	return nil
}

func getOrganizationByIdTx(tx *gorm.DB, id int) (*Organization, error) {
	if id <= 0 {
		return nil, ErrOrgNotFound
	}
	var org Organization
	if err := tx.Where("id = ?", id).First(&org).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrOrgNotFound
		}
		return nil, err
	}
	return &org, nil
}

func getOrgMemberByIdTx(tx *gorm.DB, id int) (*OrgMember, error) {
	if id <= 0 {
		return nil, ErrOrgMemberNotFound
	}
	var member OrgMember
	if err := tx.Where("id = ?", id).First(&member).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrOrgMemberNotFound
		}
		return nil, err
	}
	return &member, nil
}

// ---------------------------------------------------------------------------
// 鉴权上下文
// ---------------------------------------------------------------------------

// GetUserOrgContext 返回用户的企业上下文，供鉴权中间件写入 gin.Context。
// 用户没有企业时返回 (0, "", nil)。
func GetUserOrgContext(userId int) (int, string, error) {
	if userId <= 0 {
		return 0, "", nil
	}
	member, err := GetOrgMemberByUserId(userId)
	if err != nil {
		if errors.Is(err, ErrOrgMemberNotFound) {
			return 0, "", nil
		}
		return 0, "", err
	}
	return member.OrgId, member.OrgRole, nil
}

// GetActiveOrganizationForUser 返回用户可用于计费的企业与成员记录。
// 用户无企业、企业被禁用、成员被停用或成员记录缺失时返回 (nil, nil, nil)，
// 由调用方按非企业路径处理。
func GetActiveOrganizationForUser(userId int) (*Organization, *OrgMember, error) {
	if userId <= 0 {
		return nil, nil, nil
	}
	var member OrgMember
	if err := DB.Where("user_id = ? AND status = ?", userId, OrgMemberStatusEnabled).
		First(&member).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	org, err := GetOrganizationById(member.OrgId)
	if err != nil {
		if errors.Is(err, ErrOrgNotFound) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	if org.Status != OrgStatusEnabled {
		return nil, nil, nil
	}
	return org, &member, nil
}

// ---------------------------------------------------------------------------
// 钱包权限策略（禁用个人账户）
// ---------------------------------------------------------------------------

// OrgWalletPolicy 是用户的企业钱包权限快照，供充值/兑换/订阅入口与计费侧统一判权。
// 矩阵：管理员（含子账号）充值直入企业池；普通成员在企业开关开启时被拦截；
// 子账号成员永远无个人钱包权限（与企业 disable_personal_wallet 开关无关）。
type OrgWalletPolicy struct {
	OrgId          int
	IsAdmin        bool
	SubUser        bool
	WalletDisabled bool
}

// CanTopUp 能否发起在线充值：管理员永远可以（入池）；
// 子账号成员永远不可以；普通成员仅在开关关闭时可以（入个人钱包）。
func (p *OrgWalletPolicy) CanTopUp() bool {
	if p == nil {
		return true
	}
	if p.IsAdmin {
		return true
	}
	return !p.SubUser && !p.WalletDisabled
}

// TopUpOrgId 返回充值应入账的企业池 ID：仅管理员的充值直入池，
// 其余（非成员、普通成员）返回 0 入个人钱包。
func (p *OrgWalletPolicy) TopUpOrgId() int {
	if p == nil || !p.IsAdmin {
		return 0
	}
	return p.OrgId
}

// CanUsePersonalWallet 个人钱包能否用于兑换码/订阅/计费回落：
// 子账号成员永远不可；开关开启时全体不可（计费侧强制仅池，
// 无视 AllowWalletFallback）；非成员不受限。
func (p *OrgWalletPolicy) CanUsePersonalWallet() bool {
	if p == nil {
		return true
	}
	if p.SubUser {
		return false
	}
	return !p.WalletDisabled
}

// GetUserOrgWalletPolicy 返回用户的钱包权限策略；非企业成员返回 (nil, nil)，
// 调用方按全放行处理。只取启用状态的成员与启用状态的企业，
// 口径与计费入口 GetActiveOrganizationForUser 一致。
func GetUserOrgWalletPolicy(userId int) (*OrgWalletPolicy, error) {
	if userId <= 0 {
		return nil, nil
	}
	var member OrgMember
	if err := DB.Where("user_id = ? AND status = ?", userId, OrgMemberStatusEnabled).
		First(&member).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	org, err := GetOrganizationById(member.OrgId)
	if err != nil {
		if errors.Is(err, ErrOrgNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if org.Status != OrgStatusEnabled {
		return nil, nil
	}
	return &OrgWalletPolicy{
		OrgId:          org.Id,
		IsAdmin:        member.OrgRole == OrgRoleAdmin,
		SubUser:        member.SubUser,
		WalletDisabled: org.DisablePersonalWallet,
	}, nil
}

// ---------------------------------------------------------------------------
// 企业额度池计费
// ---------------------------------------------------------------------------

// getOrgPromisedQuotaTx 汇总企业内全部成员子额度的承诺量（excludeMemberId>0 时排除该成员）。
// 调用方应已持有企业行锁，保证与并发的调额/扣费串行。
func getOrgPromisedQuotaTx(tx *gorm.DB, orgId int, excludeMemberId int) (int64, error) {
	var members []OrgMember
	query := tx.Model(&OrgMember{}).Where("org_id = ?", orgId)
	if excludeMemberId > 0 {
		query = query.Where("id <> ?", excludeMemberId)
	}
	if err := query.Find(&members).Error; err != nil {
		return 0, err
	}
	var total int64
	for i := range members {
		total += members[i].PromisedQuota()
	}
	return total, nil
}

// checkOrgQuotaCommitmentTx 校验严格分配不变量：变更后全部成员子额度承诺总额不得超过池余额。
// oldPromised/newPromised 为本次变更成员变更前/后的承诺量（新建成员 oldPromised=0）。
// 企业已处于超承诺状态（存量脏数据）时只允许不增加该成员承诺量的修改（ratchet），
// 保证脏数据始终能向下修正回合规，而不是把管理入口整体锁死。
func checkOrgQuotaCommitmentTx(tx *gorm.DB, org *Organization, excludeMemberId int, oldPromised int64, newPromised int64) error {
	others, err := getOrgPromisedQuotaTx(tx, org.Id, excludeMemberId)
	if err != nil {
		return err
	}
	if others+newPromised <= org.Quota {
		return nil
	}
	if newPromised <= oldPromised {
		return nil
	}
	return ErrOrgMemberQuotaExceedsPool
}

// ConsumeOrgQuota 从企业额度池扣减额度，并在同一事务内校验成员子额度。
// 双条件：企业池余额充足 且 成员 QuotaUsed+quota <= QuotaLimit（QuotaLimit<=0 视为不限）。
// 任一条件不满足则整体回滚，分别返回 ErrOrgQuotaInsufficient / ErrOrgMemberQuotaExceeded。
func ConsumeOrgQuota(orgId int, userId int, quota int64) error {
	if orgId <= 0 {
		return ErrOrgNotFound
	}
	if quota == 0 {
		return nil
	}
	if quota < 0 {
		return RefundOrgQuota(orgId, userId, -quota)
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var org Organization
		if err := lockForUpdate(tx).Where("id = ?", orgId).First(&org).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrOrgNotFound
			}
			return err
		}
		if org.Status != OrgStatusEnabled {
			return ErrOrgDisabled
		}
		if org.Quota < quota {
			return ErrOrgQuotaInsufficient
		}
		if userId > 0 {
			var member OrgMember
			if err := lockForUpdate(tx).Where("org_id = ? AND user_id = ?", orgId, userId).
				First(&member).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrOrgMemberNotFound
				}
				return err
			}
			if member.Status != OrgMemberStatusEnabled {
				return ErrOrgMemberDisabled
			}
			if member.QuotaLimit > 0 {
				if member.QuotaUsed+quota > member.QuotaLimit {
					return ErrOrgMemberQuotaExceeded
				}
			} else {
				// 不限成员不承诺具体数额，只允许消费池的"自由余量"（池余额-Σ capped 承诺），
				// 否则不限成员会吃掉已承诺给 capped 成员子额度剩余的部分，
				// 使 capped 成员端展示的"剩余"在运行时兑付失败。
				promised, err := getOrgPromisedQuotaTx(tx, orgId, 0)
				if err != nil {
					return err
				}
				if org.Quota-quota < promised {
					return ErrOrgQuotaInsufficient
				}
			}
			if err := tx.Model(&OrgMember{}).Where("id = ?", member.Id).
				Update("quota_used", gorm.Expr("quota_used + ?", quota)).Error; err != nil {
				return err
			}
		}
		return tx.Model(&Organization{}).Where("id = ?", orgId).Updates(map[string]interface{}{
			"quota":      gorm.Expr("quota - ?", quota),
			"used_quota": gorm.Expr("used_quota + ?", quota),
		}).Error
	})
}

// RefundOrgQuota 把额度退回企业额度池并同步回滚成员子额度用量。
func RefundOrgQuota(orgId int, userId int, quota int64) error {
	if orgId <= 0 {
		return ErrOrgNotFound
	}
	if quota == 0 {
		return nil
	}
	if quota < 0 {
		return ConsumeOrgQuota(orgId, userId, -quota)
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var org Organization
		if err := lockForUpdate(tx).Where("id = ?", orgId).First(&org).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrOrgNotFound
			}
			return err
		}
		if userId > 0 {
			// 成员子额度用量不允许为负，用 GREATEST 语义在应用层收敛
			var member OrgMember
			err := tx.Where("org_id = ? AND user_id = ?", orgId, userId).First(&member).Error
			if err == nil {
				newUsed := member.QuotaUsed - quota
				if newUsed < 0 {
					newUsed = 0
				}
				if err := tx.Model(&OrgMember{}).Where("id = ?", member.Id).
					Update("quota_used", newUsed).Error; err != nil {
					return err
				}
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		newUsedQuota := org.UsedQuota - quota
		if newUsedQuota < 0 {
			newUsedQuota = 0
		}
		return tx.Model(&Organization{}).Where("id = ?", orgId).Updates(map[string]interface{}{
			"quota":      gorm.Expr("quota + ?", quota),
			"used_quota": newUsedQuota,
		}).Error
	})
}

// UpdateOrgAlertTimestamp 记录告警触发时间，用于 24h 冷却去重。
// field 取 "last_alert_at"（额度预警）或 "last_daily_alert_at"（日用量告警）。
func UpdateOrgAlertTimestamp(orgId int, field string, ts int64) error {
	if orgId <= 0 {
		return ErrOrgNotFound
	}
	if field != "last_alert_at" && field != "last_daily_alert_at" {
		return errors.New("invalid alert timestamp field")
	}
	return DB.Model(&Organization{}).Where("id = ?", orgId).Update(field, ts).Error
}
