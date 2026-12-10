package director

import (
	"context"
	"errors"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

// ModelRelay dispatches server-side requests through the authenticated gateway handlers.
var ModelRelay func(context.Context, int, string, string, []byte) ([]byte, error)

type RelayError struct {
	Status  int
	Code    any
	Message string
}

var relayCredentialPattern = regexp.MustCompile(`(?i)(\bbearer\s+|\b(?:api[_ -]?key|authorization|access[_ -]?token|(?:client[_ -]?)?secret(?:[_ -]?key)?|password)["']?\s*[:=]\s*["']?(?:bearer\s+)?)[^\s"',;}]+|\bsk-[a-z0-9_-]+`)

// MaskRelayErrorDetail removes provider connection details and credentials from public errors.
func MaskRelayErrorDetail(detail string) string {
	detail = relayCredentialPattern.ReplaceAllString(detail, "${1}***")
	return common.MaskSensitiveInfo(strings.TrimSpace(detail))
}

func (e *RelayError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Status == http.StatusNotFound {
		return "模型渠道返回 404，请管理员检查渠道接口地址和模型映射"
	}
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
	explicitRatios := ratio_setting.GetModelRatioCopy()
	catalog := model.GetPricing()
	endpoints := model.GetSupportedEndpointMap()
	for _, entry := range catalog {
		if !slices.Contains(entry.EnableGroup, user.Group) || !supportsCreativeCapability(entry, endpoints, category) {
			continue
		}
		name := entry.ModelName
		price, hasPrice := ratio_setting.GetModelPrice(name, false)
		ratio, hasRatio, ratioKey := ratio_setting.GetModelRatio(name)
		if !helper.HasModelBillingConfig(name) ||
			hasPrice && (price < 0 || math.IsNaN(price) || math.IsInf(price, 0)) ||
			!hasPrice && hasRatio && (ratio < 0 || math.IsNaN(ratio) || math.IsInf(ratio, 0)) {
			continue
		}
		if !hasPrice && operation_setting.SelfUseModeEnabled {
			if _, configured := explicitRatios[ratioKey]; !configured {
				continue
			}
		}
		if category == "video" && !hasPrice && !hasRatio {
			continue
		}
		result = append(result, name)
	}
	slices.Sort(result)
	return result, nil
}

// supportsCreativeCapability uses catalog endpoints and recognizes provider models
// advertised through a generic OpenAI-compatible endpoint.
func supportsCreativeCapability(entry model.Pricing, endpoints map[string]common.EndpointInfo, category string) bool {
	var text, image, video, audio bool
	for _, endpoint := range entry.SupportedEndpointTypes {
		name := string(endpoint)
		path := strings.TrimRight(endpoints[name].Path, "/")
		switch {
		case endpoint == constant.EndpointTypeImageGeneration || path == "/v1/images/generations":
			image = true
		case endpoint == constant.EndpointTypeOpenAIVideo || path == "/v1/videos" || path == "/v1/video/generations":
			video = true
		case path == "/v1/audio/speech" || name == "audio-speech" || name == "text-to-speech" || name == "tts":
			audio = true
		case endpoint == constant.EndpointTypeOpenAI || path == "/v1/chat/completions":
			text = true
		}
	}
	if text && !image && !video && !audio {
		name := strings.ToLower(entry.ModelName)
		image = common.IsImageGenerationModel(name) || strings.Contains(name, "seedream") ||
			strings.Contains(name, "gpt-image-") || strings.Contains(name, "qwen-image") ||
			strings.Contains(name, "wanx-image")
		video = strings.Contains(name, "seedance") || strings.Contains(name, "sora-") ||
			strings.Contains(name, "kling-") || strings.Contains(name, "vidu-") ||
			strings.Contains(name, "veo-") || strings.Contains(name, "hailuo") ||
			strings.Contains(name, "hunyuanvideo") || strings.Contains(name, "wan2.") ||
			strings.Contains(name, "wan-2") || strings.Contains(name, "jimeng-video")
		audio = strings.Contains(name, "tts-") || strings.HasSuffix(name, "-tts") ||
			strings.Contains(name, "speech-02") || strings.Contains(name, "speech-2.") ||
			strings.Contains(name, "cosyvoice")
	}
	switch category {
	case "text":
		return text && !image && !video && !audio
	case "image":
		return image
	case "video":
		return video
	case "audio":
		return audio
	default:
		return false
	}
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
