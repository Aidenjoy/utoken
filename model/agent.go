package model

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"gorm.io/gorm"
)

// 代理商（Reseller）体系：管理员把已注册用户提升为代理商，并授权其一批模型 +
// 每个模型的折扣下限；代理商用邀请码引流，被邀请用户注册后绑定到该代理商，
// 只能调用授权的这些模型，代理商可在下限之上为自己的成员单独设置按模型折扣。
//
// 与"企业（组织）"完全解耦：代理商不是系统角色，成员之间不互见、不共享额度池，
// 平台也不自动返佣（无佣金）。折扣只作用于钱包计费，额度与倍率口径不变。
const (
	AgentStatusEnabled  = 1
	AgentStatusDisabled = 2
)

var (
	ErrAgentNotFound      = errors.New("agent not found")
	ErrAgentAlreadyExists = errors.New("user is already an agent")
	// ErrAgentUserInOrg 已是企业成员的用户不得被提升为代理商。企业折扣保存时整表覆盖
	// 全部成员的 users.model_discounts，而计费只认这一个字段：该用户一旦成为代理商，
	// 他自己的定价就会被企业折扣冲掉。与 ErrOrgMemberIsAgent 是同一条互斥规则的两端。
	ErrAgentUserInOrg = errors.New("user already belongs to an organization and cannot become an agent")
	// ErrAgentDisabled 代理商已被停用：不得再绑定新的成员/企业，存量绑定不受影响。
	ErrAgentDisabled = errors.New("agent is disabled")
	// ErrAgentModelDiscountsInvalid 是授权配置各类校验失败（通配键、值域、条目数、键长度）
	// 收敛后的哨兵错误。common 里这些子错误多为包内私有，controller 无法逐个 errors.Is，
	// 因此在此统一包一层：前端展示 i18n 文案，具体原因保留在 wrapped message 里供日志排查。
	// 「授权清单为空」不收敛，它有自己的 i18n 文案（common.ErrAgentModelsEmpty）。
	ErrAgentModelDiscountsInvalid = errors.New("invalid agent model discounts")
)

// Agent 代理商记录。ModelDiscounts 存 JSON：{"模型名": 折扣下限}，
// 键即授权模型清单（成员只能调这些模型），值即代理商能给该模型设置的最低折扣，
// 例如 {"gpt-4o":0.8} 表示只授权 gpt-4o，且代理商最多只能给到 8 折（可设 0.8~1.0）。
// 校验统一走 common.NormalizeAgentModelFloors（非空、精确模型名、值域 (0,1]）。
//
// 历史的 min_discount / max_discount 两列已废弃：结构体不再声明，GORM AutoMigrate
// 不会删列，故它们作为孤儿列留在库里，无任何代码读写。
type Agent struct {
	Id     int `json:"id"`
	UserId int `json:"user_id" gorm:"type:int;uniqueIndex;column:user_id"`
	// ModelDiscounts 是授权配置的落库文本，JSON 响应里由 ModelDiscountMap  以对象形式下发。
	ModelDiscounts string `json:"-" gorm:"type:text;column:model_discounts"`
	// MenuVisibility 是代理商可见功能菜单的落库文本（JSON 字符串数组）。空串表示
	// 全部隐藏——代理商默认只发展客户、不使用系统功能菜单；要展示哪些由管理员在
	// 代理商管理里逐个开启。合法键集合见 AgentMenuKeys。
	MenuVisibility string `json:"-" gorm:"type:text;column:menu_visibility"`
	Status         int    `json:"status" gorm:"type:int;default:1;column:status"`
	Remark         string `json:"remark" gorm:"type:varchar(255);column:remark" validate:"max=255"`
	CreatedBy      int    `json:"created_by" gorm:"type:int;column:created_by"`
	CreatedAt      int64  `json:"created_at" gorm:"autoCreateTime;column:created_at"`
	UpdatedAt      int64  `json:"updated_at" gorm:"autoUpdateTime;column:updated_at"`

	// 列表返回时回填，不落库
	Username    string `json:"username" gorm:"-"`
	DisplayName string `json:"display_name" gorm:"-"`
	Email       string `json:"email" gorm:"-"`
	InviteCount int64  `json:"invite_count" gorm:"-"`
	// ModelDiscountMap 是授权配置的对象视图，前端直接当 Record<string, number> 用，
	// 不必自己 JSON.parse 一段字符串。永不为 nil（无配置时是空对象）。
	ModelDiscountMap map[string]float64 `json:"model_discounts" gorm:"-"`
	// MenuVisibilityList 是 MenuVisibility 的对象视图（string[]），前端直接消费。
	// 永不为 nil（无配置时是空数组，等价于全部隐藏）。
	MenuVisibilityList []string `json:"menu_visibility" gorm:"-"`
}

