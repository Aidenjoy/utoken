package controller

import (
	"errors"
	"sort"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
)

// 企业（组织）接口。
//
// 权限分三层，与系统角色完全解耦：
//   - 成员：只看自己企业内与自己相关的信息
//   - 企业管理员（OrgAdminAuth）：管理本企业的设置、成员、报表与消费明细
//   - 系统管理员（AdminAuth）：/api/org/admin 下的企业 CRUD、充值调额与禁用
//
// 企业管理员不是系统角色：其权限严格限定在本企业内，与 RoleAdminUser 无任何交集。
// 跨企业访问一律按"企业不存在"响应，不泄露他人企业的存在性。

// orgUsageDefaultRangeDays 是用量报表与消费明细未显式传时间窗时的默认回溯天数
const orgUsageDefaultRangeDays = 30

// orgNotifyTypes 是企业可用的通知渠道；空值表示未配置渠道（告警仅审计不投递）。
var orgNotifyTypes = map[string]bool{
	"":                    true,
	dto.NotifyTypeEmail:   true,
	dto.NotifyTypeWebhook: true,
}

// loadScopedOrganization 解析本次请求的企业：企业管理员取自己所属企业，
// 系统管理员代管时用 org_id 查询参数显式指定。失败时已写好响应，调用方直接 return。
func loadScopedOrganization(c *gin.Context) (*model.Organization, bool) {
	orgId := middleware.OrgScopeId(c)
	if orgId <= 0 {
		common.ApiErrorI18n(c, i18n.MsgOrgNotFound)
		return nil, false
	}
	return loadOrganization(c, orgId)
}

// loadOrganizationByIdParam 系统管理员按路径参数读取企业，失败时已写好响应
func loadOrganizationByIdParam(c *gin.Context) (*model.Organization, bool) {
	orgId, err := strconv.Atoi(c.Param("id"))
	if err != nil || orgId <= 0 {
		common.ApiErrorI18n(c, i18n.MsgOrgNotFound)
		return nil, false
	}
	return loadOrganization(c, orgId)
}

func loadOrganization(c *gin.Context, orgId int) (*model.Organization, bool) {
	org, err := model.GetOrganizationById(orgId)
	if err != nil {
		if errors.Is(err, model.ErrOrgNotFound) {
			common.ApiErrorI18n(c, i18n.MsgOrgNotFound)
		} else {
			common.ApiError(c, err)
		}
		return nil, false
	}
	return org, true
}

// loadScopedOrgMember 按成员主键读取，并校验其确实属于本次请求的企业。
// 不属于时同样按"成员不存在"响应，跨企业探测拿不到任何可区分的信息。
func loadScopedOrgMember(c *gin.Context, orgId int, paramName string) (*model.OrgMember, bool) {
	memberId, err := strconv.Atoi(c.Param(paramName))
	if err != nil || memberId <= 0 {
		common.ApiErrorI18n(c, i18n.MsgOrgMemberNotFound)
		return nil, false
	}
	member, err := model.GetOrgMemberById(memberId)
	if err != nil || member.OrgId != orgId {
		common.ApiErrorI18n(c, i18n.MsgOrgMemberNotFound)
		return nil, false
	}
	return member, true
}

// orgAuditName 审计文案里展示的企业名，优先显示名
func orgAuditName(org *model.Organization) string {
	if org == nil {
		return ""
	}
	if org.DisplayName != "" {
		return org.DisplayName
	}
	return org.Name
}

