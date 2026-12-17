package dto

import (
	"fmt"
	"math"
	"strings"
)

// ChannelModelRouteConfig 描述渠道模型映射行参与 B 端视频 Key 创建时选路的配置。
// Priority 取值 1~100，数值越大越优先；空值表示不参与自动匹配。
type ChannelModelRouteConfig struct {
	Priority   *int `json:"priority,omitempty"`
	Supports4K bool `json:"supports_4k,omitempty"`
}

func (c ChannelModelRouteConfig) Validate(modelName string) error {
	if strings.TrimSpace(modelName) == "" {
		return fmt.Errorf("模型路由配置包含空模型名")
	}
	if c.Priority != nil && (*c.Priority < 1 || *c.Priority > 100) {
		return fmt.Errorf("模型 %s 的优先级必须在 1 到 100 之间", modelName)
	}
	return nil
}

// ResolutionSupported 依据「模型 → 不支持的分辨率」黑名单判断 model 能否服务
// resolution。resolution 为空（用户未指定，走上游默认档）时恒为 true；黑名单为空
// 或未包含该模型时视为支持全部分辨率。比较大小写/空格不敏感。
func ResolutionSupported(blacklist map[string][]string, model, resolution string) bool {
	res := strings.ToLower(strings.TrimSpace(resolution))
	if res == "" || len(blacklist) == 0 {
		return true
	}
	for _, blocked := range blacklist[model] {
		if strings.ToLower(strings.TrimSpace(blocked)) == res {
			return false
		}
	}
	return true
}

// SupportsResolution 是 ResolutionSupported 的方法形式，供持有完整 ChannelSettings
// 的调用方（如非内存缓存选路）直接使用。
func (s ChannelSettings) SupportsResolution(model, resolution string) bool {
	return ResolutionSupported(s.ResolutionBlacklist, model, resolution)
}

// 虚拟人像素材上传协议（仅对支持 asset:// 素材引用的视频渠道生效，如 ArkNative）
const (
	AssetUploadProtocolNone             = ""                  // 关闭
	AssetUploadProtocolRelay            = "relay"             // 中转站风格：POST {base}{asset_upload_path}
	AssetUploadProtocolArkOfficial      = "ark_official"      // 火山方舟官方：AK/SK 签名调 CreateAsset
	AssetUploadProtocolEcloud           = "ecloud"            // 移动云 MoMA 官方：query 参数签名调素材资产库 API
	AssetUploadProtocolBitOfficial      = "bit_official"      // TokenBit 官方：方舟兼容 V4 签名走 tokenbit 网关
	AssetUploadProtocolXswjOfficial     = "xswj_official"     // 星枢无极：方舟兼容 V4 签名走 mintel.591ll.com 网关
	AssetUploadProtocolByteplusOfficial = "byteplus_official" // BytePlus ModelArk（火山方舟海外版）：方舟兼容 V4 签名走 ark.ap-southeast-1.byteplusapi.com 网关
	AssetUploadProtocolBaiduDataBuilder = "baidu_databuilder" // 百度 DataBuilder：BCE V1 AK/SK 签名调素材库 Action API
	AssetUploadProtocolQihoo360         = "qihoo360"          // 360 智脑：Bearer 密钥调 /v1/images/generations（cmecloud 素材管理模型）
)

const (
	DefaultAssetUploadPath = "/api/assets/upload"
	DefaultAssetQueryPath  = "/api/assets/{id}"
	DefaultAssetRegion     = "cn-beijing"
)

// ark_official 协议的素材网关鉴权方式
const (
	// AssetAuthModeV4 火山 V4 签名（AK/SK），火山官方与 TokenBit/星枢无极等兼容网关使用。
	AssetAuthModeV4 = "v4"
	// AssetAuthModeBearer Authorization: Bearer <渠道密钥>。方舟兼容网关不一定照搬火山的
	// 鉴权方式，如百度智能云 aigw 的 /volc 路由只认 API Key，用 AK/SK 签名会一直
	// SignatureDoesNotMatch，故鉴权方式必须可配置而不能从 endpoint 推断。
	AssetAuthModeBearer = "bearer"
)

