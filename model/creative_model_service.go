package model

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"gorm.io/gorm"
)

// CreativeModelService is a user-owned external API endpoint. Secret material is never serialized.
type CreativeModelService struct {
	ID           int    `json:"id" gorm:"primaryKey"`
	CreatedAt    int64  `json:"createdAt"`
	UpdatedAt    int64  `json:"updatedAt"`
	UserID       int    `json:"userId" gorm:"uniqueIndex:idx_creative_model_service_user_name,priority:1"`
	Name         string `json:"name" gorm:"size:128;uniqueIndex:idx_creative_model_service_user_name,priority:2"`
	BaseURL      string `json:"baseUrl" gorm:"size:512"`
	APIKeyHint   string `json:"apiKeyHint" gorm:"size:32"`
	EncryptedKey string `json:"-" gorm:"type:text"`
	Version      int    `json:"version"`
	TextModel    string `json:"textModel" gorm:"size:191"`
	ImageModel   string `json:"imageModel" gorm:"size:191"`
	VideoModel   string `json:"videoModel" gorm:"size:191"`
	AudioModel   string `json:"audioModel" gorm:"size:191"`
}

func (CreativeModelService) TableName() string { return "creative_model_services" }

// CreativeModelCredential 保存个人服务的历史凭据。受管渠道只记录版本和原地址，禁止留存密钥副本。
type CreativeModelCredential struct {
	ID           int    `json:"-" gorm:"primaryKey"`
	ServiceID    int    `json:"-" gorm:"uniqueIndex:idx_creative_credential_version,priority:1"`
	Version      int    `json:"-" gorm:"uniqueIndex:idx_creative_credential_version,priority:2"`
	BaseURL      string `json:"-" gorm:"size:512"`
	EncryptedKey string `json:"-" gorm:"type:text"`
	CreatedAt    int64  `json:"-"`
}

func (CreativeModelCredential) TableName() string { return "creative_model_credentials" }

func modelKeyHint(key string) string {
	key = strings.TrimSpace(key)
	if len(key) <= 8 {
		return "****"
	}
	return key[:4] + "****" + key[len(key)-4:]
}

func encryptModelKey(plaintext string) (string, error) {
	if strings.TrimSpace(plaintext) == "" {
		return "", errors.New("API Key 不能为空")
	}
	digest := sha256.Sum256([]byte(common.CryptoSecret))
	block, err := aes.NewCipher(digest[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.RawStdEncoding.EncodeToString(sealed), nil
}

func decryptModelKey(encoded string) (string, error) {
	data, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return "", errors.New("模型服务凭证无法解码")
	}
	digest := sha256.Sum256([]byte(common.CryptoSecret))
	block, err := aes.NewCipher(digest[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil || len(data) < gcm.NonceSize() {
		return "", errors.New("模型服务凭证无效")
	}
	nonce := data[:gcm.NonceSize()]
	plaintext, err := gcm.Open(nil, nonce, data[gcm.NonceSize():], nil)
	if err != nil {
		return "", errors.New("模型服务凭证解密失败，请检查独立加密密钥配置")
	}
	return string(plaintext), nil
}

// CreateCreativeModelService validates the endpoint and atomically stores its first credential version.
func CreateCreativeModelService(userID int, service *CreativeModelService, apiKey string) error {
	baseURL, err := modelclient.NormalizeBaseURL(service.BaseURL)
	if err != nil {
		return err
	}
	service.Name = strings.TrimSpace(service.Name)
	if userID <= 0 || service.Name == "" || len([]rune(service.Name)) > 128 {
		return errors.New("配置名称无效")
	}
	encrypted, err := encryptModelKey(apiKey)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	service.ID = 0
	service.UserID = userID
	service.BaseURL = baseURL
	service.APIKeyHint = modelKeyHint(strings.TrimSpace(apiKey))
	service.EncryptedKey = encrypted
	service.Version = 1
	service.CreatedAt, service.UpdatedAt = now, now
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(service).Error; err != nil {
			return err
		}
		return tx.Create(&CreativeModelCredential{ServiceID: service.ID, Version: 1, BaseURL: baseURL, EncryptedKey: encrypted, CreatedAt: now}).Error
	})
}

const utokenModelServiceName = "UToken"

// ListCreativeModelServices 在统一渠道下仅提供站点视频服务的脱敏标识，供素材入口使用。
func ListCreativeModelServices(userID int) ([]CreativeModelService, error) {
	channel, err := userModelChannel(context.Background(), userID)
	if err != nil {
		return nil, err
	}
	if channel.Managed() {
		videoModel := channel.defaultVideoModel()
		if videoModel == "" {
			return []CreativeModelService{}, nil
		}
		return []CreativeModelService{{
			ID: ChannelServiceID, UserID: userID, Name: channel.Name, VideoModel: videoModel,
			Version: channel.Catalogs[modelclient.CategoryVideo].CredentialVersion,
		}}, nil
	}
	return listPersonalServices(userID)
}

// listPersonalServices 仅用于兼容未启用统一渠道的旧服务，不能从中恢复本次原站登录凭据。
func listPersonalServices(userID int) ([]CreativeModelService, error) {
	var services []CreativeModelService
	query := DB.Where("user_id = ?", userID)
	if common.CreativeModelBaseURL != "" {
		baseURL, err := modelclient.NormalizeBaseURL(common.CreativeModelBaseURL)
		if err != nil {
			return nil, err
		}
		query = query.Where("name = ? AND base_url = ?", utokenModelServiceName, baseURL)
	}
	err := query.Order("id ASC").Find(&services).Error
	return services, err
}

func GetCreativeModelService(userID, serviceID int) (*CreativeModelService, error) {
	var service CreativeModelService
	err := DB.Where("id = ? AND user_id = ?", serviceID, userID).First(&service).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errors.New("模型服务不存在或无权访问")
	}
	return &service, err
}