// orgFieldNames 返回被修改字段名的有序列表，供审计文案概要使用
func orgFieldNames(fields map[string]interface{}) string {
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

// parseOrgTimeRange 解析用量与明细的时间窗，缺省回溯 orgUsageDefaultRangeDays 天
func parseOrgTimeRange(c *gin.Context) (int64, int64) {
	now := common.GetTimestamp()
	start, err := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	if err != nil || start <= 0 {
		start = now - orgUsageDefaultRangeDays*86400
	}
	end, err := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	if err != nil || end <= 0 {
		end = now
	}
	if end < start {
		start, end = end, start
	}
	return start, end
}

// normalizeOrgRoleParam 归一化并校验成员角色入参，空值按普通成员处理
func normalizeOrgRoleParam(c *gin.Context, raw string) (string, bool) {
	role := strings.TrimSpace(raw)
	if role == "" {
		return model.OrgRoleMember, true
	}
	if !model.IsValidOrgRole(role) {
		common.ApiErrorI18n(c, i18n.MsgOrgRoleInvalid)
		return "", false
	}
	return role, true
}

// ---------------------------------------------------------------------------
// 成员视角
// ---------------------------------------------------------------------------

// orgSummaryResponse 成员视角的企业概览
type orgSummaryResponse struct {
	OrgId         int    `json:"org_id"`
	Name          string `json:"name"`
	DisplayName   string `json:"display_name"`
	Group         string `json:"group"`
	OrgRole       string `json:"org_role"`
	MemberStatus  int    `json:"member_status"`
	QuotaLimit    int64  `json:"quota_limit"`
	QuotaUsed     int64  `json:"quota_used"`
	QuotaRemain   int64  `json:"quota_remain"`
	PoolQuota     int64  `json:"pool_quota"`
	PoolUsedQuota int64  `json:"pool_used_quota"`
	PoolHidden    bool   `json:"pool_quota_hidden"`
	QuotaHeadroom int64  `json:"quota_headroom"`
	// AvailableQuota 成员当前还能消费的额度：有上限成员即子额度余量；无上限成员
	// 的消耗全部走共享池，可用额度就是池余额——即使企业隐藏了池余额也必须给出，
	// 否则"无限制"对成员不含任何可用信息。
	AvailableQuota int64 `json:"available_quota"`
	MemberCount    int64 `json:"member_count"`
	CacheEnabled   bool  `json:"cache_enabled"`
	// 企业钱包策略（禁用个人账户）：前端据此隐藏充值/兑换/订阅入口，并在管理员充值时
	// 注明入池。非企业成员时这些字段缺省，前端按「不受限」处理。
	DisablePersonalWallet bool `json:"disable_personal_wallet"`
	CanTopUp              bool `json:"can_top_up"`
	TopUpToPool           bool `json:"top_up_to_pool"`
	CanUsePersonalWallet  bool `json:"can_use_personal_wallet"`
}

// GetOrgSummary 我的企业概览：企业名、我的子额度与已用量，
// 额度池余额按企业设置决定是否展示。
//
// 本接口只要求登录（UserAuth），不挂 OrgMemberAuth：无企业是正常状态而非错误，
// 前端据 org_id=0 渲染空态引导页。
func GetOrgSummary(c *gin.Context) {
	org, member, err := model.GetActiveOrganizationForUser(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if org == nil || member == nil {
		common.ApiSuccess(c, gin.H{"org_id": 0})
		return
	}
	resp := orgSummaryResponse{
		OrgId:        org.Id,
		Name:         org.Name,
		DisplayName:  org.DisplayName,
		Group:        org.Group,
		OrgRole:      member.OrgRole,
		MemberStatus: member.Status,
		QuotaLimit:   member.QuotaLimit,
		QuotaUsed:    member.QuotaUsed,
		QuotaRemain:  member.RemainQuota(),
		CacheEnabled: org.CacheEnabled,
	}
	// 钱包权限策略与守卫（controller/org_wallet_guard.go）同源：管理员充值直入池，
	// 普通成员在开关开启时被拦截，子账号永远无个人钱包权限。
	policy := &model.OrgWalletPolicy{
		OrgId:          org.Id,
		IsAdmin:        member.IsAdmin(),
		SubUser:        member.SubUser,
		WalletDisabled: org.DisablePersonalWallet,
	}
	resp.DisablePersonalWallet = org.DisablePersonalWallet
	resp.CanTopUp = policy.CanTopUp()
	resp.TopUpToPool = policy.TopUpOrgId() > 0
	resp.CanUsePersonalWallet = policy.CanUsePersonalWallet()
	if member.QuotaLimit <= 0 {
		resp.AvailableQuota = org.Quota
	} else {
		resp.AvailableQuota = member.RemainQuota()
	}
	// 池余额可见性由 HidePoolQuota 控制（零值 false 即默认可见）；
	// 企业管理员与系统管理员始终可见，便于核对余额
	if !org.HidePoolQuota || member.IsAdmin() || middleware.IsSystemAdmin(c) {
		resp.PoolQuota = org.Quota
		resp.PoolUsedQuota = org.UsedQuota
		// 可分配余量与池余额同可见性：成员子额度新增/上调不得超过该余量
		if headroom, headroomErr := model.GetOrgQuotaHeadroom(org.Id); headroomErr == nil {
			resp.QuotaHeadroom = headroom
		}
	} else {
		resp.PoolHidden = true
	}
	if count, countErr := model.CountOrgMembers(org.Id); countErr == nil {
		resp.MemberCount = count
	}
	common.ApiSuccess(c, resp)
}

// ---------------------------------------------------------------------------
// 企业管理员
// ---------------------------------------------------------------------------

// GetOrganization 企业信息与设置。cache_supported 告知前端 Redis 是否可用，
// 未启用时缓存开关在 UI 上禁用并提示。
func GetOrganization(c *gin.Context) {
	org, ok := loadScopedOrganization(c)
	if !ok {
		return
	}
	// 企业管理员非超管：剥离内部费率口径（采购折扣/期望折扣/费率），
	// 企业自身折扣仍经 model_discounts 下发；超管详情（AdminGetOrganization）保留全部。
	org.StripInternalRateFields()
	memberCount, _ := model.CountOrgMembers(org.Id)
	headroom, _ := model.GetOrgQuotaHeadroom(org.Id)
	common.ApiSuccess(c, gin.H{
		"organization":    org,
		"member_count":    memberCount,
		"quota_headroom":  headroom,
		"cache_supported": common.RedisEnabled,
	})
}

// updateOrganizationRequest 企业管理员可改的设置项。
//
// 字段全用指针以区分"未提交"与"提交零值"。分组、额度池余额、启用状态与企业标识
// 属于系统管理员权限——分组决定计费倍率，企业管理员自行改组等于自选倍率，
// 因此这些字段不在本结构内。
type updateOrganizationRequest struct {
	DisplayName         *string `json:"display_name"`
	WarningThreshold    *int64  `json:"warning_threshold"`
	NotifyType          *string `json:"notify_type"`
	NotifyTarget        *string `json:"notify_target"`
	DailyUsageAlert     *int64  `json:"daily_usage_alert"`
	CacheEnabled        *bool   `json:"cache_enabled"`
	CacheTTL            *int    `json:"cache_ttl"`
	AllowWalletFallback *bool   `json:"allow_wallet_fallback"`
	HidePoolQuota       *bool   `json:"hide_pool_quota"`
}

// UpdateOrganization 更新企业设置（显示名、预警阈值与通知方式、日用量告警、
// 缓存开关与 TTL、池余额是否对成员可见、池不足是否回落个人钱包）。
func UpdateOrganization(c *gin.Context) {
	org, ok := loadScopedOrganization(c)
	if !ok {
		return
	}
	var req updateOrganizationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	fields := map[string]interface{}{}
	cacheTouched := false
	alertTouched := false

	if req.DisplayName != nil {
		displayName := strings.TrimSpace(*req.DisplayName)
		if displayName == "" {
			common.ApiErrorI18n(c, i18n.MsgOrgDisplayNameEmpty)
			return
		}
		fields["display_name"] = displayName
	}
	if req.WarningThreshold != nil {
		if *req.WarningThreshold < 0 {
			common.ApiErrorI18n(c, i18n.MsgOrgThresholdInvalid)
			return
		}
		fields["warning_threshold"] = *req.WarningThreshold
		alertTouched = true
	}
	if req.DailyUsageAlert != nil {
		if *req.DailyUsageAlert < 0 {
			common.ApiErrorI18n(c, i18n.MsgOrgThresholdInvalid)
			return
		}
		fields["daily_usage_alert"] = *req.DailyUsageAlert
		alertTouched = true
	}
	if req.NotifyType != nil || req.NotifyTarget != nil {
		// 渠道与目标成对校验：目标语义随渠道变化（邮箱列表 / webhook URL），
		// 未配置渠道时目标一并清空。
		notifyType := org.NotifyType
		if req.NotifyType != nil {
			notifyType = strings.TrimSpace(*req.NotifyType)
		}
		notifyTarget := org.NotifyTarget
		if req.NotifyTarget != nil {
			notifyTarget = strings.TrimSpace(*req.NotifyTarget)
		}
		if !orgNotifyTypes[notifyType] {
			common.ApiErrorI18n(c, i18n.MsgOrgNotifyTypeInvalid)
			return
		}
		if notifyType == "" {
			notifyTarget = ""
		} else if err := model.ValidateOrgNotify(notifyType, notifyTarget); err != nil {
			common.ApiErrorI18n(c, i18n.MsgOrgNotifyTargetInvalid)
			return
		}
		fields["notify_type"] = notifyType
		fields["notify_target"] = notifyTarget
		alertTouched = true
	}
	if req.CacheEnabled != nil {
		// Redis 未启用时缓存能力整体关闭，直接拒绝开启避免设置与行为不一致
		if *req.CacheEnabled && !common.RedisEnabled {
			common.ApiErrorI18n(c, i18n.MsgOrgCacheFeatureDisabled)
			return
		}
		fields["cache_enabled"] = *req.CacheEnabled
		cacheTouched = true
	}
	if req.CacheTTL != nil {
		if *req.CacheTTL < 1 || *req.CacheTTL > model.OrgCacheTTLMax {
			common.ApiErrorI18n(c, i18n.MsgOrgCacheTTLInvalid, map[string]any{"Max": model.OrgCacheTTLMax})
			return
		}
		fields["cache_ttl"] = *req.CacheTTL
		cacheTouched = true
	}
	if req.AllowWalletFallback != nil {
		fields["allow_wallet_fallback"] = *req.AllowWalletFallback
	}
	if req.HidePoolQuota != nil {
		fields["hide_pool_quota"] = *req.HidePoolQuota
	}
	if len(fields) == 0 {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}

	if err := model.UpdateOrganizationFields(org.Id, fields); err != nil {
		common.ApiError(c, err)
		return
	}
	// 重新读取，使专项审计记录的是生效后的值而非本次是否提交
	updated, ok := loadOrganization(c, org.Id)
	if !ok {
		return
	}
	name := orgAuditName(updated)
	recordManageAudit(c, "org.update", map[string]interface{}{
		"id":     updated.Id,
		"name":   name,
		"fields": orgFieldNames(fields),
	})
	if cacheTouched {
		recordManageAudit(c, "org.cache_config", map[string]interface{}{
			"id":      updated.Id,
			"name":    name,
			"enabled": updated.CacheEnabled,
			"ttl":     updated.CacheTTL,
		})
	}
	if alertTouched {
		recordManageAudit(c, "org.alert_config", map[string]interface{}{
			"id":        updated.Id,
			"name":      name,
			"threshold": updated.WarningThreshold,
			"daily":     updated.DailyUsageAlert,
			"notify":    updated.NotifyType,
		})
	}
	common.ApiSuccessI18n(c, i18n.MsgUpdateSuccess, nil)
}

// GetOrgMembers 分页查询企业成员，keyword 匹配用户名与显示名
func GetOrgMembers(c *gin.Context) {
	org, ok := loadScopedOrganization(c)
	if !ok {
		return
	}
	pageInfo := common.GetPageQuery(c)
	keyword := strings.TrimSpace(c.Query("keyword"))
	members, total, err := model.GetOrgMembers(org.Id, keyword, pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(members)
	common.ApiSuccess(c, pageInfo)
}

// createOrgMemberRequest 在企业内新建成员账号
type createOrgMemberRequest struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	OrgRole     string `json:"org_role"`
	QuotaLimit  int64  `json:"quota_limit"`
}

// CreateOrgMember 建成员账号：系统角色固定为普通用户（role=1），
// org_id 与 group 取企业配置，并写入初始子额度。
func CreateOrgMember(c *gin.Context) {
	org, ok := loadScopedOrganization(c)
	if !ok {
		return
	}
	createOrgMember(c, org)
}

// createOrgMember 在指定企业内新建成员账号的共享实现，供企业管理员（本企业）与
// 代理商（名下企业）两条入口复用；企业归属校验由调用方在进入前完成。
func createOrgMember(c *gin.Context, org *model.Organization) {
	if org.Status != model.OrgStatusEnabled {
		common.ApiErrorI18n(c, i18n.MsgOrgDisabled)
		return
	}
	var req createOrgMemberRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" {
		common.ApiErrorI18n(c, i18n.MsgOrgUsernameRequired)
		return
	}
	// 与 User.Password 的 validate:"min=8,max=20" 对齐，先给出可读的企业侧提示
	if len(req.Password) < 8 || len(req.Password) > 20 {
		common.ApiErrorI18n(c, i18n.MsgOrgPasswordInvalid)
		return
	}
	if req.QuotaLimit < 0 {
		common.ApiErrorI18n(c, i18n.MsgOrgMemberQuotaInvalid)
		return
	}
	orgRole, ok := normalizeOrgRoleParam(c, req.OrgRole)
	if !ok {
		return
	}
	displayName := strings.TrimSpace(req.DisplayName)
	if displayName == "" {
		displayName = req.Username
	}
	user := &model.User{
		Username:    req.Username,
		Password:    req.Password,
		DisplayName: displayName,
		Email:       strings.TrimSpace(req.Email),
	}
	if err := common.Validate.Struct(user); err != nil {
		common.ApiErrorI18n(c, i18n.MsgUserInputInvalid, map[string]any{"Error": err.Error()})
		return
	}
	exist, err := model.CheckUserExistOrDeleted(user.Username, user.Email)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if exist {
		common.ApiErrorI18n(c, i18n.MsgUserExists)
		return
	}
	member := &model.OrgMember{
		OrgId:      org.Id,
		OrgRole:    orgRole,
		QuotaLimit: req.QuotaLimit,
	}
	if err := model.CreateOrgMemberUser(user, member); err != nil {
		if errors.Is(err, model.ErrOrgMemberQuotaExceedsPool) {
			common.ApiErrorI18n(c, i18n.MsgOrgMemberQuotaExceedsPool)
			return
		}
		common.ApiError(c, err)
		return
	}
	recordManageAuditFor(c, user.Id, "org.member.create", map[string]interface{}{
		"id":          org.Id,
		"name":        orgAuditName(org),
		"username":    user.Username,
		"role":        member.OrgRole,
		"quota_limit": member.QuotaLimit,
	})
	common.ApiSuccessI18n(c, i18n.MsgCreateSuccess, gin.H{
		"id":       member.Id,
		"user_id":  user.Id,
		"username": user.Username,
	})
}

// inviteOrgMemberRequest 按用户名邀请既有用户直接加入企业
type inviteOrgMemberRequest struct {
	Username   string `json:"username"`
	OrgRole    string `json:"org_role"`
	QuotaLimit int64  `json:"quota_limit"`
}

// InviteOrgMember 邀请既有用户加入企业：写入成员记录并同步其 org_id 与分组。
// 一个用户最多属于一个企业，已在任何企业内的用户会被拒绝。
// 添加已有用户是系统管理员专属操作：企业侧成员页只保留创建成员，
// 管理端企业成员弹窗以系统管理员身份经本接口代加。
func InviteOrgMember(c *gin.Context) {
	if c.GetInt("role") < common.RoleAdminUser {
		common.ApiErrorI18n(c, i18n.MsgUnauthorized)
		return
	}
	org, ok := loadScopedOrganization(c)
	if !ok {
		return
	}
	inviteOrgMember(c, org)
}

// inviteOrgMember 邀请既有用户加入指定企业的共享实现，仅由 InviteOrgMember 调用。
func inviteOrgMember(c *gin.Context, org *model.Organization) {
	if org.Status != model.OrgStatusEnabled {
		common.ApiErrorI18n(c, i18n.MsgOrgDisabled)
		return
	}
	var req inviteOrgMemberRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	username := strings.TrimSpace(req.Username)
	if username == "" {
		common.ApiErrorI18n(c, i18n.MsgOrgUsernameRequired)
		return
	}
	if req.QuotaLimit < 0 {
		common.ApiErrorI18n(c, i18n.MsgOrgMemberQuotaInvalid)
		return
	}
	orgRole, ok := normalizeOrgRoleParam(c, req.OrgRole)
	if !ok {
		return
	}
	if username == c.GetString("username") {
		common.ApiErrorI18n(c, i18n.MsgOrgInviteSelf)
		return
	}
	user, err := model.GetUserByUsername(username)
	if err != nil {
		common.ApiErrorI18n(c, i18n.MsgOrgUserNotFound)
		return
	}
	member := &model.OrgMember{
		OrgId:      org.Id,
		UserId:     user.Id,
		OrgRole:    orgRole,
		QuotaLimit: req.QuotaLimit,
	}
	if err := model.AddOrgMember(member); err != nil {
		if errors.Is(err, model.ErrOrgUserAlreadyInOrg) {
			common.ApiErrorI18n(c, i18n.MsgOrgUserAlreadyInOrg)
			return
		}
		if errors.Is(err, model.ErrOrgMemberIsAgent) {
			common.ApiErrorI18n(c, i18n.MsgOrgMemberIsAgent)
			return
		}
		if errors.Is(err, model.ErrOrgMemberQuotaExceedsPool) {
			common.ApiErrorI18n(c, i18n.MsgOrgMemberQuotaExceedsPool)
			return
		}
		common.ApiError(c, err)
		return
	}
	recordManageAuditFor(c, user.Id, "org.member.invite", map[string]interface{}{
		"id":          org.Id,
		"name":        orgAuditName(org),
		"username":    user.Username,
		"role":        member.OrgRole,
		"quota_limit": member.QuotaLimit,
	})
	common.ApiSuccessI18n(c, i18n.MsgOperationSuccess, gin.H{
		"id":       member.Id,
		"user_id":  user.Id,
		"username": user.Username,
	})
}

// updateOrgMemberRequest 调整成员子额度 / 企业角色 / 启用状态
type updateOrgMemberRequest struct {
	OrgRole    *string `json:"org_role"`
	QuotaLimit *int64  `json:"quota_limit"`
	Status     *int    `json:"status"`
}

// UpdateOrgMember 更新成员设置。降级或停用最后一个管理员会被拒绝，
// 否则企业将无人可管（系统管理员代管除外，其入口在 /api/org/admin 下）。
func UpdateOrgMember(c *gin.Context) {
	org, ok := loadScopedOrganization(c)
	if !ok {
		return
	}
	member, ok := loadScopedOrgMember(c, org.Id, "id")
	if !ok {
		return
	}
	updateOrgMember(c, org, member)
}

// updateOrgMember 更新指定企业某成员的角色/子额度/状态的共享实现，供企业管理员、
// 系统管理员代管与代理商管理名下企业三条入口复用；最后管理员保护对所有入口一致生效。
func updateOrgMember(c *gin.Context, org *model.Organization, member *model.OrgMember) {
	var req updateOrgMemberRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	fields := map[string]interface{}{}
	losingAdmin := false

	if req.OrgRole != nil {
		orgRole, valid := normalizeOrgRoleParam(c, *req.OrgRole)
		if !valid {
			return
		}
		if orgRole != member.OrgRole {
			// 代理商不得成为企业管理员：企业折扣保存时整表覆盖全部成员的
			// users.model_discounts，而计费只认这一个字段，代理商当上管理员就会
			// 被企业折扣冲掉自身定价。入企环节已拦住，这里是兜存量脏数据。
			if orgRole == model.OrgRoleAdmin {
				isAgent, err := model.IsAgentUser(member.UserId)
				if err != nil {
					common.ApiError(c, err)
					return
				}
				if isAgent {
					common.ApiErrorI18n(c, i18n.MsgOrgMemberIsAgent)
					return
				}
			}
			fields["org_role"] = orgRole
			if member.IsAdmin() && orgRole != model.OrgRoleAdmin {
				losingAdmin = true
			}
		}
	}
	if req.QuotaLimit != nil {
		// 允许把上限调到已用量之下：此后该成员无法再消费，但不追溯既有用量
		if *req.QuotaLimit < 0 {
			common.ApiErrorI18n(c, i18n.MsgOrgMemberQuotaInvalid)
			return
		}
		if *req.QuotaLimit != member.QuotaLimit {
			fields["quota_limit"] = *req.QuotaLimit
		}
	}
	if req.Status != nil {
		status := *req.Status
		if status != model.OrgMemberStatusEnabled && status != model.OrgMemberStatusDisabled {
			common.ApiErrorI18n(c, i18n.MsgOrgMemberStatusInvalid)
			return
		}
		if status != member.Status {
			fields["status"] = status
			if member.IsAdmin() && status == model.OrgMemberStatusDisabled {
				losingAdmin = true
			}
		}
	}
	if len(fields) == 0 {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	if losingAdmin {
		adminIds, err := model.GetOrgAdminUserIds(org.Id)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		if len(adminIds) <= 1 {
			common.ApiErrorI18n(c, i18n.MsgOrgLastAdmin)
			return
		}
	}
	if err := model.UpdateOrgMemberFields(member.Id, fields); err != nil {
		if errors.Is(err, model.ErrOrgMemberQuotaExceedsPool) {
			common.ApiErrorI18n(c, i18n.MsgOrgMemberQuotaExceedsPool)
			return
		}
		common.ApiError(c, err)
		return
	}
	username, _ := model.GetUsernameById(member.UserId, false)
	recordManageAuditFor(c, member.UserId, "org.member.update", map[string]interface{}{
		"id":          org.Id,
		"name":        orgAuditName(org),
		"member_id":   member.Id,
		"username":    username,
		"role":        valueOrFallback(fields["org_role"], member.OrgRole),
		"quota_limit": valueOrFallback(fields["quota_limit"], member.QuotaLimit),
		"status":      valueOrFallback(fields["status"], member.Status),
	})
	common.ApiSuccessI18n(c, i18n.MsgUpdateSuccess, nil)
}

// valueOrFallback 审计取值：本次提交了就用新值，否则回落到变更前的值，
// 使每条审计都是完整快照而不是一堆空洞占位符。
func valueOrFallback(value interface{}, fallback interface{}) interface{} {
	if value == nil {
		return fallback
	}
	return value
}

// RemoveOrgMember 把成员移出企业：只解绑不删账号，用户的密钥与历史日志保留，
// 其分组回落系统默认组。
func RemoveOrgMember(c *gin.Context) {
	org, ok := loadScopedOrganization(c)
	if !ok {
		return
	}
	member, ok := loadScopedOrgMember(c, org.Id, "id")
	if !ok {
		return
	}
	removeOrgMember(c, org, member, middleware.IsSystemAdmin(c))
}

// removeOrgMember 把成员移出指定企业的共享实现，供企业管理员、系统管理员代管
// 与代理商管理名下企业三条入口复用。bypassProtections 为真时（代管方本身就是
// 企业的兜底管理渠道）跳过自移除与最后管理员保护。
func removeOrgMember(c *gin.Context, org *model.Organization, member *model.OrgMember, bypassProtections bool) {
	if member.UserId == c.GetInt("id") && !bypassProtections {
		common.ApiErrorI18n(c, i18n.MsgOrgRemoveSelf)
		return
	}
	// 最后管理员保护是防止企业失去自管理入口；系统管理员代管时自己就是兜底
	// 渠道，且清空成员是删除企业的前置条件，故该限制对其不生效。
	if member.IsAdmin() && !bypassProtections {
		adminIds, err := model.GetOrgAdminUserIds(org.Id)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		if len(adminIds) <= 1 {
			common.ApiErrorI18n(c, i18n.MsgOrgLastAdmin)
			return
		}
	}
	username, _ := model.GetUsernameById(member.UserId, false)
	if err := model.RemoveOrgMember(org.Id, member.UserId); err != nil {
		if errors.Is(err, model.ErrOrgMemberNotFound) {
			common.ApiErrorI18n(c, i18n.MsgOrgMemberNotFound)
			return
		}
		common.ApiError(c, err)
		return
	}
	recordManageAuditFor(c, member.UserId, "org.member.remove", map[string]interface{}{
		"id":       org.Id,
		"name":     orgAuditName(org),
		"username": username,
	})
	common.ApiSuccessI18n(c, i18n.MsgDeleteSuccess, nil)
}

// GetOrgUsage 企业用量报表：总量 + 按日 + 按成员 + 按模型（读 quota_data 的 org 维度）
func GetOrgUsage(c *gin.Context) {
	org, ok := loadScopedOrganization(c)
	if !ok {
		return
	}
	startTime, endTime := parseOrgTimeRange(c)
	report, err := model.GetOrgUsage(org.Id, startTime, endTime)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{
		"start_timestamp": startTime,
		"end_timestamp":   endTime,
		"report":          report,
	})
}

// GetOrgLogs 企业消费明细。logs 表没有 org_id 列，按成员 user_id 集合过滤，
// 成员归属以 org_members 为准。
func GetOrgLogs(c *gin.Context) {
	org, ok := loadScopedOrganization(c)
	if !ok {
		return
	}
	userIds, err := model.GetOrgMemberUserIds(org.Id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	// user_id 收窄参数必须是本企业成员，否则等价于无结果（不泄露他人日志）
	scopeUserId, _ := strconv.Atoi(c.Query("user_id"))
	if scopeUserId > 0 && !intInList(scopeUserId, userIds) {
		scopeUserId = -1
	}
	startTime, endTime := parseOrgTimeRange(c)
	pageInfo := common.GetPageQuery(c)
	logs, total, err := model.GetOrgLogs(userIds, startTime, endTime,
		strings.TrimSpace(c.Query("model_name")), scopeUserId, pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(logs)
	common.ApiSuccess(c, pageInfo)
}

func intInList(target int, list []int) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

// GetOrgTokens 企业成员密钥列表。密钥仍归属成员个人（relay 鉴权不变），
// 这里只做只读展示，明文 key 一律脱敏。
func GetOrgTokens(c *gin.Context) {
	org, ok := loadScopedOrganization(c)
	if !ok {
		return
	}
	userIds, err := model.GetOrgMemberUserIds(org.Id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	scopeUserId, _ := strconv.Atoi(c.Query("user_id"))
	if scopeUserId > 0 && !intInList(scopeUserId, userIds) {
		scopeUserId = -1
	}
	pageInfo := common.GetPageQuery(c)
	tokens, total, err := model.GetOrgTokens(userIds, scopeUserId,
		strings.TrimSpace(c.Query("keyword")), pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(buildOrgTokenResponses(c, tokens))
	common.ApiSuccess(c, pageInfo)
}

// buildOrgTokenResponses 脱敏并按归属用户名标注企业成员的密钥
func buildOrgTokenResponses(c *gin.Context, tokens []*model.Token) []*tokenListItemResponse {
	ids := make([]int, 0, len(tokens))
	seen := make(map[int]bool, len(tokens))
	for _, token := range tokens {
		if !seen[token.UserId] {
			seen[token.UserId] = true
			ids = append(ids, token.UserId)
		}
	}
	names := map[int]string{}
	if fetched, err := model.GetUserNamesByIds(ids); err != nil {
		common.SysLog("failed to load org token owner names: " + err.Error())
	} else {
		names = fetched
	}
	items := make([]*tokenListItemResponse, 0, len(tokens))
	for _, token := range tokens {
		items = append(items, &tokenListItemResponse{
			tokenResponse: buildMaskedTokenResponse(c, token),
			Username:      names[token.UserId],
		})
	}
	return items
}

// TransferWalletToPool 企业管理员把个人钱包余额转入本企业额度池，单向不可逆。
//
// 企业 id 只取调用者自己的成员归属，不接受任何请求参数，因此无法越权往别的
// 企业充值。系统管理员代客户加额请走 /api/org/admin/:id/quota：那条路径记为
// 线下调额，与本入口的内部转移在账单中心分开统计，两者互不影响。
func TransferWalletToPool(c *gin.Context) {
	orgId := middleware.OrgIdFromContext(c)
	if orgId <= 0 {
		common.ApiErrorI18n(c, i18n.MsgOrgMemberOnly)
		return
	}
	var req struct {
		Quota int64 `json:"quota"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Quota <= 0 {
		common.ApiErrorI18n(c, i18n.MsgOrgWalletTransferInvalid)
		return
	}
	poolQuota, err := model.TransferUserQuotaToOrg(c.GetInt("id"), orgId, req.Quota)
	if err != nil {
		switch {
		case errors.Is(err, model.ErrInsufficientUserQuota):
			common.ApiErrorI18n(c, i18n.MsgOrgWalletInsufficient)
		case errors.Is(err, model.ErrOrgDisabled):
			common.ApiErrorI18n(c, i18n.MsgOrgDisabled)
		case errors.Is(err, model.ErrOrgNotFound):
			common.ApiErrorI18n(c, i18n.MsgOrgNotFound)
		default:
			common.ApiError(c, err)
		}
		return
	}
	// 池余额取事务内锁定行的结果，保证审计里的 after 与账面一致；
	// 企业名只为日志可读性补读一次，缺失不影响已完成的转账。
	org, _ := model.GetOrganizationById(orgId)
	recordManageAudit(c, "org.wallet_transfer", map[string]interface{}{
		"id":    orgId,
		"name":  orgAuditName(org),
		"quota": req.Quota,
		"after": poolQuota,
	})
	common.ApiSuccessI18n(c, i18n.MsgOperationSuccess, gin.H{"quota": poolQuota})
}

// ---------------------------------------------------------------------------
// 系统管理员：企业 CRUD、充值调额、禁用与成员查看
// ---------------------------------------------------------------------------

// adminCreateOrganizationRequest 系统管理员创建企业
type adminCreateOrganizationRequest struct {
	Name                string `json:"name"`
	DisplayName         string `json:"display_name"`
	Group               string `json:"group"`
	Quota               int64  `json:"quota"`
	OwnerUsername       string `json:"owner_username"`
	WarningThreshold    int64  `json:"warning_threshold"`
	NotifyType          string `json:"notify_type"`
	NotifyTarget        string `json:"notify_target"`
	DailyUsageAlert     int64  `json:"daily_usage_alert"`
	CacheEnabled        bool   `json:"cache_enabled"`
	CacheTTL            int    `json:"cache_ttl"`
	AllowWalletFallback bool   `json:"allow_wallet_fallback"`
	HidePoolQuota       bool   `json:"hide_pool_quota"`
	// AgentId > 0 时创建后立即绑定该代理商（同步全部成员归属），0=直销企业。
	AgentId int `json:"agent_id"`
	// DisablePersonalWallet 禁用成员个人账户：充值/兑换/订阅拦截、计费强制仅池。
	DisablePersonalWallet bool `json:"disable_personal_wallet"`
}

// AdminGetAllOrganizations 企业列表（分页 + 关键字）
func AdminGetAllOrganizations(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	keyword := strings.TrimSpace(c.Query("keyword"))
	agentId, _ := strconv.Atoi(c.Query("agent_id"))
	orgs, total, err := model.GetAllOrganizations(keyword, agentId, pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(orgs)
	common.ApiSuccess(c, pageInfo)
}

// AdminGetOrganization 企业详情（系统管理员按路径参数）
func AdminGetOrganization(c *gin.Context) {
	org, ok := loadOrganizationByIdParam(c)
	if !ok {
		return
	}
	memberCount, _ := model.CountOrgMembers(org.Id)
	headroom, _ := model.GetOrgQuotaHeadroom(org.Id)
	common.ApiSuccess(c, gin.H{
		"organization":    org,
		"member_count":    memberCount,
		"quota_headroom":  headroom,
		"cache_supported": common.RedisEnabled,
	})
}

// AdminCreateOrganization 创建企业，可同时指定一位既有用户作为企业管理员，
// 并写入初始额度池。
func AdminCreateOrganization(c *gin.Context) {
	var req adminCreateOrganizationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	name := model.NormalizeOrgName(req.Name)
	if !model.IsValidOrgName(name) {
		common.ApiErrorI18n(c, i18n.MsgOrgNameInvalid)
		return
	}
	group := strings.TrimSpace(req.Group)
	if group == "" {
		group = model.DefaultUserGroup
	}
	if !ratio_setting.ContainsGroupRatio(group) {
		common.ApiErrorI18n(c, i18n.MsgOrgGroupInvalid)
		return
	}
	if req.WarningThreshold < 0 || req.DailyUsageAlert < 0 {
		common.ApiErrorI18n(c, i18n.MsgOrgThresholdInvalid)
		return
	}
	notifyType := strings.TrimSpace(req.NotifyType)
	if !orgNotifyTypes[notifyType] {
		common.ApiErrorI18n(c, i18n.MsgOrgNotifyTypeInvalid)
		return
	}
	notifyTarget := strings.TrimSpace(req.NotifyTarget)
	if notifyType == "" {
		notifyTarget = ""
	} else if err := model.ValidateOrgNotify(notifyType, notifyTarget); err != nil {
		common.ApiErrorI18n(c, i18n.MsgOrgNotifyTargetInvalid)
		return
	}
	cacheTTL := req.CacheTTL
	if cacheTTL <= 0 {
		cacheTTL = model.OrgCacheTTLDefault
	}
	if cacheTTL > model.OrgCacheTTLMax {
		common.ApiErrorI18n(c, i18n.MsgOrgCacheTTLInvalid, map[string]any{"Max": model.OrgCacheTTLMax})
		return
	}
	// Redis 未启用时缓存能力整体关闭，强制落库为关闭避免设置与实际行为不一致
	cacheEnabled := req.CacheEnabled && common.RedisEnabled

	// 先解析企业管理员再落库：用户名不存在时必须零副作用返回，
	// 否则企业已提交而管理员缺失，重试即报标识被占用并留下无主企业
	ownerUserId := 0
	ownerUsername := strings.TrimSpace(req.OwnerUsername)
	if ownerUsername != "" {
		owner, err := model.GetUserByUsername(ownerUsername)
		if err != nil {
			common.ApiErrorI18n(c, i18n.MsgOrgUserNotFound)
			return
		}
		ownerUserId = owner.Id
	}

	org := &model.Organization{
		Name:                  name,
		DisplayName:           strings.TrimSpace(req.DisplayName),
		Group:                 group,
		OwnerUserId:           0,
		WarningThreshold:      req.WarningThreshold,
		NotifyType:            notifyType,
		NotifyTarget:          notifyTarget,
		DailyUsageAlert:       req.DailyUsageAlert,
		CacheEnabled:          cacheEnabled,
		CacheTTL:              cacheTTL,
		AllowWalletFallback:   req.AllowWalletFallback,
		HidePoolQuota:         req.HidePoolQuota,
		DisablePersonalWallet: req.DisablePersonalWallet,
	}
	// 建企业、初始额度池与首位管理员在同一事务内完成，任一步失败整体回滚
	if err := model.CreateOrganizationWithSetup(org, req.Quota, ownerUserId); err != nil {
		switch {
		case errors.Is(err, model.ErrOrgNameTaken):
			common.ApiErrorI18n(c, i18n.MsgOrgNameTaken)
		case errors.Is(err, model.ErrOrgUserNotFound):
			common.ApiErrorI18n(c, i18n.MsgOrgUserNotFound)
		case errors.Is(err, model.ErrOrgUserAlreadyInOrg):
			common.ApiErrorI18n(c, i18n.MsgOrgUserAlreadyInOrg)
		case errors.Is(err, model.ErrOrgMemberIsAgent):
			common.ApiErrorI18n(c, i18n.MsgOrgMemberIsAgent)
		default:
			common.ApiError(c, err)
		}
		return
	}

	recordManageAudit(c, "org.create", map[string]interface{}{
		"id":     org.Id,
		"name":   orgAuditName(org),
		"group":  org.Group,
		"quota":  req.Quota,
		"owner":  ownerUsername,
		"status": org.Status,
	})
	// 归属代理商单独走绑定路径：写 organizations.agent_id 并同步全部成员 users.agent_id。
	if req.AgentId > 0 {
		if err := model.SetOrganizationAgent(org.Id, req.AgentId); err != nil {
			respondOrgAgentError(c, err)
			return
		}
		recordManageAudit(c, "org.agent_bind", map[string]interface{}{
			"id":     org.Id,
			"name":   orgAuditName(org),
			"agent":  req.AgentId,
			"action": "create",
		})
	}
	created, ok := loadOrganization(c, org.Id)
	if !ok {
		return
	}
	common.ApiSuccessI18n(c, i18n.MsgCreateSuccess, created)
}

// adminUpdateOrganizationRequest 系统管理员可改的全部企业字段（含分组与标识以外的计费相关项）
type adminUpdateOrganizationRequest struct {
	DisplayName         *string `json:"display_name"`
	Group               *string `json:"group"`
	WarningThreshold    *int64  `json:"warning_threshold"`
	NotifyType          *string `json:"notify_type"`
	NotifyTarget        *string `json:"notify_target"`
	DailyUsageAlert     *int64  `json:"daily_usage_alert"`
	CacheEnabled        *bool   `json:"cache_enabled"`
	CacheTTL            *int    `json:"cache_ttl"`
	AllowWalletFallback *bool   `json:"allow_wallet_fallback"`
	HidePoolQuota       *bool   `json:"hide_pool_quota"`
	// DisablePersonalWallet 禁用成员个人账户开关（充值/兑换/订阅拦截 + 计费强制仅池）。
	DisablePersonalWallet *bool `json:"disable_personal_wallet"`
	// AgentId 非 nil 时重设归属代理商（0=收回为直销），走 SetOrganizationAgent 同步成员。
	AgentId *int `json:"agent_id"`
}

// AdminUpdateOrganization 更新企业设置。分组变更会连带同步全部成员账号的分组，
// 否则新老成员计费倍率不一致。企业标识 name 是唯一稳定键，创建后不可改。
func AdminUpdateOrganization(c *gin.Context) {
	org, ok := loadOrganizationByIdParam(c)
	if !ok {
		return
	}
	var req adminUpdateOrganizationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	fields := map[string]interface{}{}
	cacheTouched := false
	alertTouched := false

	if req.DisplayName != nil {
		displayName := strings.TrimSpace(*req.DisplayName)
		if displayName == "" {
			common.ApiErrorI18n(c, i18n.MsgOrgDisplayNameEmpty)
			return
		}
		fields["display_name"] = displayName
	}
	if req.WarningThreshold != nil {
		if *req.WarningThreshold < 0 {
			common.ApiErrorI18n(c, i18n.MsgOrgThresholdInvalid)
			return
		}
		fields["warning_threshold"] = *req.WarningThreshold
		alertTouched = true
	}
	if req.DailyUsageAlert != nil {
		if *req.DailyUsageAlert < 0 {
			common.ApiErrorI18n(c, i18n.MsgOrgThresholdInvalid)
			return
		}
		fields["daily_usage_alert"] = *req.DailyUsageAlert
		alertTouched = true
	}
	if req.NotifyType != nil || req.NotifyTarget != nil {
		// 渠道与目标成对校验：目标语义随渠道变化（邮箱列表 / webhook URL），
		// 未配置渠道时目标一并清空。
		notifyType := org.NotifyType
		if req.NotifyType != nil {
			notifyType = strings.TrimSpace(*req.NotifyType)
		}
		notifyTarget := org.NotifyTarget
		if req.NotifyTarget != nil {
			notifyTarget = strings.TrimSpace(*req.NotifyTarget)
		}
		if !orgNotifyTypes[notifyType] {
			common.ApiErrorI18n(c, i18n.MsgOrgNotifyTypeInvalid)
			return
		}
		if notifyType == "" {
			notifyTarget = ""
		} else if err := model.ValidateOrgNotify(notifyType, notifyTarget); err != nil {
			common.ApiErrorI18n(c, i18n.MsgOrgNotifyTargetInvalid)
			return
		}
		fields["notify_type"] = notifyType
		fields["notify_target"] = notifyTarget
		alertTouched = true
	}
	if req.CacheEnabled != nil {
		if *req.CacheEnabled && !common.RedisEnabled {
			common.ApiErrorI18n(c, i18n.MsgOrgCacheFeatureDisabled)
			return
		}
		fields["cache_enabled"] = *req.CacheEnabled
		cacheTouched = true
	}
	if req.CacheTTL != nil {
		if *req.CacheTTL < 1 || *req.CacheTTL > model.OrgCacheTTLMax {
			common.ApiErrorI18n(c, i18n.MsgOrgCacheTTLInvalid, map[string]any{"Max": model.OrgCacheTTLMax})
			return
		}
		fields["cache_ttl"] = *req.CacheTTL
		cacheTouched = true
	}
	if req.AllowWalletFallback != nil {
		fields["allow_wallet_fallback"] = *req.AllowWalletFallback
	}
	if req.HidePoolQuota != nil {
		fields["hide_pool_quota"] = *req.HidePoolQuota
	}
	if req.DisablePersonalWallet != nil {
		fields["disable_personal_wallet"] = *req.DisablePersonalWallet
	}

	// 分组单独走一条同步路径：需要连带更新成员账号的 group
	newGroup := ""
	if req.Group != nil {
		newGroup = strings.TrimSpace(*req.Group)
		if newGroup == "" {
			newGroup = model.DefaultUserGroup
		}
		if !ratio_setting.ContainsGroupRatio(newGroup) {
			common.ApiErrorI18n(c, i18n.MsgOrgGroupInvalid)
			return
		}
	}
	if len(fields) == 0 && newGroup == "" && req.AgentId == nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	if len(fields) > 0 {
		if err := model.UpdateOrganizationFields(org.Id, fields); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	if newGroup != "" && newGroup != org.Group {
		if err := model.UpdateOrganizationGroup(org.Id, newGroup); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	// 归属代理商变更单独走绑定/解绑路径（同步全部成员 users.agent_id + 清授权清单内折扣），
	// 不能当普通字段直写 organizations.agent_id，否则成员归属与白名单不会随之更新。
	if req.AgentId != nil && *req.AgentId != org.AgentId {
		newAgentId := *req.AgentId
		if newAgentId < 0 {
			newAgentId = 0
		}
		if err := model.SetOrganizationAgent(org.Id, newAgentId); err != nil {
			respondOrgAgentError(c, err)
			return
		}
		if newAgentId > 0 {
			recordManageAudit(c, "org.agent_bind", map[string]interface{}{
				"id":     org.Id,
				"name":   orgAuditName(org),
				"agent":  newAgentId,
				"action": "rebind",
			})
		} else {
			recordManageAudit(c, "org.agent_unbind", map[string]interface{}{
				"id":    org.Id,
				"name":  orgAuditName(org),
				"agent": org.AgentId,
			})
		}
	}

	updated, ok := loadOrganization(c, org.Id)
	if !ok {
		return
	}
	name := orgAuditName(updated)
	recordManageAudit(c, "org.update", map[string]interface{}{
		"id":     updated.Id,
		"name":   name,
		"fields": orgFieldNames(fields),
		"group":  updated.Group,
	})
	if cacheTouched {
		recordManageAudit(c, "org.cache_config", map[string]interface{}{
			"id":      updated.Id,
			"name":    name,
			"enabled": updated.CacheEnabled,
			"ttl":     updated.CacheTTL,
		})
	}
	if alertTouched {
		recordManageAudit(c, "org.alert_config", map[string]interface{}{
			"id":        updated.Id,
			"name":      name,
			"threshold": updated.WarningThreshold,
			"daily":     updated.DailyUsageAlert,
			"notify":    updated.NotifyType,
		})
	}
	common.ApiSuccessI18n(c, i18n.MsgUpdateSuccess, updated)
}

// AdminAdjustOrgQuota 企业额度池充值/调额，delta 可为负（负值不得使余额为负）
func AdminAdjustOrgQuota(c *gin.Context) {
	org, ok := loadOrganizationByIdParam(c)
	if !ok {
		return
	}
	var req struct {
		Quota int64 `json:"quota"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	if req.Quota == 0 {
		common.ApiErrorI18n(c, i18n.MsgOrgQuotaInvalid)
		return
	}
	if err := model.IncreaseOrgQuota(org.Id, req.Quota); err != nil {
		if errors.Is(err, model.ErrOrgQuotaInsufficient) {
			common.ApiErrorI18n(c, i18n.MsgOrgQuotaInsufficient)
			return
		}
		if errors.Is(err, model.ErrOrgPoolBelowCommitments) {
			common.ApiErrorI18n(c, i18n.MsgOrgPoolBelowCommitments)
			return
		}
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "org.quota_adjust", map[string]interface{}{
		"id":     org.Id,
		"name":   orgAuditName(org),
		"delta":  req.Quota,
		"before": org.Quota,
		"after":  org.Quota + req.Quota,
	})
	common.ApiSuccessI18n(c, i18n.MsgOperationSuccess, gin.H{"quota": org.Quota + req.Quota})
}

// AdminUpdateOrgStatus 启用/禁用企业。禁用后成员请求不再走企业池。
func AdminUpdateOrgStatus(c *gin.Context) {
	org, ok := loadOrganizationByIdParam(c)
	if !ok {
		return
	}
	var req struct {
		Status int `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	if req.Status != model.OrgStatusEnabled && req.Status != model.OrgStatusDisabled {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	if err := model.UpdateOrganizationStatus(org.Id, req.Status); err != nil {
		common.ApiError(c, err)
		return
	}
	statusText := "enabled"
	if req.Status == model.OrgStatusDisabled {
		statusText = "disabled"
	}
	recordManageAudit(c, "org.status_update", map[string]interface{}{
		"id":     org.Id,
		"name":   orgAuditName(org),
		"status": statusText,
	})
	common.ApiSuccessI18n(c, i18n.MsgUpdateSuccess, nil)
}

// AdminUpdateOrgTokenRate 设置企业 token 消耗费率（0-100，0 表示清除恢复默认 1.0 倍）。
// 保存即覆盖：企业费率同步写入全部成员的个人费率，最后设置覆盖先前设置。
func AdminUpdateOrgTokenRate(c *gin.Context) {
	org, ok := loadOrganizationByIdParam(c)
	if !ok {
		return
	}
	var req struct {
		ExpectedDiscount float64 `json:"expected_discount"`
		PurchaseDiscount float64 `json:"purchase_discount"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	rate, ok := resolveTokenRateFromDiscounts(req.ExpectedDiscount, req.PurchaseDiscount)
	if !ok {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	if err := model.SetOrganizationTokenRate(org.Id, rate, req.ExpectedDiscount, req.PurchaseDiscount); err != nil {
		if errors.Is(err, model.ErrOrgNotFound) {
			common.ApiErrorI18n(c, i18n.MsgOrgNotFound)
			return
		}
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "org.token_rate", map[string]interface{}{
		"id":                org.Id,
		"name":              orgAuditName(org),
		"token_rate":        rate,
		"expected_discount": req.ExpectedDiscount,
		"purchase_discount": req.PurchaseDiscount,
	})
	common.ApiSuccessI18n(c, i18n.MsgUpdateSuccess, nil)
}

// respondOrgAgentError 将企业↔代理商绑定/解绑的哨兵错误映射为 i18n 文案。
func respondOrgAgentError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, model.ErrAgentNotFound):
		common.ApiErrorI18n(c, i18n.MsgAgentNotFound)
	case errors.Is(err, model.ErrAgentDisabled):
		common.ApiErrorI18n(c, i18n.MsgAgentDisabled)
	case errors.Is(err, model.ErrOrgAgentSelfBind):
		common.ApiErrorI18n(c, i18n.MsgOrgAgentSelfBind)
	case errors.Is(err, model.ErrOrgNotFound):
		common.ApiErrorI18n(c, i18n.MsgOrgNotFound)
	default:
		common.ApiError(c, err)
	}
}

// AdminUpdateOrgModelDiscounts 设置企业级按模型折扣（直销企业由超管设，无下限约束），
// 整表覆盖企业折扣并同步全部成员。空配置表示清除（成员一并回到原价）。
func AdminUpdateOrgModelDiscounts(c *gin.Context) {
	org, ok := loadOrganizationByIdParam(c)
	if !ok {
		return
	}
	var req struct {
		Discounts map[string]float64 `json:"discounts"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	normalized, err := common.NormalizeModelDiscounts(req.Discounts)
	if err != nil {
		common.ApiErrorI18n(c, i18n.MsgOrgDiscountInvalid)
		return
	}
	discountsJSON := ""
	if len(normalized) > 0 {
		payload, err := common.Marshal(normalized)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		discountsJSON = string(payload)
	}
	if err := model.SetOrganizationModelDiscounts(org.Id, discountsJSON); err != nil {
		if errors.Is(err, model.ErrOrgNotFound) {
			common.ApiErrorI18n(c, i18n.MsgOrgNotFound)
			return
		}
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "org.model_discounts", map[string]interface{}{
		"id":     org.Id,
		"name":   orgAuditName(org),
		"models": len(normalized),
	})
	common.ApiSuccessI18n(c, i18n.MsgUpdateSuccess, gin.H{"discounts": normalized})
}

// AdminDeleteOrganization 删除企业。仅允许删除已清空成员的企业，
// 避免一次误操作批量解绑用户并重置其分组。
func AdminDeleteOrganization(c *gin.Context) {
	org, ok := loadOrganizationByIdParam(c)
	if !ok {
		return
	}
	if err := model.DeleteOrganization(org.Id); err != nil {
		switch {
		case errors.Is(err, model.ErrOrgNotEmpty):
			common.ApiErrorI18n(c, i18n.MsgOrgNotEmpty)
		case errors.Is(err, model.ErrOrgNotFound):
			common.ApiErrorI18n(c, i18n.MsgOrgNotFound)
		default:
			common.ApiError(c, err)
		}
		return
	}
	recordManageAudit(c, "org.delete", map[string]interface{}{
		"id":   org.Id,
		"name": orgAuditName(org),
	})
	common.ApiSuccessI18n(c, i18n.MsgDeleteSuccess, nil)
}

// AdminGetOrgMembers 查看企业成员（系统管理员按路径参数指定企业）
func AdminGetOrgMembers(c *gin.Context) {
	org, ok := loadOrganizationByIdParam(c)
	if !ok {
		return
	}
	pageInfo := common.GetPageQuery(c)
	keyword := strings.TrimSpace(c.Query("keyword"))
	members, total, err := model.GetOrgMembers(org.Id, keyword, pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(members)
	common.ApiSuccess(c, pageInfo)
}
