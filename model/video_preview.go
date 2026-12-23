package model

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
)

// VideoPreviewChannels 从数据库读取分组内可用的视频渠道，绑定 Key 时只查该渠道。
// 仅选路需要的列，配置解析失败时不能调用会清空并保存配置的 GetSetting/GetOtherSettings。
func VideoPreviewChannels(group, modelName, resolution, requestPath string, boundID int) ([]*Channel, error) {
	query := DB.Table("channels").
		Select("channels.id, channels.type, channels.name, channels.status, channels.setting, channels.settings, abilities.priority, abilities.weight").
		Joins("JOIN abilities ON abilities.channel_id = channels.id").
		Where("channels.status = ? AND abilities.enabled = ?", common.ChannelStatusEnabled, true).
		Where("abilities."+commonGroupCol+" = ? AND abilities.model = ?", group, modelName)
	if boundID > 0 {
		query = query.Where("channels.id = ?", boundID)
	}
	var channels []*Channel
	if err := query.Order("abilities.weight DESC").Find(&channels).Error; err != nil {
		return nil, err
	}

	// 和正式选路一样，先过滤路径、分辨率，再取最高优先级。不可用时不改派绑定渠道。
	var tier []*Channel
	for _, channel := range channels {
		if channel.Type == constant.ChannelTypeAdvancedCustom {
			var other dto.ChannelOtherSettings
			if common.UnmarshalJsonStr(channel.OtherSettings, &other) != nil || !other.AdvancedCustom.SupportsPath(requestPath) {
				continue
			}
		}
		if resolution != "" && channel.Setting != nil && *channel.Setting != "" {
			var settings dto.ChannelSettings
			if common.UnmarshalJsonStr(*channel.Setting, &settings) != nil || !settings.SupportsResolution(modelName, resolution) {
				continue
			}
		}
		if len(tier) == 0 || channel.GetPriority() > tier[0].GetPriority() {
			tier = []*Channel{channel}
		} else if channel.GetPriority() == tier[0].GetPriority() {
			tier = append(tier, channel)
		}
	}
	return tier, nil
}
