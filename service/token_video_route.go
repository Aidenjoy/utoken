package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
)

var ErrNoVideoKeyChannel = errors.New("当前模型和分辨率暂无可用渠道，请联系管理员")

const (
	videoMappingEmpty        = "mapping_empty"
	videoMappingModelMissing = "mapping_model_missing"
)

// VideoKeyOption 只暴露用户创建视频 Key 所需的模型能力，不包含渠道路由配置。
type VideoKeyOption struct {
	Model      string `json:"model"`
	Supports4K bool   `json:"supports_4k"`
}

// videoRouteContext 保存本次视频 Key 查询、创建或改派使用的账号和授权范围。
type videoRouteContext struct {
	user    *model.UserBase
	groups  []string
	allowed model.AllowedModels
}

// newVideoRouteContext 解析目标账号和有效分组，按需向选项查询记录失败原因。
func newVideoRouteContext(userId int, tokenGroup string, trace *videoOptionTrace) (*videoRouteContext, error) {
	user, err := model.GetUserCache(userId)
	if err != nil {
		trace.add("reason=user_lookup_failed error_type=%T", err)
		return nil, err
	}
	trace.add("account_group=%q has_agent=%t", user.Group, user.AgentId > 0)
	if tokenGroup == "" {
		tokenGroup = user.Group
	}
	var groups []string
	if tokenGroup == "auto" {
		groups = GetUserAutoGroup(user.Group)
	} else {
		if !GroupInUserUsableGroups(user.Group, tokenGroup) {
			trace.add("reason=group_denied")
			return nil, fmt.Errorf("无权访问 %s 分组", tokenGroup)
		}
		groups = []string{tokenGroup}
	}
	if len(groups) == 0 {
		trace.add("reason=no_auto_groups")
		return nil, ErrNoVideoKeyChannel
	}
	return &videoRouteContext{
		user:    user,
		groups:  groups,
		allowed: model.ResolveAllowedModels(user.AgentId, user.AllowedModels),
	}, nil
}

func (ctx *videoRouteContext) allowsModel(modelName string) bool {
	return len(ctx.allowed) == 0 || ctx.allowed.Allows(modelName)
}

// videoRouteConfig 只接受模型映射对应的路由配置。返回空原因表示通过，失败只给出脱敏原因。
func videoRouteConfig(channel *model.Channel, modelName string) (dto.ChannelModelRouteConfig, string) {
	var mapping map[string]string
	raw := channel.GetModelMapping()
	if raw == "" {
		return dto.ChannelModelRouteConfig{}, videoMappingEmpty
	}
	if common.UnmarshalJsonStr(raw, &mapping) != nil {
		return dto.ChannelModelRouteConfig{}, "mapping_invalid"
	}
	if _, ok := mapping[modelName]; !ok {
		return dto.ChannelModelRouteConfig{}, videoMappingModelMissing
	}
	config, ok := channel.GetSetting().ModelRouteConfigs[modelName]
	if !ok {
		return dto.ChannelModelRouteConfig{}, "route_missing"
	}
	if config.Validate(modelName) != nil {
		return dto.ChannelModelRouteConfig{}, "priority_invalid"
	}
	return config, ""
}

