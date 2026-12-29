package asset

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
)

// ArkOfficialProtocol 火山方舟官方素材协议：
// Action=CreateAsset/GetAsset，Version=2024-01-01，service=ark。
// 网关地址默认 open.volcengineapi.com，可由渠道 asset_endpoint 改成方舟兼容网关；
// 鉴权方式由 asset_auth_mode 决定：默认 AK/SK V4 签名，bearer 则发渠道密钥。
type ArkOfficialProtocol struct {
	cfg ChannelConfig
	// endpoint 素材网关地址：来自渠道 asset_endpoint 配置（也允许测试覆盖），
	// 空时用默认的 https://open.volcengineapi.com。
	endpoint string
	// now 允许测试注入固定时间做确定性签名断言。
	now func() time.Time
	// signHost 覆写签名规范请求中的 host 头值（用于网关把路径前缀纳入 host 签名的场景，
	// 如星枢无极 mintel.591ll.com/render/api）。空时用 URL.Host。
	signHost string
	// signPath 覆写签名规范请求中的 URI 路径（如 "/assets/"）。空时用 URL.Path。
	signPath string
	// retryDelays 写操作遇限流/503 时的退避序列；空时用 arkDefaultRetryDelays。
	// 单独留字段是为了让测试能把退避压到毫秒级。
	retryDelays []time.Duration
}

const (
	arkOfficialDefaultEndpoint = "https://open.volcengineapi.com"
	arkOfficialService         = "ark"
	arkOfficialVersion         = "2024-01-01"
	arkActionCreateAsset       = "CreateAsset"
	arkActionCreateAssetGroup  = "CreateAssetGroup"
	arkActionGetAsset          = "GetAsset"
	arkActionUpdateAsset       = "UpdateAsset"
	arkActionUpdateAssetGroup  = "UpdateAssetGroup"
	arkActionDeleteAsset       = "DeleteAsset"
	arkActionDeleteAssetGroup  = "DeleteAssetGroup"
	// arkDefaultAssetGroupName 渠道未配置 asset_group_id 时自动创建的默认虚拟人像素材组名称。
	arkDefaultAssetGroupName = "new-api-assets"
	// arkDefaultGroupType 自动建默认组时使用的组类型（与官方缺省一致）。
	arkDefaultGroupType = "AIGC"
	// arkMaxRetryAfterDelay 上游 Retry-After 的封顶值：上游可能要求等几十秒，
	// 素材请求不能因此把调用线程占住，超出封顶就按封顶等。
	arkMaxRetryAfterDelay = 2 * time.Second
)

// arkDefaultRetryDelays 写操作遇限流/503 时的退避序列。
// 上游限流必须由平台自己扛下：直接回给下游等于让客户永远创建不成功。
var arkDefaultRetryDelays = []time.Duration{300 * time.Millisecond, 800 * time.Millisecond, 2 * time.Second}

// normalizeAssetEndpoint 归一化渠道配置的方舟兼容素材网关地址。
// 留空返回 ""，由 call() 回退到火山官方默认地址；非空则要求是带 host 的绝对 URL。
// query 与 fragment 一律剥除：Action/Version 由 call() 按接口写入，而运维往往直接
// 从对接方给的 curl 里复制完整 URL（已带 ?Action=...&Version=...），不剥除会把
// 该次调用的 Action 固化到所有请求上。路径与尾斜杠原样保留，
// 因为部分网关的路径前缀既参与路由也参与签名（如 /seedance25/openapi/）。
func normalizeAssetEndpoint(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("invalid asset endpoint %q: expect an absolute http(s) URL like %s", raw, arkOfficialDefaultEndpoint)
	}
	return u.Scheme + "://" + u.Host + u.Path, nil
}

