package model

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"
)

// CreativeModelCategoryOverride 保存用户对自动分类结果的手动纠正。
// 自动分类对无法可靠识别的模型可能归类不准，允许用户显式指定，
// 覆盖只影响本用户本服务的该模型，不扩大 API Key 本身的模型权限。
type CreativeModelCategoryOverride struct {
	ID        int    `json:"id" gorm:"primaryKey"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
	UserID    int    `json:"userId" gorm:"uniqueIndex:idx_creative_model_override,priority:1"`
	ServiceID int    `json:"serviceId" gorm:"uniqueIndex:idx_creative_model_override,priority:2"`
	ModelName string `json:"modelName" gorm:"size:191;uniqueIndex:idx_creative_model_override,priority:3"`
	Category  string `json:"category" gorm:"size:16"`
}

func (CreativeModelCategoryOverride) TableName() string { return "creative_model_category_overrides" }

// CreativeAvailableModel 是业务页面可选的一个模型。
// ServiceID 与 ModelName 共同构成唯一选择依据：多个服务可能提供同名模型，
// 只凭模型名无法确定实际使用的 Base URL 与 API Key。
type CreativeAvailableModel struct {
	Endpoints       []string              `json:"-"`
	Metadata        modelclient.ModelInfo `json:"-"`
	ServiceID       int                   `json:"serviceId"`
	ServiceName     string                `json:"serviceName"`
	BaseURL         string                `json:"baseUrl"`
	CredentialVer   int                   `json:"credentialVersion"`
	Model           string                `json:"model"`
	Category        string                `json:"category"`
	CategorySource  string                `json:"categorySource"`
	InputModalities []string              `json:"inputModalities,omitempty"`
	OwnedBy         string                `json:"ownedBy,omitempty"`
}

// CreativeServiceCatalogState 记录单个服务的模型获取结果，
// 用于区分「连接失败」与「连接成功但模型列表为空」。
type CreativeServiceCatalogState struct {
	ServiceID   int    `json:"serviceId"`
	ServiceName string `json:"serviceName"`
	BaseURL     string `json:"baseUrl"`
	Reachable   bool   `json:"reachable"`
	Error       string `json:"error,omitempty"`
	ModelCount  int    `json:"modelCount"`
	HasTypeInfo bool   `json:"hasTypeInfo"`
}

// CreativeModelCatalog 为当前用户的可用模型。ChannelOnly 表示来源仅限站点渠道。
type CreativeModelCatalog struct {
	ChannelOnly bool                            `json:"channelOnly,omitempty"`
	Models      []CreativeAvailableModel        `json:"models"`
	Services    []CreativeServiceCatalogState   `json:"services"`
	Override    []CreativeModelCategoryOverride `json:"overrides"`
}

// ListCreativeModelOverrides 读取当前用户的全部手动分类纠正。
func ListCreativeModelOverrides(userID int) ([]CreativeModelCategoryOverride, error) {
	var overrides []CreativeModelCategoryOverride
	err := DB.Where("user_id = ?", userID).Find(&overrides).Error
	return overrides, err
}

// UpsertCreativeModelCategoryOverride 手动纠正某个模型的分类。
// category 传空串表示撤销纠正，恢复自动分类；传非法值必须报错，
// 不能静默当作撤销，否则用户误填会无声删除已有的纠正记录。
func UpsertCreativeModelCategoryOverride(userID, serviceID int, modelName, category string) error {
	modelName = strings.TrimSpace(modelName)
	if userID <= 0 || serviceID <= 0 || modelName == "" {
		return errors.New("模型服务或模型名称无效")
	}
	if _, err := GetCreativeModelService(userID, serviceID); err != nil {
		return err
	}
	raw := strings.TrimSpace(category)
	normalized := modelclient.NormalizeCategory(raw)
	if raw != "" && normalized == "" {
		return errors.New("模型能力类型无效，仅支持 text、image、video、audio")
	}
	category = normalized
	now := time.Now().Unix()
	if category == "" {
		return DB.Where("user_id = ? AND service_id = ? AND model_name = ?", userID, serviceID, modelName).
			Delete(&CreativeModelCategoryOverride{}).Error
	}
	var current CreativeModelCategoryOverride
	err := DB.Where("user_id = ? AND service_id = ? AND model_name = ?", userID, serviceID, modelName).
		First(&current).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return DB.Create(&CreativeModelCategoryOverride{
			UserID: userID, ServiceID: serviceID, ModelName: modelName,
			Category: category, CreatedAt: now, UpdatedAt: now,
		}).Error
	}
	if err != nil {
		return err
	}
	return DB.Model(&current).Updates(map[string]any{"category": category, "updated_at": now}).Error
}

// serviceModelsResult 是单个服务的并发拉取结果。
type serviceModelsResult struct {
	service     CreativeModelService
	models      []modelclient.Model
	infos       []modelclient.ModelInfo
	hasTypeInfo bool
	err         error
}

// fetchServiceModels 并发拉取单个服务的 /v1/models 与 /v1/modelsinfo。
// /v1/modelsinfo 失败只降级为名称分类，不影响模型列表本身。
func fetchServiceModels(ctx context.Context, service CreativeModelService) serviceModelsResult {
	result := serviceModelsResult{service: service}
	key, err := decryptModelKey(service.EncryptedKey)
	if err != nil {
		result.err = err
		return result
	}
	cfg := modelclient.Config{
		ServiceID: service.ID, CredentialVersion: service.Version,
		BaseURL: service.BaseURL, APIKey: key,
	}
	models, err := modelclient.ListModels(ctx, cfg)
	if err != nil {
		result.err = err
		return result
	}
	result.models = models
	if infos, err := modelclient.ListModelsInfo(ctx, cfg); err == nil {
		result.infos = infos
		result.hasTypeInfo = true
	}
	return result
}

// BuildCreativeModelCatalog 按能力返回已同步的渠道模型，未接入渠道的部署保留个人目录。
func BuildCreativeModelCatalog(userID int, category string) (*CreativeModelCatalog, error) {
	return buildCreativeCatalog(context.Background(), userID, category, "", false)
}

var concurrentCatalogs singleflight.Group

// CompatCatalog 在访问供应商前收窄服务，避免向被排除的主机发送凭证。
func CompatCatalog(ctx context.Context, uid int, service string, utokenID int) (*CreativeModelCatalog, error) {
	if utokenID != 0 {
		channel, err := utokenChannel(ctx, uid, utokenID)
		if err != nil {
			return nil, err
		}
		return channel.catalog("", service), nil
	}
	// 只合并同一用户、同一服务范围的同时请求，不缓存令牌授权或目录。
	result := concurrentCatalogs.DoChan(itoa(uid)+"/"+service, func() (any, error) {
		lookup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return buildCreativeCatalog(lookup, uid, "", service, true)
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return nil, r.Err
		}
		return r.Val.(*CreativeModelCatalog), nil
	}
}

// buildCreativeCatalog 先确定目录来源，渠道模式只返回同步的型号和别名，跳过个人配置和分类覆盖。
func buildCreativeCatalog(parent context.Context, userID int, category, service string, compat bool) (*CreativeModelCatalog, error) {
	// 导入令牌保留其显式授权的旧服务，不得借账号绑定读取原站个人 Key。
	var channel ChannelView
	var err error
	if compat {
		channel, err = ReadChannel(parent)
		if err != nil {
			return nil, ErrChannelConfig
		}
	} else {
		channel, err = ReadUserChannel(parent, userID)
		if err != nil {
			return nil, err
		}
	}
	if channel.Managed() {
		return channel.catalog(category, service), nil
	}
	services, err := listPersonalServices(userID)
	if err != nil {
		return nil, err
	}
	if compat {
		scoped := services[:0]
		for _, s := range services {
			if modelclient.CompatEndpoint(s.BaseURL) && (service == "" || itoa(s.ID) == service) {
				scoped = append(scoped, s)
			}
		}
		services = scoped
	}
	overrides, err := ListCreativeModelOverrides(userID)
	if err != nil {
		return nil, err
	}
	overrideMap := make(map[string]string, len(overrides))
	for _, item := range overrides {
		overrideMap[overrideKey(item.ServiceID, item.ModelName)] = item.Category
	}

	// 始终返回空数组而非 null，前端可直接遍历。
	catalog := &CreativeModelCatalog{
		Models:   []CreativeAvailableModel{},
		Services: []CreativeServiceCatalogState{},
		Override: overrides,
	}
	if catalog.Override == nil {
		catalog.Override = []CreativeModelCategoryOverride{}
	}
	if len(services) == 0 {
		return catalog, nil
	}

	ctx, cancel := context.WithTimeout(parent, modelclient.Timeout())
	defer cancel()

	results := make([]serviceModelsResult, len(services))
	var wg sync.WaitGroup
	for index := range services {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = fetchServiceModels(ctx, services[i])
		}(index)
	}
	wg.Wait()

	for _, result := range results {
		state := CreativeServiceCatalogState{
			ServiceID: result.service.ID, ServiceName: result.service.Name,
			BaseURL: result.service.BaseURL, Reachable: result.err == nil,
			HasTypeInfo: result.hasTypeInfo,
		}
		if result.err != nil {
			state.Error = result.err.Error()
			catalog.Services = append(catalog.Services, state)
			continue
		}
		infoMap := make(map[string]modelclient.ModelInfo, len(result.infos))
		for _, info := range result.infos {
			infoMap[info.ID] = info
		}
		for _, item := range result.models {
			name := strings.TrimSpace(item.ID)
			if name == "" {
				continue
			}
			var infoPtr *modelclient.ModelInfo
			if info, ok := infoMap[name]; ok {
				infoCopy := info
				infoPtr = &infoCopy
			}
			resolved, source := modelclient.Categorize(name, infoPtr, item.SupportedEndpointTypes...)
			if manual, ok := overrideMap[overrideKey(result.service.ID, name)]; ok {
				resolved, source = manual, modelclient.CategorySourceManual
			}
			if category != "" && resolved != category {
				continue
			}
			entry := CreativeAvailableModel{
				ServiceID: result.service.ID, ServiceName: result.service.Name,
				BaseURL: result.service.BaseURL, CredentialVer: result.service.Version,
				Model: name, Category: resolved, CategorySource: source,
			}
			if infoPtr != nil {
				entry.Metadata = *infoPtr
				entry.InputModalities = infoPtr.InputModalities
				entry.OwnedBy = infoPtr.OwnedBy
			}
			if compat {
				entry.Endpoints = item.SupportedEndpointTypes
				if entry.Metadata.Created == 0 {
					entry.Metadata.Created = item.Created
				}
			}
			if entry.OwnedBy == "" {
				entry.OwnedBy = item.OwnedBy
			}
			catalog.Models = append(catalog.Models, entry)
		}
		state.ModelCount = len(result.models)
		catalog.Services = append(catalog.Services, state)
	}

	// 稳定排序：先按服务 ID，再按模型名，保证多页面渲染顺序一致。
	sort.SliceStable(catalog.Models, func(i, j int) bool {
		if catalog.Models[i].ServiceID != catalog.Models[j].ServiceID {
			return catalog.Models[i].ServiceID < catalog.Models[j].ServiceID
		}
		return catalog.Models[i].Model < catalog.Models[j].Model
	})
	return catalog, nil
}

func overrideKey(serviceID int, modelName string) string {
	return strings.Join([]string{itoa(serviceID), modelName}, "\x00")
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	var buf [20]byte
	index := len(buf)
	for value > 0 {
		index--
		buf[index] = byte('0' + value%10)
		value /= 10
	}
	if negative {
		index--
		buf[index] = '-'
	}
	return string(buf[index:])
}

// ResolveCreativeModelForCall 按业务显式提交的 serviceId 与模型名解析调用凭证。
// 先按身份选定凭据，再校验类别和目录，未指定型号时使用当前用户的有效绑定。
func ResolveCreativeModelForCall(userID, serviceID int, modelName, capability string) (modelclient.Config, error) {
	channel, err := userModelChannel(context.Background(), userID)
	if err != nil {
		return modelclient.Config{}, err
	}
	if channel.Managed() {
		if strings.TrimSpace(modelName) == "" {
			if serviceID != 0 && serviceID != ChannelServiceID {
				return modelclient.Config{}, ErrChannelOnly
			}
			return channel.directorConfig(userID, capability)
		}
		return channel.config(serviceID, capability, modelName)
	}
	if serviceID > 0 && common.CreativeModelBaseURL == "" {
		service, err := GetCreativeModelService(userID, serviceID)
		if err != nil {
			return modelclient.Config{}, err
		}
		modelName = strings.TrimSpace(modelName)
		if modelName == "" {
			modelName = serviceModel(service, capability)
		}
		if modelName == "" {
			return modelclient.Config{}, errors.New("请先选择要使用的模型")
		}
		key, err := decryptModelKey(service.EncryptedKey)
		if err != nil {
			return modelclient.Config{}, err
		}
		return modelclient.Config{
			ServiceID: service.ID, CredentialVersion: service.Version,
			BaseURL: service.BaseURL, APIKey: key, Model: modelName,
		}, nil
	}
	// 未显式指定服务时：只有一个服务就自动使用它，多个服务才回退到能力绑定。
	services, err := listPersonalServices(userID)
	if err != nil {
		return modelclient.Config{}, err
	}
	if len(services) == 1 {
		service := services[0]
		resolved := strings.TrimSpace(modelName)
		if resolved == "" {
			resolved = serviceModel(&service, capability)
		}
		if resolved == "" {
			if common.CreativeModelBaseURL != "" {
				return ResolveCreativeModel(userID, capability)
			}
			return modelclient.Config{}, errors.New("请先选择要使用的模型")
		}
		key, err := decryptModelKey(service.EncryptedKey)
		if err != nil {
			return modelclient.Config{}, err
		}
		return modelclient.Config{
			ServiceID: service.ID, CredentialVersion: service.Version,
			BaseURL: service.BaseURL, APIKey: key, Model: resolved,
		}, nil
	}
	return ResolveCreativeModel(userID, capability)
}

// CountPendingVideoGenerationsByService 统计仍依赖该服务的未完成异步视频任务。
// 删除服务会使这些任务无法继续向上游查询结果，因此删除前必须提示。
func CountPendingVideoGenerationsByService(userID, serviceID int) (int, error) {
	var count int64
	err := DB.Model(&DirectorVideoGeneration{}).
		Where("user_id = ? AND model_service_id = ? AND status IN ?",
			userID, serviceID, []string{DirectorGenStatusPending, DirectorGenStatusProcessing}).
		Count(&count).Error
	return int(count), err
}

// ClearDirectorModelServiceBinding 清空指向已删除服务的能力绑定，
// 避免留下指向不存在服务的无效绑定。
func ClearDirectorModelServiceBinding(userID, serviceID int) error {
	var current DirectorModelSettings
	err := DB.Where("user_id = ?", userID).First(&current).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	updates := map[string]any{"updated_at": time.Now().Unix()}
	if current.TextServiceID == serviceID {
		updates["text_service_id"], updates["text_model"] = 0, ""
	}
	if current.ImageServiceID == serviceID {
		updates["image_service_id"], updates["image_model"] = 0, ""
	}
	if current.VideoServiceID == serviceID {
		updates["video_service_id"], updates["video_model"] = 0, ""
	}
	if current.AudioServiceID == serviceID {
		updates["audio_service_id"], updates["audio_model"] = 0, ""
	}
	if len(updates) == 1 {
		return nil
	}
	return DB.Model(&current).Updates(updates).Error
}

// CategorizeServiceModels 对单个服务已获取的模型列表做分类，
// 供视频工厂按能力筛选该服务下可用的模型。
func CategorizeServiceModels(userID, serviceID int, models []modelclient.Model) ([]CreativeAvailableModel, error) {
	service, err := GetCreativeModelService(userID, serviceID)
	if err != nil {
		return nil, err
	}
	overrides, err := ListCreativeModelOverrides(userID)
	if err != nil {
		return nil, err
	}
	overrideMap := make(map[string]string, len(overrides))
	for _, item := range overrides {
		if item.ServiceID == serviceID {
			overrideMap[item.ModelName] = item.Category
		}
	}

	key, err := decryptModelKey(service.EncryptedKey)
	if err != nil {
		return nil, err
	}
	cfg := modelclient.Config{
		ServiceID: service.ID, CredentialVersion: service.Version,
		BaseURL: service.BaseURL, APIKey: key,
	}
	ctx, cancel := context.WithTimeout(context.Background(), modelclient.Timeout())
	defer cancel()
	infoMap := map[string]modelclient.ModelInfo{}
	if infos, infoErr := modelclient.ListModelsInfo(ctx, cfg); infoErr == nil {
		for _, info := range infos {
			infoMap[info.ID] = info
		}
	}

	entries := make([]CreativeAvailableModel, 0, len(models))
	for _, item := range models {
		name := strings.TrimSpace(item.ID)
		if name == "" {
			continue
		}
		var infoPtr *modelclient.ModelInfo
		if info, ok := infoMap[name]; ok {
			infoCopy := info
			infoPtr = &infoCopy
		}
		resolved, source := modelclient.Categorize(name, infoPtr, item.SupportedEndpointTypes...)
		if manual, ok := overrideMap[name]; ok {
			resolved, source = manual, modelclient.CategorySourceManual
		}
		entry := CreativeAvailableModel{
			ServiceID: service.ID, ServiceName: service.Name, BaseURL: service.BaseURL,
			CredentialVer: service.Version, Model: name,
			Category: resolved, CategorySource: source, OwnedBy: item.OwnedBy,
		}
		if infoPtr != nil {
			entry.InputModalities = infoPtr.InputModalities
			if infoPtr.OwnedBy != "" {
				entry.OwnedBy = infoPtr.OwnedBy
			}
		}
		entries = append(entries, entry)
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Model < entries[j].Model })
	return entries, nil
}
