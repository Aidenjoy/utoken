package controller

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"github.com/gin-gonic/gin"
)

// CreativeImageGeneration 图片工作台（模特穿搭/爆款主图/爆款设计）生成入口。
// 请求体与 OpenAI /v1/images/generations 兼容，直接转发到用户自己配置的模型服务，
// 平台不做任何价格计算、预扣或结算。
func CreativeImageGeneration(c *gin.Context) {
	userID := c.GetInt("id")
	var body map[string]any
	if err := common.DecodeJson(c.Request.Body, &body); err != nil {
		creativeImageError(c, http.StatusBadRequest, "请求体不是合法的 JSON")
		return
	}
	cfg, err := model.ResolveCreativeModel(userID, "image")
	if err != nil {
		creativeImageError(c, http.StatusBadRequest, err.Error())
		return
	}
	// 业务页面可指定具体模型；未指定时使用绑定的图片模型
	if requested, ok := body["model"].(string); ok && strings.TrimSpace(requested) != "" {
		cfg.Model = strings.TrimSpace(requested)
	}
	body["model"] = cfg.Model
	if raw, ok := body["n"]; ok {
		count, valid := raw.(float64)
		if !valid || count != float64(int(count)) || int(count) < 1 || int(count) > dto.MaxImageN {
			creativeImageError(c, http.StatusBadRequest, "图片数量必须是 1 到 "+strconv.Itoa(dto.MaxImageN)+" 之间的整数")
			return
		}
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), modelclient.Timeout())
	defer cancel()
	data, err := modelclient.PostBytes(ctx, cfg, "/v1/images/generations", body, "")
	if err != nil {
		var upstream *modelclient.UpstreamError
		if errors.As(err, &upstream) {
			creativeImageError(c, upstream.StatusCode, upstream.Message)
			return
		}
		creativeImageError(c, http.StatusBadGateway, err.Error())
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", data)
}

func creativeImageError(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{"error": gin.H{"message": message}})
}
