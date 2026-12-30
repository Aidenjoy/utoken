package model

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/bytedance/gopkg/util/gopool"
	"gorm.io/gorm"
)

const UserNameMaxLength = 20

// User 保存账户资料、钱包金额及调用计数；订阅额度由用户订阅独立管理。
// User if you add sensitive fields, don't forget to clean them in setupLogin function.
// Otherwise, the sensitive information will be saved on local storage in plain text!
type User struct {
	Id               int    `json:"id"`
	Username         string `json:"username" gorm:"unique;index" validate:"max=20"`
	Password         string `json:"password" gorm:"not null;" validate:"min=8,max=20"`
	OriginalPassword string `json:"original_password" gorm:"-:all"` // this field is only for Password change verification, don't save it to database!
	// SessionVersion 登录凭证版本：每次改密自增，旧版本签发的网页登录会话立即失效，
	// 必须重新登录。仅服务端读写，不下发前端，也不得由通用更新路径改写。
	SessionVersion   int     `json:"-" gorm:"type:int;not null;default:0;column:session_version"`
	DisplayName      string  `json:"display_name" gorm:"index" validate:"max=20"`
	Role             int     `json:"role" gorm:"type:int;default:1"`   // admin, common
	Status           int     `json:"status" gorm:"type:int;default:1"` // enabled, disabled
	Email            string  `json:"email" gorm:"index" validate:"max=50"`
	Phone            string  `json:"phone" gorm:"index;column:phone;type:varchar(32)"`
	GitHubId         string  `json:"github_id" gorm:"column:github_id;index"`
	DiscordId        string  `json:"discord_id" gorm:"column:discord_id;index"`
	OidcId           string  `json:"oidc_id" gorm:"column:oidc_id;index"`
	WeChatId         string  `json:"wechat_id" gorm:"column:wechat_id;index"`
	TelegramId       string  `json:"telegram_id" gorm:"column:telegram_id;index"`
	VerificationCode string  `json:"verification_code" gorm:"-:all"`                         // this field is only for Email verification, don't save it to database!
	AccessToken      *string `json:"-" gorm:"type:char(32);column:access_token;uniqueIndex"` // this token is for system management
	Quota            int     `json:"quota" gorm:"type:int;default:0"`
	// TestQuota 是钱包内的「测试额度」子池余额，恒满足 0 <= TestQuota <= Quota。
	// 余额池 = Quota - TestQuota；扣减一律先扣测试额度、不足再扣余额池，
	// 因此日志写入时就能确定本行由哪个池承担（见 model/wallet_funding.go）。
	TestQuota int `json:"test_quota" gorm:"type:int;not null;default:0"`
	// IdentityTag 是持有人的身份口径，把测试额度拆成员工/测试人员/客户体验三类成本。
	// 空串 = 未分类。只能由专用接口写入，通用更新路径不得覆盖。
	IdentityTag string `json:"identity_tag" gorm:"type:varchar(32);not null;default:''"`
	UsedQuota   int    `json:"used_quota" gorm:"type:int;default:0;column:used_quota"` // used quota
	// SubscriptionRequestCount 仅统计真实使用订阅资金来源的调用，不包含购买、补扣或退款。
	SubscriptionRequestCount int64  `json:"subscription_request_count" gorm:"type:bigint;not null;default:0"`
	RequestCount             int    `json:"request_count" gorm:"type:int;default:0;"` // request number
	Group                    string `json:"group" gorm:"type:varchar(64);default:'default'"`
	AffCode                  string `json:"aff_code" gorm:"type:varchar(32);column:aff_code;uniqueIndex"`
	AffCount                 int    `json:"aff_count" gorm:"type:int;default:0;column:aff_count"`
	AffQuota                 int    `json:"aff_quota" gorm:"type:int;default:0;column:aff_quota"`           // 邀请剩余额度
	AffHistoryQuota          int    `json:"aff_history_quota" gorm:"type:int;default:0;column:aff_history"` // 邀请历史额度
	InviterId                int    `json:"inviter_id" gorm:"type:int;column:inviter_id;index"`
	OrgId                    int    `json:"org_id" gorm:"type:int;column:org_id;index;default:0"` // 所属企业（组织），0=无企业
	OrgName                  string `json:"org_name" gorm:"-"`                                    // 所属企业展示名（列表返回时回填，不落库）
	OrgQuotaLimit            int    `json:"org_quota_limit" gorm:"-"`                             // 企业子额度上限（列表返回时回填，0=不限，不落库）
	OrgQuotaUsed             int    `json:"org_quota_used" gorm:"-"`                              // 企业子额度已用（列表返回时回填，不落库）
	// CouponQuotaUsed 终生优惠券消耗，与 used_quota 同口径由消费日志写入时累加，
	// 列表/详情直接读列，不再聚合 logs。
	CouponQuotaUsed int            `json:"coupon_quota_used" gorm:"type:int;not null;default:0;column:coupon_quota_used"`
	DeletedAt       gorm.DeletedAt `gorm:"index"`
	LinuxDOId       string         `json:"linux_do_id" gorm:"column:linux_do_id;index"`
	Setting         string         `json:"setting" gorm:"type:text;column:setting"`
	// ModelDiscounts 按模型折扣（管理员或所属代理商配置，JSON：{"模型名":0.8}，值域 (0,1]）。
	// 空字符串 = 无折扣（原价）。仅 model_discounts 专用接口可写，通用更新路径不得覆盖。
	ModelDiscounts   string  `json:"model_discounts,omitempty" gorm:"type:text;column:model_discounts"`
	Remark           string  `json:"remark,omitempty" gorm:"type:varchar(255)" validate:"max=255"`
	TokenRate        float64 `json:"token_rate" gorm:"default:0;column:token_rate"`               // token 消耗费率（=渠道采购折扣/客户期望折扣），0=未设置（等效 1.0）
	ExpectedDiscount float64 `json:"expected_discount" gorm:"default:0;column:expected_discount"` // 客户期望折扣（费率分母），0=未设置；服务端由 采购/期望 反算 token_rate
	PurchaseDiscount float64 `json:"purchase_discount" gorm:"default:0;column:purchase_discount"` // 渠道采购折扣（费率分子），0=未设置；服务端由 采购/期望 反算 token_rate
	// AgentId 是所属代理商（agents.id），0 = 无代理归属。
	// 由注册时消费邀请码写入，是模型白名单的唯一依据：大于 0 时该用户只能调用
	// 代理商授权清单内的模型。与 model_discounts 同属权限字段，通用更新路径不得覆盖，
	// 否则用户自己 PUT 一个 agent_id=0 就能绕开白名单。仅注册绑定与删除代理商时解绑可写。
	AgentId int `json:"agent_id" gorm:"type:int;index;default:0;column:agent_id"`
	// 已废弃：recharge_discount / recharge_discount_code 两列曾是「折扣邀请码 + 充值立减」
	// 的落库字段，该功能已由按模型折扣取代。结构体不再声明这两个字段，GORM AutoMigrate
	// 不会删列，故它们作为孤儿列留在库里，无任何代码读写。
	AgentUsername    string                     `json:"agent_username" gorm:"-"`  // 所属代理商用户名（列表返回时回填，不落库）
	InviteCode       string                     `json:"invite_code" gorm:"-:all"` // 注册请求透传的邀请码，不落库
	StripeCustomer   string                     `json:"stripe_customer" gorm:"type:varchar(64);column:stripe_customer;index"`
	CreatedAt        int64                      `json:"created_at" gorm:"autoCreateTime;column:created_at;index"`
	LastLoginAt      int64                      `json:"last_login_at" gorm:"default:0;column:last_login_at"`
	AdminPermissions map[string]map[string]bool `json:"admin_permissions,omitempty" gorm:"-:all"`
}

