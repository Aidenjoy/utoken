package service

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"golang.org/x/sync/singleflight"
)

// ErrMultipleAssetBindings 阻止未来新增上游后将用户素材静默送往不确定的审核方。
var ErrMultipleAssetBindings = errors.New("multiple video asset bindings")

// ResolveVideoAssetChannel 按会话用户的视频密钥解析唯一可用的素材渠道。0 表示没有有效绑定。
func ResolveVideoAssetChannel(userID int, clientIP string) (int, error) {
	// 步骤1：复用令牌鉴权的分组和 IP 限制，多模型与不同分辨率的密钥可共用同一绑定。
	user, err := model.GetUserCache(userID)
	if err != nil || user == nil || user.Status != common.UserStatusEnabled {
		return 0, err
	}
	bindings, err := model.GetVideoAssetBindings(userID)
	if err != nil {
		return 0, err
	}
	usable := GetUserUsableGroups(user.Group)
	ip := net.ParseIP(clientIP)
	groups := make(map[int][]string)
	for i := range bindings {
		key := &bindings[i]
		if allowed := key.GetIpLimits(); len(allowed) > 0 && (ip == nil || !common.IsIpInCIDRList(ip, allowed)) {
			continue
		}
		group := key.Group
		if group == "" {
			group = user.Group
		}
		if _, ok := usable[group]; !ok {
			continue
		}
		if group == "auto" {
			groups[key.ChannelId] = append(groups[key.ChannelId], GetUserAutoGroup(user.Group)...)
		} else if ratio_setting.ContainsGroupRatio(group) {
			groups[key.ChannelId] = append(groups[key.ChannelId], group)
		}
	}
	if len(groups) == 0 {
		return 0, nil
	}

	// 步骤2：只允许启用且支持素材协议的绑定；不能将空结果交给默认全量同步。
	channels, err := model.GetChannelsByIds(slices.Collect(maps.Keys(groups)))
	if err != nil {
		return 0, err
	}
	var selected int
	for _, ch := range channels {
		if ch.Status != common.ChannelStatusEnabled || !slices.ContainsFunc(ch.GetGroups(), func(group string) bool {
			return slices.Contains(groups[ch.Id], group)
		}) {
			continue
		}
		var other dto.ChannelOtherSettings
		if ch.OtherSettings == "" || common.UnmarshalJsonStr(ch.OtherSettings, &other) != nil || other.AssetUploadProtocol == "" {
			continue
		}
		if selected != 0 {
			return 0, ErrMultipleAssetBindings
		}
		selected = ch.Id
	}
	return selected, nil
}

var sourceReviews singleflight.Group

// ReviewSourceAsset 只提交一份已校验归属的原件。合并同一实例内的并发请求，避免首次送审时重复上传。
func ReviewSourceAsset(source *model.SourceAsset, channelID int) SyncResult {
	if source == nil || channelID <= 0 || AssetProtocolFactoryFunc == nil {
		return SyncResult{Status: model.AssetStatusFailed}
	}
	key := fmt.Sprintf("%d/%d/%d", source.UserID, source.ID, channelID)
	result, _, _ := sourceReviews.Do(key, func() (any, error) {
		return syncToChannel(source, channelID), nil
	})
	return result.(SyncResult)
}
