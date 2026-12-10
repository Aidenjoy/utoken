package controller

import (
	"io"

	"github.com/QuantumNous/new-api/common"

	"github.com/gin-gonic/gin"
)

// UploadFile 通用文件上传：存入对象存储并返回可访问 URL；未配置对象存储时
// 回退本地磁盘（经 /api/local-file/{name} 会话鉴权访问，仅归属用户可读）。
// 仅供后台配置类场景使用（客服二维码、站点图片等），不登记任何业务素材库。
func UploadFile(c *gin.Context) {
	userId := c.GetInt("id")
	header, err := c.FormFile("file")
	if err != nil {
		common.ApiErrorMsg(c, "请选择要上传的文件")
		return
	}
	f, err := header.Open()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	defer f.Close()

	var url string
	if _, ok := common.GetTOSUploadConfig(); ok {
		url, _, err = common.UploadReaderToTOS(f, header.Filename, userId, "uploads")
	} else {
		var content []byte
		content, err = io.ReadAll(f)
		if err == nil {
			url, err = common.SaveUploadLocal(content, header.Filename, userId)
		}
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"url": url})
}