// 上游测试期模式：额度模式扣完上游赠送额度自动转商用；时间模式到达指定时刻转商用。
const (
	UpstreamTestModeQuota = "quota"
	UpstreamTestModeTime  = "time"
)

// MaxUpstreamAmountUSD 上游金额输入（测试额度/充值/对账余额）的统一上限，
// 防止极端输入换算成 quota 后溢出 int64 金额列。
const MaxUpstreamAmountUSD = 1e9

// UpstreamTestSettings 渠道上游测试期配置（存 settings JSON，管理员在渠道抽屉编辑）。
// 只影响上游成本核算（渠道账单中心），用户侧扣费完全不变。
// 运行时累计计数器是 channels 表独立列，不在本配置内，也不可被渠道编辑回写。
type UpstreamTestSettings struct {
	Mode          string  `json:"mode,omitempty"`            // ""(不启用) | quota | time
	TrialQuotaUSD float64 `json:"trial_quota_usd,omitempty"` // 额度模式：上游赠送的测试金额（美元）
	CommercialAt  int64   `json:"commercial_at,omitempty"`   // 时间模式：转商用时刻（秒级时间戳）
}

func (s UpstreamTestSettings) Validate() error {
	switch s.Mode {
	case "":
		return nil
	case UpstreamTestModeQuota:
		if s.TrialQuotaUSD < 0 || math.IsNaN(s.TrialQuotaUSD) || math.IsInf(s.TrialQuotaUSD, 0) || s.TrialQuotaUSD > MaxUpstreamAmountUSD {
			return fmt.Errorf("上游测试额度必须是 0 到 %g 之间的有限数（美元）", MaxUpstreamAmountUSD)
		}
		return nil
	case UpstreamTestModeTime:
		if s.CommercialAt <= 0 {
			return fmt.Errorf("时间模式必须设置转商用时间")
		}
		return nil
	default:
		return fmt.Errorf("上游测试期模式无效: %s", s.Mode)
	}
}

// AssetUploadPathOrDefault 返回 relay 协议素材注册路径。
func (s *ChannelOtherSettings) AssetUploadPathOrDefault() string {
	if s == nil || strings.TrimSpace(s.AssetUploadPath) == "" {
		return DefaultAssetUploadPath
	}
	return strings.TrimSpace(s.AssetUploadPath)
}

// AssetQueryPathOrDefault 返回 relay 协议素材查询路径模板（{id} 为占位符）。
func (s *ChannelOtherSettings) AssetQueryPathOrDefault() string {
	if s == nil || strings.TrimSpace(s.AssetQueryPath) == "" {
		return DefaultAssetQueryPath
	}
	return strings.TrimSpace(s.AssetQueryPath)
}

// AssetRegionOrDefault 返回官方协议区域。
func (s *ChannelOtherSettings) AssetRegionOrDefault() string {
	if s == nil || strings.TrimSpace(s.AssetRegion) == "" {
		return DefaultAssetRegion
	}
	return strings.TrimSpace(s.AssetRegion)
}

// AssetAuthModeOrDefault 返回 ark_official 协议的鉴权方式，留空按 V4 签名处理，
// 保证已有渠道（火山官方 / TokenBit / 星枢无极）升级后行为不变。
// 无法识别的取值同样回落 V4：宁可报签名错误也不要把 AK/SK 当 Bearer 明文发出去。
func (s *ChannelOtherSettings) AssetAuthModeOrDefault() string {
	if s == nil {
		return AssetAuthModeV4
	}
	switch strings.TrimSpace(s.AssetAuthMode) {
	case AssetAuthModeBearer:
		return AssetAuthModeBearer
	default:
		return AssetAuthModeV4
	}
}
