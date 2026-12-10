package controller

import (
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/director"
	"github.com/gin-gonic/gin"
)

// ---------- 模型服务绑定 ----------

// DirectorGetSettings 获取当前用户各能力绑定的模型服务与模型
func DirectorGetSettings(c *gin.Context) {
	settings, err := model.GetDirectorModelSettings(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"settings": settings})
}

// DirectorUpdateSettings 保存各能力绑定的模型服务与模型；服务归属在模型层校验
func DirectorUpdateSettings(c *gin.Context) {
	userId := c.GetInt("id")
	var req model.DirectorModelSettings
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	current, err := model.GetDirectorModelSettings(userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	previous := map[string]string{"text": current.TextModel, "image": current.ImageModel, "video": current.VideoModel, "audio": current.AudioModel}
	for category, name := range map[string]string{"text": req.TextModel, "image": req.ImageModel, "video": req.VideoModel, "audio": req.AudioModel} {
		if name == "" || name == previous[category] {
			continue
		}
		models, err := director.AvailableModels(userId, category)
		if err != nil || !slices.Contains(models, name) {
			common.ApiErrorMsg(c, "模型不可用或缺少价格配置")
			return
		}
	}
	if err := model.UpsertDirectorModelSettings(userId, &req); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
