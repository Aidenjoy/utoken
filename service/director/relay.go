package director

import (
	"context"
	"errors"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/helper"
)

// ModelRelay dispatches server-side requests through the authenticated gateway handlers.
var ModelRelay func(context.Context, int, string, string, []byte) ([]byte, error)

type RelayError struct {
	Status int
}

func (e *RelayError) Error() string {
	return "模型请求失败，请查看余额、模型配置或稍后重试"
}

type directorCallConfig struct {
	VideoSubmission   string
	UserID            int
	ServiceID         int
	CredentialVersion int
	Model             string
}

// AvailableModels lists priced models enabled for the user's current group.
func AvailableModels(userID int, category string) ([]string, error) {
	user, err := model.GetUserCache(userID)
	if err != nil || user == nil || user.Status != common.UserStatusEnabled {
		return nil, errors.New("用户不可用")
	}
	result := make([]string, 0)
	for _, name := range model.GetGroupEnabledModels(user.Group) {
		price, hasPrice := ratio_setting.GetModelPrice(name, false)
		ratio, hasRatio, ratioKey := ratio_setting.GetModelRatio(name)
		if !helper.HasModelBillingConfig(name) ||
			hasPrice && (price < 0 || math.IsNaN(price) || math.IsInf(price, 0)) ||
			!hasPrice && hasRatio && (ratio < 0 || math.IsNaN(ratio) || math.IsInf(ratio, 0)) {
			continue
		}
		if !hasPrice && operation_setting.SelfUseModeEnabled {
			if _, configured := ratio_setting.GetModelRatioCopy()[ratioKey]; !configured {
				continue
			}
		}
		if category == "video" && !hasPrice && !hasRatio {
			continue
		}
		for _, endpoint := range model.GetModelSupportEndpointTypes(name) {
			switch {
			case category == "image" && endpoint == constant.EndpointTypeImageGeneration,
				category == "video" && endpoint == constant.EndpointTypeOpenAIVideo,
				category == "text" && endpoint == constant.EndpointTypeOpenAI && !strings.HasPrefix(name, "tts-"),
				category == "audio" && endpoint == constant.EndpointTypeOpenAI && strings.HasPrefix(name, "tts-"):
				result = append(result, name)
			}
		}
	}
	return result, nil
}

func getDirectorTextConfig(userID int) (directorCallConfig, error) {
	return getDirectorConfig(userID, "text")
}

func getDirectorImageConfig(userID int) (directorCallConfig, error) {
	return getDirectorConfig(userID, "image")
}

func getDirectorConfig(userID int, category string) (directorCallConfig, error) {
	settings, err := model.GetDirectorModelSettings(userID)
	if err != nil {
		return directorCallConfig{}, err
	}
	selected := map[string]string{"text": settings.TextModel, "image": settings.ImageModel, "video": settings.VideoModel, "audio": settings.AudioModel}[category]
	models, err := AvailableModels(userID, category)
	if err != nil {
		return directorCallConfig{}, err
	}
	for _, name := range models {
		if name == selected || selected == "" {
			return directorCallConfig{UserID: userID, Model: name}, nil
		}
	}
	return directorCallConfig{}, errors.New("没有可用的已配置价格模型")
}

func relayPost(cfg directorCallConfig, path string, body any, out any) error {
	data, err := relayPostRaw(cfg, path, body)
	if err != nil {
		return err
	}
	return common.Unmarshal(data, out)
}

func relayPostRaw(cfg directorCallConfig, path string, body any) ([]byte, error) {
	data, err := common.Marshal(body)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	return ModelRelay(ctx, cfg.UserID, http.MethodPost, path, data)
}

func relayGet(cfg directorCallConfig, path string, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	data, err := ModelRelay(ctx, cfg.UserID, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	return common.Unmarshal(data, out)
}
