package model

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// CanvasVideoModel 仅用于兼容旧客户端的单密钥字段，不限制多模型签发。
const CanvasVideoModel = "doubao-seedance-2.0"

const desktopVideoNamePrefix = "yuncanvas-auto-vid-"

// 与网关画布目录的视频关键词和任务标记保持一致，避免给同系列的 t2i 图片模型签发视频密钥。
var desktopVideoPattern = regexp.MustCompile(`(?i)seedance|sora|hailuo|vidu|kling|jimeng|veo|wan-|hunyuanvideo|pika|video|(^|[-_./])(t2v|i2v|s2v|r2v|v2v|kf2v)([-_./]|$)`)

// DesktopVideoKey 仅在桌面授权码换取凭证时返回，不暴露令牌记录或渠道信息。
type DesktopVideoKey struct {
	Model   string `json:"video_model"`
	APIKey  string `json:"video_api_key"`
	Video4K bool   `json:"video_4k"`
}

// desktopVideoToken 仅映射业务网关已有的视频字段，不改变普通 Token 的读写、缓存或迁移。
type desktopVideoToken struct {
	Token
	VideoModel string `gorm:"column:video_model"`
	Video4K    bool   `gorm:"column:video_4k"`
}

// desktopVideoRoute 记录单个模型可复用的原绑定，以及新签发时优先选择的渠道和分辨率。
type desktopVideoRoute struct {
	bindings  map[int]bool // 键为仍有效的绑定渠道，值表示该渠道没有显式禁用本模型的 4K。
	channelID int
	priority  int
	video4K   bool
}

// desktopVideoKeyName 按画布 classifyKeySpec 的模型名和 4K 标志生成专名，兼容已有密钥。
func desktopVideoKeyName(modelName string, video4K bool) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%t", modelName, video4K)))
	return fmt.Sprintf("%s%x", desktopVideoNamePrefix, sum[:6])
}

// loginKey 仅将已提交或复用的密钥转成客户端可直接使用的凭证。
func (v *desktopVideoToken) loginKey() DesktopVideoKey {
	return DesktopVideoKey{Model: v.VideoModel, APIKey: "sk-" + v.Key, Video4K: v.Video4K}
}