// matchChannel 优先匹配已配置的路由，仅普通视频 Key 可回退到支持原模型名的渠道。
// 选项查询通过 trace 记录 4K 匹配过程，创建时只记录实际选中的备用渠道。
func (ctx *videoRouteContext) matchChannel(modelName string, video4K bool, trace *videoOptionTrace) *model.Channel {
	if modelName == "" || !ctx.allowsModel(modelName) {
		return nil
	}
	type candidate struct {
		channel  *model.Channel
		priority int
	}
	seen := make(map[int]bool)
	candidates := make([]candidate, 0)
	// 步骤1：沿用分组和渠道去重规则，记录实际取得的 ID，区分空候选和读库失败。
	trace.add("4k=%t", video4K)
	for _, group := range ctx.groups {
		ids, lookupErr := model.LookupEnabledChannelIdsForGroupModel(group, modelName)
		trace.add("group=%q channel_ids=%v", group, ids)
		if lookupErr != nil {
			trace.add("reason=channel_ids_query_failed error_type=%T", lookupErr)
		} else if len(ids) == 0 {
			trace.add("reason=no_channel_ids")
		}
		for _, channelId := range ids {
			if seen[channelId] {
				trace.add("channel_id=%d reason=duplicate", channelId)
				continue
			}
			seen[channelId] = true
			// 步骤2：按原短路顺序记录第一个不符合条件的原因，避免多读取渠道配置。
			channel, err := model.GetChannelById(channelId, true)
			if err != nil {
				trace.add("channel_id=%d reason=channel_read_failed error_type=%T", channelId, err)
				continue
			}
			if channel.Status != common.ChannelStatusEnabled {
				trace.add("channel_id=%d reason=disabled status=%d", channelId, channel.Status)
				continue
			}
			// 现有 getter 解码失败会清空对应字段，但可能返回部分结果。单独记录异常，不重复解析或改变判定。
			previousSettings := channel.OtherSettings
			bindable := VideoKeyBindableChannel(channel)
			if previousSettings != channel.OtherSettings {
				trace.add("channel_id=%d warning=other_settings_invalid", channelId)
			}
			if !bindable {
				trace.add("channel_id=%d reason=asset_protocol_missing type=%d", channelId, channel.Type)
				continue
			}
			hadSetting := channel.Setting != nil
			config, reason := videoRouteConfig(channel, modelName)
			if hadSetting && channel.Setting == nil {
				trace.add("channel_id=%d warning=setting_invalid", channelId)
			}
			switch {
			case !video4K && (reason == videoMappingEmpty || reason == videoMappingModelMissing) &&
				model.IsVideoModelName(modelName) && slices.Contains(channel.GetModels(), modelName):
				// 未映射的模型按原名转发，忽略残留路由。排序值 0 低于所有显式优先级，不写入渠道配置。
				candidates = append(candidates, candidate{channel: channel, priority: 0})
				continue
			case reason != "":
				trace.add("channel_id=%d reason=%s", channelId, reason)
				continue
			case config.Priority == nil:
				trace.add("channel_id=%d reason=priority_missing", channelId)
				continue
			case video4K && !config.Supports4K:
				trace.add("channel_id=%d reason=4k_unsupported", channelId)
				continue
			}
			trace.add("channel_id=%d priority=%d eligible=true", channelId, *config.Priority)
			candidates = append(candidates, candidate{channel: channel, priority: *config.Priority})
		}
	}
	// 步骤3：记录最终结果，优先级相同时仍选 ID 最小的渠道。
	if len(candidates) == 0 {
		trace.add("reason=no_eligible_channel")
		return nil
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].priority != candidates[j].priority {
			return candidates[i].priority > candidates[j].priority
		}
		return candidates[i].channel.Id < candidates[j].channel.Id
	})
	selected := candidates[0]
	if selected.priority == 0 {
		common.SysLog(fmt.Sprintf("video-key route=original_model user_id=%d model=%q channel_id=%d", ctx.user.Id, modelName, selected.channel.Id))
	}
	trace.add("selected_channel_id=%d", selected.channel.Id)
	return selected.channel
}

// MatchVideoKeyChannel 在创建视频 Key 时计算一次渠道快照，运行时不得重复调用。
func MatchVideoKeyChannel(userId int, tokenGroup, modelName string, video4K bool) (*model.Channel, error) {
	ctx, err := newVideoRouteContext(userId, tokenGroup, nil)
	if err != nil {
		return nil, err
	}
	channel := ctx.matchChannel(modelName, video4K, nil)
	if channel == nil {
		return nil, ErrNoVideoKeyChannel
	}
	return channel, nil
}

// ListVideoKeyOptions 列出指定分组下用户有权查看的已启用视频模型。
func ListVideoKeyOptions(userId int, tokenGroup string) ([]VideoKeyOption, error) {
	return ListVideoKeyOptionsWithContext(context.Background(), userId, tokenGroup)
}

