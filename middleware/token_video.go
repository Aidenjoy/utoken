package middleware

import (
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// validateVideoTokenRequest 保证视频 Key 的模型和 4K 档位不能在调用时被绕过。
// 通用 Key 不额外限制视频模型和档位，分发层根据渠道绑定情况决定是否自动选路。
func validateVideoTokenRequest(c *gin.Context, modelName, resolution string) error {
	keyType := c.GetString("token_key_type")
	if keyType == "" {
		return nil
	}
	if keyType != model.TokenKeyTypeVideo {
		return errors.New("当前密钥不能用于视频生成，请使用视频模型 Key")
	}
	if boundModel := c.GetString("token_video_model"); boundModel != "" {
		if modelName != boundModel {
			return fmt.Errorf("当前密钥仅允许调用模型 %s", boundModel)
		}
		is4K := strings.EqualFold(strings.TrimSpace(resolution), "4k")
		if c.GetBool("token_video_4k") && !is4K {
			return errors.New("当前密钥仅允许 4K 视频请求，请显式设置 resolution 为 4k")
		}
		if !c.GetBool("token_video_4k") && is4K {
			return errors.New("当前密钥不支持 4K 视频请求，请使用已选择 4K 的视频模型 Key")
		}
		return nil
	}
	// 渠道型视频 Key（超管按渠道创建，未绑定单一模型）：模型跟随绑定渠道，
	// 不锁 4K 档位，分辨率由分发层按渠道能力逐请求校验。
	boundChannelId := c.GetInt("token_channel_id")
	if boundChannelId <= 0 {
		return service.ErrTokenChannelBindingRequired
	}
	channel, err := model.GetChannelById(boundChannelId, true)
	if err != nil || channel.Status != common.ChannelStatusEnabled {
		return fmt.Errorf("绑定的渠道 %d 不可用，请联系管理员", boundChannelId)
	}
	if !service.VideoChannelAllowsModel(channel, modelName) {
		return fmt.Errorf("当前密钥绑定的渠道不支持模型 %s", modelName)
	}
	return nil
}
