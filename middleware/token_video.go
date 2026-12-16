package middleware

import (
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// validateVideoTokenRequest 校验视频 Key 绑定的模型，仅请求 4K 时要求开通 4K 权限。
// 存量空类型 Key 返回 nil，继续沿用原有锁渠道行为。
func validateVideoTokenRequest(c *gin.Context, modelName, resolution string) error {
	keyType := c.GetString("token_key_type")
	if keyType == "" {
		return nil
	}
	if keyType != model.TokenKeyTypeVideo {
		return errors.New("当前密钥不能用于视频生成，请使用视频模型 Key")
	}
	if modelName != c.GetString("token_video_model") {
		return fmt.Errorf("当前密钥仅允许调用模型 %s", c.GetString("token_video_model"))
	}
	if !c.GetBool("token_video_4k") && strings.EqualFold(strings.TrimSpace(resolution), "4k") {
		return errors.New("当前密钥不支持 4K 视频请求，请使用已选择 4K 的视频模型 Key")
	}
	return nil
}