func (p *ArkOfficialProtocol) Upload(req UploadRequest) (*UploadResult, error) {
	groupID := strings.TrimSpace(p.cfg.Settings.AssetGroupID)
	createdGroupID := ""
	createdGroupName := ""
	// “default” 不是火山合法的素材组 ID（组 ID 形如 group-xxxx），视同未配置走自动建组
	if groupID == "" || groupID == "default" {
		var err error
		groupID, err = p.CreateAssetGroup(arkDefaultAssetGroupName, "", arkDefaultGroupType, strings.TrimSpace(p.cfg.Settings.AssetProjectName))
		if err != nil {
			return nil, fmt.Errorf("auto-create default asset group failed: %w", err)
		}
		createdGroupID = groupID
		createdGroupName = arkDefaultAssetGroupName
	}
	body, err := common.Marshal(map[string]any{
		"GroupId":     groupID,
		"URL":         req.URL,
		"AssetType":   req.AssetType,
		"Name":        req.Name,
		"ProjectName": p.cfg.Settings.AssetProjectName,
	})
	if err != nil {
		return nil, err
	}

	var result struct {
		ID string `json:"Id"`
	}
	if err := p.call(arkActionCreateAsset, body, &result); err != nil {
		return nil, err
	}
	if strings.TrimSpace(result.ID) == "" {
		return nil, fmt.Errorf("ark official CreateAsset returned empty asset id")
	}
	return &UploadResult{
		AssetID:          result.ID,
		GroupID:          groupID,
		ProjectName:      p.cfg.Settings.AssetProjectName,
		CreatedGroupID:   createdGroupID,
		CreatedGroupName: createdGroupName,
	}, nil
}

// CreateAssetGroup 调用官方 CreateAssetGroup 创建素材组并返回其 ID。
// description/groupType/projectName 为空时不写入 body，交由上游取缺省（GroupType 默认 AIGC、
// ProjectName 默认 default）。既服务于官方兼容 API 的显式建组，也复用于 Upload 的自动建默认组。
func (p *ArkOfficialProtocol) CreateAssetGroup(name, description, groupType, projectName string) (string, error) {
	payload := map[string]any{"Name": name}
	if description != "" {
		payload["Description"] = description
	}
	if groupType != "" {
		payload["GroupType"] = groupType
	}
	if projectName != "" {
		payload["ProjectName"] = projectName
	}
	body, err := common.Marshal(payload)
	if err != nil {
		return "", err
	}
	var result struct {
		ID string `json:"Id"`
	}
	if err := p.call(arkActionCreateAssetGroup, body, &result); err != nil {
		return "", err
	}
	if strings.TrimSpace(result.ID) == "" {
		return "", fmt.Errorf("ark official CreateAssetGroup returned empty group id")
	}
	return result.ID, nil
}

// CreateAssetInGroup 在指定组内创建素材（官方兼容 API 的 CreateAsset 用）：
// 与 Upload 的区别是显式指定组——不读渠道 asset_group_id、不自动建组，
// 由调用方保证 groupID 与建组时同一上游渠道。
func (p *ArkOfficialProtocol) CreateAssetInGroup(groupID, url, assetType, name, projectName string) (*UploadResult, error) {
	body, err := common.Marshal(map[string]any{
		"GroupId":     groupID,
		"URL":         url,
		"AssetType":   assetType,
		"Name":        name,
		"ProjectName": projectName,
	})
	if err != nil {
		return nil, err
	}
	var result struct {
		ID string `json:"Id"`
	}
	if err := p.call(arkActionCreateAsset, body, &result); err != nil {
		return nil, err
	}
	if strings.TrimSpace(result.ID) == "" {
		return nil, fmt.Errorf("ark official CreateAsset returned empty asset id")
	}
	return &UploadResult{
		AssetID:     result.ID,
		GroupID:     groupID,
		ProjectName: projectName,
	}, nil
}

// UpdateAsset 更新素材（官方当前仅支持改名）：body {Id,Name,ProjectName}，空字段不写入。
func (p *ArkOfficialProtocol) UpdateAsset(assetID, name, projectName string) error {
	payload := map[string]any{"Id": assetID}
	if name != "" {
		payload["Name"] = name
	}
	if projectName != "" {
		payload["ProjectName"] = projectName
	}
	body, err := common.Marshal(payload)
	if err != nil {
		return err
	}
	return p.call(arkActionUpdateAsset, body, nil)
}

// UpdateAssetGroup 更新素材组名称/描述：body {Id,Name,Description,ProjectName}，空字段不写入。
func (p *ArkOfficialProtocol) UpdateAssetGroup(groupID, name, description, projectName string) error {
	payload := map[string]any{"Id": groupID}
	if name != "" {
		payload["Name"] = name
	}
	if description != "" {
		payload["Description"] = description
	}
	if projectName != "" {
		payload["ProjectName"] = projectName
	}
	body, err := common.Marshal(payload)
	if err != nil {
		return err
	}
	return p.call(arkActionUpdateAssetGroup, body, nil)
}

