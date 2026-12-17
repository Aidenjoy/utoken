package model

import (
	"errors"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"

	"github.com/gin-gonic/gin"
)

const userCacheSchemaVersion = 2

type UserBase struct {
	Id       int    `json:"id"`
	Group    string `json:"group"`
	Email    string `json:"email"`
	Quota    int64  `json:"quota"`
	Status   int    `json:"status"`
	Role     int    `json:"role"`
	Username string `json:"username"`
	Setting  string `json:"setting"`
	// ModelDiscounts 按模型折扣 JSON（管理员配置，空=无折扣），
	// 随用户快照下发至 context，计费链路无需额外查库。
	ModelDiscounts string `json:"model_discounts"`
	// OrgId / OrgRole 是企业（组织）上下文：OrgId=0 表示无企业，
	// OrgRole 取 model.OrgRoleAdmin / OrgRoleMember，与系统角色无关。
	// 两者随用户缓存一起失效（成员变更时调 invalidateUserCache）。
	OrgId   int    `json:"org_id"`
	OrgRole string `json:"org_role"`
	// AgentId / AllowedModels 是代理商授权上下文：AgentId=0 表示无代理归属，
	// 模型访问不受限；AllowedModels 是代理商授权模型清单的 JSON 数组。
	//
	// AllowedModels 不在 users 表上，仅缓存 miss 时回查 agents 表一次（与 OrgRole 同理），
	// 因此分发层每个请求零额外查库。代理商授权变更时由 InvalidateAgentMembersCache
	// 批量删键，共享 Redis 使各节点立即一致。
	//
	// AgentId>0 而 AllowedModels 为空表示代理行缺失或配置损坏，
	// 分发层据此走 fail-open（放行 + 记录错误）而不是把全部流量拦下。
	AgentId        int    `json:"agent_id"`
	AllowedModels  string `json:"allowed_models"`
	AuthVersion    int64  `json:"-"`
	CacheSchema    int    `json:"-"`
	CacheExpiresAt int64  `json:"-"`
	CacheMAC       string `json:"-"`
}

func (user UserBase) cacheMAC() (string, error) {
	user.Quota = 0
	return authCacheMAC(getUserCacheKey(user.Id), struct {
		User           UserBase
		AuthVersion    int64
		CacheSchema    int
		CacheExpiresAt int64
	}{user, user.AuthVersion, user.CacheSchema, user.CacheExpiresAt})
}

func (user *UserBase) WriteContext(c *gin.Context) {
	common.SetContextKey(c, constant.ContextKeyUserGroup, user.Group)
	common.SetContextKey(c, constant.ContextKeyUserQuota, user.Quota)
	common.SetContextKey(c, constant.ContextKeyUserStatus, user.Status)
	common.SetContextKey(c, constant.ContextKeyUserEmail, user.Email)
	common.SetContextKey(c, constant.ContextKeyUserName, user.Username)
	common.SetContextKey(c, constant.ContextKeyUserSetting, user.GetSetting())
	common.SetContextKey(c, constant.ContextKeyUserModelDiscounts, user.ModelDiscounts)
	// 企业上下文：令牌鉴权（TokenAuth）走的是本方法而非 authHelper，
	// 企业维度计费与日志归属依赖这两个 key，因此必须在这里一并写入。
	common.SetContextKey(c, constant.ContextKeyUserOrgId, user.OrgId)
	common.SetContextKey(c, constant.ContextKeyUserOrgRole, user.OrgRole)
	// 代理商授权上下文：分发层的模型白名单与模型列表过滤都读这两个 key。
	common.SetContextKey(c, constant.ContextKeyUserAgentId, user.AgentId)
	common.SetContextKey(c, constant.ContextKeyUserAllowedModels, user.AllowedModels)
}

func (user *UserBase) GetSetting() dto.UserSetting {
	setting := dto.UserSetting{}
	if user.Setting != "" {
		err := common.Unmarshal([]byte(user.Setting), &setting)
		if err != nil {
			common.SysLog(common.LogText("failed to unmarshal setting: %s", err.Error()))
		}
	}
	return setting
}