// UpdateCreativeModelService creates a new credential version only when endpoint or key changes.
// CreativeModelServiceUpdate carries an edit request. Capability models are
// pointers so an omitted field keeps the stored value instead of clearing it.
type CreativeModelServiceUpdate struct {
	Name       string
	BaseURL    string
	TextModel  *string
	ImageModel *string
	VideoModel *string
	AudioModel *string
}

func UpdateCreativeModelService(userID, serviceID int, input *CreativeModelServiceUpdate, apiKey string) (*CreativeModelService, error) {
	current, err := GetCreativeModelService(userID, serviceID)
	if err != nil {
		return nil, err
	}
	baseURL, err := modelclient.NormalizeBaseURL(input.BaseURL)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, errors.New("配置名称不能为空")
	}
	keyChanged := strings.TrimSpace(apiKey) != ""
	endpointChanged := current.BaseURL != baseURL
	encrypted := current.EncryptedKey
	if keyChanged {
		encrypted, err = encryptModelKey(apiKey)
		if err != nil {
			return nil, err
		}
	}
	now := time.Now().Unix()
	err = DB.Transaction(func(tx *gorm.DB) error {
		version := current.Version
		if keyChanged || endpointChanged {
			version++
			if err := tx.Create(&CreativeModelCredential{ServiceID: serviceID, Version: version, BaseURL: baseURL, EncryptedKey: encrypted, CreatedAt: now}).Error; err != nil {
				return err
			}
		}
		updates := map[string]any{
			"name": name, "base_url": baseURL, "updated_at": now, "version": version,
		}
		for column, value := range map[string]*string{
			"text_model": input.TextModel, "image_model": input.ImageModel,
			"video_model": input.VideoModel, "audio_model": input.AudioModel,
		} {
			if value != nil {
				updates[column] = strings.TrimSpace(*value)
			}
		}
		if keyChanged {
			updates["encrypted_key"] = encrypted
			updates["api_key_hint"] = modelKeyHint(strings.TrimSpace(apiKey))
		}
		result := tx.Model(&CreativeModelService{}).Where("id = ? AND user_id = ? AND version = ?", serviceID, userID, current.Version).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("模型服务已被其他请求更新，请刷新后重试")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return GetCreativeModelService(userID, serviceID)
}

// DeleteCreativeModelService revokes every stored credential version for this user-owned service.
func DeleteCreativeModelService(userID, serviceID int) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		result := tx.Where("id = ? AND user_id = ?", serviceID, userID).Delete(&CreativeModelService{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("模型服务不存在或无权访问")
		}
		return tx.Where("service_id = ?", serviceID).Delete(&CreativeModelCredential{}).Error
	})
}