func (user *User) ToBaseUser() *UserBase {
	cache := &UserBase{
		Id:             user.Id,
		Group:          user.Group,
		Quota:          user.Quota,
		Status:         user.Status,
		Username:       user.Username,
		Setting:        user.Setting,
		ModelDiscounts: user.ModelDiscounts,
		Email:          user.Email,
		OrgId:          user.OrgId,
		AgentId:        user.AgentId,
		SessionVersion: user.SessionVersion,
	}
	return cache
}

func (user *User) GetAccessToken() string {
	if user.AccessToken == nil {
		return ""
	}
	return *user.AccessToken
}

func (user *User) SetAccessToken(token string) {
	user.AccessToken = &token
}

func (user *User) GetSetting() dto.UserSetting {
	setting := dto.UserSetting{}
	if user.Setting != "" {
		err := common.Unmarshal([]byte(user.Setting), &setting)
		if err != nil {
			common.SysLog("failed to unmarshal setting: " + err.Error())
		}
	}
	return setting
}

func (user *User) SetSetting(setting dto.UserSetting) {
	settingBytes, err := common.Marshal(setting)
	if err != nil {
		common.SysLog("failed to marshal setting: " + err.Error())
		return
	}
	user.Setting = string(settingBytes)
}

// UpdateUserModelDiscounts 写入用户的按模型折扣 JSON（管理员专用），并刷新用户缓存。
// discountsJSON 为空字符串表示清空折扣（恢复原价）。
func UpdateUserModelDiscounts(userId int, discountsJSON string) error {
	if userId == 0 {
		return errors.New("id 为空！")
	}
	if err := DB.Model(&User{}).Where("id = ?", userId).Update("model_discounts", discountsJSON).Error; err != nil {
		return err
	}
	// 仅刷新该 hash 字段，不整条失效：quota 由原子增减路径维护，
	// 重建缓存可能回填入尚未批量落库的陈旧额度。
	return updateUserModelDiscountsCache(userId, discountsJSON)
}

func UpdateUserSetting(userId int, setting dto.UserSetting) error {
	if userId == 0 {
		return errors.New("id 为空！")
	}
	settingBytes, err := common.Marshal(setting)
	if err != nil {
		return err
	}
	settingValue := string(settingBytes)
	if err = DB.Model(&User{}).Where("id = ?", userId).Update("setting", settingValue).Error; err != nil {
		return err
	}
	return updateUserSettingCache(userId, settingValue)
}

// 根据用户角色生成默认的边栏配置
func generateDefaultSidebarConfigForRole(userRole int) string {
	defaultConfig := map[string]interface{}{}

	// 聊天区域 - 所有用户都可以访问
	defaultConfig["chat"] = map[string]interface{}{
		"enabled":    true,
		"playground": true,
		"chat":       true,
		"prompt":     true,
	}

	// 控制台区域 - 所有用户都可以访问
	defaultConfig["console"] = map[string]interface{}{
		"enabled":    true,
		"detail":     true,
		"token":      true,
		"log":        true,
		"midjourney": true,
		"task":       true,
	}

	// 个人中心区域 - 所有用户都可以访问
	defaultConfig["personal"] = map[string]interface{}{
		"enabled":      true,
		"topup":        true,
		"personal":     true,
		"organization": true,
	}

	// 管理员区域 - 根据角色决定
	if userRole == common.RoleAdminUser {
		// 管理员可以访问管理员区域，但不能访问系统设置
		defaultConfig["admin"] = map[string]interface{}{
			"enabled":      true,
			"channel":      true,
			"models":       true,
			"redemption":   true,
			"user":         true,
			"organization": true,
			"setting":      false, // 管理员不能访问系统设置
		}
	} else if userRole == common.RoleUserManager {
		// 用户管理员（运营）：仅开放用户管理入口
		defaultConfig["admin"] = map[string]interface{}{
			"enabled":      true,
			"channel":      false,
			"models":       false,
			"redemption":   false,
			"user":         true,
			"organization": false,
			"setting":      false,
			"subscription": false,
			"log":          false,
		}
	} else if userRole == common.RoleRootUser {
		// 超级管理员可以访问所有功能
		defaultConfig["admin"] = map[string]interface{}{
			"enabled":      true,
			"channel":      true,
			"models":       true,
			"redemption":   true,
			"user":         true,
			"organization": true,
			"setting":      true,
		}
	}
	// 普通用户不包含admin区域

	// 转换为JSON字符串
	configBytes, err := common.Marshal(defaultConfig)
	if err != nil {
		common.SysLog("生成默认边栏配置失败: " + err.Error())
		return ""
	}

	return string(configBytes)
}

// CheckUserExistOrDeleted check if user exist or deleted, if not exist, return false, nil, if deleted or exist, return true, nil
func CheckUserExistOrDeleted(username string, email string) (bool, error) {
	var user User

	// err := DB.Unscoped().First(&user, "username = ? or email = ?", username, email).Error
	// check email if empty
	var err error
	email = NormalizeEmail(email)
	if email == "" {
		err = DB.Unscoped().First(&user, "username = ?", username).Error
	} else {
		err = DB.Unscoped().First(&user, "username = ? or LOWER(email) = ?", username, email).Error
	}
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// not exist, return false, nil
			return false, nil
		}
		// other error, return false, err
		return false, err
	}
	// exist, return true, nil
	return true, nil
}

func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func emailQuery(tx *gorm.DB, email string) *gorm.DB {
	if tx == nil {
		tx = DB
	}
	return tx.Unscoped().Model(&User{}).Where("LOWER(email) = ?", NormalizeEmail(email))
}

func CountUsersByEmail(email string) (int64, error) {
	email = NormalizeEmail(email)
	if email == "" {
		return 0, nil
	}
	var count int64
	err := emailQuery(DB, email).Count(&count).Error
	return count, err
}

func IsEmailAvailable(email string, excludeUserID int) (bool, error) {
	email = NormalizeEmail(email)
	if email == "" {
		return true, nil
	}
	query := emailQuery(DB, email)
	if excludeUserID > 0 {
		query = query.Where("id <> ?", excludeUserID)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return false, err
	}
	return count == 0, nil
}

func EnsureEmailAvailable(email string, excludeUserID int) error {
	available, err := IsEmailAvailable(email, excludeUserID)
	if err != nil {
		return err
	}
	if !available {
		return ErrEmailAlreadyTaken
	}
	return nil
}

// NormalizePhone 归一化手机号：去空格/横线/括号，仅保留可选 + 前缀与数字。
func NormalizePhone(phone string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-', '(', ')':
			return -1
		}
		return r
	}, strings.TrimSpace(phone))
}

func IsPhoneAvailable(phone string, excludeUserID int) (bool, error) {
	phone = NormalizePhone(phone)
	if phone == "" {
		return true, nil
	}
	query := DB.Unscoped().Model(&User{}).Where("phone = ?", phone)
	if excludeUserID > 0 {
		query = query.Where("id <> ?", excludeUserID)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return false, err
	}
	return count == 0, nil
}

