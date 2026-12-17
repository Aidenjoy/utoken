package service

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
)

var ErrNoVideoKeyChannel = errors.New("当前模型和分辨率暂无可用渠道，请联系管理员")

// VideoKeyOption 只暴露用户创建视频 Key 所需的模型能力，不包含渠道路由配置。
type VideoKeyOption struct {
	Model      string `json:"model"`
	Supports4K bool   `json:"supports_4k"`
}

// VideoKeyChannelOption 超管「按渠道」创建视频 Key 的渠道候选：
// 只暴露渠道 ID/名称及其可用视频模型，不包含进价与路由细节。
type VideoKeyChannelOption struct {
	Id     int      `json:"id"`
	Name   string   `json:"name"`
	Models []string `json:"models"`
}

type videoRouteContext struct {
	user    *model.UserBase
	groups  []string
	allowed model.AllowedModels
}

func newVideoRouteContext(userId int, tokenGroup string) (*videoRouteContext, error) {
	user, err := model.GetUserCache(userId)
	if err != nil {
		return nil, err
	}
	if tokenGroup == "" {
		tokenGroup = user.Group
	}
	var groups []string
	if tokenGroup == "auto" {
		groups = GetUserAutoGroup(user.Group)
	} else {
		if !GroupInUserUsableGroups(user.Group, tokenGroup) {
			return nil, fmt.Errorf("无权访问 %s 分组", tokenGroup)
		}
		groups = []string{tokenGroup}
	}
	if len(groups) == 0 {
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

// videoRouteConfig 只接受模型映射行对应的路由配置，防止残留配置参与匹配。
func videoRouteConfig(channel *model.Channel, modelName string) (dto.ChannelModelRouteConfig, bool) {
	var mapping map[string]string
	if channel.GetModelMapping() == "" || common.UnmarshalJsonStr(channel.GetModelMapping(), &mapping) != nil {
		return dto.ChannelModelRouteConfig{}, false
	}
	if _, ok := mapping[modelName]; !ok {
		return dto.ChannelModelRouteConfig{}, false
	}
	config, ok := channel.GetSetting().ModelRouteConfigs[modelName]
	if !ok || config.Validate(modelName) != nil {
		return dto.ChannelModelRouteConfig{}, false
	}
	return config, true
}

func (ctx *videoRouteContext) matchChannel(modelName string, video4K bool) *model.Channel {
	if modelName == "" || !ctx.allowsModel(modelName) {
		return nil
	}
	type candidate struct {
		channel  *model.Channel
		priority int
	}
	seen := make(map[int]bool)
	candidates := make([]candidate, 0)
	for _, group := range ctx.groups {
		for _, channelId := range model.GetEnabledChannelIdsForGroupModel(group, modelName) {
			if seen[channelId] {
				continue
			}
			seen[channelId] = true
			channel, err := model.GetChannelById(channelId, true)
			if err != nil || channel.Status != common.ChannelStatusEnabled {
				continue
			}
			config, ok := videoRouteConfig(channel, modelName)
			if !ok || config.Priority == nil || (video4K && !config.Supports4K) {
				continue
			}
			candidates = append(candidates, candidate{channel: channel, priority: *config.Priority})
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].priority != candidates[j].priority {
			return candidates[i].priority > candidates[j].priority
		}
		return candidates[i].channel.Id < candidates[j].channel.Id
	})
	return candidates[0].channel
}

// MatchVideoKeyChannel 在创建视频 Key 时计算一次渠道快照，运行时不得重复调用。
func MatchVideoKeyChannel(userId int, tokenGroup, modelName string, video4K bool) (*model.Channel, error) {
	ctx, err := newVideoRouteContext(userId, tokenGroup)
	if err != nil {
		return nil, err
	}
	channel := ctx.matchChannel(modelName, video4K)
	if channel == nil {
		return nil, ErrNoVideoKeyChannel
	}
	return channel, nil
}

// ListVideoKeyOptions 枚举当前用户至少有一个可匹配渠道的视频模型。
func ListVideoKeyOptions(userId int, tokenGroup string) ([]VideoKeyOption, error) {
	ctx, err := newVideoRouteContext(userId, tokenGroup)
	if err != nil {
		return nil, err
	}
	modelSet := make(map[string]bool)
	for _, group := range ctx.groups {
		for _, modelName := range model.GetGroupEnabledModels(group) {
			if model.IsVideoModelName(modelName) && ctx.allowsModel(modelName) {
				modelSet[modelName] = true
			}
		}
	}
	modelNames := make([]string, 0, len(modelSet))
	for modelName := range modelSet {
		modelNames = append(modelNames, modelName)
	}
	sort.Strings(modelNames)
	options := make([]VideoKeyOption, 0, len(modelNames))
	for _, modelName := range modelNames {
		if ctx.matchChannel(modelName, false) == nil {
			continue
		}
		options = append(options, VideoKeyOption{
			Model:      modelName,
			Supports4K: ctx.matchChannel(modelName, true) != nil,
		})
	}
	return options, nil
}

// videoChannelModels 枚举渠道上在用户授权范围内且在 Key 分组下启用的视频模型。
// 「按渠道」创建与空模型 Key 改派共用这一口径：模型跟随渠道，不做快照，
// 不要求素材上传协议或模型映射/路由配置（路由配置仅参与按模型自动匹配）。
func videoChannelModels(ctx *videoRouteContext, channel *model.Channel) []string {
	models := make([]string, 0)
	for _, modelName := range channel.GetModels() {
		modelName = strings.TrimSpace(modelName)
		if modelName == "" || !model.IsVideoModelName(modelName) || !ctx.allowsModel(modelName) {
			continue
		}
		enabled := false
		for _, group := range ctx.groups {
			if model.IsChannelEnabledForGroupModel(group, modelName, channel.Id) {
				enabled = true
				break
			}
		}
		if enabled {
			models = append(models, modelName)
		}
	}
	sort.Strings(models)
	return models
}

// ListVideoKeyChannels 枚举目标用户/分组下可被视频 Key 绑定的渠道及其可用视频模型。
func ListVideoKeyChannels(userId int, tokenGroup string) ([]VideoKeyChannelOption, error) {
	ctx, err := newVideoRouteContext(userId, tokenGroup)
	if err != nil {
		return nil, err
	}
	channels, err := model.GetEnabledChannels()
	if err != nil {
		return nil, err
	}
	options := make([]VideoKeyChannelOption, 0)
	for _, channel := range channels {
		models := videoChannelModels(ctx, channel)
		if len(models) == 0 {
			continue
		}
		options = append(options, VideoKeyChannelOption{Id: channel.Id, Name: channel.Name, Models: models})
	}
	sort.Slice(options, func(i, j int) bool { return options[i].Id < options[j].Id })
	return options, nil
}

// VideoChannelAllowsModel 判定渠道型视频 Key（未绑定单一模型）能否调用给定模型：
// 模型必须是视频模型且在渠道模型列表中。分组/代理商授权由分发层另行校验。
func VideoChannelAllowsModel(channel *model.Channel, modelName string) bool {
	if channel == nil || !model.IsVideoModelName(modelName) {
		return false
	}
	for _, name := range channel.GetModels() {
		if strings.TrimSpace(name) == modelName {
			return true
		}
	}
	return false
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
	ctx, err := newVideoRouteContext(token.UserId, token.Group)
	if err != nil {
		return err
	}
	if token.VideoModel == "" {
		// 渠道型视频 Key：模型跟随渠道，只要求渠道在 Key 分组下至少有一个可用视频模型。
		if len(videoChannelModels(ctx, channel)) == 0 {
			return fmt.Errorf("渠道 %d 在密钥分组下没有可用的视频模型", channelID)
		}
		return nil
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
	if !VideoChannelAllowsModel(channel, token.VideoModel) {
		return fmt.Errorf("渠道 %d 不支持密钥模型 %s", channelID, token.VideoModel)
	}
	// 4K 能力仅在渠道显式声明了路由配置时校验；未配置的渠道不因此拦截。
	if token.Video4K {
		if config, ok := videoRouteConfig(channel, token.VideoModel); ok && !config.Supports4K {
			return fmt.Errorf("渠道 %d 不支持密钥模型 %s 的 4K 分辨率", channelID, token.VideoModel)
		}
	}
	return nil
}