func serviceModel(service *CreativeModelService, capability string) string {
	switch capability {
	case "image":
		return strings.TrimSpace(service.ImageModel)
	case "video":
		return strings.TrimSpace(service.VideoModel)
	case "audio":
		return strings.TrimSpace(service.AudioModel)
	default:
		return strings.TrimSpace(service.TextModel)
	}
}

// ResolveCreativeModel 根据当前站点渠道与导演偏好解析能力，禁用、缺少密钥或未同步时禁止个人回退。
func ResolveCreativeModel(userID int, capability string) (modelclient.Config, error) {
	channel, err := userModelChannel(context.Background(), userID)
	if err != nil {
		return modelclient.Config{}, err
	}
	if channel.Managed() {
		return channel.directorConfig(userID, capability)
	}
	settings, err := GetDirectorModelSettings(userID)
	if err != nil {
		return modelclient.Config{}, err
	}
	var serviceID int
	var modelName string
	switch capability {
	case "image":
		serviceID, modelName = settings.ImageServiceID, settings.ImageModel
	case "video":
		serviceID, modelName = settings.VideoServiceID, settings.VideoModel
	case "audio":
		serviceID, modelName = settings.AudioServiceID, settings.AudioModel
	default:
		serviceID, modelName = settings.TextServiceID, settings.TextModel
	}
	if common.CreativeModelBaseURL != "" {
		services, err := listPersonalServices(userID)
		if err != nil {
			return modelclient.Config{}, err
		}
		if len(services) == 0 {
			return modelclient.Config{}, errors.New("请重新登录获取模型凭据")
		}
		serviceID = services[0].ID
	}
	if serviceID <= 0 {
		return modelclient.Config{}, fmt.Errorf("请先为%s选择服务", DirectorServiceLabel(capability))
	}
	service, err := GetCreativeModelService(userID, serviceID)
	if err != nil {
		return modelclient.Config{}, err
	}
	modelName = strings.TrimSpace(modelName)
	if modelName == "" {
		modelName = serviceModel(service, capability)
	}
	if modelName == "" {
		return modelclient.Config{}, fmt.Errorf("请先在模型设定中选择%s", DirectorServiceLabel(capability))
	}
	key, err := decryptModelKey(service.EncryptedKey)
	if err != nil {
		return modelclient.Config{}, err
	}
	return modelclient.Config{ServiceID: service.ID, CredentialVersion: service.Version, BaseURL: service.BaseURL, APIKey: key, Model: modelName}, nil
}

// CreativeModelServiceConfig 为素材接口解析当前视频凭证，受管渠道仅使用已同步的默认视频型号。
func CreativeModelServiceConfig(userID, serviceID int) (modelclient.Config, error) {
	channel, err := userModelChannel(context.Background(), userID)
	if err != nil {
		return modelclient.Config{}, err
	}
	return channel.videoConfig(userID, serviceID)
}

// videoConfig 在已经确认的来源内选择视频凭证，服务编号不能改变账号的密钥来源。
func (channel channelRecord) videoConfig(userID, serviceID int) (modelclient.Config, error) {
	if channel.Managed() {
		return channel.config(serviceID, modelclient.CategoryVideo, channel.defaultVideoModel())
	}
	service, err := GetCreativeModelService(userID, serviceID)
	if err != nil {
		return modelclient.Config{}, err
	}
	key, err := decryptModelKey(service.EncryptedKey)
	if err != nil {
		return modelclient.Config{}, err
	}
	return modelclient.Config{
		ServiceID: service.ID, CredentialVersion: service.Version,
		BaseURL: service.BaseURL, APIKey: key,
	}, nil
}

// CompatChannelConfig 为已验证目录的模型调用解析凭据，导入令牌无法借用原站登录密钥。
func CompatChannelConfig(ctx context.Context, userID, serviceID, utokenID int, kind, name string) (modelclient.Config, error) {
	if utokenID != 0 && name != "" {
		// 调用方已核对本人实时目录。派发前再次匹配当前令牌，轮换期间禁止用其他 Key 提交。
		cfg, _, err := utokenModelConfigOn(compatDB().WithContext(ctx), userID)
		if err != nil || serviceID != cfg.ServiceID || cfg.CredentialVersion != utokenID {
			return modelclient.Config{}, ErrUtokenCredential
		}
		cfg.Model = name
		return cfg, nil
	}
	return CompatCatalogConfig(ctx, userID, serviceID, utokenID, kind, name)
}

