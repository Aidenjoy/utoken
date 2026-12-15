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
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// CreativeImageGeneration 图片工作台（模特穿搭/爆款主图/爆款设计）生成入口。
// 请求体与 OpenAI /v1/images/generations 兼容，直接转发到用户自己配置的模型服务，
// 平台不做任何价格计算、预扣或结算。
//
// 业务页面显式提交 serviceId 与 model：多个服务可能提供同名模型，
// 只凭模型名无法确定实际使用的 Base URL 与 API Key，因此调用凭证严格按
// 提交的 serviceId 解析，绝不跨服务匹配，也不做跨服务失败重试。
func CreativeImageGeneration(c *gin.Context) {
	userID := c.GetInt("id")
	var body map[string]any
	if err := common.DecodeJson(c.Request.Body, &body); err != nil {
		creativeImageError(c, http.StatusBadRequest, "请求体不是合法的 JSON")
		return
	}
	requestedModel := ""
	if requested, ok := body["model"].(string); ok {
		requestedModel = strings.TrimSpace(requested)
	}
	serviceID := 0
	if raw, ok := body["serviceId"]; ok {
		parsed, valid := raw.(float64)
		if !valid || parsed != float64(int(parsed)) || int(parsed) < 0 {
			creativeImageError(c, http.StatusBadRequest, "模型服务编号无效")
			return
		}
		serviceID = int(parsed)
	}
	cfg, err := model.ResolveCreativeModelForCall(userID, serviceID, requestedModel, "image")
	if err != nil {
		creativeImageError(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := model.AllowLegacy("workbench", cfg.Model); err != nil {
		creativeImageError(c, http.StatusForbidden, err.Error())
		return
	}
	// serviceId 只用于本平台解析凭证，不转发给上游，避免污染请求体。
	delete(body, "serviceId")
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
	resolvedBody, err := service.ResolveSourceAssetURLs(body, c.GetInt("id"))
	if err != nil {
		creativeImageError(c, http.StatusBadRequest, err.Error())
		return
	}
	data, err := modelclient.PostBytes(ctx, cfg, "/v1/images/generations", resolvedBody, "")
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