func EnsurePhoneAvailable(phone string, excludeUserID int) error {
	available, err := IsPhoneAvailable(phone, excludeUserID)
	if err != nil {
		return err
	}
	if !available {
		return ErrPhoneAlreadyTaken
	}
	return nil
}

// withNormalizedEmailLock serializes concurrent writers that target the same
// normalized email inside tx, so a "check then write" sequence cannot be raced
// by two transactions. It must be called inside an active transaction; the lock
// is scoped to that transaction and released on commit/rollback.
//
//   - PostgreSQL: transaction-level advisory lock keyed by the normalized email.
//   - MySQL (default REPEATABLE READ): a locking read that takes a next-key/gap
//     lock on the email index, blocking concurrent inserts of the same value.
//   - SQLite: no explicit lock; the single-writer model already serializes the
//     write, so a racing second write fails instead of duplicating.
//
// An empty email is allowed to repeat and needs no serialization.
func withNormalizedEmailLock(tx *gorm.DB, email string, fn func(tx *gorm.DB) error) error {
	email = NormalizeEmail(email)
	if email == "" {
		return fn(tx)
	}
	switch {
	case common.UsingMainDatabase(common.DatabaseTypePostgreSQL):
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", email).Error; err != nil {
			return err
		}
	case common.UsingMainDatabase(common.DatabaseTypeMySQL):
		var ids []int
		if err := tx.Raw("SELECT id FROM users WHERE email = ? FOR UPDATE", email).Scan(&ids).Error; err != nil {
			return err
		}
	}
	return fn(tx)
}

func GetMaxUserId() int {
	var user User
	DB.Unscoped().Last(&user)
	return user.Id
}

func GetAllUsers(pageInfo *common.PageInfo) (users []*User, total int64, err error) {
	// Start transaction
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	// Get total count within transaction
	err = tx.Unscoped().Model(&User{}).Count(&total).Error
	if err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	// Get paginated users within same transaction
	err = tx.Unscoped().Order("id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Omit("password", "access_token").Find(&users).Error
	if err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	// Commit transaction
	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}

	if err = AttachOrgNames(users); err != nil {
		return nil, 0, err
	}

	if err = AttachOrgMemberQuotas(users); err != nil {
		return nil, 0, err
	}

	if err = AttachAgentOwners(users); err != nil {
		return nil, 0, err
	}

	return users, total, nil
}

// SearchUsers 管理端用户检索。keyword/group/role/status 是常规筛选，
// agentKeyword 与 orgKeyword 按归属收窄：前者命中「代理商名下的人 + 其名下企业的成员」，
// 后者只命中「该企业的成员」，两者同时给出时取交集。
func SearchUsers(keyword string, group string, role *int, status *int, agentKeyword string, orgKeyword string, startIdx int, num int) ([]*User, int64, error) {
	var users []*User
	var total int64
	var err error

	// 开始事务
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	// 构建基础查询
	query := tx.Unscoped().Model(&User{})

	// 构建搜索条件
	likeCondition := "username LIKE ? OR email LIKE ? OR display_name LIKE ?"
	likeArgs := []interface{}{"%" + keyword + "%", "%" + keyword + "%", "%" + keyword + "%"}

	// 尝试将关键字转换为整数ID
	keywordInt, err := strconv.Atoi(keyword)
	if err == nil {
		// 如果是数字，同时搜索ID和其他字段
		likeCondition = "id = ? OR " + likeCondition
		likeArgs = append([]interface{}{keywordInt}, likeArgs...)
	}

	query = query.Where("("+likeCondition+")", likeArgs...)
	if group != "" {
		query = query.Where(commonGroupCol+" = ?", group)
	}
	if role != nil {
		query = query.Where("role = ?", *role)
	}
	if status != nil {
		if *status == -1 {
			query = query.Where("deleted_at IS NOT NULL")
		} else {
			query = query.Where("deleted_at IS NULL").Where("status = ?", *status)
		}
	}
	if agentKeyword != "" {
		// 代理商口径 = 归属其名下的人 + 其名下企业里的所有人。
		// users.agent_id 是企业绑定代理商时同步下来的快照，可能滞后于 org_members，
		// 因此企业成员一律按 org_members 再并一次，两条来源取并集。
		// 代理商以其归属账号的用户名/显示名匹配；内层 Unscoped 与外层一致，
		// 账号被软删后其发展的人仍可被检索。
		agentLike := "%" + agentKeyword + "%"
		agentScope := DB.Model(&Agent{}).Select("id").
			Where("user_id IN (?)", DB.Unscoped().Model(&User{}).Select("id").
				Where("username LIKE ? OR display_name LIKE ?", agentLike, agentLike))
		agentOrgMemberScope := DB.Model(&OrgMember{}).Select("user_id").
			Where("org_id IN (?)", DB.Model(&Organization{}).Select("id").Where("agent_id IN (?)", agentScope))
		query = query.Where("(agent_id IN (?) OR id IN (?))", agentScope, agentOrgMemberScope)
	}
	if orgKeyword != "" {
		// 企业口径只认 org_members（事实源），不看 users.org_id 快照。
		orgLike := "%" + orgKeyword + "%"
		orgScope := DB.Model(&Organization{}).Select("id").
			Where("name LIKE ? OR display_name LIKE ?", orgLike, orgLike)
		query = query.Where("id IN (?)", DB.Model(&OrgMember{}).Select("user_id").Where("org_id IN (?)", orgScope))
	}

	// 获取总数
	err = query.Count(&total).Error
	if err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	// 获取分页数据
	err = query.Omit("password", "access_token").Order("id desc").Limit(num).Offset(startIdx).Find(&users).Error
	if err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	// 提交事务
	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}

	if err = AttachOrgNames(users); err != nil {
		return nil, 0, err
	}

	if err = AttachOrgMemberQuotas(users); err != nil {
		return nil, 0, err
	}

	if err = AttachAgentOwners(users); err != nil {
		return nil, 0, err
	}

	return users, total, nil
}

// AttachOrgNames 为列表中的用户批量回填所属企业展示名（优先 display_name）：
// 一次查询企业表完成映射，无企业的用户保持空串。
func AttachOrgNames(users []*User) error {
	orgIds := make([]int, 0, 8)
	seen := make(map[int]bool, 8)
	for _, u := range users {
		if u.OrgId > 0 && !seen[u.OrgId] {
			seen[u.OrgId] = true
			orgIds = append(orgIds, u.OrgId)
		}
	}
	if len(orgIds) == 0 {
		return nil
	}
	var orgs []Organization
	if err := DB.Select("id, name, display_name").Where("id IN ?", orgIds).Find(&orgs).Error; err != nil {
		return err
	}
	names := make(map[int]string, len(orgs))
	for _, org := range orgs {
		if org.DisplayName != "" {
			names[org.Id] = org.DisplayName
		} else {
			names[org.Id] = org.Name
		}
	}
	for _, u := range users {
		u.OrgName = names[u.OrgId]
	}
	return nil
}

