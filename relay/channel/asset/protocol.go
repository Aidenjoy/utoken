package asset

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
)

// ChannelConfig 素材协议运行所需的渠道信息。
type ChannelConfig struct {
	BaseURL  string
	ApiKey   string
	Proxy    string
	Settings dto.ChannelOtherSettings
}

// UploadRequest 素材注册请求（上游仅接受 URL，不支持 base64）。
type UploadRequest struct {
	URL       string
	AssetType string // Image/Video/Audio
	Name      string
}

// UploadResult 上游注册成功返回。
type UploadResult struct {
	AssetID     string
	GroupID     string
	ProjectName string
	// CreatedGroupID 渠道未配置 asset_group_id 时自动创建的默认素材组 ID，
	// 非空时调用方应回写渠道配置以便后续复用。
	CreatedGroupID string
	// CreatedGroupName 与 CreatedGroupID 配套的上游组名，供调用方在本地登记该组时使用。
	CreatedGroupName string
}

// QueryResult 上游素材状态查询返回（Status 已归一化为 model.AssetStatus*）。
type QueryResult struct {
	Status     string
	PreviewURL string
	ErrorCode  string
	ErrorMsg   string
}

// Protocol 素材上传协议适配器：每种中转站/官方协议一个实现。
type Protocol interface {
	Upload(req UploadRequest) (*UploadResult, error)
	Query(assetID string) (*QueryResult, error)
}

// AssetDeleter 是上游素材删除能力。完整官方管理协议和中转站协议可分别实现。
type AssetDeleter interface {
	DeleteAsset(assetID, projectName string) error
}

// AssetManagement 官方素材库管理能力（组/素材的显式增改删）。
// 控制器经 NewProtocol 拿到 Protocol 后做类型断言，不支持时返回明确错误。
type AssetManagement interface {
	AssetDeleter
	CreateAssetGroup(name, description, groupType, projectName string) (string, error)
	CreateAssetInGroup(groupID, url, assetType, name, projectName string) (*UploadResult, error)
	UpdateAsset(assetID, name, projectName string) error
	UpdateAssetGroup(groupID, name, description, projectName string) error
	DeleteAssetGroup(groupID, projectName string) error
}

var (
	_ AssetManagement = (*ArkOfficialProtocol)(nil)
	_ AssetManagement = (*BaiduDataBuilderProtocol)(nil)
	_ AssetManagement = (*EcloudOfficialProtocol)(nil)
	_ AssetManagement = (*Qihoo360Protocol)(nil)
	_ AssetDeleter    = (*RelayProtocol)(nil)
)

// NewProtocol 按渠道配置的协议类型构造适配器；未开启协议返回错误。
func NewProtocol(cfg ChannelConfig) (Protocol, error) {
	// 凭据去杂质：粘贴密钥常带首尾空白/换行，会直接破坏签名或 Authorization 头解析。
	cfg.Settings.AssetAK = sanitizeCredential(cfg.Settings.AssetAK)
	cfg.Settings.AssetSK = sanitizeCredential(cfg.Settings.AssetSK)
	switch cfg.Settings.AssetUploadProtocol {
	case dto.AssetUploadProtocolRelay:
		return &RelayProtocol{cfg: cfg}, nil
	case dto.AssetUploadProtocolArkOfficial:
		// 方舟兼容网关（如百度智能云 aigw）与火山官方协议一致，但鉴权方式可能不同：
		// 因此 endpoint 与 auth_mode 都开放配置，endpoint 留空仍走官方默认地址。
		// bearer 模式用渠道密钥，此时 AK/SK 不参与请求，不能再当成必填项拦住。
		if cfg.Settings.AssetAuthModeOrDefault() == dto.AssetAuthModeBearer {
			if strings.TrimSpace(cfg.ApiKey) == "" {
				return nil, fmt.Errorf("ark_official asset protocol with bearer auth requires a channel api key")
			}
		} else if strings.TrimSpace(cfg.Settings.AssetAK) == "" || strings.TrimSpace(cfg.Settings.AssetSK) == "" {
			return nil, fmt.Errorf("ark_official asset protocol requires asset_ak and asset_sk")
		}
		endpoint, err := normalizeAssetEndpoint(cfg.Settings.AssetEndpoint)
		if err != nil {
			return nil, err
		}
		return &ArkOfficialProtocol{cfg: cfg, endpoint: endpoint}, nil
	case dto.AssetUploadProtocolEcloud:
		if strings.TrimSpace(cfg.Settings.AssetAK) == "" || strings.TrimSpace(cfg.Settings.AssetSK) == "" {
			return nil, fmt.Errorf("ecloud asset protocol requires asset_ak and asset_sk")
		}
		return &EcloudOfficialProtocol{cfg: cfg}, nil
	case dto.AssetUploadProtocolBitOfficial:
		if strings.TrimSpace(cfg.Settings.AssetAK) == "" || strings.TrimSpace(cfg.Settings.AssetSK) == "" {
			return nil, fmt.Errorf("bit_official asset protocol requires asset_ak and asset_sk")
		}
		return newBitOfficialProtocol(cfg), nil
	case dto.AssetUploadProtocolXswjOfficial:
		if strings.TrimSpace(cfg.Settings.AssetAK) == "" || strings.TrimSpace(cfg.Settings.AssetSK) == "" {
			return nil, fmt.Errorf("xswj_official asset protocol requires asset_ak and asset_sk")
		}
		return newXswjOfficialProtocol(cfg), nil
	case dto.AssetUploadProtocolByteplusOfficial:
		if strings.TrimSpace(cfg.Settings.AssetAK) == "" || strings.TrimSpace(cfg.Settings.AssetSK) == "" {
			return nil, fmt.Errorf("byteplus_official asset protocol requires asset_ak and asset_sk")
		}
		return newByteplusOfficialProtocol(cfg)
	case dto.AssetUploadProtocolBaiduDataBuilder:
		// AK/SK 优先取 asset_ak/asset_sk，未配置时回落渠道密钥 "AK|SK"（构造函数内校验）
		return newBaiduDataBuilderProtocol(cfg)
	case dto.AssetUploadProtocolQihoo360:
		// 360 智脑用渠道密钥做 Bearer 鉴权（与视频任务同一把 key），无需 AK/SK
		return newQihoo360Protocol(cfg)
	case dto.AssetUploadProtocolTurboKZ:
		return newTurboKZProtocol(cfg)
	default:
		return nil, fmt.Errorf("asset upload protocol is not enabled on this channel")
	}
}

func httpClient(proxy string) (*http.Client, error) {
	client, err := service.GetHttpClientWithProxy(proxy)
	if err != nil {
		return nil, fmt.Errorf("create http client failed: %w", err)
	}
	if client == nil {
		// 全局 client 由 service.InitHttpClient 在启动时初始化；
		// 未初始化（如单测环境）时退回默认 client。
		client = http.DefaultClient
	}
	return client, nil
}

// NormalizeUpstreamStatus 把上游状态文案归一化为本地三态。
func NormalizeUpstreamStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "active", "success", "succeeded", "completed":
		return model.AssetStatusActive
	case "failed", "error", "expired":
		return model.AssetStatusFailed
	default: // 含移动云的 PROCESSING 及其它未知状态，统一按处理中轮询
		return model.AssetStatusPending
	}
}

const defaultRequestTimeout = 30 * time.Second

// sanitizeCredential 去除凭据中的空白与控制字符（AK/SK 不含空格，剥离是安全的）。
func sanitizeCredential(s string) string {
	return strings.Map(func(r rune) rune {
		if r <= ' ' || r == '\u00a0' {
			return -1
		}
		return r
	}, s)
}
