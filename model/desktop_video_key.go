package model

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// CanvasVideoModel 是画布登录下发的唯一视频模型，也是视频密钥的调用和目录白名单。
const CanvasVideoModel = "doubao-seedance-2.0"

// desktopVideoToken 仅映射业务网关已有的视频字段，不改变普通 Token 的读写、缓存或迁移。
type desktopVideoToken struct {
	Token
	VideoModel string `gorm:"column:video_model"`
	Video4K    bool   `gorm:"column:video_4k"`
}

// desktopVideoKeyName 按画布 classifyKeySpec 的模型名和 4K 标志生成分辨率专名，供客户端按名复用。
func desktopVideoKeyName(video4K bool) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%t", CanvasVideoModel, video4K)))
	return fmt.Sprintf("yuncanvas-auto-vid-%x", sum[:6])
}

// GetOrCreateDesktopVideoKey 按账号可用分组和换码时间复用或签发画布视频密钥。
// 返回密钥及其实际 4K 标志，空串表示本次不下发视频密钥。
func GetOrCreateDesktopVideoKey(ctx context.Context, account *User, groups []string, now int64) (string, bool) {
	if account == nil || account.Id <= 0 || account.Group == "" || len(groups) == 0 {
		return "", false
	}
	// 网关的 TokenAuth 会拒绝已停用的显式分组。
	if account.Group != "auto" && !ratio_setting.ContainsGroupRatio(account.Group) {
		common.SysLog(fmt.Sprintf("desktop video key skipped user_id=%d stage=group", account.Id))
		return "", false
	}
	// 视频签发是附加能力，独立事务及超时避免共享库配置异常拖住桌面登录。
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	db := DB.WithContext(ctx)
	// 独立创作库没有网关视频列。只取列名，不读取令牌记录，也不触发数据库迁移。
	rows, err := db.Table("tokens").Limit(0).Rows()
	if err != nil {
		common.SysLog(fmt.Sprintf("desktop video key skipped user_id=%d stage=video_schema error_type=%T", account.Id, err))
		return "", false
	}
	columns, err := rows.Columns()
	rows.Close()
	if err != nil || !slices.Contains(columns, "video_model") || !slices.Contains(columns, "video_4k") {
		common.SysLog(fmt.Sprintf("desktop video key skipped user_id=%d stage=video_schema", account.Id))
		return "", false
	}

	standardName, name4K := desktopVideoKeyName(false), desktopVideoKeyName(true)
	var video desktopVideoToken
	stage := "account"
	err = db.Transaction(func(tx *gorm.DB) error {
		// 步骤1：锁定账号以串行化同一用户的并发登录，复核用户状态、分组及网关代理授权。
		var owner struct{ AgentID int }
		if err := lockForUpdate(tx).Model(&User{}).Select("agent_id").
			Where(&User{Id: account.Id, Status: common.UserStatusEnabled, Group: account.Group}).
			Take(&owner).Error; err != nil {
			return err
		}
		if owner.AgentID > 0 {
			stage = "agent_policy"
			var agent struct{ ModelDiscounts string }
			if err := tx.Table("agents").Select("model_discounts").Where("id = ?", owner.AgentID).Take(&agent).Error; err != nil {
				return err
			}
			var allowed map[string]float64
			if err := common.UnmarshalJsonStr(agent.ModelDiscounts, &allowed); err != nil {
				return err
			}
			if _, ok := allowed[CanvasVideoModel]; !ok {
				return errors.New("video model not authorized")
			}
		}

		// 步骤2：各档只认本人最新的精确同名记录。两档并存时沿用原普通密钥，避免改变旧客户端的请求限制。
		stage = "lookup"
		var matches []desktopVideoToken
		if err := tx.Table("tokens").Select("id", "name", "key", "key_type", "video_model", "video_4k",
			"model_limits_enabled", "model_limits", "channel_id", "group", "status", "expired_time", "unlimited_quota", "remain_quota").
			Where("user_id = ? AND name IN ?", account.Id, []string{standardName, name4K}).
			Order("id DESC").Find(&matches).Error; err != nil {
			return err
		}
		for _, existing := range matches {
			if existing.Name == standardName {
				video = existing
				break
			}
			if existing.Name == name4K && video.Id == 0 {
				video = existing
			}
		}
		if video.Id > 0 {
			stage = "existing_key"
			if video.KeyType != TokenKeyTypeVideo || video.VideoModel != CanvasVideoModel || video.Video4K != (video.Name == name4K) ||
				!video.ModelLimitsEnabled || video.ModelLimits != CanvasVideoModel || video.ChannelId <= 0 ||
				(video.Group != "" && video.Group != account.Group) || !video.usableDesktopKey(now) {
				return errors.New("existing canvas key unavailable")
			}
		}

		// 步骤3：已有密钥只校验原渠道。新密钥与后台默认勾选一致，有可用 4K 渠道时优先选择 4K。
		stage = "channel"
		channelID, video4K, err := desktopVideoChannel(tx, groups, video.ChannelId)
		if err != nil || video.Id > 0 {
			return err
		}

		// 步骤4：遵守账号密钥数量上限，同时写入列表白名单与视频调用约束。
		stage = "create"
		name := standardName
		if video4K {
			name = name4K
		}
		token, err := newDesktopMediaToken(tx, account.Id, account.Group, TokenKeyTypeVideo, name, now)
		if err != nil {
			return err
		}
		token.ChannelId = channelID
		token.ModelLimitsEnabled = true
		token.ModelLimits = CanvasVideoModel
		video = desktopVideoToken{Token: token, VideoModel: CanvasVideoModel, Video4K: video4K}
		// 禁止 GORM 在慢查询、调试模式或插入失败时展开含有明文密钥的 SQL。
		return tx.Session(&gorm.Session{Logger: logger.Discard}).Table("tokens").Create(&video).Error
	})
	if err != nil {
		// 不输出数据库错误正文，避免唯一索引冲突时把密钥写进日志。
		common.SysLog(fmt.Sprintf("desktop video key skipped user_id=%d stage=%s error_type=%T", account.Id, stage, err))
		return "", false
	}
	return video.Key, video.Video4K
}

