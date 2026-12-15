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

// GetOrCreateDesktopVideoKey 为已授权账号复用或签发非 4K 画布密钥。
// groups 来自账号当前分组，now 为换取授权码时的数据库时间。返回空串表示本次不下发视频密钥。
func GetOrCreateDesktopVideoKey(ctx context.Context, account *User, groups []string, now int64) string {
	if account == nil || account.Id <= 0 || account.Group == "" || len(groups) == 0 {
		return ""
	}
	// 网关的 TokenAuth 会拒绝已停用的显式分组。
	if account.Group != "auto" && !ratio_setting.ContainsGroupRatio(account.Group) {
		common.SysLog(fmt.Sprintf("desktop video key skipped user_id=%d stage=group", account.Id))
		return ""
	}
	// 视频签发是附加能力，独立事务及超时避免共享库配置异常拖住桌面登录。
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	db := DB.WithContext(ctx)
	// 独立创作库没有网关视频列。只取列名，不读取令牌记录，也不触发数据库迁移。
	rows, err := db.Table("tokens").Limit(0).Rows()
	if err != nil {
		common.SysLog(fmt.Sprintf("desktop video key skipped user_id=%d stage=video_schema error_type=%T", account.Id, err))
		return ""
	}
	columns, err := rows.Columns()
	rows.Close()
	if err != nil || !slices.Contains(columns, "video_model") || !slices.Contains(columns, "video_4k") {
		common.SysLog(fmt.Sprintf("desktop video key skipped user_id=%d stage=video_schema", account.Id))
		return ""
	}

	// 与画布 classifyKeySpec 的模型名、4K 标志和哈希长度一致，旧客户端也能按名复用。
	sum := sha256.Sum256([]byte(CanvasVideoModel + ":false"))
	name := fmt.Sprintf("yuncanvas-auto-vid-%x", sum[:6])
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

		// 步骤2：只认本人的画布专名。与客户端一样以最新记录为准，不重置、替换或改绑失效密钥。
		stage = "lookup"
		var matches []desktopVideoToken
		if err := tx.Table("tokens").Select("id", "name", "key", "key_type", "video_model", "video_4k",
			"model_limits_enabled", "model_limits", "channel_id", "group", "status", "expired_time", "unlimited_quota", "remain_quota").
			Where("user_id = ? AND name = ?", account.Id, name).
			Order("id DESC").Find(&matches).Error; err != nil {
			return err
		}
		for _, existing := range matches {
			if existing.Name != name { // MySQL 的名称比较可能忽略大小写。
				continue
			}
			stage = "existing_key"
			if existing.KeyType != TokenKeyTypeVideo || existing.VideoModel != CanvasVideoModel || existing.Video4K ||
				!existing.ModelLimitsEnabled || existing.ModelLimits != CanvasVideoModel || existing.ChannelId <= 0 ||
				(existing.Group != "" && existing.Group != account.Group) || !existing.usableDesktopKey(now) {
				return errors.New("existing canvas key unavailable")
			}
			video = existing
			break
		}

		// 步骤3：已有密钥只校验原渠道。新密钥按网关的模型路由优先级选定一次渠道。
		stage = "channel"
		channelID, err := desktopVideoChannel(tx, groups, video.ChannelId)
		if err != nil || video.Id > 0 {
			return err
		}

		// 步骤4：遵守账号密钥数量上限，同时写入列表白名单与视频调用约束。
		stage = "create"
		token, err := newDesktopMediaToken(tx, account.Id, account.Group, TokenKeyTypeVideo, name, now)
		if err != nil {
			return err
		}
		token.ChannelId = channelID
		token.ModelLimitsEnabled = true
		token.ModelLimits = CanvasVideoModel
		video = desktopVideoToken{Token: token, VideoModel: CanvasVideoModel, Video4K: false}
		// 禁止 GORM 在慢查询、调试模式或插入失败时展开含有明文密钥的 SQL。
		return tx.Session(&gorm.Session{Logger: logger.Discard}).Table("tokens").Create(&video).Error
	})
	if err != nil {
		// 不输出数据库错误正文，避免唯一索引冲突时把密钥写进日志。
		common.SysLog(fmt.Sprintf("desktop video key skipped user_id=%d stage=%s error_type=%T", account.Id, stage, err))
		return ""
	}
	return video.Key
}

// desktopVideoChannel 在账号可用分组内检查 Seedance 任务渠道。boundID 非零时只检查原绑定。
// 新建非 4K 密钥优先使用已配置的路由，无匹配时才选择支持原模型名的渠道。全程只读。
func desktopVideoChannel(tx *gorm.DB, groups []string, boundID int) (int, error) {
	abilities := tx.Model(&Ability{}).Select("channel_id").
		Where(map[string]any{"group": groups, "model": CanvasVideoModel, "enabled": true})
	query := tx.Where("status = ? AND id IN (?)", common.ChannelStatusEnabled, abilities)
	if boundID > 0 {
		query = query.Where("id = ?", boundID)
	}
	var channels []Channel
	if err := query.Select("id", "type", "models", "setting", "settings", "model_mapping").Order("id ASC").Find(&channels).Error; err != nil {
		return 0, err
	}
	bestID, bestPriority := 0, 0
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
			return channel.Id, nil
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
				Priority int `json:"priority"`
			} `json:"model_route_configs"`
		}
		if common.UnmarshalJsonStr(*channel.Setting, &setting) != nil {
			continue
		}
		priority := setting.ModelRouteConfigs[CanvasVideoModel].Priority
		if priority > bestPriority && priority <= 100 {
			bestID, bestPriority = channel.Id, priority
		}
	}
	if bestID == 0 && fallbackID != 0 {
		common.SysLog(fmt.Sprintf("desktop video key route=original_model model=%s channel_id=%d", CanvasVideoModel, fallbackID))
		return fallbackID, nil
	}
	if bestID == 0 {
		return 0, errors.New("no available canvas video channel")
	}
	return bestID, nil
}