// AttachAgentOwners 为列表中归属代理商的用户批量回填代理商用户名：
// 先按去重后的 agent_id 查 agents 表拿到 user_id，再查用户表拿到用户名，避免 N+1。
// 代理商已被删除或归属用户不存在时保持空串。
func AttachAgentOwners(users []*User) error {
	agentSet := make(map[int]struct{}, len(users))
	agentIds := make([]int, 0, len(users))
	for _, u := range users {
		if u.AgentId <= 0 {
			continue
		}
		if _, ok := agentSet[u.AgentId]; !ok {
			agentSet[u.AgentId] = struct{}{}
			agentIds = append(agentIds, u.AgentId)
		}
	}
	if len(agentIds) == 0 {
		return nil
	}
	var agents []Agent
	if err := DB.Select("id, user_id").Where("id IN ?", agentIds).Find(&agents).Error; err != nil {
		return err
	}
	if len(agents) == 0 {
		return nil
	}
	ownerIdByAgent := make(map[int]int, len(agents))
	idSet := make(map[int]struct{}, len(agents))
	ownerIds := make([]int, 0, len(agents))
	for _, a := range agents {
		ownerIdByAgent[a.Id] = a.UserId
		if _, ok := idSet[a.UserId]; !ok {
			idSet[a.UserId] = struct{}{}
			ownerIds = append(ownerIds, a.UserId)
		}
	}
	var owners []User
	if err := DB.Select("id, username").Where("id IN ?", ownerIds).Find(&owners).Error; err != nil {
		return err
	}
	nameById := make(map[int]string, len(owners))
	for _, o := range owners {
		nameById[o.Id] = o.Username
	}
	for _, u := range users {
		if ownerId, ok := ownerIdByAgent[u.AgentId]; ok {
			u.AgentUsername = nameById[ownerId]
		}
	}
	return nil
}

// AttachOrgMemberQuotas 为列表中的企业成员批量回填子额度上限与用量（org_members）：
// 一次查询完成映射，无企业或无成员记录的用户保持零值。
// 成员可能存有历史多企业记录，只取 (user_id, org_id) 与用户归属快照匹配的那条。
func AttachOrgMemberQuotas(users []*User) error {
	userIds := make([]int, 0, len(users))
	orgIds := make([]int, 0, 8)
	want := make(map[int]int, len(users))
	seenOrg := make(map[int]bool, 8)
	for _, u := range users {
		if u.OrgId <= 0 {
			continue
		}
		userIds = append(userIds, u.Id)
		want[u.Id] = u.OrgId
		if !seenOrg[u.OrgId] {
			seenOrg[u.OrgId] = true
			orgIds = append(orgIds, u.OrgId)
		}
	}
	if len(userIds) == 0 {
		return nil
	}
	var members []OrgMember
	if err := DB.Where("user_id IN ? AND org_id IN ?", userIds, orgIds).
		Find(&members).Error; err != nil {
		return err
	}
	byUser := make(map[int]*OrgMember, len(members))
	for i := range members {
		if want[members[i].UserId] == members[i].OrgId {
			byUser[members[i].UserId] = &members[i]
		}
	}
	for _, u := range users {
		if m := byUser[u.Id]; m != nil {
			u.OrgQuotaLimit = m.QuotaLimit
			u.OrgQuotaUsed = m.QuotaUsed
		}
	}
	return nil
}

// IncreaseUserCouponQuotaUsed 累加用户终生优惠券消耗：券消费日志写入时调用一次，
// 与 used_quota 同口径维护，列表/详情直接读列。
func IncreaseUserCouponQuotaUsed(id int, quota int64) {
	if id <= 0 || quota == 0 {
		return
	}
	if err := DB.Model(&User{}).Where("id = ?", id).
		Update("coupon_quota_used", gorm.Expr("coupon_quota_used + ?", quota)).Error; err != nil {
		common.SysLog("failed to increase user coupon quota used: " + err.Error())
	}
}

// GetUserNamesByIds 批量查询 用户 ID → 用户名，供管理员跨用户列表展示归属。
// 缺失的 ID 不会出现在返回 map 中，由调用方决定回落展示。
func GetUserNamesByIds(ids []int) (map[int]string, error) {
	names := make(map[int]string, len(ids))
	if len(ids) == 0 {
		return names, nil
	}
	var rows []struct {
		Id       int
		Username string
	}
	err := DB.Model(&User{}).Select("id, username").Where("id IN ?", ids).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		names[row.Id] = row.Username
	}
	return names, nil
}

