package model

import (
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"

	"github.com/gin-gonic/gin"

	"github.com/bytedance/gopkg/util/gopool"
)

// UserBase struct remains the same as it represents the cached data structure
type UserBase struct {
	Id       int    `json:"id"`
	Group    string `json:"group"`
	Email    string `json:"email"`
	Quota    int    `json:"quota"`
	Status   int    `json:"status"`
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
	AgentId       int    `json:"agent_id"`
	AllowedModels string `json:"allowed_models"`
	// SessionVersion 登录凭证版本：改密自增，鉴权时与会话签发时的版本比对，
	// 不一致即视为登录失效（Cookie 会话无法服务端删除，只能靠版本比对）。
	SessionVersion int `json:"session_version"`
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
			common.SysLog("failed to unmarshal setting: " + err.Error())
		}
	}
	return setting
}

// getUserCacheKey returns the key for user cache
func getUserCacheKey(userId int) string {
	return fmt.Sprintf("user:%d", userId)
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

func populateUserCache(userCache *UserBase) error {
	if !common.RedisEnabled {
		return nil
	}

	return common.RedisHSetObj(
		getUserCacheKey(userCache.Id),
		userCache,
		time.Duration(common.RedisKeyCacheSeconds())*time.Second,
	)
}

// updateUserCache refreshes non-quota user cache fields.
// Quota is maintained by atomic quota delta paths and must not be overwritten
// by stale user snapshots from profile/settings updates.
func updateUserCache(user User) error {
	if !common.RedisEnabled {
		return nil
	}
	if err := updateUserGroupCache(user.Id, user.Group); err != nil {
		return err
	}
	if err := updateUserEmailCache(user.Id, user.Email); err != nil {
		return err
	}
	if err := updateUserStatusCache(user.Id, user.Status == common.UserStatusEnabled); err != nil {
		return err
	}
	if err := updateUserNameCache(user.Id, user.Username); err != nil {
		return err
	}
	// ModelDiscounts 故意不在此处刷新：本函数可能收到只带部分字段的 User
	// （如 UpdateSelf 的 cleanUser），零值会误清折扣缓存；折扣写入走专用
	// updateUserModelDiscountsCache，缓存重建时由 ToBaseUser 带入。
	return updateUserSettingCache(user.Id, user.Setting)
}

// GetUserCache gets complete user cache from hash
func GetUserCache(userId int) (userCache *UserBase, err error) {
	var user *User
	var fromDB bool
	defer func() {
		// Update Redis cache asynchronously on successful DB read
		if shouldUpdateRedis(fromDB, err) && userCache != nil {
			cacheToPopulate := *userCache
			gopool.Go(func() {
				if err := populateUserCache(&cacheToPopulate); err != nil {
					common.SysLog("failed to update user status cache: " + err.Error())
				}
			})
		}
	}()

	// Try getting from Redis first
	userCache, err = cacheGetUserBase(userId)
	if err == nil {
		return userCache, nil
	}

	// If Redis fails, get from DB
	fromDB = true
	user, err = GetUserById(userId, false)
	if err != nil {
		return nil, err // Return nil and error if DB lookup fails
	}

	// Create cache object from user data
	userCache = user.ToBaseUser()
	// 企业上下文：OrgRole 不在 users 表上，需回查成员记录（仅缓存 miss 时发生）
	if user.OrgId > 0 {
		if member, memberErr := GetOrgMember(user.OrgId, userId); memberErr == nil {
			userCache.OrgRole = member.OrgRole
		}
	}
	// 代理商授权清单同样不在 users 表上，仅缓存 miss 时回查。
	// 查不到（代理行已删）时保持空串，分发层会 fail-open 并记录错误。
	if user.AgentId > 0 {
		if agent, agentErr := GetAgentById(user.AgentId); agentErr == nil {
			userCache.AllowedModels = agent.AllowedModelsJSON()
		} else {
			common.SysError(fmt.Sprintf("user %d references missing agent %d: %v", userId, user.AgentId, agentErr))
		}
	}

	return userCache, nil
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
	return &userCache, nil
}

// Add atomic quota operations using hash fields
func cacheIncrUserQuota(userId int, delta int64) error {
	if !common.RedisEnabled {
		return nil
	}
	return common.RedisHIncrBy(getUserCacheKey(userId), "Quota", delta)
}

func cacheDecrUserQuota(userId int, delta int64) error {
	return cacheIncrUserQuota(userId, -delta)
}

// Helper functions to get individual fields if needed
func getUserGroupCache(userId int) (string, error) {
	cache, err := GetUserCache(userId)
	if err != nil {
		return "", err
	}
	return cache.Group, nil
}

func getUserQuotaCache(userId int) (int, error) {
	cache, err := GetUserCache(userId)
	if err != nil {
		return 0, err
	}
	return cache.Quota, nil
}

func getUserStatusCache(userId int) (int, error) {
	cache, err := GetUserCache(userId)
	if err != nil {
		return 0, err
	}
	return cache.Status, nil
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

// New functions for individual field updates
func updateUserStatusCache(userId int, status bool) error {
	if !common.RedisEnabled {
		return nil
	}
	statusInt := common.UserStatusEnabled
	if !status {
		statusInt = common.UserStatusDisabled
	}
	return common.RedisHSetField(getUserCacheKey(userId), "Status", fmt.Sprintf("%d", statusInt))
}

func updateUserQuotaCache(userId int, quota int) error {
	if !common.RedisEnabled {
		return nil
	}
	return common.RedisHSetField(getUserCacheKey(userId), "Quota", fmt.Sprintf("%d", quota))
}

func updateUserGroupCache(userId int, group string) error {
	if !common.RedisEnabled {
		return nil
	}
	return common.RedisHSetField(getUserCacheKey(userId), "Group", group)
}

func UpdateUserGroupCache(userId int, group string) error {
	return updateUserGroupCache(userId, group)
}

func updateUserEmailCache(userId int, email string) error {
	if !common.RedisEnabled {
		return nil
	}
	return common.RedisHSetField(getUserCacheKey(userId), "Email", email)
}

func updateUserNameCache(userId int, username string) error {
	if !common.RedisEnabled {
		return nil
	}
	return common.RedisHSetField(getUserCacheKey(userId), "Username", username)
}

func updateUserSettingCache(userId int, setting string) error {
	if !common.RedisEnabled {
		return nil
	}
	return common.RedisHSetField(getUserCacheKey(userId), "Setting", setting)
}

func updateUserModelDiscountsCache(userId int, discounts string) error {
	if !common.RedisEnabled {
		return nil
	}
	return common.RedisHSetField(getUserCacheKey(userId), "ModelDiscounts", discounts)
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
