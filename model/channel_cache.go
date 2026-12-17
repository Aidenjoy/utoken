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
	kitdto "github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

var group2model2channels map[string]map[string][]int // enabled channel
var channelsIDM map[int]*Channel                     // all channels include disabled
// channel2advancedCustomConfig caches parsed Advanced Custom (type 58) configs so
// path-aware selection avoids re-parsing JSON per request. Refreshed on full sync.
var channel2advancedCustomConfig map[int]*kitdto.AdvancedCustomConfig

// channel2resolutionBlacklist 缓存每个渠道预解析的「模型 → 不支持的分辨率」黑名单
// （见 kitdto.ChannelSettings.ResolutionBlacklist），使按分辨率选路时无需在热路径反复
// 解析 setting JSON。仅收录显式配置了黑名单的渠道；随全量同步刷新。
var channel2resolutionBlacklist map[int]map[string][]string

// channel2upstreamDiscounts 缓存每个渠道预解析的进货折扣（模型名 → ratio），
// 计费快照热路径只读 map，无需反复解析 JSON 或查库。随全量同步刷新。
var channel2upstreamDiscounts map[int]map[string]float64

// channel2upstreamOffpeakModels 缓存每个渠道启用「分时计价」的模型集合，
// 计费快照热路径只读 map。随全量同步刷新（同 channel2upstreamDiscounts）。
var channel2upstreamOffpeakModels map[int]map[string]bool

// channel2discountCredit 缓存每个渠道的优惠汇总状态（未优惠时间窗口 + 优惠
// 金额累加余额 B），计费快照热路径只读 map。优惠记录增删改/调整都经
// InitChannelCache 广播即时刷新；窗口判定由热路径/重算按时间比较，
// 不依赖缓存重建时机。
var channel2discountCredit map[int]ChannelDiscountCredit
var channelSyncLock sync.RWMutex