// DeleteAsset 删除上游素材：body {Id,ProjectName}。上游「not found」等错误原样返回，
// 由调用方（删除联动）按 best-effort 语义决定是否忽略。
func (p *ArkOfficialProtocol) DeleteAsset(assetID, projectName string) error {
	payload := map[string]any{"Id": assetID}
	if projectName != "" {
		payload["ProjectName"] = projectName
	}
	body, err := common.Marshal(payload)
	if err != nil {
		return err
	}
	return p.call(arkActionDeleteAsset, body, nil)
}

// DeleteAssetGroup 删除上游素材组：body {Id,ProjectName}。错误处理同 DeleteAsset。
func (p *ArkOfficialProtocol) DeleteAssetGroup(groupID, projectName string) error {
	payload := map[string]any{"Id": groupID}
	if projectName != "" {
		payload["ProjectName"] = projectName
	}
	body, err := common.Marshal(payload)
	if err != nil {
		return err
	}
	return p.call(arkActionDeleteAssetGroup, body, nil)
}

func (p *ArkOfficialProtocol) Query(assetID string) (*QueryResult, error) {
	payload := map[string]any{"Id": assetID}
	// 项目隔离：非 default 项目的素材（如 BytePlus 邀测账号仅授权专属项目）
	// 不带 ProjectName 会落到 default/project/* 鉴权，直接 403 AccessDenied。
	if projectName := strings.TrimSpace(p.cfg.Settings.AssetProjectName); projectName != "" {
		payload["ProjectName"] = projectName
	}
	body, err := common.Marshal(payload)
	if err != nil {
		return nil, err
	}

	var result struct {
		Status     string `json:"Status"`
		URL        string `json:"URL"`
		PreviewURL string `json:"PreviewURL"`
		// Error 是素材自身的失败原因（如百度网关对图片尺寸有 300–6000px 约束），
		// 与信封层 ResponseMetadata.Error 不同：后者会让 call() 直接返回 error。
		// 上游在成功时也可能带上空的 Error 对象，故必须判空后才能当失败原因用。
		Error *struct {
			Code    string `json:"Code"`
			Message string `json:"Message"`
		} `json:"Error"`
	}
	if err := p.call(arkActionGetAsset, body, &result); err != nil {
		// 终端性错误（如帧率/参数不合规）转成 failed 结果，前端不再无限转圈；
		// 可重试错误（限流/鉴权/服务端/网络）原样返回，素材保持 pending 继续轮询。
		if failed := terminalFailureResult(err); failed != nil {
			return failed, nil
		}
		return nil, err
	}
	preview := result.PreviewURL
	if preview == "" {
		preview = result.URL
	}
	errCode := ""
	errMsg := ""
	if result.Error != nil {
		errCode = strings.TrimSpace(result.Error.Code)
		errMsg = strings.TrimSpace(result.Error.Message)
		if errMsg == "" {
			errMsg = errCode
		}
	}
	// 素材级错误只有内容类终态（尺寸/帧率/编码不合规）才落 failed；
	// 网关把上游 503 之类的瞬时故障挂到素材上时必须保持 pending，等下一轮复查自愈。
	return assetQueryResult(result.Status, preview, errCode, errMsg), nil
}

// call 执行请求并把 Result 解析到 out；写操作遇限流/503 时按退避内部重试。
// 鉴权方式按 asset_auth_mode 分支。
func (p *ArkOfficialProtocol) call(action string, body []byte, out any) error {
	delays := p.retryDelays
	if len(delays) == 0 {
		delays = arkDefaultRetryDelays
	}
	for attempt := 0; ; attempt++ {
		err, retryAfter := p.callOnce(action, body, out)
		if err == nil {
			return nil
		}
		// 读路径不重试：GetAsset 的失败本来就被降级为 pending，重试只会拖慢列表/详情响应。
		if action == arkActionGetAsset || attempt >= len(delays) || !retryableRequestError(err) {
			return err
		}
		delay := delays[attempt]
		if retryAfter > 0 {
			delay = retryAfter
		}
		time.Sleep(delay)
	}
}