// syncResponseFields 把落库文本同步到 JSON 响应视图字段（授权折扣 + 可见菜单）。
// 凡是写出 Agent 之前都要调一次，否则响应里会是上一版的配置。
func (a *Agent) syncResponseFields() {
	floors := FilterDiscountsToOnlineModels(a.ModelFloors())
	a.ModelDiscountMap = floors
	a.MenuVisibilityList = ParseAgentMenuVisibility(a.MenuVisibility)
}

// AgentMenuKeys 是代理商可见性可配置的菜单键全集，必须与前端
// features/agents/types.ts 的 AGENT_MENU_KEYS 保持一致。未列出的键在
// NormalizeAgentMenuVisibility 里会被拒绝，防止脏数据写入。
var AgentMenuKeys = []string{
	"experience",     // 体验 / Test Models
	"prompt_library", // 提示词库 / Prompt Library
	"enterprises",    // 我的企业 / My Enterprises（代理商发展企业客户）
}

var agentMenuKeySet = func() map[string]bool {
	set := make(map[string]bool, len(AgentMenuKeys))
	for _, key := range AgentMenuKeys {
		set[key] = true
	}
	return set
}()

// retiredAgentMenuKeys 是已下线业务的菜单键。存量代理商配置里可能还留着这些键，
// 写入时静默丢弃而不是报错，避免旧前端回传历史键时代理商管理接口整体失败。
var retiredAgentMenuKeys = map[string]bool{
	"video_factory": true,
	"model_styling": true,
	"viral_hero":    true,
	"viral_design":  true,
	"asset_library": true,
}

// ParseAgentMenuVisibility 解析可见菜单落库文本。空串或解析失败返回空数组
// （等价于全部隐藏），并过滤掉不在 AgentMenuKeys 里的历史脏键。
func ParseAgentMenuVisibility(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return []string{}
	}
	var keys []string
	if err := common.Unmarshal([]byte(trimmed), &keys); err != nil {
		common.SysError("failed to unmarshal agent menu visibility: " + err.Error())
		return []string{}
	}
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		if agentMenuKeySet[key] {
			out = append(out, key)
		}
	}
	return out
}

// NormalizeAgentMenuVisibility 校验并序列化可见菜单键为落库文本。出现未知键直接
// 报错（交由控制器返回参数错误），已下线业务的键静默丢弃，合法键去重并按
// AgentMenuKeys 固定顺序排列，与前端展示顺序一致。空输入或过滤后为空返回空串（全部隐藏）。
func NormalizeAgentMenuVisibility(keys []string) (string, error) {
	requested := make(map[string]bool, len(keys))
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if retiredAgentMenuKeys[key] {
			continue
		}
		if !agentMenuKeySet[key] {
			return "", errors.New("unknown agent menu key: " + key)
		}
		requested[key] = true
	}
	ordered := make([]string, 0, len(AgentMenuKeys))
	for _, key := range AgentMenuKeys {
		if requested[key] {
			ordered = append(ordered, key)
		}
	}
	if len(ordered) == 0 {
		return "", nil
	}
	payload, err := common.Marshal(ordered)
	if err != nil {
		return "", err
	}
	return string(payload), nil
}

// AllowedModels 是代理商授权模型清单的内存表示，用于按请求模型名做白名单匹配。
type AllowedModels map[string]bool

// ParseAllowedModels 解析授权模型清单 JSON（字符串数组）。
// 空串或解析失败返回 nil，调用方据此走 fail-open（放行并记录错误），
// 因为白名单查不到就拒绝会让配置异常放大成全站中断。
func ParseAllowedModels(modelsJSON string) AllowedModels {
	trimmed := strings.TrimSpace(modelsJSON)
	if trimmed == "" {
		return nil
	}
	var names []string
	if err := common.Unmarshal([]byte(trimmed), &names); err != nil {
		common.SysError("failed to unmarshal agent allowed models: " + err.Error())
		return nil
	}
	allowed := make(AllowedModels, len(names)*2)
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		allowed[name] = true
		// 与渠道能力表（group2model2channels）一致：额外登记归一化模型名，
		// 使 gpt-4o-2024-11-20 这类带日期后缀的变体能命中管理员配置的族名。
		allowed[ratio_setting.FormatMatchingModelName(name)] = true
	}
	return allowed
}

