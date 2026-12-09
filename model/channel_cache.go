package model

import (
	"errors"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

var group2model2channels map[string]map[string][]int // enabled channel
var channelsIDM map[int]*Channel                     // all channels include disabled
// channel2advancedCustomConfig caches parsed Advanced Custom (type 58) configs so
// path-aware selection avoids re-parsing JSON per request. Refreshed on full sync.
var channel2advancedCustomConfig map[int]*dto.AdvancedCustomConfig

// channel2resolutionBlacklist 缓存每个渠道预解析的「模型 → 不支持的分辨率」黑名单
// （见 dto.ChannelSettings.ResolutionBlacklist），使按分辨率选路时无需在热路径反复
// 解析 setting JSON。仅收录显式配置了黑名单的渠道；随全量同步刷新。
var channel2resolutionBlacklist map[int]map[string][]string

// channel2upstreamDiscounts 缓存每个渠道预解析的进货折扣（模型名 → ratio），
// 计费快照热路径只读 map，无需反复解析 JSON 或查库。随全量同步刷新。
var channel2upstreamDiscounts map[int]map[string]float64

// channel2upstreamZeroCost 缓存每个渠道的上游 0 成本状态（生效中的渠道级
// 测试计划 / 覆盖当前时刻的渠道级优惠窗口），计费快照热路径只读 map。
// 计划保存/转正、补录/调整/删除都经 InitChannelCache 广播即时刷新；
// 窗口到期由热路径按时间比较兜底，周期同步负责收敛。
var channel2upstreamZeroCost map[int]ChannelUpstreamZeroCost
var channelSyncLock sync.RWMutex

// InitChannelCache 重建本节点渠道/能力缓存，并广播失效通知让其它节点立即重建。
// 所有管理端渠道增删改、密钥刷新、能力修复、上游模型更新都经此入口，因此天然
// 获得跨节点即时同步；周期轮询与订阅端请改用 reloadChannelCacheFromDB 以免回环/风暴。
func InitChannelCache() {
	reloadChannelCacheFromDB()
	publishChannelInvalidation()
}

// reloadChannelCacheFromDB 仅在本节点从数据库重建渠道/能力缓存，不广播。
// 供启动初始化、SyncChannelCache 周期轮询、以及跨节点订阅端调用。
func reloadChannelCacheFromDB() {
	if !common.MemoryCacheEnabled {
		return
	}
	newChannelId2channel := make(map[int]*Channel)
	newChannel2advancedCustomConfig := make(map[int]*dto.AdvancedCustomConfig)
	newChannel2resolutionBlacklist := make(map[int]map[string][]string)
	newChannel2upstreamDiscounts := make(map[int]map[string]float64)
	newChannel2upstreamZeroCost := buildChannelUpstreamZeroCost()
	var channels []*Channel
	DB.Find(&channels)
	for _, channel := range channels {
		newChannelId2channel[channel.Id] = channel
		if channel.Type == constant.ChannelTypeAdvancedCustom {
			if config := channel.GetOtherSettings().AdvancedCustom; config != nil {
				newChannel2advancedCustomConfig[channel.Id] = config
			}
		}
		// 预解析分辨率黑名单，避免按分辨率选路时在热路径反复解析 setting JSON。
		if blacklist := channel.GetSetting().ResolutionBlacklist; len(blacklist) > 0 {
			newChannel2resolutionBlacklist[channel.Id] = blacklist
		}
		if raw := strings.TrimSpace(string(channel.UpstreamDiscounts)); raw != "" {
			var discounts map[string]float64
			if err := common.UnmarshalJsonStr(raw, &discounts); err == nil && len(discounts) > 0 {
				newChannel2upstreamDiscounts[channel.Id] = discounts
			} else if err != nil {
				common.SysError(fmt.Sprintf("channel %d upstream_discounts parse failed: %s", channel.Id, err.Error()))
			}
		}
	}
	var abilities []*Ability
	DB.Find(&abilities)
	groups := make(map[string]bool)
	for _, ability := range abilities {
		groups[ability.Group] = true
	}
	newGroup2model2channels := make(map[string]map[string][]int)
	for group := range groups {
		newGroup2model2channels[group] = make(map[string][]int)
	}
	for _, channel := range channels {
		if channel.Status != common.ChannelStatusEnabled {
			continue // skip disabled channels
		}
		groups := strings.Split(channel.Group, ",")
		for _, group := range groups {
			models := strings.Split(channel.Models, ",")
			for _, model := range models {
				if _, ok := newGroup2model2channels[group][model]; !ok {
					newGroup2model2channels[group][model] = make([]int, 0)
				}
				newGroup2model2channels[group][model] = append(newGroup2model2channels[group][model], channel.Id)
			}
		}
	}

	// sort by priority
	for group, model2channels := range newGroup2model2channels {
		for model, channels := range model2channels {
			sort.Slice(channels, func(i, j int) bool {
				return newChannelId2channel[channels[i]].GetPriority() > newChannelId2channel[channels[j]].GetPriority()
			})
			newGroup2model2channels[group][model] = channels
		}
	}

	channelSyncLock.Lock()
	group2model2channels = newGroup2model2channels
	//channelsIDM = newChannelId2channel
	for i, channel := range newChannelId2channel {
		if channel.ChannelInfo.IsMultiKey {
			channel.Keys = channel.GetKeys()
			if channel.ChannelInfo.MultiKeyMode == constant.MultiKeyModePolling {
				if oldChannel, ok := channelsIDM[i]; ok {
					// 存在旧的渠道，如果是多key且轮询，保留轮询索引信息
					if oldChannel.ChannelInfo.IsMultiKey && oldChannel.ChannelInfo.MultiKeyMode == constant.MultiKeyModePolling {
						channel.ChannelInfo.MultiKeyPollingIndex = oldChannel.ChannelInfo.MultiKeyPollingIndex
					}
				}
			}
		}
	}
	channelsIDM = newChannelId2channel
	channel2advancedCustomConfig = newChannel2advancedCustomConfig
	channel2resolutionBlacklist = newChannel2resolutionBlacklist
	channel2upstreamDiscounts = newChannel2upstreamDiscounts
	channel2upstreamZeroCost = newChannel2upstreamZeroCost
	channelSyncLock.Unlock()
	common.SysLog("channels synced from database")
}

// buildChannelUpstreamZeroCost 重建渠道上游 0 成本状态：生效中的渠道级
// 测试计划（ModelName 空串）+ 覆盖当前时刻的优惠窗口（渠道级与历史按模型）。
// 查询失败只记日志并返回已构建部分，不阻断渠道缓存同步。
func buildChannelUpstreamZeroCost() map[int]ChannelUpstreamZeroCost {
	states := make(map[int]ChannelUpstreamZeroCost)
	activePlans := make([]UpstreamTrialPlan, 0)
	if err := DB.Where("status = ? AND model_name = ?", UpstreamTrialPlanActive, "").
		Find(&activePlans).Error; err != nil {
		common.SysError(fmt.Sprintf("load active channel trial plans failed: %s", err.Error()))
	}
	for i := range activePlans {
		plan := &activePlans[i]
		state := states[plan.ChannelId]
		state.PlanId = plan.Id
		states[plan.ChannelId] = state
	}
	windows, err := listEffectiveGraduationZeroCostWindows()
	if err != nil {
		common.SysError(fmt.Sprintf("load upstream credit windows failed: %s", err.Error()))
		return states
	}
	now := time.Now().Unix()
	for _, window := range windows {
		state := states[window.ChannelId]
		state.applyWindow(window, now)
		states[window.ChannelId] = state
	}
	return states
}

// GetChannelUpstreamZeroCost 返回渠道此刻的上游 0 成本状态（计费快照热路径）。
// 缓存开启时读预构建 map（零 DB）；关闭时回退按渠道限界查询。
// 状态只是入口提示：计划是否仍 active 由调用方读库判定（转正 CAS 以库为准）。
func GetChannelUpstreamZeroCost(channelId int) ChannelUpstreamZeroCost {
	if channelId <= 0 {
		return ChannelUpstreamZeroCost{}
	}
	if common.MemoryCacheEnabled {
		channelSyncLock.RLock()
		state := channel2upstreamZeroCost[channelId]
		channelSyncLock.RUnlock()
		return state
	}
	state := ChannelUpstreamZeroCost{}
	plan, err := GetActiveUpstreamTrialPlan(channelId, "")
	if err != nil {
		common.SysError(fmt.Sprintf("get channel %d active trial plan failed: %s", channelId, err.Error()))
	} else if plan != nil {
		state.PlanId = plan.Id
	}
	windows, err := listChannelGraduationZeroCostWindows(channelId)
	if err != nil {
		common.SysError(fmt.Sprintf("get channel %d credit windows failed: %s", channelId, err.Error()))
		return state
	}
	now := time.Now().Unix()
	for _, window := range windows {
		state.applyWindow(window, now)
	}
	return state
}

func SyncChannelCache(frequency int) {
	for {
		time.Sleep(time.Duration(frequency) * time.Second)
		common.SysLog("syncing channels from database")
		reloadChannelCacheFromDB()
	}
}

// GetChannelUpstreamDiscountRatio 返回渠道某模型的进货折扣 ratio（计费快照热路径）。
// 缓存开启时读预解析 map（零 DB、零 JSON 解析）；关闭时回退单列主键查询。
// 未配置（缺失键）或值非法（NaN/Inf/<0/>1）返回 false，调用方不记录上游金额；
// 显式 0 = 测试渠道，返回 (0, true)，上游成本按 0 快照。
func GetChannelUpstreamDiscountRatio(channelId int, modelName string) (float64, bool) {
	if channelId <= 0 || modelName == "" {
		return 0, false
	}
	var ratio float64
	var ok bool
	if common.MemoryCacheEnabled {
		channelSyncLock.RLock()
		ratio, ok = channel2upstreamDiscounts[channelId][modelName]
		channelSyncLock.RUnlock()
	} else {
		discounts, err := GetChannelUpstreamDiscountsRaw(channelId)
		if err != nil {
			common.SysError(fmt.Sprintf("get channel %d upstream discounts failed: %s", channelId, err.Error()))
			return 0, false
		}
		ratio, ok = discounts[modelName]
	}
	if !ok || math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio < 0 || ratio > 1 {
		return 0, false
	}
	return ratio, true
}

func GetRandomSatisfiedChannel(group string, model string, retry int, requestPath string, requiredResolution string) (*Channel, error) {
	// if memory cache is disabled, get channel directly from database
	if !common.MemoryCacheEnabled {
		return GetChannel(group, model, retry, requestPath, requiredResolution)
	}

	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	// First, try to find channels with the exact model name.
	channels := filterChannelsByRequestPath(group2model2channels[group][model], requestPath)
	channels = filterChannelsByResolution(channels, model, requiredResolution)

	// If no channels found, try to find channels with the normalized model name.
	if len(channels) == 0 {
		normalizedModel := ratio_setting.FormatMatchingModelName(model)
		channels = filterChannelsByRequestPath(group2model2channels[group][normalizedModel], requestPath)
		channels = filterChannelsByResolution(channels, model, requiredResolution)
	}

	if len(channels) == 0 {
		return nil, nil
	}

	if len(channels) == 1 {
		if channel, ok := channelsIDM[channels[0]]; ok {
			return channel, nil
		}
		return nil, fmt.Errorf("数据库一致性错误，渠道# %d 不存在，请联系管理员修复", channels[0])
	}

	uniquePriorities := make(map[int]bool)
	for _, channelId := range channels {
		if channel, ok := channelsIDM[channelId]; ok {
			uniquePriorities[int(channel.GetPriority())] = true
		} else {
			return nil, fmt.Errorf("数据库一致性错误，渠道# %d 不存在，请联系管理员修复", channelId)
		}
	}
	var sortedUniquePriorities []int
	for priority := range uniquePriorities {
		sortedUniquePriorities = append(sortedUniquePriorities, priority)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(sortedUniquePriorities)))

	if retry >= len(uniquePriorities) {
		retry = len(uniquePriorities) - 1
	}
	targetPriority := int64(sortedUniquePriorities[retry])

	// get the priority for the given retry number
	var sumWeight = 0
	var targetChannels []*Channel
	for _, channelId := range channels {
		if channel, ok := channelsIDM[channelId]; ok {
			if channel.GetPriority() == targetPriority {
				sumWeight += channel.GetWeight()
				targetChannels = append(targetChannels, channel)
			}
		} else {
			return nil, fmt.Errorf("数据库一致性错误，渠道# %d 不存在，请联系管理员修复", channelId)
		}
	}

	if len(targetChannels) == 0 {
		return nil, errors.New(fmt.Sprintf("no channel found, group: %s, model: %s, priority: %d", group, model, targetPriority))
	}

	// smoothing factor and adjustment
	smoothingFactor := 1
	smoothingAdjustment := 0

	if sumWeight == 0 {
		// when all channels have weight 0, set sumWeight to the number of channels and set smoothing adjustment to 100
		// each channel's effective weight = 100
		sumWeight = len(targetChannels) * 100
		smoothingAdjustment = 100
	} else if sumWeight/len(targetChannels) < 10 {
		// when the average weight is less than 10, set smoothing factor to 100
		smoothingFactor = 100
	}

	// Calculate the total weight of all channels up to endIdx
	totalWeight := sumWeight * smoothingFactor

	// Generate a random value in the range [0, totalWeight)
	randomWeight := rand.Intn(totalWeight)

	// Find a channel based on its weight
	for _, channel := range targetChannels {
		randomWeight -= channel.GetWeight()*smoothingFactor + smoothingAdjustment
		if randomWeight < 0 {
			return channel, nil
		}
	}
	// return null if no channel is not found
	return nil, errors.New("channel not found")
}