// desktopVideoChannel 返回账号分组内的 Seedance 渠道 ID 和新建密钥使用的 4K 标志。
// boundID 非零时只检查原绑定，调用方保留已有密钥的分辨率。全程只读。
func desktopVideoChannel(tx *gorm.DB, groups []string, boundID int) (int, bool, error) {
	abilities := tx.Model(&Ability{}).Select("channel_id").
		Where(map[string]any{"group": groups, "model": CanvasVideoModel, "enabled": true})
	query := tx.Where("status = ? AND id IN (?)", common.ChannelStatusEnabled, abilities)
	if boundID > 0 {
		query = query.Where("id = ?", boundID)
	}
	var channels []Channel
	if err := query.Select("id", "type", "models", "setting", "settings", "model_mapping").Order("id ASC").Find(&channels).Error; err != nil {
		return 0, false, err
	}
	bestID, bestPriority := 0, 0
	best4K := false
	fallbackID := 0
	for _, channel := range channels {
		// GetSetting / GetOtherSettings 解析失败会回写渠道，登录只能只读解析。
		var other dto.ChannelOtherSettings
		if channel.OtherSettings != "" && common.UnmarshalJsonStr(channel.OtherSettings, &other) != nil {
			continue
		}
		if channel.Type == constant.ChannelTypeAdvancedCustom && !other.AdvancedCustom.SupportsPath("/api/v3/contents/generations/tasks") {
			continue
		}
		if boundID > 0 {
			return channel.Id, false, nil
		}
		if other.AssetUploadProtocol == "" && channel.Type != constant.ChannelTypeWanNative && channel.Type != constant.ChannelTypeAli {
			continue
		}
		var mapping map[string]string
		if raw := channel.GetModelMapping(); raw != "" && common.UnmarshalJsonStr(raw, &mapping) != nil {
			continue
		}
		if _, ok := mapping[CanvasVideoModel]; !ok {
			// 渠道已按 ID 升序排列。无映射时不使用历史路由优先级，也不修改渠道配置。
			if fallbackID == 0 && slices.Contains(channel.GetModels(), CanvasVideoModel) {
				fallbackID = channel.Id
			}
			continue
		}
		if channel.Setting == nil {
			continue
		}
		var setting struct {
			ModelRouteConfigs map[string]struct {
				Priority   int  `json:"priority"`
				Supports4K bool `json:"supports_4k"`
			} `json:"model_route_configs"`
		}
		if common.UnmarshalJsonStr(*channel.Setting, &setting) != nil {
			continue
		}
		route := setting.ModelRouteConfigs[CanvasVideoModel]
		if route.Priority < 1 || route.Priority > 100 {
			continue
		}
		// 与后台 video-options 一致，先判断 4K 是否可选，同档再按优先级降序、ID 升序选择。
		if (route.Supports4K && !best4K) || (route.Supports4K == best4K && route.Priority > bestPriority) {
			bestID, bestPriority, best4K = channel.Id, route.Priority, route.Supports4K
		}
	}
	if bestID == 0 && fallbackID != 0 {
		common.SysLog(fmt.Sprintf("desktop video key route=original_model model=%s channel_id=%d", CanvasVideoModel, fallbackID))
		return fallbackID, false, nil
	}
	if bestID == 0 {
		return 0, false, errors.New("no available canvas video channel")
	}
	return bestID, best4K, nil
}