// GetOrCreateDesktopVideoKeys 按账号分组和换码时间复用或签发画布视频密钥。
// 每个模型只补齐首选档位，最多返回一把可用密钥，优先 4K。
func GetOrCreateDesktopVideoKeys(ctx context.Context, account *User, groups []string, now int64) []DesktopVideoKey {
	keys := make([]DesktopVideoKey, 0)
	if account == nil || account.Id <= 0 || account.Group == "" || len(groups) == 0 {
		return keys
	}
	if account.Group != "auto" && !ratio_setting.ContainsGroupRatio(account.Group) {
		common.SysLog(fmt.Sprintf("desktop video key skipped user_id=%d stage=group", account.Id))
		return keys
	}

	// 视频签发是附加能力，独立事务及超时避免共享库配置异常拖住桌面登录。
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	db := DB.WithContext(ctx)
	// 独立创作库没有网关视频列。只取列名，不读取令牌记录，也不触发数据库迁移。
	rows, err := db.Table("tokens").Limit(0).Rows()
	if err != nil {
		common.SysLog(fmt.Sprintf("desktop video key skipped user_id=%d stage=video_schema error_type=%T", account.Id, err))
		return keys
	}
	columns, err := rows.Columns()
	rows.Close()
	if err != nil || !slices.Contains(columns, "video_model") || !slices.Contains(columns, "video_4k") {
		common.SysLog(fmt.Sprintf("desktop video key skipped user_id=%d stage=video_schema", account.Id))
		return keys
	}

	var pending []desktopVideoToken
	stage := "account"
	err = db.Transaction(func(tx *gorm.DB) error {
		// 步骤1：锁定账号，防止并发登录重复创建。代理授权异常时仍停止视频签发。
		var owner struct{ AgentID int }
		if err := lockForUpdate(tx).Model(&User{}).Select("agent_id").
			Where(&User{Id: account.Id, Status: common.UserStatusEnabled, Group: account.Group}).
			Take(&owner).Error; err != nil {
			return err
		}
		var allowed map[string]float64
		if owner.AgentID > 0 {
			stage = "agent_policy"
			var agent struct{ ModelDiscounts string }
			if err := tx.Table("agents").Select("model_discounts").Where("id = ?", owner.AgentID).Take(&agent).Error; err != nil {
				return err
			}
			if err := common.UnmarshalJsonStr(agent.ModelDiscounts, &allowed); err != nil {
				return err
			}
			if len(allowed) == 0 {
				return errors.New("empty agent model policy")
			}
		}

		// 步骤2：批量读取账号可用的模型及渠道。名额有限时优先保证旧客户端使用的型号。
		stage = "channel"
		routes, err := desktopVideoRoutes(tx, groups, allowed)
		if err != nil {
			return err
		}
		if len(routes) == 0 {
			common.SysLog(fmt.Sprintf("desktop video key skipped user_id=%d stage=channel reason=no_authorized_video_models", account.Id))
			return nil
		}
		models := slices.Sorted(maps.Keys(routes))
		if i := slices.Index(models, CanvasVideoModel); i > 0 {
			copy(models[1:i+1], models[:i])
			models[0] = CanvasVideoModel
		}

		// 步骤3：只查本人画布视频专名，每个名称以最新记录为准。手工创建的其他 Key 不下发。
		stage = "lookup"
		var matches []desktopVideoToken
		if err := tx.Table("tokens").Select("id", "name", "key", "key_type", "video_model", "video_4k",
			"model_limits_enabled", "model_limits", "channel_id", "group", "status", "expired_time", "unlimited_quota", "remain_quota").
			Where("user_id = ? AND name LIKE ?", account.Id, desktopVideoNamePrefix+"%").
			Order("id DESC").Find(&matches).Error; err != nil {
			return err
		}
		existing := make(map[string]*desktopVideoToken, len(matches))
		for i := range matches {
			if existing[matches[i].Name] == nil {
				existing[matches[i].Name] = &matches[i]
			}
		}
		slots, err := desktopMediaTokenSlots(tx, account.Id)
		if err != nil {
			return err
		}

		// 步骤4：分别校验两档已签发密钥，缺少首选档才创建。无效或停用的同名记录不重建、不改绑。
		stage = "create"
		for _, name := range models {
			route := routes[name]
			for _, video4K := range []bool{true, false} {
				keyName := desktopVideoKeyName(name, video4K)
				if v := existing[keyName]; v != nil {
					allows4K, enabled := route.bindings[v.ChannelId]
					if v.KeyType != TokenKeyTypeVideo || v.VideoModel != name || v.Video4K != video4K ||
						!v.ModelLimitsEnabled || v.ModelLimits != name || !enabled || (video4K && !allows4K) ||
						(v.Group != "" && v.Group != account.Group) || !v.usableDesktopKey(now) {
						common.SysLog(fmt.Sprintf("desktop video key skipped user_id=%d model=%q video_4k=%t stage=existing_key", account.Id, name, video4K))
						continue
					}
					keys = append(keys, v.loginKey())
					continue
				}
				if video4K != route.video4K {
					continue
				}
				if route.channelID == 0 {
					common.SysLog(fmt.Sprintf("desktop video key skipped user_id=%d stage=channel model=%q", account.Id, name))
					continue
				}
				if slots <= 0 {
					common.SysLog(fmt.Sprintf("desktop video key skipped user_id=%d stage=token_limit model=%q", account.Id, name))
					continue
				}
				if route.priority == 0 {
					common.SysLog(fmt.Sprintf("desktop video key route=original_model model=%q channel_id=%d", name, route.channelID))
				}
				token, err := newDesktopMediaToken(account.Id, account.Group, TokenKeyTypeVideo, keyName, now)
				if err != nil {
					return err
				}
				token.ChannelId = route.channelID
				token.ModelLimitsEnabled = true
				token.ModelLimits = name
				pending = append(pending, desktopVideoToken{Token: token, VideoModel: name, Video4K: video4K})
				slots--
			}
		}

		// 步骤5：小批量写入，兼容 SQLite 参数上限，不让调试日志或慢查询展开密钥。
		if len(pending) == 0 {
			return nil
		}
		return tx.Session(&gorm.Session{Logger: logger.Discard}).Table("tokens").CreateInBatches(&pending, 32).Error
	})
	if err != nil {
		// 回滚时绝不返回未提交的密钥。已核验的旧密钥仍可复用。
		common.SysLog(fmt.Sprintf("desktop video key skipped user_id=%d stage=%s error_type=%T", account.Id, stage, err))
	} else {
		for i := range pending {
			keys = append(keys, pending[i].loginKey())
			common.SysLog(fmt.Sprintf("desktop video key created user_id=%d model=%q channel_id=%d video_4k=%t",
				account.Id, pending[i].VideoModel, pending[i].ChannelId, pending[i].Video4K))
		}
	}
	// 步骤6：合并已生效的密钥后再按模型选取首条，确保新建 4K 回滚时仍能返回已有普通密钥。
	slices.SortFunc(keys, func(a, b DesktopVideoKey) int {
		if a.Model != b.Model {
			return strings.Compare(a.Model, b.Model)
		}
		if a.Video4K == b.Video4K {
			return 0
		}
		if a.Video4K {
			return -1
		}
		return 1
	})
	return slices.CompactFunc(keys, func(a, b DesktopVideoKey) bool {
		return a.Model == b.Model
	})
}

