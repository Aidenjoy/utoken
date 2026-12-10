package controller

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"github.com/gin-gonic/gin"
)

// ---------- 用户自备模型服务（BYOK） ----------
// 平台只保存加密后的 API Key，并且只用于调用用户自己的外部模型服务。
// 任何响应都不回传明文 Key，跨用户读取在模型层按 user_id 过滤。

type creativeModelServiceRequest struct {
	Name       string `json:"name"`
	BaseURL    string `json:"baseUrl"`
	APIKey     string `json:"apiKey"`
	TextModel  string `json:"textModel"`
	ImageModel string `json:"imageModel"`
	VideoModel string `json:"videoModel"`
	AudioModel string `json:"audioModel"`
}

func creativeModelServiceID(c *gin.Context) (int, error) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		return 0, errors.New("模型服务编号无效")
	}
	return id, nil
}

// CreativeListModelServices 返回当前用户的全部模型服务（Key 仅脱敏展示）
func CreativeListModelServices(c *gin.Context) {
	services, err := model.ListCreativeModelServices(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, services)
}

// CreativeCreateModelService 新增模型服务并加密保存首个凭证版本
func CreativeCreateModelService(c *gin.Context) {
	var req creativeModelServiceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	service := &model.CreativeModelService{
		Name: req.Name, BaseURL: req.BaseURL,
		TextModel: strings.TrimSpace(req.TextModel), ImageModel: strings.TrimSpace(req.ImageModel),
		VideoModel: strings.TrimSpace(req.VideoModel), AudioModel: strings.TrimSpace(req.AudioModel),
	}
	if err := model.CreateCreativeModelService(c.GetInt("id"), service, req.APIKey); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, service)
}

// CreativeUpdateModelService 修改模型服务；Base URL 或 Key 变化会生成新的凭证版本
func CreativeUpdateModelService(c *gin.Context) {
	serviceID, err := creativeModelServiceID(c)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var req struct {
		Name       string  `json:"name"`
		BaseURL    string  `json:"baseUrl"`
		APIKey     string  `json:"apiKey"`
		TextModel  *string `json:"textModel"`
		ImageModel *string `json:"imageModel"`
		VideoModel *string `json:"videoModel"`
		AudioModel *string `json:"audioModel"`
	}
	if err = c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	input := &model.CreativeModelServiceUpdate{
		Name: req.Name, BaseURL: req.BaseURL,
		TextModel: req.TextModel, ImageModel: req.ImageModel,
		VideoModel: req.VideoModel, AudioModel: req.AudioModel,
	}
	service, err := model.UpdateCreativeModelService(c.GetInt("id"), serviceID, input, req.APIKey)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, service)
}

// CreativeDeleteModelService 删除模型服务并吊销其全部凭证版本
func CreativeDeleteModelService(c *gin.Context) {
	serviceID, err := creativeModelServiceID(c)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if err = model.DeleteCreativeModelService(c.GetInt("id"), serviceID); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

// CreativeTestModelService 使用未保存或已保存的凭证测试连接并返回可用模型
func CreativeTestModelService(c *gin.Context) {
	var req struct {
		ServiceID int    `json:"serviceId"`
		BaseURL   string `json:"baseUrl"`
		APIKey    string `json:"apiKey"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	var cfg modelclient.Config
	var err error
	if strings.TrimSpace(req.APIKey) != "" || strings.TrimSpace(req.BaseURL) != "" {
		cfg, err = model.ProbeModelService(req.BaseURL, req.APIKey)
	} else {
		cfg, err = model.CreativeModelServiceConfig(c.GetInt("id"), req.ServiceID)
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	models, err := listExternalModels(cfg)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"models": models})
}

// CreativeListServiceModels 从用户配置的外部服务获取可用模型列表
func CreativeListServiceModels(c *gin.Context) {
	serviceID, err := creativeModelServiceID(c)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	cfg, err := model.CreativeModelServiceConfig(c.GetInt("id"), serviceID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	models, err := listExternalModels(cfg)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, models)
}

func listExternalModels(cfg modelclient.Config) ([]modelclient.Model, error) {
	ctx, cancel := context.WithTimeout(context.Background(), modelclient.Timeout())
	defer cancel()
	return modelclient.ListModels(ctx, cfg)
}