// GetUserByUsername 按用户名精确读取账号（企业邀请既有用户时使用）。
// 不回密码与 access_token；软删除的账号不可被邀请，因此不加 Unscoped。
// 未找到返回 gorm.ErrRecordNotFound。
func GetUserByUsername(username string) (*User, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var user User
	if err := DB.Omit("password", "access_token").Where("username = ?", username).First(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func GetUserById(id int, selectAll bool) (*User, error) {
	if id == 0 {
		return nil, errors.New("id 为空！")
	}
	user := User{Id: id}
	var err error = nil
	if selectAll {
		err = DB.First(&user, "id = ?", id).Error
	} else {
		err = DB.Omit("password", "access_token").First(&user, "id = ?", id).Error
	}
	return &user, err
}

// AutoDisableUserIfEnabled 仅当用户当前为启用状态且非 root 时，原子地置为系统自动禁用。
// 条件更新保证：不会覆盖管理员的手动禁用（status=2），也不会禁用 root；
// 返回是否实际发生了状态变更，供调用方在并发触发下去重缓存失效与审计写入。
func AutoDisableUserIfEnabled(userId int) (bool, error) {
	if userId == 0 {
		return false, errors.New("id 为空！")
	}
	result := DB.Model(&User{}).
		Where("id = ? AND status = ? AND role <> ?", userId, common.UserStatusEnabled, common.RoleRootUser).
		Update("status", common.UserStatusAutoDisabled)
	return result.RowsAffected > 0, result.Error
}

func GetUserIdByAffCode(affCode string) (int, error) {
	if affCode == "" {
		return 0, errors.New("affCode 为空！")
	}
	var user User
	err := DB.Select("id").First(&user, "aff_code = ?", affCode).Error
	return user.Id, err
}

func DeleteUserById(id int) (err error) {
	if id == 0 {
		return errors.New("id 为空！")
	}
	user := User{Id: id}
	return user.Delete()
}

func HardDeleteUserById(id int) error {
	if id == 0 {
		return errors.New("id 为空！")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := deleteUserOAuthBindingsByUserId(tx, id); err != nil {
			return err
		}
		return tx.Unscoped().Delete(&User{}, "id = ?", id).Error
	})
}

func inviteUser(inviterId int) (err error) {
	user, err := GetUserById(inviterId, true)
	if err != nil {
		return err
	}
	user.AffCount++
	user.AffQuota += common.QuotaForInviter
	user.AffHistoryQuota += common.QuotaForInviter
	return DB.Save(user).Error
}

func (user *User) TransferAffQuotaToQuota(quota int) error {
	// 检查quota是否小于最小额度
	if float64(quota) < common.QuotaPerUnit {
		return fmt.Errorf("转移额度最小为%s！", logger.LogQuota(int(common.QuotaPerUnit)))
	}

	// 开始数据库事务
	tx := DB.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	defer tx.Rollback() // 确保在函数退出时事务能回滚

	// 加锁查询用户以确保数据一致性
	err := lockForUpdate(tx).First(&user, user.Id).Error
	if err != nil {
		return err
	}

	// 再次检查用户的AffQuota是否足够
	if user.AffQuota < quota {
		return errors.New("邀请额度不足！")
	}

	// 更新用户额度
	user.AffQuota -= quota
	user.Quota += quota

	// 保存用户状态
	if err := tx.Save(user).Error; err != nil {
		return err
	}

	// 提交事务
	return tx.Commit().Error
}

func (user *User) prepareForInsert(tx *gorm.DB) error {
	user.Email = NormalizeEmail(user.Email)
	if err := ensureEmailAvailableWithTx(tx, user.Email, 0); err != nil {
		return err
	}
	if user.Password == "" {
		return nil
	}
	var err error
	user.Password, err = common.Password2Hash(user.Password)
	return err
}

// BindEmailToUser atomically checks email availability and assigns it to the
// user, serializing concurrent binds of the same email so two accounts cannot
// end up sharing one address. The email is normalized before check and store.
func BindEmailToUser(user *User, email string) error {
	email = NormalizeEmail(email)
	if err := DB.Transaction(func(tx *gorm.DB) error {
		return withNormalizedEmailLock(tx, email, func(tx *gorm.DB) error {
			if err := ensureEmailAvailableWithTx(tx, email, user.Id); err != nil {
				return err
			}
			user.Email = email
			return user.UpdateWithTx(tx, false)
		})
	}); err != nil {
		return err
	}
	return updateUserCache(*user)
}

func ensureEmailAvailableWithTx(tx *gorm.DB, email string, excludeUserID int) error {
	email = NormalizeEmail(email)
	if email == "" {
		return nil
	}
	query := emailQuery(tx, email)
	if excludeUserID > 0 {
		query = query.Where("id <> ?", excludeUserID)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrEmailAlreadyTaken
	}
	return nil
}

func (user *User) Insert(inviterId int) error {
	if err := DB.Transaction(func(tx *gorm.DB) error {
		return withNormalizedEmailLock(tx, user.Email, func(tx *gorm.DB) error {
			if err := user.prepareForInsert(tx); err != nil {
				return err
			}
			user.Quota = common.QuotaForNewUser
			user.AffCode = common.GetRandomString(4)

			// 初始化用户设置，包括默认的边栏配置
			if user.Setting == "" {
				defaultSetting := dto.UserSetting{}
				// 这里暂时不设置SidebarModules，因为需要在用户创建后根据角色设置
				user.SetSetting(defaultSetting)
			}

			return tx.Create(user).Error
		})
	}); err != nil {
		return err
	}

	user.finishInsert(inviterId)
	return nil
}

func (user *User) finishInsert(inviterId int) {
	// 用户创建成功后，根据角色初始化边栏配置
	// 需要重新获取用户以确保有正确的ID和Role
	var createdUser User
	if err := DB.Where("username = ?", user.Username).First(&createdUser).Error; err == nil {
		// 生成基于角色的默认边栏配置
		defaultSidebarConfig := generateDefaultSidebarConfigForRole(createdUser.Role)
		if defaultSidebarConfig != "" {
			currentSetting := createdUser.GetSetting()
			currentSetting.SidebarModules = defaultSidebarConfig
			createdUser.SetSetting(currentSetting)
			createdUser.Update(false)
			common.SysLog(fmt.Sprintf("为新用户 %s (角色: %d) 初始化边栏配置", createdUser.Username, createdUser.Role))
		}
	}

	if common.QuotaForNewUser > 0 {
		RecordLog(user.Id, LogTypeSystem, fmt.Sprintf("新用户注册赠送 %s", logger.LogQuota(common.QuotaForNewUser)))
	}
	if inviterId != 0 && operation_setting.IsPaymentComplianceConfirmed() {
		if common.QuotaForInvitee > 0 {
			_ = IncreaseUserQuota(user.Id, common.QuotaForInvitee, true)
			RecordLog(user.Id, LogTypeSystem, fmt.Sprintf("使用邀请码赠送 %s", logger.LogQuota(common.QuotaForInvitee)))
		}
		if common.QuotaForInviter > 0 {
			//_ = IncreaseUserQuota(inviterId, common.QuotaForInviter)
			RecordLog(inviterId, LogTypeSystem, fmt.Sprintf("邀请用户赠送 %s", logger.LogQuota(common.QuotaForInviter)))
			_ = inviteUser(inviterId)
		}
	}
}

func (user *User) FinishInsert(inviterId int) {
	user.finishInsert(inviterId)
}

// InsertWithTx inserts a new user within an existing transaction.
// This is used for OAuth registration where user creation and binding need to be atomic.
// Post-creation tasks (sidebar config, logs, inviter rewards) are handled after the transaction commits.
func (user *User) InsertWithTx(tx *gorm.DB, inviterId int) error {
	return withNormalizedEmailLock(tx, user.Email, func(tx *gorm.DB) error {
		if err := user.prepareForInsert(tx); err != nil {
			return err
		}
		user.Quota = common.QuotaForNewUser
		user.AffCode = common.GetRandomString(4)

		// 初始化用户设置
		if user.Setting == "" {
			defaultSetting := dto.UserSetting{}
			user.SetSetting(defaultSetting)
		}

		return tx.Create(user).Error
	})
}

// FinalizeOAuthUserCreation performs post-transaction tasks for OAuth user creation.
// This should be called after the transaction commits successfully.
func (user *User) FinalizeOAuthUserCreation(inviterId int) {
	// 用户创建成功后，根据角色初始化边栏配置
	var createdUser User
	if err := DB.Where("id = ?", user.Id).First(&createdUser).Error; err == nil {
		defaultSidebarConfig := generateDefaultSidebarConfigForRole(createdUser.Role)
		if defaultSidebarConfig != "" {
			currentSetting := createdUser.GetSetting()
			currentSetting.SidebarModules = defaultSidebarConfig
			createdUser.SetSetting(currentSetting)
			createdUser.Update(false)
			common.SysLog(fmt.Sprintf("为新用户 %s (角色: %d) 初始化边栏配置", createdUser.Username, createdUser.Role))
		}
	}

	if common.QuotaForNewUser > 0 {
		RecordLog(user.Id, LogTypeSystem, fmt.Sprintf("新用户注册赠送 %s", logger.LogQuota(common.QuotaForNewUser)))
	}
	if inviterId != 0 && operation_setting.IsPaymentComplianceConfirmed() {
		if common.QuotaForInvitee > 0 {
			_ = IncreaseUserQuota(user.Id, common.QuotaForInvitee, true)
			RecordLog(user.Id, LogTypeSystem, fmt.Sprintf("使用邀请码赠送 %s", logger.LogQuota(common.QuotaForInvitee)))
		}
		if common.QuotaForInviter > 0 {
			RecordLog(inviterId, LogTypeSystem, fmt.Sprintf("邀请用户赠送 %s", logger.LogQuota(common.QuotaForInviter)))
			_ = inviteUser(inviterId)
		}
	}
}

func (user *User) Update(updatePassword bool) error {
	if err := user.UpdateWithTx(DB, updatePassword); err != nil {
		return err
	}
	cacheErr := updateUserCache(*user)
	if updatePassword {
		common.NotifyYunControlPasswordChanged(user.Id)
		// 改密后旧会话必须立刻失效：缓存里的凭证版本不能等 TTL 过期，
		// 因此在字段级刷新之后整键删掉，下次鉴权回源读到新版本。
		if err := invalidateUserCache(user.Id); err != nil {
			common.SysLog("failed to invalidate user cache after password change: " + err.Error())
		}
	}
	return cacheErr
}

func (user *User) UpdateWithTx(tx *gorm.DB, updatePassword bool) error {
	var err error
	if updatePassword {
		user.Password, err = common.Password2Hash(user.Password)
		if err != nil {
			return err
		}
	}
	newUser := *user
	current := User{}
	if err = tx.First(&current, user.Id).Error; err != nil {
		return err
	}
	// model_discounts 与 agent_id 同属资金/权限相关字段：通用更新路径（管理员 PUT /api/user/）
	// 不得覆盖，否则请求体里带上该字段就能绕过专用接口的校验与审计。
	// coupon_quota_used 同理：只能由券消费日志累加，通用更新不得改写。
	// session_version 只能由改密自增，通用更新不得改写，否则能伪造一个仍然有效的旧会话版本。
	// identity_tag 同理：只能由专用接口写入，否则统计口径可被通用更新绕过审计改写。
	if err = tx.Model(&current).Omit("quota", "used_quota", "request_count", "subscription_request_count", "coupon_quota_used", "model_discounts", "agent_id", "session_version", "identity_tag").Updates(newUser).Error; err != nil {
		return err
	}
	if updatePassword {
		if err = tx.Model(&current).Update("session_version", gorm.Expr("session_version + 1")).Error; err != nil {
			return err
		}
	}
	return tx.First(user, user.Id).Error
}

func (user *User) Edit(updatePassword bool) error {
	if err := user.EditWithTx(DB, updatePassword); err != nil {
		return err
	}
	cacheErr := updateUserCache(*user)
	if updatePassword {
		common.NotifyYunControlPasswordChanged(user.Id)
		if err := invalidateUserCache(user.Id); err != nil {
			common.SysLog("failed to invalidate user cache after password change: " + err.Error())
		}
	}
	return cacheErr
}

func (user *User) EditWithTx(tx *gorm.DB, updatePassword bool) error {
	var err error
	if updatePassword {
		user.Password, err = common.Password2Hash(user.Password)
		if err != nil {
			return err
		}
	}

	newUser := *user
	updates := map[string]interface{}{
		"username":     newUser.Username,
		"display_name": newUser.DisplayName,
		"group":        newUser.Group,
		"remark":       newUser.Remark,
		"role":         newUser.Role,
	}
	if updatePassword {
		updates["password"] = newUser.Password
		updates["session_version"] = gorm.Expr("session_version + 1")
	}

	current := User{}
	if err = tx.First(&current, user.Id).Error; err != nil {
		return err
	}
	if err = tx.Model(&current).Updates(updates).Error; err != nil {
		return err
	}
	return tx.First(user, user.Id).Error
}

func (user *User) ClearBinding(bindingType string) error {
	if user.Id == 0 {
		return errors.New("user id is empty")
	}

	bindingColumnMap := map[string]string{
		"email":    "email",
		"github":   "github_id",
		"discord":  "discord_id",
		"oidc":     "oidc_id",
		"wechat":   "wechat_id",
		"telegram": "telegram_id",
		"linuxdo":  "linux_do_id",
	}

	column, ok := bindingColumnMap[bindingType]
	if !ok {
		return errors.New("invalid binding type")
	}

	if err := DB.Model(&User{}).Where("id = ?", user.Id).Update(column, "").Error; err != nil {
		return err
	}

	if err := DB.Where("id = ?", user.Id).First(user).Error; err != nil {
		return err
	}

	return updateUserCache(*user)
}

func (user *User) Delete() error {
	if user.Id == 0 {
		return errors.New("id 为空！")
	}
	if err := DB.Delete(user).Error; err != nil {
		return err
	}

	// 清除缓存
	return invalidateUserCache(user.Id)
}

func (user *User) HardDelete() error {
	if user.Id == 0 {
		return errors.New("id 为空！")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := deleteUserOAuthBindingsByUserId(tx, user.Id); err != nil {
			return err
		}
		return tx.Unscoped().Delete(user).Error
	})
}