// ListVideoKeyOptionsWithContext 按目标用户和指定分组列出视频选项，用请求 ID 关联每个筛选阶段。
func ListVideoKeyOptionsWithContext(req context.Context, userId int, tokenGroup string) ([]VideoKeyOption, error) {
	// 步骤1：确认实际分组和代理限制，不记录授权配置或折扣。
	var scope videoOptionTrace
	ctx, err := newVideoRouteContext(userId, tokenGroup, &scope)
	if err != nil {
		logger.LogWarn(req, fmt.Sprintf("video-options stage=scope user_id=%d%s", userId, scope.String()))
		return nil, err
	}
	logger.LogInfo(req, fmt.Sprintf("video-options stage=scope user_id=%d%s groups=%q allowlist_enabled=%t",
		userId, scope.String(), ctx.groups, len(ctx.allowed) > 0))

	// 步骤2：区分分组没有模型、未识别为视频、代理未授权和查询异常。
	modelSet := make(map[string]bool)
	for _, group := range ctx.groups {
		models, lookupErr := model.LookupGroupEnabledModels(group)
		if lookupErr != nil {
			logger.LogWarn(req, fmt.Sprintf("video-options stage=models user_id=%d group=%q reason=models_query_failed error_type=%T", userId, group, lookupErr))
		}
		var denied []string
		candidates := 0
		for _, modelName := range models {
			if !model.IsVideoModelName(modelName) {
				continue
			}
			if !ctx.allowsModel(modelName) {
				denied = append(denied, modelName)
				continue
			}
			candidates++
			modelSet[modelName] = true
		}
		logger.LogInfo(req, fmt.Sprintf("video-options stage=models user_id=%d group=%q enabled=%d non_video=%d agent_denied=%q candidates=%d",
			userId, group, len(models), len(models)-candidates-len(denied), denied, candidates))
	}
	modelNames := make([]string, 0, len(modelSet))
	for modelName := range modelSet {
		modelNames = append(modelNames, modelName)
	}
	sort.Strings(modelNames)
	// 步骤3：分组和授权决定模型可见性。渠道匹配仅用于判断 4K 能力，创建 Key 时仍独立校验。
	source := "abilities"
	if common.MemoryCacheEnabled {
		source = "memory"
	}
	options := make([]VideoKeyOption, 0, len(modelNames))
	for _, modelName := range modelNames {
		var trace videoOptionTrace
		supports4K := ctx.matchChannel(modelName, true, &trace) != nil
		options = append(options, VideoKeyOption{Model: modelName, Supports4K: supports4K})
		logger.LogInfo(req, fmt.Sprintf("video-options stage=match user_id=%d model=%q source=%s included=true supports_4k=%t%s",
			userId, modelName, source, supports4K, trace.String()))
	}
	return options, nil
}

// ValidateVideoTokenChannel 校验超管手动改派，优先级不参与手动改派判断。
func ValidateVideoTokenChannel(token *model.Token, channelID int) error {
	if token == nil || token.KeyType != model.TokenKeyTypeVideo || channelID <= 0 {
		return ValidateTokenBindChannel(channelID)
	}
	channel, err := resolveBoundVideoChannel(channelID)
	if err != nil {
		return err
	}
	ctx, err := newVideoRouteContext(token.UserId, token.Group, nil)
	if err != nil {
		return err
	}
	if !ctx.allowsModel(token.VideoModel) {
		return fmt.Errorf("渠道 %d 不在目标用户的模型授权范围内", channelID)
	}
	enabled := false
	for _, group := range ctx.groups {
		if model.IsChannelEnabledForGroupModel(group, token.VideoModel, channelID) {
			enabled = true
			break
		}
	}
	if !enabled {
		return fmt.Errorf("渠道 %d 不支持密钥分组和模型 %s", channelID, token.VideoModel)
	}
	config, reason := videoRouteConfig(channel, token.VideoModel)
	if reason != "" || (token.Video4K && !config.Supports4K) {
		return fmt.Errorf("渠道 %d 不支持密钥模型 %s 或所需分辨率", channelID, token.VideoModel)
	}
	return nil
}

// videoOptionTrace 汇总分组授权或单个视频模型的 4K 能力匹配记录。
type videoOptionTrace struct {
	strings.Builder
}

// add 仅追加 ID、分组、状态和预定义原因，不写入渠道配置或错误正文。
func (t *videoOptionTrace) add(format string, args ...any) {
	if t != nil {
		fmt.Fprintf(&t.Builder, " ["+format+"]", args...)
	}
}