// filterChannelsByResolution 剔除对当前请求分辨率不支持的渠道。能力矩阵是
// (渠道 × 模型 × 分辨率) 三维：黑名单按模型分列（见 dto.ResolutionSupported）。
// requiredResolution 为空（用户未指定，走上游默认档）时不过滤。未收录进
// channel2resolutionBlacklist 的渠道视为支持全部分辨率（向后兼容）。
// 调用方必须持有 channelSyncLock（读锁）；缓存切片只读不改。
func filterChannelsByResolution(channels []int, model string, requiredResolution string) []int {
	res := strings.ToLower(strings.TrimSpace(requiredResolution))
	if res == "" || len(channels) == 0 {
		return channels
	}
	filtered := make([]int, 0, len(channels))
	for _, channelId := range channels {
		if dto.ResolutionSupported(channel2resolutionBlacklist[channelId], model, res) {
			filtered = append(filtered, channelId)
		}
	}
	return filtered
}

// ChannelSupportsResolution 判断渠道在 (模型 × 分辨率) 上是否可用，让选路之外的
// 调用方（素材锁定、智能素材挑渠道）复用同一份能力矩阵判定，避免各处自行解析
// setting。resolution 为空、或渠道未配置黑名单时视为支持（向后兼容）；内存缓存
// 开启时读缓存的黑名单，渠道读不到时不阻断，交由后续选路与提交预检处理。
func ChannelSupportsResolution(channelId int, modelName string, resolution string) bool {
	res := strings.ToLower(strings.TrimSpace(resolution))
	if res == "" {
		return true
	}
	if common.MemoryCacheEnabled {
		channelSyncLock.RLock()
		blacklist := channel2resolutionBlacklist[channelId]
		channelSyncLock.RUnlock()
		return dto.ResolutionSupported(blacklist, modelName, res)
	}
	channel, err := GetChannelById(channelId, true)
	if err != nil || channel == nil {
		return true
	}
	return dto.ResolutionSupported(channel.GetSetting().ResolutionBlacklist, modelName, res)
}