// ValidateAndFill check password & user status
func (user *User) ValidateAndFill() (err error) {
	// When querying with struct, GORM will only query with non-zero fields,
	// that means if your field's value is 0, '', false or other zero values,
	// it won't be used to build query conditions
	password := user.Password
	username := strings.TrimSpace(user.Username)
	if username == "" || password == "" {
		return ErrUserEmptyCredentials
	}
	// find by username or email
	err = DB.Where("username = ? OR email = ?", username, username).First(user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrInvalidCredentials
		}
		return fmt.Errorf("%w: %v", ErrDatabase, err)
	}
	if user.Password == "" {
		return ErrInvalidCredentials
	}
	okay := common.ValidatePasswordAndHash(password, user.Password)
	if !okay || user.Status != common.UserStatusEnabled {
		return ErrInvalidCredentials
	}
	return nil
}

func (user *User) FillUserById() error {
	if user.Id == 0 {
		return errors.New("id 为空！")
	}
	DB.Where(User{Id: user.Id}).First(user)
	return nil
}

func (user *User) FillUserByEmail() error {
	if user.Email == "" {
		return errors.New("email 为空！")
	}
	DB.Where(User{Email: user.Email}).First(user)
	return nil
}

func (user *User) FillUserByGitHubId() error {
	if user.GitHubId == "" {
		return errors.New("GitHub id 为空！")
	}
	DB.Where(User{GitHubId: user.GitHubId}).First(user)
	return nil
}

// UpdateGitHubId updates the user's GitHub ID (used for migration from login to numeric ID)
func (user *User) UpdateGitHubId(newGitHubId string) error {
	if user.Id == 0 {
		return errors.New("user id is empty")
	}
	return DB.Model(user).Update("github_id", newGitHubId).Error
}

func (user *User) FillUserByDiscordId() error {
	if user.DiscordId == "" {
		return errors.New("discord id 为空！")
	}
	DB.Where(User{DiscordId: user.DiscordId}).First(user)
	return nil
}

func (user *User) FillUserByOidcId() error {
	if user.OidcId == "" {
		return errors.New("oidc id 为空！")
	}
	DB.Where(User{OidcId: user.OidcId}).First(user)
	return nil
}

func (user *User) FillUserByWeChatId() error {
	if user.WeChatId == "" {
		return errors.New("WeChat id 为空！")
	}
	DB.Where(User{WeChatId: user.WeChatId}).First(user)
	return nil
}

func (user *User) FillUserByTelegramId() error {
	if user.TelegramId == "" {
		return errors.New("Telegram id 为空！")
	}
	err := DB.Where(User{TelegramId: user.TelegramId}).First(user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return errors.New("该 Telegram 账户未绑定")
	}
	return nil
}

func IsEmailAlreadyTaken(email string) bool {
	count, err := CountUsersByEmail(email)
	return err == nil && count > 0
}

func GetUniqueUserByEmail(email string) (*User, error) {
	email = NormalizeEmail(email)
	if email == "" {
		return nil, ErrEmailNotFound
	}
	var users []User
	if err := DB.Where("LOWER(email) = ?", email).Limit(2).Find(&users).Error; err != nil {
		return nil, err
	}
	switch len(users) {
	case 0:
		return nil, ErrEmailNotFound
	case 1:
		return &users[0], nil
	default:
		return nil, ErrEmailAmbiguous
	}
}

func IsWeChatIdAlreadyTaken(wechatId string) bool {
	return DB.Unscoped().Where("wechat_id = ?", wechatId).Find(&User{}).RowsAffected == 1
}

