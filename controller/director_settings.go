package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

// ---------- 模型服务绑定 ----------

// DirectorGetSettings 返回当前用户在唯一渠道中的可用偏好，隐藏旧个人服务绑定。
func DirectorGetSettings(c *gin.Context) {
	channel, err := model.ReadUserChannel(c.Request.Context(), c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	settings, err := model.GetDirectorModelSettings(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if channel.Managed() {
		channel.DirectorSettings(settings)
		common.ApiSuccess(c, gin.H{"settings": settings, "channelOnly": true})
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
	if req.TextServiceID <= 0 && req.ImageServiceID <= 0 && req.VideoServiceID <= 0 && req.AudioServiceID <= 0 {
		common.ApiErrorMsg(c, "请至少为一个能力选择模型服务")
		return
	}
	if err := model.UpsertDirectorModelSettings(userId, &req); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
