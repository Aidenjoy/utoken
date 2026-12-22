package asset

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
)

// TurboKZProtocol 使用视频渠道的 Bearer 凭据访问 -kz 独立素材库，默认组由上游管理。
type TurboKZProtocol struct {
	endpoint string
	apiKey   string
	proxy    string
}

// turboKZAsset 是 REST 创建和查询接口直接返回的素材对象。
type turboKZAsset struct {
	ID      string          `json:"id"`
	GroupID string          `json:"group_id"`
	Status  string          `json:"status"`
	URL     string          `json:"url"`
	Error   json.RawMessage `json:"error"`
	Code    string          `json:"code"`
	Message string          `json:"message"`
}

// newTurboKZProtocol 解析独立素材地址和渠道令牌，不继承视频地址或方舟签名配置。
func newTurboKZProtocol(cfg ChannelConfig) (*TurboKZProtocol, error) {
	key := strings.TrimSpace(cfg.ApiKey)
	if key == "" || strings.ContainsAny(key, "\r\n,") {
		return nil, fmt.Errorf("turbo_kz asset protocol requires a single channel api key")
	}
	base, err := normalizeAssetEndpoint(cfg.Settings.AssetEndpoint)
	if err != nil {
		return nil, fmt.Errorf("invalid turbo_kz asset endpoint")
	}
	if base == "" {
		base = "https://kz.asset.turbo-api.com"
	}
	const path = "/api/v1/assets"
	base = strings.TrimSuffix(strings.TrimRight(base, "/"), path)
	base = strings.TrimSuffix(base, "/api/v1")
	return &TurboKZProtocol{endpoint: base + path, apiKey: key, proxy: cfg.Proxy}, nil
}

// Upload 注册公网 URL，返回 asset:// 引用所需的素材 ID 和上游默认组 ID。
func (p *TurboKZProtocol) Upload(req UploadRequest) (*UploadResult, error) {
	body, err := common.Marshal(struct {
		AssetType string `json:"asset_type"`
		URL       string `json:"url"`
		Name      string `json:"name"`
	}{AssetType: req.AssetType, URL: req.URL, Name: req.Name})
	if err != nil {
		return nil, err
	}
	result, err := p.call(http.MethodPost, p.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if result.ID == "" {
		return nil, fmt.Errorf("turbo_kz asset upload returned empty id")
	}
	return &UploadResult{AssetID: result.ID, GroupID: result.GroupID}, nil
}

// Query 按素材 ID 获取审核状态，限流、鉴权或服务故障留待后续轮询。
func (p *TurboKZProtocol) Query(assetID string) (*QueryResult, error) {
	if strings.TrimSpace(assetID) == "" {
		return nil, fmt.Errorf("turbo_kz asset id is required")
	}
	result, err := p.call(http.MethodGet, p.endpoint+"/"+url.PathEscape(assetID), nil)
	if err != nil {
		if failed := terminalFailureResult(err); failed != nil {
			return failed, nil
		}
		return nil, err
	}
	if (result.ID != "" && result.ID != assetID) || strings.TrimSpace(result.Status) == "" {
		return nil, fmt.Errorf("invalid turbo_kz asset query response")
	}
	return assetQueryResult(result.Status, result.URL, result.Code, result.Message), nil
}

// call 发送带有超时的 REST 请求，区分请求级错误和素材审核结果，不记录原始请求或响应。
func (p *TurboKZProtocol) call(method, uri string, body io.Reader) (*turboKZAsset, error) {
	ctx, cancel := context.WithTimeout(context.Background(), defaultRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, uri, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client, err := httpClient(p.proxy)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("turbo_kz asset request failed: %w", err)
	}
	defer resp.Body.Close()
	var result turboKZAsset
	decodeErr := common.DecodeJson(io.LimitReader(resp.Body, 1<<20), &result)
	// error 可为 null、失败原因文本或结构化错误。只提取诊断字段，避免透传原始响应。
	switch common.GetJsonType(result.Error) {
	case "string":
		result.Message = common.JsonRawMessageToString(result.Error)
	case "object":
		var detail struct {
			Code    json.RawMessage `json:"code"`
			Message string          `json:"message"`
		}
		if common.Unmarshal(result.Error, &detail) == nil {
			result.Code = common.JsonRawMessageToString(detail.Code)
			result.Message = detail.Message
		}
	}
	result.ID = strings.TrimSpace(result.ID)
	result.Code = strings.ReplaceAll(result.Code, p.apiKey, "***")
	result.Message = common.MaskSensitiveInfo(strings.ReplaceAll(result.Message, p.apiKey, "***"))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &UpstreamError{
			Protocol: dto.AssetUploadProtocolTurboKZ, Action: method,
			Status: resp.StatusCode, Code: result.Code, Message: result.Message,
		}
	}
	if decodeErr != nil {
		return nil, fmt.Errorf("invalid turbo_kz asset response: %w", decodeErr)
	}
	if result.ID == "" && result.Status == "" && (result.Code != "" || result.Message != "") {
		return nil, &UpstreamError{Protocol: dto.AssetUploadProtocolTurboKZ, Action: method, Code: result.Code, Message: result.Message}
	}
	return &result, nil
}