func IsGitHubIdAlreadyTaken(githubId string) bool {
	return DB.Unscoped().Where("github_id = ?", githubId).Find(&User{}).RowsAffected == 1
}

func IsDiscordIdAlreadyTaken(discordId string) bool {
	return DB.Unscoped().Where("discord_id = ?", discordId).Find(&User{}).RowsAffected == 1
}

func IsOidcIdAlreadyTaken(oidcId string) bool {
	return DB.Where("oidc_id = ?", oidcId).Find(&User{}).RowsAffected == 1
}

func IsTelegramIdAlreadyTaken(telegramId string) bool {
	return DB.Unscoped().Where("telegram_id = ?", telegramId).Find(&User{}).RowsAffected == 1
}

func ResetUserPasswordByEmail(email string, password string) error {
	if email == "" || password == "" {
		return errors.New("邮箱地址或密码为空！")
	}
	user, err := GetUniqueUserByEmail(email)
	if err != nil {
		return err
	}
	hashedPassword, err := common.Password2Hash(password)
	if err != nil {
		return err
	}
	err = DB.Model(&User{}).Where("id = ?", user.Id).Updates(map[string]interface{}{
		"password":        hashedPassword,
		"session_version": gorm.Expr("session_version + 1"),
	}).Error
	if err == nil {
		common.NotifyYunControlPasswordChanged(user.Id)
		if cacheErr := invalidateUserCache(user.Id); cacheErr != nil {
			common.SysLog("failed to invalidate user cache after password reset: " + cacheErr.Error())
		}
	}
	return err
}

// GetUserSessionVersion 读取用户当前的登录凭证版本，登录时写进会话。
// 每次登录都回源读一次，避免登录方传入的用户结构体只带了部分列而写入过期版本。
func GetUserSessionVersion(userId int) (int, error) {
	var user User
	if err := DB.Select("session_version").First(&user, "id = ?", userId).Error; err != nil {
		return 0, err
	}
	return user.SessionVersion, nil
}

func IsAdmin(userId int) bool {
	if userId == 0 {
		return false
	}
	var user User
	err := DB.Where("id = ?", userId).Select("role").Find(&user).Error
	if err != nil {
		common.SysLog("no such user " + err.Error())
		return false
	}
	return user.Role >= common.RoleAdminUser
}