// getUserCacheKey returns the key for user cache
// 键名带 micro 段：金额口径迁移后，迁移前写入的旧单位余额缓存绝不能被读到。
func getUserCacheKey(userId int) string {
	return fmt.Sprintf("user:micro:%d", userId)
}

func userCacheTTLSeconds() int {
	ttl := common.RedisKeyCacheSeconds()
	if ttl <= 0 {
		return 60
	}
	return ttl
}

// invalidateUserCache clears user cache
func invalidateUserCache(userId int) error {
	if !common.RedisEnabled {
		return nil
	}
	return common.RedisDelKey(getUserCacheKey(userId))
}

// InvalidateUserCache is the exported version of invalidateUserCache.
// 供 controller 等上层包在用户状态变更（如禁用、删除、角色变更）后主动清理缓存。
func InvalidateUserCache(userId int) error {
	return invalidateUserCache(userId)
}

// userBaseWithContext 在用户快照上补齐企业/代理商上下文：OrgRole 与
// AllowedModels 不在 users 表上，仅缓存 miss 时回查一次，分发层每个请求
// 零额外查库。查不到代理行时保持空串，分发层 fail-open 并记录错误。
func userBaseWithContext(user *User) *UserBase {
	base := user.ToBaseUser()
	if user.OrgId > 0 {
		if member, memberErr := GetOrgMember(user.OrgId, user.Id); memberErr == nil {
			base.OrgRole = member.OrgRole
		}
	}
	if user.AgentId > 0 {
		if agent, agentErr := GetAgentById(user.AgentId); agentErr == nil {
			base.AllowedModels = agent.AllowedModelsJSON()
		} else {
			common.SysError(fmt.Sprintf("user %d references missing agent %d: %v", user.Id, user.AgentId, agentErr))
		}
	}
	return base
}

func populateUserCache(user User) error {
	if !common.RedisEnabled {
		return nil
	}
	return writeUserCache(userBaseWithContext(&user), true)
}

// updateUserCache refreshes non-quota user cache fields.
// Quota is maintained by atomic quota delta paths and must not be overwritten
// by stale user snapshots from profile/settings updates.
func updateUserCache(user User) error {
	if !common.RedisEnabled {
		return nil
	}
	return writeUserCache(userBaseWithContext(&user), false)
}

// GetUserCache gets complete user cache from hash
func GetUserCache(userId int) (*UserBase, error) {
	// Try getting from Redis first
	userCache, err := cacheGetUserBase(userId)
	if err == nil {
		return userCache, nil
	}

	// Redis misses and read failures both fall back to the shared database. A
	// version fence newer than the database is the one exception: allowing that
	// snapshot would re-authorize a user while a restrictive update is pending.
	user, err := GetUserById(userId, false)
	if err != nil {
		return nil, err
	}
	if common.RedisEnabled {
		floor, floorErr := getUserAuthVersionFloor(userId)
		if floorErr == nil && floor > user.AuthVersion {
			return nil, ErrUserAuthCachePending
		}
		if err := populateUserCache(*user); err != nil {
			if errors.Is(err, ErrUserAuthCachePending) {
				return nil, err
			}
			common.SysLog(common.LogText("failed to synchronously populate user cache: %s", err.Error()))
		}
	}
	return userBaseWithContext(user), nil
}

func cacheGetUserBase(userId int) (*UserBase, error) {
	if !common.RedisEnabled {
		return nil, fmt.Errorf("redis is not enabled")
	}
	var userCache UserBase
	// Try getting from Redis first
	err := common.RedisHGetObj(getUserCacheKey(userId), &userCache)
	if err != nil {
		return nil, err
	}
	if userCache.Id != userId || userCache.CacheSchema != userCacheSchemaVersion || userCache.AuthVersion <= 0 {
		return nil, fmt.Errorf("user cache schema is stale")
	}
	mac, err := userCache.cacheMAC()
	if err != nil || !validAuthCacheMAC(mac, userCache.CacheMAC, userCache.CacheExpiresAt) {
		return nil, fmt.Errorf("user cache integrity check failed")
	}
	floor, err := getUserAuthVersionFloor(userId)
	if err != nil {
		return nil, err
	}
	if floor > userCache.AuthVersion {
		return nil, ErrUserAuthCachePending
	}
	return &userCache, nil
}

