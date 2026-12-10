package modelclient

import (
	"context"
	"strings"
)

// 能力分类取值。text/image/video 与原 UToken /v1/modelsinfo 的 type 口径一致；
// audio 是本平台扩展，原 UToken 未提供该 type，只能由名称线索识别。
const (
	CategoryText  = "text"
	CategoryImage = "image"
	CategoryVideo = "video"
	CategoryAudio = "audio"
)

// 分类来源，便于前端提示「分类可能不准，可手动纠正」。
const (
	CategorySourceInfo   = "modelsinfo" // 上游 /v1/modelsinfo 明确返回
	CategorySourceName   = "name"       // 回退到模型名称线索
	CategorySourceManual = "manual"     // 用户手动纠正
)

// 名称线索与原 yunb 分支 model/model_info.go、web/src/lib/model-category.ts 保持一致，
// 视频先于图片判定，使同时带两类线索的名字（如 hunyuanvideo）保持视频归类。
var categoryVideoHints = []string{
	"seedance", "sora", "hailuo", "vidu", "kling", "jimeng",
	"veo", "wan-", "hunyuanvideo", "pika", "video",
}

var categoryImageHints = []string{
	"seedream", "dall-e", "gpt-image", "cogview", "flux", "imagen",
	"stable-diffusion", "sdxl", "kolors", "qwen-image", "hunyuan-image",
	"step-1x", "ideogram", "recraft", "t2i", "image",
}

// 音频线索是本平台新增：原 UToken 的 /v1/modelsinfo 不提供 audio type，
// 只能按名称识别，避免把语音合成模型误归为文本模型。
var categoryAudioHints = []string{
	"tts", "text-to-speech", "speech", "audio", "voice",
	"whisper", "elevenlabs", "suno", "music", "asr",
}

// ModelInfo 对应原 UToken /v1/modelsinfo 的单条记录。
// InputModalities 只表示输入能力：支持图片输入的语言模型不是图片生成模型，
// 因此分类只看 Type，不看 InputModalities。
type ModelInfo struct {
	ID              string   `json:"id"`
	Object          string   `json:"object,omitempty"`
	Created         int64    `json:"created,omitempty"`
	OwnedBy         string   `json:"owned_by,omitempty"`
	Type            string   `json:"type,omitempty"`
	InputModalities []string `json:"input_modalities,omitempty"`
	Input           []string `json:"input,omitempty"`
	ContextWindow   int      `json:"context_window,omitempty"`
	MaxOutputTokens int      `json:"max_output_tokens,omitempty"`
}

// ListModelsInfo 调用原 UToken 的 GET /v1/modelsinfo?type=all 补充分类信息。
// 只使用 type=all：原 UToken 不接受 audio 参数，逐类型请求既无必要也增加失败面。
// 上游不支持该接口时返回错误，由调用方回退到 /v1/models + 名称分类。
func ListModelsInfo(ctx context.Context, cfg Config) ([]ModelInfo, error) {
	var result struct {
		Success bool        `json:"success"`
		Message string      `json:"message"`
		Data    []ModelInfo `json:"data"`
	}
	if err := GetJSON(ctx, cfg, "/v1/modelsinfo?type=all", &result); err != nil {
		return nil, err
	}
	// HTTP 200 但业务失败必须当作「未获取到分类信息」，不能当成空列表，
	// 否则会把所有模型静默降级为名称分类。
	if !result.Success {
		return nil, &UpstreamError{StatusCode: 200, Message: strings.TrimSpace(result.Message)}
	}
	infos := make([]ModelInfo, 0, len(result.Data))
	for _, item := range result.Data {
		if strings.TrimSpace(item.ID) != "" {
			infos = append(infos, item)
		}
	}
	return infos, nil
}

// NormalizeCategory 把上游返回值收敛到本平台的四类，非法值返回空串。
func NormalizeCategory(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case CategoryText:
		return CategoryText
	case CategoryImage:
		return CategoryImage
	case CategoryVideo:
		return CategoryVideo
	case CategoryAudio:
		return CategoryAudio
	default:
		return ""
	}
}

// CategorizeByName 按模型名称线索分类，作为上游未提供明确类型时的回退。
func CategorizeByName(modelName string) string {
	lower := strings.ToLower(modelName)
	for _, hint := range categoryAudioHints {
		if strings.Contains(lower, hint) {
			return CategoryAudio
		}
	}
	for _, hint := range categoryVideoHints {
		if strings.Contains(lower, hint) {
			return CategoryVideo
		}
	}
	for _, hint := range categoryImageHints {
		if strings.Contains(lower, hint) {
			return CategoryImage
		}
	}
	return CategoryText
}

// Categorize 综合上游明确类型与名称回退，返回分类及其来源。
// 优先级：上游明确 type > 名称线索。InputModalities 不参与分类。
func Categorize(modelName string, info *ModelInfo) (category string, source string) {
	if info != nil {
		if explicit := NormalizeCategory(info.Type); explicit != "" {
			return explicit, CategorySourceInfo
		}
	}
	return CategorizeByName(modelName), CategorySourceName
}