// GetUsernamesByIDs 批量获取用户 ID → 用户名映射（不存在的用户不出现在结果中）
func GetUsernamesByIDs(ids []int) (map[int]string, error) {
	result := make(map[int]string, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	var users []User
	if err := DB.Where("id IN ?", ids).Select("id", "username").Find(&users).Error; err != nil {
		return nil, err
	}
	for _, u := range users {
		result[u.Id] = u.Username
	}
	return result, nil
}

func ValidateAccessToken(token string) (*User, error) {
	if token == "" {
		return nil, nil
	}
	token = strings.Replace(token, "Bearer ", "", 1)
	user := &User{}
	err := DB.Where("access_token = ?", token).First(user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("%w: %v", ErrDatabase, err)
	}
	return user, nil
}

// GetUserQuota gets quota from Redis first, falls back to DB if needed
func GetUserQuota(id int, fromDB bool) (quota int, err error) {
	defer func() {
		// Update Redis cache asynchronously on successful DB read
		if shouldUpdateRedis(fromDB, err) {
			gopool.Go(func() {
				if err := updateUserQuotaCache(id, quota); err != nil {
					common.SysLog("failed to update user quota cache: " + err.Error())
				}
			})
		}
	}()
	if !fromDB && common.RedisEnabled {
		quota, err := getUserQuotaCache(id)
		if err == nil {
			return quota, nil
		}
		// Don't return error - fall through to DB
	}
	fromDB = true
	err = DB.Model(&User{}).Where("id = ?", id).Select("quota").Find(&quota).Error
	if err != nil {
		return 0, err
	}

	return quota, nil
}

func GetUserUsedQuota(id int) (quota int, err error) {
	err = DB.Model(&User{}).Where("id = ?", id).Select("used_quota").Find(&quota).Error
	return quota, err
}

func GetUserEmail(id int) (email string, err error) {
	err = DB.Model(&User{}).Where("id = ?", id).Select("email").Find(&email).Error
	return email, err
}

// GetUserGroup gets group from Redis first, falls back to DB if needed
func GetUserGroup(id int, fromDB bool) (group string, err error) {
	defer func() {
		// Update Redis cache asynchronously on successful DB read
		if shouldUpdateRedis(fromDB, err) {
			gopool.Go(func() {
				if err := updateUserGroupCache(id, group); err != nil {
					common.SysLog("failed to update user group cache: " + err.Error())
				}
			})
		}
	}()
	if !fromDB && common.RedisEnabled {
		group, err := getUserGroupCache(id)
		if err == nil {
			return group, nil
		}
		// Don't return error - fall through to DB
	}
	fromDB = true
	err = DB.Model(&User{}).Where("id = ?", id).Select(commonGroupCol).Find(&group).Error
	if err != nil {
		return "", err
	}

	return group, nil
}

// GetUserSetting gets setting from Redis first, falls back to DB if needed
func GetUserSetting(id int, fromDB bool) (settingMap dto.UserSetting, err error) {
	var setting string
	defer func() {
		// Update Redis cache asynchronously on successful DB read
		if shouldUpdateRedis(fromDB, err) {
			gopool.Go(func() {
				if err := updateUserSettingCache(id, setting); err != nil {
					common.SysLog("failed to update user setting cache: " + err.Error())
				}
			})
		}
	}()
	if !fromDB && common.RedisEnabled {
		setting, err := getUserSettingCache(id)
		if err == nil {
			return setting, nil
		}
		// Don't return error - fall through to DB
	}
	fromDB = true
	// can be nil setting
	var safeSetting sql.NullString
	err = DB.Model(&User{}).Where("id = ?", id).Select("setting").Find(&safeSetting).Error
	if err != nil {
		return settingMap, err
	}
	if safeSetting.Valid {
		setting = safeSetting.String
	} else {
		setting = ""
	}
	userBase := &UserBase{
		Setting: setting,
	}
	return userBase.GetSetting(), nil
}

// IncreaseUserQuota 回补钱包余额池（test_quota 不变）。
// 需要按原扣减对称回补测试额度时必须改用 RefundUserWallet。
func IncreaseUserQuota(id int, quota int, db bool) (err error) {
	if quota < 0 {
		return errors.New("quota 不能为负数！")
	}
	return RefundUserWallet(id, quota, 0, db)
}

// DecreaseUserQuota 扣减钱包（先扣测试额度、不足再扣余额池），丢弃拆分。
// 需要把拆分写入日志时必须改用 ChargeUserWallet。
func DecreaseUserQuota(id int, quota int, db bool) (err error) {
	if quota < 0 {
		return errors.New("quota 不能为负数！")
	}
	_, err = ChargeUserWallet(id, quota, db)
	return err
}

func DeltaUpdateUserQuota(id int, delta int) (err error) {
	if delta == 0 {
		return nil
	}
	if delta > 0 {
		return IncreaseUserQuota(id, delta, false)
	} else {
		return DecreaseUserQuota(id, -delta, false)
	}
}

//func GetRootUserEmail() (email string) {
//	DB.Model(&User{}).Where("role = ?", common.RoleRootUser).Select("email").Find(&email)
//	return email
//}

func GetRootUser() (user *User) {
	DB.Where("role = ?", common.RoleRootUser).First(&user)
	return user
}

func UpdateUserLastLoginAt(id int) {
	if err := DB.Model(&User{}).Where("id = ?", id).Update("last_login_at", common.GetTimestamp()).Error; err != nil {
		common.SysLog("failed to update user last_login_at: " + err.Error())
	}
}

// UpdateUserUsedQuotaAndRequestCount 保留普通钱包消费入口，每次调用累计金额和一个请求。
func UpdateUserUsedQuotaAndRequestCount(id int, quota int) {
	UpdateUserConsumption(id, quota, false, false, true)
}

// UpdateUserConsumption 按实际资金来源分别统计钱包金额和调用次数。
// subscription/organization 为真时不累计钱包总用量（企业池实付不属于个人钱包）；
// 订阅次数只认订阅，企业付费仅计请求次数。countRequest 仅在真实调用完成时为真，差额修正不能计数。
func UpdateUserConsumption(id int, quota int, subscription bool, organization bool, countRequest bool) {
	requestCount, subscriptionCount := 0, 0
	if subscription || organization {
		quota = 0
	}
	if countRequest {
		requestCount = 1
		if subscription {
			subscriptionCount = 1
		}
	}
	if quota == 0 && requestCount == 0 {
		return
	}
	if common.BatchUpdateEnabled {
		if quota != 0 {
			addNewRecord(BatchUpdateTypeUsedQuota, id, quota)
		}
		if requestCount != 0 {
			addNewRecord(BatchUpdateTypeRequestCount, id, requestCount)
		}
		if subscriptionCount != 0 {
			addNewRecord(BatchUpdateTypeSubscriptionRequestCount, id, subscriptionCount)
		}
		return
	}
	updateUserUsedQuotaAndRequestCount(id, quota, requestCount, subscriptionCount)
}

// DecreaseUserUsedQuota reduces used_quota by the given amount (for refunds).
// Unlike UpdateUserUsedQuotaAndRequestCount, this does not affect request_count.
func DecreaseUserUsedQuota(id int, quota int) {
	if quota <= 0 {
		return
	}
	if common.BatchUpdateEnabled {
		addNewRecord(BatchUpdateTypeUsedQuota, id, -quota)
		return
	}
	updateUserUsedQuota(id, -quota)
}

// updateUserUsedQuotaAndRequestCount 在一次更新中累计金额、总请求和套餐请求；省略套餐增量兼容旧调用。
func updateUserUsedQuotaAndRequestCount(id int, quota int, count int, subscriptionCounts ...int) {
	subscriptionCount := 0
	if len(subscriptionCounts) > 0 {
		subscriptionCount = subscriptionCounts[0]
	}
	err := DB.Model(&User{}).Where("id = ?", id).Updates(
		map[string]interface{}{
			"used_quota":                 gorm.Expr("used_quota + ?", quota),
			"request_count":              gorm.Expr("request_count + ?", count),
			"subscription_request_count": gorm.Expr("subscription_request_count + ?", subscriptionCount),
		},
	).Error
	if err != nil {
		common.SysLog("failed to update user used quota and request count: " + err.Error())
		return
	}

	//// 更新缓存
	//if err := invalidateUserCache(id); err != nil {
	//	common.SysError("failed to invalidate user cache: " + err.Error())
	//}
}

func updateUserQuotaUsedQuotaAndRequestCount(id int, quota int, usedQuota int, requestCount int, subscriptionCounts ...int) {
	subscriptionCount := 0
	if len(subscriptionCounts) > 0 {
		subscriptionCount = subscriptionCounts[0]
	}
	if quota == 0 && usedQuota == 0 && requestCount == 0 && subscriptionCount == 0 {
		return
	}

	err := DB.Model(&User{}).Where("id = ?", id).Updates(
		map[string]interface{}{
			"quota":                      gorm.Expr("quota + ?", quota),
			"used_quota":                 gorm.Expr("used_quota + ?", usedQuota),
			"request_count":              gorm.Expr("request_count + ?", requestCount),
			"subscription_request_count": gorm.Expr("subscription_request_count + ?", subscriptionCount),
		},
	).Error
	if err != nil {
		common.SysLog("failed to batch update user quota, used quota and request count: " + err.Error())
	}
}

func updateUserUsedQuota(id int, quota int) {
	err := DB.Model(&User{}).Where("id = ?", id).Updates(
		map[string]interface{}{
			"used_quota": gorm.Expr("used_quota + ?", quota),
		},
	).Error
	if err != nil {
		common.SysLog("failed to update user used quota: " + err.Error())
	}
}

func updateUserRequestCount(id int, count int) {
	err := DB.Model(&User{}).Where("id = ?", id).Update("request_count", gorm.Expr("request_count + ?", count)).Error
	if err != nil {
		common.SysLog("failed to update user request count: " + err.Error())
	}
}

// GetUsernameById gets username from Redis first, falls back to DB if needed
func GetUsernameById(id int, fromDB bool) (username string, err error) {
	defer func() {
		// Update Redis cache asynchronously on successful DB read
		if shouldUpdateRedis(fromDB, err) {
			gopool.Go(func() {
				if err := updateUserNameCache(id, username); err != nil {
					common.SysLog("failed to update user name cache: " + err.Error())
				}
			})
		}
	}()
	if !fromDB && common.RedisEnabled {
		username, err := getUserNameCache(id)
		if err == nil {
			return username, nil
		}
		// Don't return error - fall through to DB
	}
	fromDB = true
	err = DB.Model(&User{}).Where("id = ?", id).Select("username").Find(&username).Error
	if err != nil {
		return "", err
	}

	return username, nil
}

// GetUsernameAndGroupById returns both username and group for a user in a single query.
// Used by log recording functions that need the group for filtering.
func GetUsernameAndGroupById(id int) (username string, group string) {
	if common.RedisEnabled {
		username, err := getUserNameCache(id)
		if err == nil {
			group, err = getUserGroupCache(id)
			if err == nil {
				return username, group
			}
			// username cached but group not, fall through to DB for both
		}
	}
	var result struct {
		Username string
		Group    string
	}
	err := DB.Model(&User{}).Where("id = ?", id).Select("username, " + commonGroupCol).Scan(&result).Error
	if err != nil {
		return "", ""
	}
	username = result.Username
	group = result.Group
	if common.RedisEnabled {
		gopool.Go(func() {
			if err := updateUserNameCache(id, username); err != nil {
				common.SysLog("failed to update user name cache: " + err.Error())
			}
		})
	}
	return username, group
}

func IsLinuxDOIdAlreadyTaken(linuxDOId string) bool {
	var user User
	err := DB.Unscoped().Where("linux_do_id = ?", linuxDOId).First(&user).Error
	return !errors.Is(err, gorm.ErrRecordNotFound)
}

func (user *User) FillUserByLinuxDOId() error {
	if user.LinuxDOId == "" {
		return errors.New("linux do id is empty")
	}
	err := DB.Where("linux_do_id = ?", user.LinuxDOId).First(user).Error
	return err
}

func RootUserExists() bool {
	var user User
	err := DB.Where("role = ?", common.RoleRootUser).First(&user).Error
	if err != nil {
		return false
	}
	return true
}