// CompatCatalogConfig 从令牌可见的目录校验型号并解析凭据。素材接口未经过生成请求的目录校验，必须走此入口。
func CompatCatalogConfig(ctx context.Context, userID, serviceID, utokenID int, kind, name string) (modelclient.Config, error) {
	var channel channelRecord
	var err error
	if utokenID != 0 {
		channel, err = utokenChannel(ctx, userID, utokenID)
	} else {
		channel, err = readChannel(DB.WithContext(ctx))
	}
	if err != nil {
		return modelclient.Config{}, ErrChannelConfig
	}
	if kind == modelclient.CategoryVideo && (name == "" || !channel.Managed()) {
		return channel.videoConfig(userID, serviceID)
	}
	return channel.config(serviceID, kind, name)
}

// ProbeModelService validates an unsaved endpoint and key before the user stores them.
func ProbeModelService(baseURL, apiKey string) (modelclient.Config, error) {
	normalized, err := modelclient.NormalizeBaseURL(baseURL)
	if err != nil {
		return modelclient.Config{}, err
	}
	if strings.TrimSpace(apiKey) == "" {
		return modelclient.Config{}, errors.New("API Key 不能为空")
	}
	return modelclient.Config{BaseURL: normalized, APIKey: apiKey}, nil
}

// ResolveCreativeModelSnapshot 按已受理任务的来源恢复凭证。原站和本站历史视频分别校验原绑定或渠道地址。
func ResolveCreativeModelSnapshot(userID, serviceID, version int, modelName string) (modelclient.Config, error) {
	if serviceID == ChannelServiceID {
		if version > maxSiteChannelVersion {
			return utokenTaskConfig(userID, version, modelName)
		}
		channel, err := readChannel(DB)
		if err != nil || userID <= 0 {
			return modelclient.Config{}, ErrChannelModel
		}
		return channel.videoTaskConfig(DB, version, modelName)
	}
	if _, err := GetCreativeModelService(userID, serviceID); err != nil {
		return modelclient.Config{}, errors.New("原模型服务或凭证已删除，历史任务无法继续查询")
	}
	var credential CreativeModelCredential
	if err := DB.Where("service_id = ? AND version = ?", serviceID, version).First(&credential).Error; err != nil {
		return modelclient.Config{}, errors.New("历史任务凭证版本不存在，无法继续查询")
	}
	key, err := decryptModelKey(credential.EncryptedKey)
	if err != nil {
		return modelclient.Config{}, err
	}
	return modelclient.Config{ServiceID: serviceID, CredentialVersion: version, BaseURL: credential.BaseURL, APIKey: key, Model: modelName}, nil
}

// videoTaskConfig 仅供已受理的渠道视频查询和取消。换钥可继续访问原地址，换站、停用或缺少原版本均拒绝请求。
func (r channelRecord) videoTaskConfig(db *gorm.DB, version int, modelName string) (modelclient.Config, error) {
	current := r.Catalogs[modelclient.CategoryVideo].CredentialVersion
	if !r.Enabled || !r.HasKey || !validChannelKey(r.Key) || version < 1 || version > current || int64(current) > r.Revision ||
		!modelclient.CompatEndpoint(r.BaseURL) {
		return modelclient.Config{}, ErrChannelModel
	}
	// 地址用完整字符串比较，避免数据库排序规则忽略网关路径大小写，或把相同主机上的不同端口视为同一渠道。
	var original CreativeModelCredential
	err := db.Select("base_url").Where("service_id = ? AND version = ?", ChannelServiceID, version).Take(&original).Error
	if err != nil || original.BaseURL != r.BaseURL {
		return modelclient.Config{}, ErrChannelModel
	}
	return modelclient.Config{ServiceID: ChannelServiceID, CredentialVersion: version, BaseURL: r.BaseURL, APIKey: r.Key, Model: modelName}, nil
}
