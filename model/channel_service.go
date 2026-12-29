package model

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/pkg/modelclient"
)

// supportedChannelVideoModel 限制受管视频的真实型号范围，明确标注 4K 的型号不能绕过分辨率限制。
func supportedChannelVideoModel(name string) bool {
	// 导演任务的实际模型名最多存储 128 个字符。
	return utf8.RuneCountInString(name) <= 128 && modelclient.IsSeedanceModel(name) && !channelVideo4K.MatchString(name)
}

// target 先解析一次别名，再按真实型号校验已同步的能力目录和视频范围。
func (v ChannelView) target(kind, name string) string {
	catalog, ok := v.Catalogs[kind]
	if !v.Enabled || !v.HasKey || !ok || !slices.Contains(channelKinds, kind) {
		return ""
	}
	if mapped, ok := v.ModelMapping[name]; ok {
		name = mapped
	}
	if !slices.Contains(catalog.Models, name) || kind == modelclient.CategoryVideo && !supportedChannelVideoModel(name) {
		return ""
	}
	return name
}

// catalog 仅展示上次同步的型号与有效别名，绝不向客户端传递渠道密钥或内部地址。
func (v ChannelView) catalog(category, service string) *CreativeModelCatalog {
	out := &CreativeModelCatalog{
		ChannelOnly: true, Models: []CreativeAvailableModel{}, Services: []CreativeServiceCatalogState{},
		Override: []CreativeModelCategoryOverride{},
	}
	if !v.Enabled || !v.HasKey || service != "" && service != itoa(ChannelServiceID) {
		return out
	}
	for _, kind := range channelKinds {
		catalog := v.Catalogs[kind]
		if category != "" && category != kind {
			continue
		}
		names := slices.Clone(catalog.Models)
		if kind == modelclient.CategoryVideo {
			names = slices.DeleteFunc(names, func(name string) bool { return !supportedChannelVideoModel(name) })
		}
		for alias := range v.ModelMapping {
			if v.target(kind, alias) != "" {
				names = append(names, alias)
			}
		}
		slices.Sort(names)
		for _, name := range names {
			out.Models = append(out.Models, CreativeAvailableModel{
				ServiceID: ChannelServiceID, ServiceName: v.Name, CredentialVer: catalog.CredentialVersion,
				Model: name, Category: kind, CategorySource: modelclient.CategorySourceInfo,
			})
		}
	}
	out.Services = append(out.Services, CreativeServiceCatalogState{
		ServiceID: ChannelServiceID, ServiceName: v.Name, Reachable: true, HasTypeInfo: true, ModelCount: len(out.Models),
	})
	return out
}

// config 用同一版密文中的目录、目标和统一凭据生成请求，禁止相信客户端指定的其他服务。
func (r channelRecord) config(serviceID int, kind, name string) (modelclient.Config, error) {
	if serviceID != 0 && serviceID != ChannelServiceID {
		return modelclient.Config{}, ErrChannelOnly
	}
	target := r.target(kind, strings.TrimSpace(name))
	key := r.Key
	version := r.Catalogs[kind].CredentialVersion
	if target == "" || !validChannelKey(key) || version < 1 {
		return modelclient.Config{}, ErrChannelModel
	}
	return modelclient.Config{ServiceID: ChannelServiceID, CredentialVersion: version,
		BaseURL: r.BaseURL, APIKey: key, Model: target}, nil
}

// DirectorSettings 保留有效选择，视频优先沿用原默认型号，其他能力取目录首项，不写回个人服务配置。
func (v ChannelView) DirectorSettings(s *DirectorModelSettings) {
	for _, slot := range []struct {
		kind string
		id   *int
		name *string
	}{
		{modelclient.CategoryText, &s.TextServiceID, &s.TextModel},
		{modelclient.CategoryImage, &s.ImageServiceID, &s.ImageModel},
		{modelclient.CategoryVideo, &s.VideoServiceID, &s.VideoModel},
	} {
		if *slot.id == ChannelServiceID && v.target(slot.kind, *slot.name) != "" {
			continue
		}
		*slot.id, *slot.name = 0, ""
		models := v.Catalogs[slot.kind].Models
		if slot.kind == modelclient.CategoryVideo {
			*slot.name = v.defaultVideoModel()
		} else if len(models) > 0 && v.target(slot.kind, models[0]) != "" {
			*slot.name = models[0]
		}
		if *slot.name != "" {
			*slot.id = ChannelServiceID
		}
	}
	s.AudioServiceID, s.AudioModel = 0, ""
}

// defaultVideoModel 为未指定型号的素材与导演入口选择已同步的真实视频型号，原默认型号下架后取首个可用项。
func (v ChannelView) defaultVideoModel() string {
	if !v.Enabled || !v.HasKey {
		return ""
	}
	models := v.Catalogs[modelclient.CategoryVideo].Models
	if slices.Contains(models, channelVideoModel) {
		return channelVideoModel
	}
	for _, name := range models {
		if supportedChannelVideoModel(name) {
			return name
		}
	}
	return ""
}

// directorConfig 从与目录一致的快照解析导演项目的实际型号和凭据。
func (r channelRecord) directorConfig(userID int, capability string) (modelclient.Config, error) {
	settings, err := GetDirectorModelSettings(userID)
	if err != nil {
		return modelclient.Config{}, err
	}
	r.DirectorSettings(settings)
	switch capability {
	case modelclient.CategoryImage:
		return r.config(settings.ImageServiceID, capability, settings.ImageModel)
	case modelclient.CategoryVideo:
		return r.config(settings.VideoServiceID, capability, settings.VideoModel)
	case modelclient.CategoryText:
		return r.config(settings.TextServiceID, capability, settings.TextModel)
	default:
		return modelclient.Config{}, ErrChannelModel
	}
}

// DesktopModel 仅公开桌面调用需要的模型标识、能力和服务编号。
type DesktopModel struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	ServiceID int    `json:"service_id"`
}

// DesktopModels 在统一渠道已开放的目录内按会员权益筛选，category 为空时包含所有类型。
func (v ChannelView) DesktopModels(member CanvasMembership, category string) []DesktopModel {
	catalog := v.catalog(category, "")
	models := make([]DesktopModel, 0, len(catalog.Models))
	for _, item := range catalog.Models {
		// 与任务受理共用准入规则，别名和实际型号必须同时满足非空的会员名单。
		if !member.allowsModel(item.Model, v.ModelMapping[item.Model]) {
			continue
		}
		models = append(models, DesktopModel{ID: item.Model, Type: item.Category, ServiceID: item.ServiceID})
	}
	return models
}