// Add atomic quota operations using hash fields.
// 通过守卫式 Lua 脚本执行：哈希不存在时直接跳过（下次读取会从数据库水合），
// 不会像裸 HINCRBY 那样创建只含 Quota 字段的残缺哈希。
func cacheIncrUserQuota(userId int, delta int64) error {
	if !common.RedisEnabled {
		return nil
	}
	_, err := cacheApplyUserQuotaDelta(userId, delta)
	return err
}

func cacheDecrUserQuota(userId int, delta int64) error {
	return cacheIncrUserQuota(userId, -delta)
}

// syncCreditUserQuotaCache 在授信事务（充值/兑换等）提交后同步把增量补进缓存
// 余额。预扣以缓存值为准（存在期间），授信不能绕过它，否则新到账的额度在
// 缓存过期前不可用；缓存未命中无需处理，下次读取会从已提交的数据库余额水合。
func syncCreditUserQuotaCache(userId int, quota int64, operation string) {
	if quota <= 0 {
		return
	}
	if err := cacheIncrUserQuota(userId, quota); err != nil {
		common.SysLog(common.LogText("failed to sync %s credit to user quota cache: %s", operation, err.Error()))
	}
	rearmWalletQuotaReminderIfRecovered(userId)
}

// Helper functions to get individual fields if needed
func getUserGroupCache(userId int) (string, error) {
	cache, err := GetUserCache(userId)
	if err != nil {
		return "", err
	}
	return cache.Group, nil
}

func getUserQuotaCache(userId int) (int64, error) {
	cache, err := GetUserCache(userId)
	if err != nil {
		return 0, err
	}
	return cache.Quota, nil
}

func getUserNameCache(userId int) (string, error) {
	cache, err := GetUserCache(userId)
	if err != nil {
		return "", err
	}
	return cache.Username, nil
}

func getUserSettingCache(userId int) (dto.UserSetting, error) {
	cache, err := GetUserCache(userId)
	if err != nil {
		return dto.UserSetting{}, err
	}
	return cache.GetSetting(), nil
}

// updateUserQuotaCache 直接回填 Quota 字段。Quota 不参与 cacheMAC 签名，
// 且 RedisHSetField 仅在缓存键已存在时写入，不会创建残缺哈希。
func updateUserQuotaCache(userId int, quota int64) error {
	if !common.RedisEnabled {
		return nil
	}
	return common.RedisHSetField(getUserCacheKey(userId), "Quota", fmt.Sprintf("%d", quota))
}

// updateUserNameCache 刷新用户名。Username 参与 cacheMAC 签名，不能裸改
// 单字段（会使整条缓存校验失败），改为从数据库整体重发布元数据；
// writeUserCache(includeQuota=false) 保留原子增减路径维护的 Quota 计数。
func updateUserNameCache(userId int, _ string) error {
	return PublishUserAuthCache(userId)
}

// RefreshUserGroupCache publishes current user metadata after a group change.
func RefreshUserGroupCache(userId int) error {
	return PublishUserAuthCache(userId)
}

// updateUserModelDiscountsCache 刷新按模型折扣。调用方均已先把折扣写入
// users 表；ModelDiscounts 参与 cacheMAC 签名，同样走整体重发布，
// 保留原子增减路径维护的 Quota 计数。
func updateUserModelDiscountsCache(userId int, _ string) error {
	return PublishUserAuthCache(userId)
}

// GetUserLanguage returns the user's language preference from cache
// Uses the existing GetUserCache mechanism for efficiency
func GetUserLanguage(userId int) string {
	userCache, err := GetUserCache(userId)
	if err != nil {
		return ""
	}
	return userCache.GetSetting().Language
}
