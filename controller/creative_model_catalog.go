package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service/director"
	"github.com/gin-gonic/gin"
)

// CreativeListAvailableModels exposes only priced model names and capabilities.
func CreativeListAvailableModels(c *gin.Context) {
	result := make([]gin.H, 0)
	category := c.Query("category")
	for _, capability := range []string{"text", "image", "video", "audio"} {
		if category != "" && category != capability {
			continue
		}
		names, err := director.AvailableModels(c.GetInt("id"), capability)
		if err != nil {
			common.ApiErrorMsg(c, "模型目录暂不可用")
			return
		}
		for _, name := range names {
			result = append(result, gin.H{"model": name, "category": capability})
		}
	}
	common.ApiSuccess(c, result)
}