// channelCacheReloadLock runs one channel cache reload at a time, so a reload
// that read the database earlier never publishes over a later one.
var channelCacheReloadLock sync.Mutex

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
	channelCacheReloadLock.Lock()
	defer channelCacheReloadLock.Unlock()
	if !common.MemoryCacheEnabled {
		InvalidatePricingCache()
		rebuildTaskAliasView()
		return
	}
	newChannelId2channel := make(map[int]*Channel)
	newChannel2advancedCustomConfig := make(map[int]*kitdto.AdvancedCustomConfig)
	newChannel2resolutionBlacklist := make(map[int]map[string][]string)
	newChannel2upstreamDiscounts := make(map[int]map[string]float64)
	newChannel2upstreamOffpeakModels := make(map[int]map[string]bool)
	newChannel2discountCredit := buildChannelDiscountCredit()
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
		if raw := strings.TrimSpace(string(channel.UpstreamOffpeakModels)); raw != "" {
			var models []string
			if err := common.UnmarshalJsonStr(raw, &models); err == nil && len(models) > 0 {
				set := make(map[string]bool, len(models))
				for _, name := range models {
					set[name] = true
				}
				newChannel2upstreamOffpeakModels[channel.Id] = set
			} else if err != nil {
				common.SysError(fmt.Sprintf("channel %d upstream_offpeak_models parse failed: %s", channel.Id, err.Error()))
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
		groups := strings.SplitSeq(channel.Group, ",")
		for group := range groups {
			models := channel.GetModels()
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
	channel2upstreamOffpeakModels = newChannel2upstreamOffpeakModels
	channel2discountCredit = newChannel2discountCredit
	channelSyncLock.Unlock()
	// Lock ordering: InvalidatePricingCache acquires updatePricingLock, and
	// GetPricing (holding updatePricingLock) nests channelSyncLock.RLock via
	// loadPricingAdvancedCustomConfigs. channelSyncLock MUST be released before
	// invalidating the pricing cache, otherwise the reversed order deadlocks.
	InvalidatePricingCache()
	rebuildTaskAliasView()
	common.SysLog(common.LogText("channels synced from database"))
}

// buildChannelDiscountCredit 重建渠道优惠汇总状态（未优惠时间窗口 + 余额 B）。
// 查询失败只记日志并返回空 map，不阻断渠道缓存同步。
func buildChannelDiscountCredit() map[int]ChannelDiscountCredit {
	credits, err := listEffectiveChannelDiscountCredits()
	if err != nil {
		common.SysError(fmt.Sprintf("load channel discount credits failed: %s", err.Error()))
		return make(map[int]ChannelDiscountCredit)
	}
	return credits
}

func SyncChannelCache(frequency int) {
	for {
		time.Sleep(time.Duration(frequency) * time.Second)
		common.SysLog(common.LogText("syncing channels from database"))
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

// IsChannelUpstreamOffpeakModel 判断渠道某模型是否启用「分时计价」（计费快照
// 热路径）。缓存开启时读预解析集合；关闭时回退单列主键查询。
func IsChannelUpstreamOffpeakModel(channelId int, modelName string) bool {
	if channelId <= 0 || modelName == "" {
		return false
	}
	if common.MemoryCacheEnabled {
		channelSyncLock.RLock()
		enabled := channel2upstreamOffpeakModels[channelId][modelName]
		channelSyncLock.RUnlock()
		return enabled
	}
	models, err := GetChannelUpstreamOffpeakModelsRaw(channelId)
	if err != nil {
		common.SysError(fmt.Sprintf("get channel %d upstream offpeak models failed: %s", channelId, err.Error()))
		return false
	}
	for _, name := range models {
		if name == modelName {
			return true
		}
	}
	return false
}

// GetRandomSatisfiedChannel 按请求约束 filters（请求路径、任务插件身份等）与
// 分辨率能力矩阵过滤候选后，在目标优先级层内加权随机选渠道。
func GetRandomSatisfiedChannel(group string, model string, retry int, filters []dto.ChannelFilter, requiredResolution string) (*Channel, error) {
	// if memory cache is disabled, get channel directly from database
	if !common.MemoryCacheEnabled {
		return GetChannel(group, model, retry, filters, requiredResolution)
	}

	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	// First, try to find channels with the exact model name.
	channels, _ := filterCandidateIDs(group2model2channels[group][model], model, filters)
	channels = filterChannelsByResolution(channels, model, requiredResolution)

	// If no channels found, try to find channels with the normalized model name.
	if len(channels) == 0 {
		normalizedModel := ratio_setting.RoutingMatchModelName(model)
		channels, _ = filterCandidateIDs(group2model2channels[group][normalizedModel], model, filters)
		channels = filterChannelsByResolution(channels, model, requiredResolution)
	}

	if len(channels) == 0 {
		return nil, nil
	}

	if len(channels) == 1 {
		if channel, ok := channelsIDM[channels[0]]; ok {
			return channel, nil
		}
		return nil, fmt.Errorf("database consistency error: channel #%d does not exist, please contact the administrator", channels[0])
	}

	uniquePriorities := make(map[int]bool)
	for _, channelId := range channels {
		if channel, ok := channelsIDM[channelId]; ok {
			uniquePriorities[int(channel.GetPriority())] = true
		} else {
			return nil, fmt.Errorf("database consistency error: channel #%d does not exist, please contact the administrator", channelId)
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
	var targetChannels []*Channel
	for _, channelId := range channels {
		if channel, ok := channelsIDM[channelId]; ok {
			if channel.GetPriority() == targetPriority {
				targetChannels = append(targetChannels, channel)
			}
		} else {
			return nil, fmt.Errorf("database consistency error: channel #%d does not exist, please contact the administrator", channelId)
		}
	}

	if len(targetChannels) == 0 {
		return nil, errors.New(fmt.Sprintf("no channel found, group: %s, model: %s, priority: %d", group, model, targetPriority))
	}

	return PickWeightedChannel(targetChannels)
}

// PickWeightedChannel selects among channels at the same priority. A set
// with only zero weights is distributed uniformly.
func PickWeightedChannel(targetChannels []*Channel) (*Channel, error) {
	if len(targetChannels) == 0 {
		return nil, errors.New("no channel found")
	}
	sumWeight := 0
	for _, channel := range targetChannels {
		sumWeight += channel.GetWeight()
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
// (渠道 × 模型 × 分辨率) 三维：黑名单按模型分列（见 kitdto.ResolutionSupported）。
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
		if kitdto.ResolutionSupported(channel2resolutionBlacklist[channelId], model, res) {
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
		return kitdto.ResolutionSupported(blacklist, modelName, res)
	}
	channel, err := GetChannelById(channelId, true)
	if err != nil || channel == nil {
		return true
	}
	return kitdto.ResolutionSupported(channel.GetSetting().ResolutionBlacklist, modelName, res)
}

func CacheGetChannel(id int) (*Channel, error) {
	if !common.MemoryCacheEnabled {
		return GetChannelById(id, true)
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	c, ok := channelsIDM[id]
	if !ok {
		return nil, fmt.Errorf("channel #%d no longer exists", id)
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
		return nil, fmt.Errorf("channel #%d no longer exists", id)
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
	if channel == nil {
		channelSyncLock.Unlock()
		return
	}

	if channelsIDM == nil {
		channelsIDM = make(map[int]*Channel)
	}
	if oldChannel, ok := channelsIDM[channel.Id]; ok {
		logger.LogDebug(nil, "CacheUpdateChannel before: id=%d, name=%s, status=%d, polling_index=%d", channel.Id, channel.Name, channel.Status, oldChannel.ChannelInfo.MultiKeyPollingIndex)
	}
	channelsIDM[channel.Id] = channel
	if channel2advancedCustomConfig == nil {
		channel2advancedCustomConfig = make(map[int]*kitdto.AdvancedCustomConfig)
	}
	delete(channel2advancedCustomConfig, channel.Id)
	if channel.Type == constant.ChannelTypeAdvancedCustom {
		if config := channel.GetOtherSettings().AdvancedCustom; config != nil {
			channel2advancedCustomConfig[channel.Id] = config
		}
	}
	logger.LogDebug(nil, "CacheUpdateChannel after: id=%d, name=%s, status=%d, polling_index=%d", channel.Id, channel.Name, channel.Status, channel.ChannelInfo.MultiKeyPollingIndex)
	// Lock ordering: do NOT hold channelSyncLock while calling
	// InvalidatePricingCache. GetPricing acquires updatePricingLock first and then
	// channelSyncLock.RLock (via loadPricingAdvancedCustomConfigs); acquiring
	// updatePricingLock while holding channelSyncLock would be an AB-BA deadlock.
	channelSyncLock.Unlock()
	InvalidatePricingCache()
}
