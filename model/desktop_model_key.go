package model

import (
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"gorm.io/gorm"
)

// desktopAPIKind 仅由本站换码流程签发，和离线导入的 api、桌面登录 Bearer 分开鉴权。
const desktopAPIKind = "desktop_api"

// DesktopVideoKey 保留桌面协议的型号和规格，单模型字段与列表使用同一份凭证。
type DesktopVideoKey struct {
	Model   string `json:"video_model"`
	APIKey  string `json:"video_api_key"`
	Video4K bool   `json:"video_4k"`
}

// DesktopModelKeys 只用于本次成功换码的响应，不包含上游密钥、地址或内部令牌编号。
type DesktopModelKeys struct {
	Language string            `json:"language_api_key,omitempty"`
	Image    string            `json:"image_api_key,omitempty"`
	Videos   []DesktopVideoKey `json:"video_api_keys"`
	*DesktopVideoKey
}

// validDesktopModelKey 在复用与鉴权时校验本站授权范围，避免空类型被视为全能力旧令牌。
func (row CompatCredential) validDesktopModelKey() bool {
	if row.Kind != desktopAPIKind || row.ID <= 0 || row.TokenID == nil || int64(*row.TokenID) != row.ID ||
		row.ServiceCode != strconv.Itoa(ChannelServiceID) || row.AllowPoints || row.IsVideo4K != 0 {
		return false
	}
	switch row.KeyType {
	case "language", "image":
		return row.VideoModel == ""
	case "video":
		return row.VideoModel == channelVideoModel
	default:
		return false
	}
}

// desktopModelKeys 在持有用户行锁的换码事务内，按当前渠道可用能力复用或新建个人密钥。
func (session *CompatCredential) desktopModelKeys(tx *gorm.DB, now int64) (*DesktopModelKeys, error) {
	keys := &DesktopModelKeys{Videos: []DesktopVideoKey{}}
	// 步骤1。没有可用渠道时仍允许登录。密钥签发不触发同步或上游调用。
	channel, err := readChannel(tx)
	if err != nil {
		// 配置无效只影响模型调用，数据库语句失败则统一回滚，避免不同数据库提交结果不一致。
		if !errors.Is(err, ErrChannelConfig) && !errors.Is(err, ErrOperation) {
			return nil, err
		}
		common.SysError(fmt.Sprintf("desktop model keys unavailable user=%d stage=channel", session.UserID))
		return keys, nil
	}
	if !channel.Enabled || !modelclient.CompatEndpoint(channel.BaseURL) {
		return keys, nil
	}
	for _, kind := range channelKinds {
		models := channel.Catalogs[kind].Models
		if len(models) == 0 {
			continue
		}
		if _, err := channel.config(ChannelServiceID, kind, models[0]); err != nil {
			continue
		}
		var keyType, videoModel string
		switch kind {
		case modelclient.CategoryText:
			keyType = "language"
		case modelclient.CategoryImage:
			keyType = "image"
		case modelclient.CategoryVideo:
			keyType, videoModel = "video", channelVideoModel
		default:
			continue
		}

		// 步骤2。按账号、绑定和能力读取当前有效令牌。重登和渠道换钥均保留原任务的 token_id。
		var row CompatCredential
		result := lockForUpdate(tx).Where("user_id = ? AND utoken_user_id = ? AND kind = ? AND key_type = ? AND video_model = ?",
			session.UserID, session.UtokenUserID, desktopAPIKind, keyType, videoModel).
			Where("deleted = 0 AND expires_at > ?", now).Order("id").Limit(1).Find(&row)
		if result.Error != nil {
			return nil, result.Error
		}
		var raw string
		if result.RowsAffected == 1 {
			raw, err = decryptModelKey(row.EncryptedModelKey)
			if err != nil || !row.validDesktopModelKey() || raw == "" || CompatDigest(raw) != row.Digest {
				common.SysError(fmt.Sprintf("desktop model key unavailable user=%d type=%s stage=reuse", session.UserID, keyType))
				continue
			}
		} else {
			// 步骤3。凭证独立于 90 天桌面会话，直至单独撤销。密文只供重登复用，日常鉴权只查摘要。
			raw, err = common.GenerateKey()
			if err != nil {
				return nil, err
			}
			sealed, err := encryptModelKey(raw)
			if err != nil {
				return nil, err
			}
			audit := pointAudit(session.CreateBy)
			tokenID := int(audit.ID)
			if int64(tokenID) != audit.ID {
				return nil, ErrDatabase
			}
			row = CompatCredential{
				PointAudit: audit, UserID: session.UserID, UtokenUserID: session.UtokenUserID,
				Kind: desktopAPIKind, TokenID: &tokenID, KeyType: keyType, VideoModel: videoModel,
				Digest: CompatDigest(raw), EncryptedModelKey: sealed, ExpiresAt: math.MaxInt64,
				ServiceCode: strconv.Itoa(ChannelServiceID),
			}
			if err := tx.Create(&row).Error; err != nil {
				return nil, err
			}
		}
		key := "sk-" + raw
		switch kind {
		case modelclient.CategoryText:
			keys.Language = key
		case modelclient.CategoryImage:
			keys.Image = key
		case modelclient.CategoryVideo:
			keys.Videos = append(keys.Videos, DesktopVideoKey{Model: videoModel, APIKey: key})
			keys.DesktopVideoKey = &keys.Videos[0]
		}
	}
	return keys, nil
}
