package controller

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
)

// videoChannelPreview 仅公开素材准备所需的信息，不返回上游地址、凭据及选路配置。
type videoChannelPreview struct {
	Model              string `json:"model"`
	ChannelID          int    `json:"channel_id"`
	ChannelName        string `json:"channel_name"`
	ChannelType        int    `json:"channel_type"`
	AssetUploadEnabled bool   `json:"asset_upload_enabled"`
	Source             string `json:"source"`
	BindingRequired    bool   `json:"binding_required,omitempty"`
}

// PreviewVideoChannel 在准备素材前按模型和可选分辨率查询渠道。预估结果不会锁定后续请求。
func PreviewVideoChannel(c *gin.Context) {
	modelName := strings.TrimSpace(c.Query("model"))
	resolution := strings.ToLower(strings.TrimSpace(c.Query("resolution")))
	if len(modelName) > 255 || !model.IsVideoModelName(ratio_setting.FormatMatchingModelName(modelName)) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请提供有效的视频模型名称"})
		return
	}
	switch resolution {
	case "", "480p", "720p", "1080p", "4k":
	default:
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "不支持的分辨率"})
		return
	}

	// 步骤1：只用调用者自己的 Key 校验授权，不接受查询参数指定账号、分组或渠道。
	hasKey := c.GetInt("token_id") > 0
	if hasKey {
		if !arkTaskModelAllowed(c, modelName) {
			c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "无权使用该模型"})
			return
		}
		if err := middleware.ValidateVideoPreviewKey(c, modelName, resolution); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
	}

	// 步骤2：预查不执行正式分发中间件，避免轮换上游密钥或影响后续请求的亲和性。
	channel, err := service.PreviewVideoChannel(c, modelName, resolution)
	if err != nil {
		logger.LogError(c, "video channel preview failed: "+err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "预查视频渠道失败"})
		return
	}
	if channel == nil || channel.Status != common.ChannelStatusEnabled {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "当前模型和分辨率没有可用的视频渠道"})
		return
	}

	result := videoChannelPreview{
		Model:       modelName,
		ChannelID:   channel.Id,
		ChannelName: channel.Name,
		ChannelType: channel.Type,
		Source:      "preview",
	}
	if hasKey && c.GetInt("token_channel_id") > 0 {
		result.Source = "bound"
	} else if hasKey {
		// binding_required 提示注册素材前仍须绑定渠道，通用 Key 提交视频时可自动选路。
		result.BindingRequired = true
	}
	var other dto.ChannelOtherSettings
	if channel.OtherSettings != "" && common.UnmarshalJsonStr(channel.OtherSettings, &other) == nil {
		result.AssetUploadEnabled = other.AssetUploadProtocol != ""
	}
	logger.LogDebug(c, "video channel preview: channel_id=%d source=%s binding_required=%t asset_upload_enabled=%t",
		result.ChannelID, result.Source, result.BindingRequired, result.AssetUploadEnabled)
	common.ApiSuccess(c, result)
}