// desktopVideoRoutes 在账号启用的分组、代理授权和渠道能力交集内，按模型生成独立的绑定与新建选项。
func desktopVideoRoutes(tx *gorm.DB, groups []string, allowed map[string]float64) (map[string]*desktopVideoRoute, error) {
	// 步骤1：跨分组去重，同一模型的多条渠道只产生一个新建选项。
	var abilities []Ability
	if err := tx.Distinct("model", "channel_id").Where(map[string]any{"group": groups, "enabled": true}).
		Find(&abilities).Error; err != nil {
		return nil, err
	}
	routes := make(map[string]*desktopVideoRoute)
	byChannel := make(map[int][]string)
	for _, ability := range abilities {
		name := ability.Model
		if name == "" || name != strings.TrimSpace(name) || strings.Contains(name, ",") || ability.ChannelId <= 0 {
			continue
		}
		if allowed != nil {
			if _, ok := allowed[name]; !ok {
				continue
			}
		}
		if !desktopVideoPattern.MatchString(name) && !slices.Contains(GetModelSupportEndpointTypes(name), constant.EndpointTypeOpenAIVideo) {
			continue
		}
		if routes[name] == nil {
			routes[name] = &desktopVideoRoute{bindings: make(map[int]bool)}
		}
		byChannel[ability.ChannelId] = append(byChannel[ability.ChannelId], name)
	}
	if len(byChannel) == 0 {
		return routes, nil
	}

	// 步骤2：只加载渠道能力，不读取上游密钥。按 ID 升序遍历，同档同优先级保留先遇到的渠道。
	var channels []Channel
	if err := tx.Select("id", "type", "models", "setting", "settings", "model_mapping").
		Where("status = ? AND id IN ?", common.ChannelStatusEnabled, slices.Collect(maps.Keys(byChannel))).
		Order("id ASC").Find(&channels).Error; err != nil {
		return nil, err
	}
	for _, channel := range channels {
		// GetSetting / GetOtherSettings 解析失败会回写渠道，登录只能只读解析。
		var other dto.ChannelOtherSettings
		if channel.OtherSettings != "" && common.UnmarshalJsonStr(channel.OtherSettings, &other) != nil {
			continue
		}
		bindable := other.AssetUploadProtocol != "" || channel.Type == constant.ChannelTypeWanNative || channel.Type == constant.ChannelTypeAli
		var mapping map[string]string
		if raw := channel.GetModelMapping(); raw != "" && common.UnmarshalJsonStr(raw, &mapping) != nil {
			bindable = false
		}
		var setting struct {
			ResolutionBlacklist map[string][]string `json:"resolution_blacklist"`
			ModelRouteConfigs   map[string]struct {
				Priority   int  `json:"priority"`
				Supports4K bool `json:"supports_4k"`
			} `json:"model_route_configs"`
		}
		hasRoutes := channel.Setting != nil && common.UnmarshalJsonStr(*channel.Setting, &setting) == nil
		models := channel.GetModels()
		for _, name := range byChannel[channel.Id] {
			if channel.Type == constant.ChannelTypeAdvancedCustom && !desktopVideoPathSupported(other.AdvancedCustom, name) {
				continue
			}
			route := routes[name]
			// 已有 Key 沿用原绑定。与网关校验一致，显式禁用 4K 的渠道不能下发 4K 密钥。
			allows4K := dto.ResolutionSupported(setting.ResolutionBlacklist, name, "4k")
			route.bindings[channel.Id] = allows4K
			if !bindable {
				continue
			}
			if _, mapped := mapping[name]; !mapped {
				// 无映射时仅允许原模型名的普通档保底，不使用残留的 4K 配置。
				if route.channelID == 0 && slices.Contains(models, name) {
					route.channelID = channel.Id
				}
				continue
			}
			config := setting.ModelRouteConfigs[name]
			if !hasRoutes || config.Priority < 1 || config.Priority > 100 {
				continue
			}
			// 步骤3：优先 4K，在同一分辨率内按网关配置选择最高优先级。
			config.Supports4K = config.Supports4K && allows4K
			if (config.Supports4K && !route.video4K) || (config.Supports4K == route.video4K && config.Priority > route.priority) {
				route.channelID, route.priority, route.video4K = channel.Id, config.Priority, config.Supports4K
			}
		}
	}
	return routes, nil
}

// desktopVideoPathSupported 按画布提交模型使用的协议校验高级自定义渠道。
func desktopVideoPathSupported(config *dto.AdvancedCustomConfig, modelName string) bool {
	name := strings.ToLower(modelName)
	switch {
	case strings.HasPrefix(name, "wan"):
		return config.SupportsPath("/api/v1/services/aigc/video-generation/video-synthesis")
	case strings.Contains(name, "seedance"):
		return config.SupportsPath("/api/v3/contents/generations/tasks")
	default:
		return config.SupportsPath("/v1/videos") || config.SupportsPath("/v1/video/generations")
	}
}
