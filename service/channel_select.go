package service

import (
	"errors"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
)

type RetryParam struct {
	Ctx         *gin.Context
	TokenGroup  string
	ModelName   string
	RequestPath string
	// RequiredResolution 为本次请求要求的分辨率（如 "4k"），用于在选路阶段
	// 按 (渠道 × 模型 × 分辨率) 能力矩阵剔除不支持的渠道。为空时不按分辨率过滤。
	RequiredResolution string
	Retry              *int
	resetNextTry       bool
	// previewFromDB 仅在未开启内存缓存的视频预查中使用只读查询。
	previewFromDB bool
}

func (p *RetryParam) GetRetry() int {
	if p.Retry == nil {
		return 0
	}
	return *p.Retry
}

func (p *RetryParam) SetRetry(retry int) {
	p.Retry = &retry
}

func (p *RetryParam) IncreaseRetry() {
	if p.resetNextTry {
		p.resetNextTry = false
		return
	}
	if p.Retry == nil {
		p.Retry = new(int)
	}
	*p.Retry++
}

func (p *RetryParam) ResetRetryNextTry() {
	p.resetNextTry = true
}

// CacheGetRandomSatisfiedChannel tries to get a random channel that satisfies the requirements.
// 尝试获取一个满足要求的随机渠道。
//
// For "auto" tokenGroup with cross-group Retry enabled:
// 对于启用了跨分组重试的 "auto" tokenGroup：
//
//   - Each group will exhaust all its priorities before moving to the next group.
//     每个分组会用完所有优先级后才会切换到下一个分组。
//
//   - Uses ContextKeyAutoGroupIndex to track current group index.
//     使用 ContextKeyAutoGroupIndex 跟踪当前分组索引。
//
//   - Uses ContextKeyAutoGroupRetryIndex to track the global Retry count when current group started.
//     使用 ContextKeyAutoGroupRetryIndex 跟踪当前分组开始时的全局重试次数。
//
//   - priorityRetry = Retry - startRetryIndex, represents the priority level within current group.
//     priorityRetry = Retry - startRetryIndex，表示当前分组内的优先级级别。
//
//   - When GetRandomSatisfiedChannel returns nil (priorities exhausted), moves to next group.
//     当 GetRandomSatisfiedChannel 返回 nil（优先级用完）时，切换到下一个分组。
//
// Example flow (2 groups, each with 2 priorities, RetryTimes=3):
// 示例流程（2个分组，每个有2个优先级，RetryTimes=3）：
//
//	Retry=0: GroupA, priority0 (startRetryIndex=0, priorityRetry=0)
//	         分组A, 优先级0
//
//	Retry=1: GroupA, priority1 (startRetryIndex=0, priorityRetry=1)
//	         分组A, 优先级1
//
//	Retry=2: GroupA exhausted → GroupB, priority0 (startRetryIndex=2, priorityRetry=0)
//	         分组A用完 → 分组B, 优先级0
//
//	Retry=3: GroupB, priority1 (startRetryIndex=2, priorityRetry=1)
//	         分组B, 优先级1
func CacheGetRandomSatisfiedChannel(param *RetryParam) (*model.Channel, string, error) {
	var channel *model.Channel
	var err error
	selectGroup := param.TokenGroup
	userGroup := common.GetContextKeyString(param.Ctx, constant.ContextKeyUserGroup)

	if param.TokenGroup == "auto" {
		if len(setting.GetAutoGroups()) == 0 {
			return nil, selectGroup, errors.New("auto groups is not enabled")
		}
		autoGroups := GetUserAutoGroup(userGroup)

		// startGroupIndex: the group index to start searching from
		// startGroupIndex: 开始搜索的分组索引
		startGroupIndex := 0
		crossGroupRetry := common.GetContextKeyBool(param.Ctx, constant.ContextKeyTokenCrossGroupRetry)

		if lastGroupIndex, exists := common.GetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex); exists {
			if idx, ok := lastGroupIndex.(int); ok {
				startGroupIndex = idx
			}
		}

		for i := startGroupIndex; i < len(autoGroups); i++ {
			autoGroup := autoGroups[i]
			// Calculate priorityRetry for current group
			// 计算当前分组的 priorityRetry
			priorityRetry := param.GetRetry()
			// If moved to a new group, reset priorityRetry and update startRetryIndex
			// 如果切换到新分组，重置 priorityRetry 并更新 startRetryIndex
			if i > startGroupIndex {
				priorityRetry = 0
			}
			logger.LogDebug(param.Ctx, "Auto selecting group: %s, priorityRetry: %d", autoGroup, priorityRetry)

			channel, err = param.pickChannelSkippingOpenCircuits(autoGroup, priorityRetry)
			if err != nil && param.previewFromDB {
				return nil, autoGroup, err
			}
			if channel == nil {
				// Current group has no available channel for this model, try next group
				// 当前分组没有该模型的可用渠道，尝试下一个分组
				logger.LogDebug(param.Ctx, "No available channel in group %s for model %s at priorityRetry %d, trying next group", autoGroup, param.ModelName, priorityRetry)
				// 重置状态以尝试下一个分组
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, i+1)
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupRetryIndex, 0)
				// Reset retry counter so outer loop can continue for next group
				// 重置重试计数器，以便外层循环可以为下一个分组继续
				param.SetRetry(0)
				continue
			}
			common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroup, autoGroup)
			selectGroup = autoGroup
			logger.LogDebug(param.Ctx, "Auto selected group: %s", autoGroup)

			// Prepare state for next retry
			// 为下一次重试准备状态
			if crossGroupRetry && priorityRetry >= common.RetryTimes {
				// Current group has exhausted all retries, prepare to switch to next group
				// This request still uses current group, but next retry will use next group
				// 当前分组已用完所有重试次数，准备切换到下一个分组
				// 本次请求仍使用当前分组，但下次重试将使用下一个分组
				logger.LogDebug(param.Ctx, "Current group %s retries exhausted (priorityRetry=%d >= RetryTimes=%d), preparing switch to next group for next retry", autoGroup, priorityRetry, common.RetryTimes)
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, i+1)
				// Reset retry counter so outer loop can continue for next group
				// 重置重试计数器，以便外层循环可以为下一个分组继续
				param.SetRetry(0)
				param.ResetRetryNextTry()
			} else {
				// Stay in current group, save current state
				// 保持在当前分组，保存当前状态
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, i)
			}
			break
		}
	} else {
		channel, err = param.pickChannelSkippingOpenCircuits(param.TokenGroup, param.GetRetry())
		if err != nil {
			return nil, param.TokenGroup, err
		}
	}
	return channel, selectGroup, nil
}

