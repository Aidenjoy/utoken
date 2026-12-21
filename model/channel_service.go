package model

import (
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/pkg/modelclient"
)

// target 对当前能力做一次精确映射，别名不得跨目录选择密钥。
func (v ChannelView) target(kind, name string) string {
	catalog, ok := v.Catalogs[kind]
	if !v.Enabled || !ok || !catalog.HasKey || !slices.Contains(channelKinds, kind) {
		return ""
	}
	if mapped, ok := v.ModelMapping[name]; ok {
		name = mapped
	}
	if !slices.Contains(catalog.Models, name) || kind == modelclient.CategoryVideo && name != channelVideoModel {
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
	if !v.Enabled || service != "" && service != itoa(ChannelServiceID) {
		return out
	}
	for _, kind := range channelKinds {
		catalog := v.Catalogs[kind]
		if !catalog.HasKey || category != "" && category != kind {
			continue
		}
		names := slices.Clone(catalog.Models)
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

// config 用同一版密文中的目录、目标和专用凭据生成请求，禁止相信客户端指定的其他服务。
func (r channelRecord) config(serviceID int, kind, name string) (modelclient.Config, error) {
	if serviceID != 0 && serviceID != ChannelServiceID {
		return modelclient.Config{}, ErrChannelOnly
	}
	target := r.target(kind, strings.TrimSpace(name))
	key := r.Keys[kind]
	version := r.Catalogs[kind].CredentialVersion
	if target == "" || !validChannelKey(key) || version < 1 {
		return modelclient.Config{}, ErrChannelModel
	}
	return modelclient.Config{ServiceID: ChannelServiceID, CredentialVersion: version,
		BaseURL: r.BaseURL, APIKey: key, Model: target}, nil
}

// DirectorSettings 只保留仍在目录中的选择。首次使用时选择目录第一项，不写回或复用个人服务凭据。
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
		if len(models) > 0 && v.target(slot.kind, models[0]) != "" {
			*slot.id, *slot.name = ChannelServiceID, models[0]
		}
	}
	s.AudioServiceID, s.AudioModel = 0, ""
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
