package modelclient

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

var (
	ErrVideoChannelRateLimited = errors.New("视频渠道预查请求过于频繁，请稍后重试")
	ErrVideoChannelUnavailable = errors.New("当前模型和分辨率没有可用的视频渠道")
	ErrVideoChannelPreflight   = errors.New("视频渠道预查失败，请稍后重试")
)

// VideoChannel 表示当前统一凭据的预查结果。只有 source=bound 表示绑定渠道。
type VideoChannel struct {
	Model              string
	Resolution         string
	ChannelID          int
	ChannelName        string
	ChannelType        int
	AssetUploadEnabled bool
	Source             string
	BindingRequired    bool
}

// PreflightVideoChannel 用正式请求的配置和分辨率实时查询视频渠道。
// 返回值只包含校验后的渠道字段，错误不携带请求地址、凭据或上游正文。
func PreflightVideoChannel(ctx context.Context, cfg Config, resolution string) (*VideoChannel, error) {
	// 步骤1：只接受统一渠道的实际型号和凭据，禁止降级为匿名预查。
	model := strings.TrimSpace(cfg.Model)
	if cfg.ServiceID != ChannelServiceID || strings.TrimSpace(cfg.APIKey) == "" || !CompatEndpoint(cfg.BaseURL) ||
		model == "" || len(model) > 255 || strings.Contains(model, cfg.APIKey) {
		return nil, ErrVideoChannelPreflight
	}
	query := url.Values{"model": {model}}
	resolution = strings.ToLower(strings.TrimSpace(resolution))
	switch resolution {
	case "":
		// 正式请求未指定分辨率时，预查也不按分辨率过滤。
	case "480p", "720p", "1080p", "4k":
		query.Set("resolution", resolution)
	default:
		return nil, ErrVideoChannelPreflight
	}

	// 步骤2：沿用模型请求的网络校验与重定向限制，先按 HTTP 状态处理无正文的失败。
	cfg.BaseURL = strings.TrimSuffix(strings.TrimRight(cfg.BaseURL, "/"), "/v1")
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	resp, err := Do(ctx, cfg, http.MethodGet, "/api/video/channel?"+query.Encode(), nil, "", "")
	if err != nil {
		var upstream *UpstreamError
		if !errors.As(err, &upstream) {
			return nil, ErrVideoChannelPreflight
		}
		switch upstream.StatusCode {
		case http.StatusTooManyRequests:
			return nil, ErrVideoChannelRateLimited
		case http.StatusNotFound:
			return nil, ErrVideoChannelUnavailable
		default:
			return nil, ErrVideoChannelPreflight
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, ErrVideoChannelPreflight
	}
	body, err := readModelResponse(resp.Body, 64<<10)
	if err != nil || ContainsAPIKey(body, cfg.APIKey) {
		return nil, ErrVideoChannelPreflight
	}

	// 步骤3：区分未返回上传能力和明确不支持上传，拒绝与本次型号或鉴权方式不符的响应。
	var result struct {
		Success bool    `json:"success"`
		Message *string `json:"message"`
		Data    struct {
			Model              string `json:"model"`
			ChannelID          int    `json:"channel_id"`
			ChannelName        string `json:"channel_name"`
			ChannelType        int    `json:"channel_type"`
			AssetUploadEnabled *bool  `json:"asset_upload_enabled"`
			Source             string `json:"source"`
			BindingRequired    bool   `json:"binding_required"`
		} `json:"data"`
	}
	if common.Unmarshal(body, &result) != nil || !result.Success || result.Message == nil || *result.Message != "" {
		return nil, ErrVideoChannelPreflight
	}
	data := result.Data
	// 本站统一服务的保留编号不能用作上游渠道归属。
	if data.Model != model || data.ChannelID <= 0 || data.ChannelID == ChannelServiceID || data.ChannelType <= 0 ||
		data.AssetUploadEnabled == nil || strings.TrimSpace(data.ChannelName) == "" || strings.Contains(data.ChannelName, cfg.APIKey) {
		return nil, ErrVideoChannelPreflight
	}
	// 携带凭据的 preview 必须声明需绑定；缺少该标志意味着上游按匿名请求处理。
	bound := data.Source == "bound" && !data.BindingRequired
	preview := data.Source == "preview" && data.BindingRequired
	if !bound && !preview {
		return nil, ErrVideoChannelPreflight
	}
	return &VideoChannel{
		Model: data.Model, Resolution: resolution, ChannelID: data.ChannelID, ChannelName: data.ChannelName, ChannelType: data.ChannelType,
		AssetUploadEnabled: *data.AssetUploadEnabled, Source: data.Source, BindingRequired: data.BindingRequired,
	}, nil
}