// pickChannelSkippingOpenCircuits 选择渠道并跳过处于熔断状态的渠道。
//
// GetRandomSatisfiedChannel 是加权随机选择，重复调用通常会得到不同结果，
// 因此对熔断渠道做有限次重抽即可。全部候选都熔断时返回最后一次的结果，
// 而不是直接失败——熔断是保护而非绝对禁止，让请求继续尝试比直接拒绝
// 更符合可用性预期，上游可能已经恢复。
func (p *RetryParam) pickChannelSkippingOpenCircuits(group string, retry int) (*model.Channel, error) {
	const maxPicks = 3
	var lastChannel *model.Channel
	for i := 0; i < maxPicks; i++ {
		var channel *model.Channel
		var err error
		if p.previewFromDB {
			channel, err = model.PreviewVideoChannel([]string{group}, 0, p.ModelName, p.RequestPath, p.RequiredResolution)
		} else {
			channel, err = model.GetRandomSatisfiedChannel(group, p.ModelName, retry, p.RequestPath, p.RequiredResolution)
		}
		if err != nil {
			return nil, err
		}
		if channel == nil {
			return nil, nil
		}
		lastChannel = channel
		if !IsChannelCircuitOpen(channel.Id) {
			return channel, nil
		}
	}
	return lastChannel, nil
}

// PreviewVideoChannel 预查视频使用的渠道。绑定渠道不会参与随机选路或熔断重抽。
func PreviewVideoChannel(c *gin.Context, modelName, resolution string) (*model.Channel, error) {
	const path = "/api/v3/contents/generations/tasks"
	group := model.DefaultUserGroup
	if c.GetInt("token_id") > 0 {
		group = common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
		if id := c.GetInt("token_channel_id"); id > 0 {
			groups := []string{group}
			if group == "auto" {
				groups = GetUserAutoGroup(common.GetContextKeyString(c, constant.ContextKeyUserGroup))
			}
			return model.PreviewVideoChannel(groups, id, modelName, path, resolution)
		}
	}
	channel, _, err := CacheGetRandomSatisfiedChannel(&RetryParam{
		Ctx: c, TokenGroup: group, ModelName: modelName, RequestPath: path,
		RequiredResolution: resolution, previewFromDB: !common.MemoryCacheEnabled,
	})
	return channel, err
}