// parseRetryAfter 解析上游 Retry-After（秒数或 HTTP 日期），并封顶到 arkMaxRetryAfterDelay。
func parseRetryAfter(header string) time.Duration {
	header = strings.TrimSpace(header)
	if header == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(header); err == nil {
		if seconds <= 0 {
			return 0
		}
		if delay := time.Duration(seconds) * time.Second; delay < arkMaxRetryAfterDelay {
			return delay
		}
		return arkMaxRetryAfterDelay
	}
	if deadline, err := http.ParseTime(header); err == nil {
		if delay := time.Until(deadline); delay > 0 {
			if delay < arkMaxRetryAfterDelay {
				return delay
			}
			return arkMaxRetryAfterDelay
		}
	}
	return 0
}

// callOnce 执行单次请求；返回错误与上游要求的下次重试等待时长（无要求时为 0）。
func (p *ArkOfficialProtocol) callOnce(action string, body []byte, out any) (error, time.Duration) {
	endpoint := p.endpoint
	if endpoint == "" {
		endpoint = arkOfficialDefaultEndpoint
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return fmt.Errorf("invalid ark official endpoint: %w", err), 0
	}
	query := map[string]string{
		"Action":  action,
		"Version": arkOfficialVersion,
	}
	u.RawQuery = canonicalQuery(query)

	ctx, cancel := context.WithTimeout(context.Background(), defaultRequestTimeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return err, 0
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")

	now := time.Now
	if p.now != nil {
		now = p.now
	}
	if p.cfg.Settings.AssetAuthModeOrDefault() == dto.AssetAuthModeBearer {
		// 渠道密钥可能是多行池，取第一条：整串发出去必然 401。
		apiKey := strings.TrimSpace(p.cfg.ApiKey)
		if i := strings.IndexAny(apiKey, "\r\n,"); i >= 0 {
			apiKey = strings.TrimSpace(apiKey[:i])
		}
		httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	} else {
		signHost := httpReq.URL.Host
		if p.signHost != "" {
			signHost = p.signHost
		}
		signPath := httpReq.URL.Path
		if p.signPath != "" {
			signPath = p.signPath
		}
		signRequest(httpReq, signParams{
			AK:      p.cfg.Settings.AssetAK,
			SK:      p.cfg.Settings.AssetSK,
			Region:  p.cfg.Settings.AssetRegionOrDefault(),
			Service: arkOfficialService,
			Host:    signHost,
			Path:    signPath,
			Query:   query,
			Headers: http.Header{"content-type": []string{"application/json"}},
			Body:    body,
			Now:     now(),
			SignedNames: []string{
				"content-type", "host", "x-content-sha256", "x-date",
			},
		})
	}

	client, err := httpClient(p.cfg.Proxy)
	if err != nil {
		return err, 0
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return fmt.Errorf("asset request failed: %w", err), 0
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err, 0
	}
	if resp.StatusCode != http.StatusOK {
		return &UpstreamError{Protocol: "ark_official", Action: action, Status: resp.StatusCode, Message: truncate(respBody)},
			parseRetryAfter(resp.Header.Get("Retry-After"))
	}

	var envelope struct {
		ResponseMetadata struct {
			Error *struct {
				CodeN   int    `json:"CodeN"`
				Code    string `json:"Code"`
				Message string `json:"Message"`
			} `json:"Error"`
		} `json:"ResponseMetadata"`
		Result jsonRaw `json:"Result"`
	}
	if err := common.Unmarshal(respBody, &envelope); err != nil {
		return fmt.Errorf("parse %s response failed: %w, body: %s", action, err, truncate(respBody)), 0
	}
	if envelope.ResponseMetadata.Error != nil {
		e := envelope.ResponseMetadata.Error
		// HTTP 200 但信封携带业务错误：真实状态由 C 系列错误码承载，Status 留 0，
		// 交给 Terminal() 从 Code 解析（如 C400999 → 400 → 终端错误）。
		return &UpstreamError{Protocol: "ark_official", Action: action, Code: e.Code, Message: e.Message}, 0
	}
	if out != nil {
		if err := common.Unmarshal(envelope.Result, out); err != nil {
			return fmt.Errorf("parse %s result failed: %w, body: %s", action, err, truncate(respBody)), 0
		}
	}
	return nil, 0
}

// jsonRaw 延迟解析 Result 字段。
type jsonRaw []byte

func (r *jsonRaw) UnmarshalJSON(b []byte) error {
	*r = append((*r)[0:0], b...)
	return nil
}