// Allows 判断请求模型是否在授权清单内。清单为空一律返回 false，
// 由调用方决定是"拒绝"还是"fail-open 放行"。
func (a AllowedModels) Allows(modelName string) bool {
	if len(a) == 0 || modelName == "" {
		return false
	}
	if a[modelName] {
		return true
	}
	return a[ratio_setting.FormatMatchingModelName(modelName)]
}

// Filter 从候选模型名里筛出授权的部分，保持入参顺序。
// 用于模型广场与 GetUserModels，避免前端展示的模型与实调能力不一致。
//
// 清单为空时原样返回而不返回 nil：空清单等价于「不受限」（无代理归属或
// fail-open），若在这里把列表清空，代理配置损坏就会直接把用户的可用模型清成空。
func (a AllowedModels) Filter(models []string) []string {
	if len(a) == 0 {
		return models
	}
	filtered := make([]string, 0, len(models))
	for _, name := range models {
		if a.Allows(name) {
			filtered = append(filtered, name)
		}
	}
	return filtered
}

// ResolveAllowedModels 把「用户所属代理商 + 授权清单快照」解析成白名单。
// 返回 nil 一律表示「不做白名单限制」，有两种来源，调用方靠 agentId 区分：
//   - agentId<=0：用户无代理归属，本就应放行全部模型；
//   - agentId>0 但快照解析不出清单：代理行缺失或 JSON 损坏，此时 fail-open。
//
// 三个执行点（分发拦截、模型广场列表、GetUserModels）共用这一份解析，
// 避免对同一用户给出「能看见但调不通」或反过来的不一致结果。
func ResolveAllowedModels(agentId int, allowedModelsJSON string) AllowedModels {
	if agentId <= 0 {
		return nil
	}
	return ParseAllowedModels(allowedModelsJSON)
}

// ModelFloors 返回授权配置 {模型名: 折扣下限}，解析失败或为空返回 nil。
func (a *Agent) ModelFloors() map[string]float64 {
	return common.ParseModelDiscounts(a.ModelDiscounts)
}

// AllowedModelsJSON 返回授权模型清单的 JSON 数组，用于写入用户缓存快照。
// 配置为空或序列化失败返回空串，与 ParseAllowedModels 的 fail-open 判定对齐。
func (a *Agent) AllowedModelsJSON() string {
	floors := a.ModelFloors()
	if len(floors) == 0 {
		return ""
	}
	names := make([]string, 0, len(floors))
	for name := range floors {
		names = append(names, name)
	}
	sort.Strings(names)
	payload, err := common.Marshal(names)
	if err != nil {
		common.SysError("failed to marshal agent allowed models: " + err.Error())
		return ""
	}
	return string(payload)
}

// GetAgentByUserId 按用户 ID 读取代理商，未找到返回 ErrAgentNotFound。
func GetAgentByUserId(userId int) (*Agent, error) {
	if userId <= 0 {
		return nil, ErrAgentNotFound
	}
	var agent Agent
	if err := DB.Where("user_id = ?", userId).First(&agent).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrAgentNotFound
		}
		return nil, err
	}
	agent.syncResponseFields()
	return &agent, nil
}

// GetAgentById 按主键读取代理商，未找到返回 ErrAgentNotFound。
func GetAgentById(id int) (*Agent, error) {
	if id <= 0 {
		return nil, ErrAgentNotFound
	}
	var agent Agent
	if err := DB.Where("id = ?", id).First(&agent).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrAgentNotFound
		}
		return nil, err
	}
	agent.syncResponseFields()
	return &agent, nil
}

