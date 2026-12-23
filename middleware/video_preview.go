package middleware

import (
	"errors"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// VideoPreviewRateLimit 独立按 IP 限流，避免素材预查占用登录等接口的限额。
func VideoPreviewRateLimit() gin.HandlerFunc {
	return rateLimitFactory(60, 60, "VideoPreview:")
}

// VideoPreviewAuth 允许匿名预查。显式传入 Key 时沿用正式请求的鉴权，失败不回退匿名。
func VideoPreviewAuth(c *gin.Context) {
	if c.Request.Header.Values("Authorization") == nil {
		c.Next()
		return
	}
	TokenAuth()(c)
}

// ValidateVideoPreviewKey 校验视频 Key 的模型与 4K 档位。临时指定渠道不能代表素材上传的绑定渠道。
func ValidateVideoPreviewKey(c *gin.Context, modelName, resolution string) error {
	if _, specified := common.GetContextKey(c, constant.ContextKeyTokenSpecificChannelId); specified {
		return errors.New("请使用未附加渠道编号的原始 API Key 预查")
	}
	if c.GetString("token_key_type") == model.TokenKeyTypeVideo && c.GetInt("token_channel_id") <= 0 {
		return service.ErrTokenChannelBindingRequired
	}
	return validateVideoTokenRequest(c, modelName, resolution)
}