// filterChannelsByRequestPath restricts candidates by request path. Only Advanced
// Custom (type 58) channels are path-checked: they are kept only when one of their
// configured routes matches requestPath. All other channel types always pass.
// When requestPath is empty (non-relay callers) filtering is skipped.
// Caller must hold channelSyncLock (read lock). The cached slice is never mutated.
func filterChannelsByRequestPath(channels []int, requestPath string) []int {
	if requestPath == "" || len(channels) == 0 {
		return channels
	}
	filtered := make([]int, 0, len(channels))
	for _, channelId := range channels {
		channel, ok := channelsIDM[channelId]
		if !ok {
			// keep it so the downstream consistency error is raised as before
			filtered = append(filtered, channelId)
			continue
		}
		if channel.Type != constant.ChannelTypeAdvancedCustom {
			filtered = append(filtered, channelId)
			continue
		}
		if config := channel2advancedCustomConfig[channelId]; config != nil && config.SupportsPath(requestPath) {
			filtered = append(filtered, channelId)
		}
	}
	return filtered
}

func CacheGetChannel(id int) (*Channel, error) {
	if !common.MemoryCacheEnabled {
		return GetChannelById(id, true)
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	c, ok := channelsIDM[id]
	if !ok {
		return nil, fmt.Errorf("渠道# %d，已不存在", id)
	}
	return c, nil
}

func CacheGetChannelInfo(id int) (*ChannelInfo, error) {
	if !common.MemoryCacheEnabled {
		channel, err := GetChannelById(id, true)
		if err != nil {
			return nil, err
		}
		return &channel.ChannelInfo, nil
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	c, ok := channelsIDM[id]
	if !ok {
		return nil, fmt.Errorf("渠道# %d，已不存在", id)
	}
	return &c.ChannelInfo, nil
}

func CacheUpdateChannelStatus(id int, status int) {
	if !common.MemoryCacheEnabled {
		return
	}
	channelSyncLock.Lock()
	defer channelSyncLock.Unlock()
	if channel, ok := channelsIDM[id]; ok {
		channel.Status = status
	}
	if status != common.ChannelStatusEnabled {
		// delete the channel from group2model2channels
		for group, model2channels := range group2model2channels {
			for model, channels := range model2channels {
				for i, channelId := range channels {
					if channelId == id {
						// remove the channel from the slice
						group2model2channels[group][model] = append(channels[:i], channels[i+1:]...)
						break
					}
				}
			}
		}
	}
}

func CacheUpdateChannel(channel *Channel) {
	if !common.MemoryCacheEnabled {
		return
	}
	channelSyncLock.Lock()
	defer channelSyncLock.Unlock()
	if channel == nil {
		return
	}

	if channelsIDM == nil {
		channelsIDM = make(map[int]*Channel)
	}
	if oldChannel, ok := channelsIDM[channel.Id]; ok {
		logger.LogDebug(nil, "CacheUpdateChannel before: id=%d, name=%s, status=%d, polling_index=%d", channel.Id, channel.Name, channel.Status, oldChannel.ChannelInfo.MultiKeyPollingIndex)
	}
	channelsIDM[channel.Id] = channel
	logger.LogDebug(nil, "CacheUpdateChannel after: id=%d, name=%s, status=%d, polling_index=%d", channel.Id, channel.Name, channel.Status, channel.ChannelInfo.MultiKeyPollingIndex)
}