// ListAgents 分页返回代理商，并回填用户名/邮箱与其名下邀请码数量。
func ListAgents(pageInfo *common.PageInfo) (agents []*Agent, total int64, err error) {
	if err = DB.Model(&Agent{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err = DB.Order("id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&agents).Error; err != nil {
		return nil, 0, err
	}
	backfillAgentUserInfo(agents)
	return agents, total, nil
}

// backfillAgentUserInfo 批量回填代理商展示信息，避免 N+1 查询。
func backfillAgentUserInfo(agents []*Agent) {
	if len(agents) == 0 {
		return
	}
	ids := make([]int, 0, len(agents))
	for _, a := range agents {
		ids = append(ids, a.UserId)
		a.syncResponseFields()
	}

	var users []User
	if err := DB.Model(&User{}).Where("id IN ?", ids).Find(&users).Error; err == nil {
		byId := make(map[int]*User, len(users))
		for i := range users {
			byId[users[i].Id] = &users[i]
		}
		for _, a := range agents {
			if u, ok := byId[a.UserId]; ok {
				a.Username = u.Username
				a.DisplayName = u.DisplayName
				a.Email = u.Email
			}
		}
	}

	type inviteCountRow struct {
		OwnerUserId int   `gorm:"column:owner_user_id"`
		Cnt         int64 `gorm:"column:cnt"`
	}
	var rows []inviteCountRow
	if err := DB.Model(&InviteCode{}).
		Select("owner_user_id", "count(*) as cnt").
		Where("owner_type = ? AND owner_user_id IN ?", OwnerTypeAgent, ids).
		Group("owner_user_id").
		Find(&rows).Error; err == nil {
		cntByUser := make(map[int]int64, len(rows))
		for _, r := range rows {
			cntByUser[r.OwnerUserId] = r.Cnt
		}
		for _, a := range agents {
			a.InviteCount = cntByUser[a.UserId]
		}
	}
}

// CreateAgent 提升用户为代理商。同一用户不可重复提升；已是企业成员的用户不可提升
// （企业折扣会整表覆盖其 users.model_discounts，两套折扣体系互斥）。
func CreateAgent(agent *Agent) error {
	if agent == nil || agent.UserId <= 0 {
		return ErrAgentNotFound
	}
	if err := validateAgentModelDiscounts(agent.ModelDiscounts); err != nil {
		return err
	}
	var count int64
	if err := DB.Model(&Agent{}).Where("user_id = ?", agent.UserId).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrAgentAlreadyExists
	}
	inOrg, err := isInAnyOrgTx(DB, agent.UserId)
	if err != nil {
		return err
	}
	if inOrg {
		return ErrAgentUserInOrg
	}
	if agent.Status == 0 {
		agent.Status = AgentStatusEnabled
	}
	if err := DB.Create(agent).Error; err != nil {
		return err
	}
	agent.syncResponseFields()
	return nil
}

// UpdateAgentFields 按字段白名单更新代理商信息。
// 改动授权清单会立刻影响其全部成员的模型可见性，因此必须失效成员的用户缓存，
// 否则各节点仍按旧白名单放行/拦截，最长滞后一个缓存 TTL。
func UpdateAgentFields(id int, fields map[string]interface{}) error {
	if id <= 0 {
		return ErrAgentNotFound
	}
	if len(fields) == 0 {
		return nil
	}
	if raw, ok := fields["model_discounts"]; ok {
		jsonStr, _ := raw.(string)
		if err := validateAgentModelDiscounts(jsonStr); err != nil {
			return err
		}
	}
	res := DB.Model(&Agent{}).Where("id = ?", id).Updates(fields)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrAgentNotFound
	}
	if _, touched := fields["model_discounts"]; touched {
		InvalidateAgentMembersCache(id)
	}
	return nil
}

// DeleteAgent 删除代理商记录，并解除其成员的归属（agent_id 置 0）。
// 解绑后成员恢复全模型访问——与"查不到代理行则 fail-open"的语义一致，
// 避免删除代理商把已付费成员永久锁死在白名单外。历史邀请码保留不动。
func DeleteAgent(id int) error {
	if id <= 0 {
		return ErrAgentNotFound
	}
	var agent Agent
	if err := DB.Where("id = ?", id).First(&agent).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrAgentNotFound
		}
		return err
	}

	err := DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Where("id = ?", id).Delete(&Agent{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrAgentNotFound
		}
		return tx.Model(&User{}).Where("agent_id = ?", id).Update("agent_id", 0).Error
	})
	if err != nil {
		return err
	}

	InvalidateAgentMembersCache(id)
	return nil
}

// SetUserAgentBinding 由管理员手动把用户绑定到代理商（agentId>0）或解绑（agentId=0）。
// 绑定等价于该用户用代理商邀请码注册：写入 users.agent_id 后即成为该代理商成员，
// 受授权模型白名单约束、并享受代理商为其配置的按模型折扣。agent_id 是权限字段，
// 通用更新路径不得覆盖，只走本函数与 DeleteAgent 解绑。改完必须失效该用户缓存，
// AllowedModels 才能在下次缓存 miss 时按新归属重算（与注册绑定同一口径）。
func SetUserAgentBinding(userId int, agentId int) error {
	if userId <= 0 {
		return errors.New("id 为空！")
	}
	if agentId < 0 {
		agentId = 0
	}
	if err := DB.Model(&User{}).Where("id = ?", userId).Update("agent_id", agentId).Error; err != nil {
		return err
	}
	return invalidateUserCache(userId)
}

// CreateAgentMemberUser 代理商新建个人成员账号：一个事务里建号并写入 users.agent_id，
// 中途失败不会留下无归属的孤儿账号。
//
// 与企业内建号（CreateOrgMemberUser）同口径的两条约束：
//   - 系统角色固定 RoleCommonUser，成员身份只体现在 users.agent_id
//   - 个人钱包 0 起步、不发注册赠送：赠送额度会被批量建号套走
//
// 代理商只有这一条发展个人成员的入口——认领既有用户属于权限变更，只能由系统管理员
// 在用户侧调 SetUserAgentBinding 完成。
func CreateAgentMemberUser(user *User, agentId int) error {
	if user == nil {
		return errors.New("invalid agent member user")
	}
	if agentId <= 0 {
		return ErrAgentNotFound
	}
	user.Role = common.RoleCommonUser
	user.AgentId = agentId
	if err := DB.Transaction(func(tx *gorm.DB) error {
		var agent Agent
		if err := lockForUpdate(tx).Where("id = ?", agentId).First(&agent).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrAgentNotFound
			}
			return err
		}
		if agent.Status != AgentStatusEnabled {
			return ErrAgentDisabled
		}
		if err := user.InsertWithTx(tx, 0); err != nil {
			return err
		}
		if err := tx.Model(&User{}).Where("id = ?", user.Id).Update("quota", 0).Error; err != nil {
			return err
		}
		user.Quota = 0
		return nil
	}); err != nil {
		return err
	}
	user.FinishInsert(0)
	return nil
}

// KickAgentMember 代理商踢出个人成员：解绑 users.agent_id（置 0）并清零该代理商
// 授权清单内的折扣键（清单外可能是超管直设，保留），随后失效用户缓存使 AllowedModels
// 恢复全模型访问。企业成员不走此路径（归属随企业），调用方需先确认用户不属于任何企业。
func KickAgentMember(userId int, agentId int) error {
	if userId <= 0 {
		return errors.New("id 为空！")
	}
	floorKeys, err := agentFloorModelKeysTx(DB, agentId)
	if err != nil {
		return err
	}
	if err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&User{}).Where("id = ?", userId).Update("agent_id", 0).Error; err != nil {
			return err
		}
		return stripMemberDiscountKeysTx(tx, []int{userId}, floorKeys)
	}); err != nil {
		return err
	}
	return invalidateUserCache(userId)
}

// GetAgentUsernames 批量返回代理商 ID → 代理商用户名的映射。
// 代理商已被删除或归属用户不存在时对应键缺席，调用方按空串处理。
func GetAgentUsernames(agentIds []int) (map[int]string, error) {
	names := make(map[int]string)
	if len(agentIds) == 0 {
		return names, nil
	}
	var agents []Agent
	if err := DB.Select("id, user_id").Where("id IN ?", agentIds).Find(&agents).Error; err != nil {
		return nil, err
	}
	if len(agents) == 0 {
		return names, nil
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
		return nil, err
	}
	nameById := make(map[int]string, len(owners))
	for _, o := range owners {
		nameById[o.Id] = o.Username
	}
	for agentId, ownerId := range ownerIdByAgent {
		if name, ok := nameById[ownerId]; ok {
			names[agentId] = name
		}
	}
	return names, nil
}

// validateAgentModelDiscounts 校验已序列化的授权配置：解析后交给 common 做规则校验。
// 此处只做校验，不修改入参；序列化由 controller 在拿到规范化结果后完成。
func validateAgentModelDiscounts(discountsJSON string) error {
	floors := common.ParseModelDiscounts(discountsJSON)
	if _, err := common.NormalizeAgentModelFloors(floors); err != nil {
		if errors.Is(err, common.ErrAgentModelsEmpty) {
			return err
		}
		return fmt.Errorf("%w：%v", ErrAgentModelDiscountsInvalid, err)
	}
	return nil
}

// InvalidateAgentMembersCache 清除某代理商全部成员的用户缓存。
// 用户缓存只存在于共享 Redis 中，删键即对所有节点生效，无需额外广播。
func InvalidateAgentMembersCache(agentId int) {
	if agentId <= 0 || !common.RedisEnabled {
		return
	}
	var userIds []int
	if err := DB.Model(&User{}).Where("agent_id = ?", agentId).Pluck("id", &userIds).Error; err != nil {
		common.SysError("failed to load agent members for cache invalidation: " + err.Error())
		return
	}
	for _, userId := range userIds {
		if err := invalidateUserCache(userId); err != nil {
			common.SysError("failed to invalidate agent member cache: " + err.Error())
		}
	}
}
