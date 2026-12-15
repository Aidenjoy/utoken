package controller

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// maxModelInfoTokens 上下文窗口/最大输出的 sanity 上限：纯展示元数据，
// 但仍拒绝荒谬值，避免管理页误填（如把字节数当 token 数）污染对外接口。
const maxModelInfoTokens = 100_000_000

// 画布按任务标记区分 i2v、t2v 等视频模型和同系列的 t2i 图片模型。
var canvasVideoTaskPattern = regexp.MustCompile(`(?i)(^|[-_./])(t2v|i2v|s2v|r2v|v2v|kf2v)([-_./]|$)`)

// ListModelsInfo GET /v1/modelsinfo?type=all|text|image|video
// 基于 /v1/models 的可见范围，额外过滤仅针对本接口禁用的模型并返回模态分类；
// 上下文窗口与最大输出 token 数仅语言模型携带，且仅管理员配置过的模型才有。
func ListModelsInfo(c *gin.Context) {
	listModelsInfo(c, false)
}

// ListCanvasModelsInfo 显式 type=all 时汇总账号目录，其他查询沿用当前密钥的范围。
func ListCanvasModelsInfo(c *gin.Context) {
	listModelsInfo(c, true)
}

// listModelsInfo 按请求范围筛选模型，画布和通用目录共用原有的扁平响应结构。
func listModelsInfo(c *gin.Context, canvas bool) {
	rawType, explicitType := c.GetQuery("type")
	typeParam := "all"
	if explicitType {
		typeParam = strings.ToLower(strings.TrimSpace(rawType))
	}
	switch typeParam {
	case "all", model.ModelCategoryText, model.ModelCategoryImage, model.ModelCategoryVideo:
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": types.OpenAIError{
			Message: fmt.Sprintf("Invalid type '%s': must be one of all, text, image, video", typeParam),
			Type:    "invalid_request_error",
			Param:   "type",
			Code:    "invalid_type",
		}})
		return
	}

	// 步骤1：仅显式请求画布全量目录时，使用账号范围，避免视频 Key 的单模型白名单截断目录。
	keyType := c.GetString("token_key_type")
	canvasAll := canvas && explicitType && typeParam == "all" &&
		slices.Contains([]string{"", model.TokenKeyTypeLanguage, model.TokenKeyTypeImage, model.TokenKeyTypeVideo}, keyType)
	userModelNames, groups, err := listUserModelNames(c, canvasAll)
	if err != nil {
		if canvasAll {
			logger.LogError(c, fmt.Sprintf("canvas models: user_id=%d stage=groups error_type=%T", c.GetInt("id"), err))
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "get canvas models failed"})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "get user group failed",
		})
		return
	}

	// 步骤2：汇总时只展示本人已配置视频 Key 的型号。单类和缺省查询仍按当前密钥过滤。
	var keyCategory, boundVideoModel string
	var videoKeyModels map[string]bool
	if canvasAll {
		videoKeyModels, err = model.GetUserVideoKeyModels(c.GetInt("id"))
		if err != nil {
			logger.LogError(c, fmt.Sprintf("canvas models: user_id=%d stage=video_keys error_type=%T", c.GetInt("id"), err))
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "get video key models failed"})
			return
		}
	} else if canvas {
		switch keyType {
		case "": // 存量通用密钥保留原有分类范围。
		case model.TokenKeyTypeLanguage:
			keyCategory = model.ModelCategoryText
		case model.TokenKeyTypeImage:
			keyCategory = model.ModelCategoryImage
		case model.TokenKeyTypeVideo:
			keyCategory = model.ModelCategoryVideo
			boundVideoModel = c.GetString("token_video_model")
			if boundVideoModel == "" || !slices.Contains(userModelNames, boundVideoModel) {
				userModelNames = nil
			} else {
				userModelNames = []string{boundVideoModel}
			}
		default:
			userModelNames = nil
		}
	}

	infos, err := model.GetAllModelInfos()
	if err != nil {
		common.SysError("list models info: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "get model info failed",
		})
		return
	}
	infoMap := make(map[string]model.ModelInfo, len(infos))
	for _, info := range infos {
		infoMap[info.ModelName] = info
	}

	ownerByModel := map[string]string{}
	if len(groups.ownerGroups) > 0 {
		ownerByModel = getPreferredModelOwners(userModelNames, groups.ownerGroups)
	}

	// 步骤3：保留目录禁用规则、模型元数据和视频分类。
	var returnedVideoModels []string
	data := make([]dto.ModelsInfoItem, 0, len(userModelNames))
	for _, modelName := range userModelNames {
		// 仅在信息接口过滤，不修改共用模型清单和渠道路由状态。
		if info, ok := infoMap[modelName]; ok && info.Enabled != nil && !*info.Enabled {
			continue
		}
		base := buildOpenAIModel(modelName, ownerByModel)
		category := model.GetModelCategory(modelName)
		// 已绑定视频 Key 的自定义型号可能没有视频关键词或端点标记。
		if canvas && category != model.ModelCategoryVideo &&
			(videoKeyModels[modelName] || slices.Contains(base.SupportedEndpointTypes, constant.EndpointTypeOpenAIVideo) || canvasVideoTaskPattern.MatchString(modelName)) {
			category = model.ModelCategoryVideo
		}
		if canvasAll && category == model.ModelCategoryVideo && !videoKeyModels[modelName] {
			continue
		}
		if (typeParam != "all" && category != typeParam) || (keyCategory != "" && category != keyCategory) {
			continue
		}
		item := dto.ModelsInfoItem{
			Id:      base.Id,
			Object:  base.Object,
			Created: base.Created,
			OwnedBy: base.OwnedBy,
			Type:    category,
		}
		if category == model.ModelCategoryText {
			item.InputModalities = []string{model.ModelCategoryText}
			if info, ok := infoMap[modelName]; ok {
				item.ContextWindow = info.ContextWindow
				item.MaxOutputTokens = info.MaxOutputTokens
				if len(info.InputModalities) == 2 {
					item.InputModalities = info.InputModalities
				}
			}
		}
		item.Input = item.InputModalities
		data = append(data, item)
		if canvas && category == model.ModelCategoryVideo {
			returnedVideoModels = append(returnedVideoModels, modelName)
		}
	}
	if canvas {
		logger.LogInfo(c, fmt.Sprintf("canvas models: token_id=%d key_type=%q type=%s account_scope=%t bound_video_model=%q returned_video_models=%q count=%d",
			c.GetInt("token_id"), keyType, typeParam, canvasAll, boundVideoModel, returnedVideoModels, len(data)))
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"object":  "list",
		"data":    data,
	})
}

// GetModelInfoSettings 管理页数据源：平台全部语言模型名单 + 已配置值。
func GetModelInfoSettings(c *gin.Context) {
	infos, err := model.GetAllModelInfos()
	if err != nil {
		common.SysError("get model info settings: " + err.Error())
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "get model info failed",
		})
		return
	}
	languageModels := make([]string, 0)
	for _, pricing := range model.GetPricing() {
		if model.GetModelCategory(pricing.ModelName) == model.ModelCategoryText {
			languageModels = append(languageModels, pricing.ModelName)
		}
	}
	sort.Strings(languageModels)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"language_models": languageModels,
			"infos":           infos,
		},
	})
}

// UpdateModelInfoSettings 全量保存管理页提交的配置列表。
func UpdateModelInfoSettings(c *gin.Context) {
	var req struct {
		Infos []model.ModelInfo `json:"infos"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Invalid request: " + err.Error(),
		})
		return
	}
	seen := make(map[string]bool, len(req.Infos))
	disabledModels := make([]string, 0)
	for i := range req.Infos {
		info := &req.Infos[i]
		info.ModelName = strings.TrimSpace(info.ModelName)
		if info.ModelName == "" {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "model_name cannot be empty",
			})
			return
		}
		if seen[info.ModelName] {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": fmt.Sprintf("duplicate model_name: %s", info.ModelName),
			})
			return
		}
		seen[info.ModelName] = true
		if modalities := info.InputModalities; modalities != nil {
			if model.GetModelCategory(info.ModelName) != model.ModelCategoryText ||
				len(modalities) == 0 || len(modalities) > 2 ||
				modalities[0] != model.ModelCategoryText ||
				(len(modalities) == 2 && modalities[1] != model.ModelCategoryImage) {
				c.JSON(http.StatusBadRequest, gin.H{
					"success": false,
					"message": fmt.Sprintf("model %s: input_modalities must be [text] or [text, image] for language models", info.ModelName),
				})
				return
			}
		}
		if info.Enabled != nil && !*info.Enabled {
			disabledModels = append(disabledModels, info.ModelName)
		}
		if info.ContextWindow < 0 || info.ContextWindow > maxModelInfoTokens ||
			info.MaxOutputTokens < 0 || info.MaxOutputTokens > maxModelInfoTokens {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": fmt.Sprintf("model %s: token counts must be between 0 and %d", info.ModelName, maxModelInfoTokens),
			})
			return
		}
	}
	if err := model.SaveModelInfos(req.Infos); err != nil {
		common.SysError("save model info settings: " + err.Error())
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "save model info failed",
		})
		return
	}
	common.SysLog(fmt.Sprintf("model info settings saved: admin_id=%d, models=%d, modelsinfo_disabled=%v", c.GetInt("id"), len(req.Infos), disabledModels))
	c.JSON(http.StatusOK, gin.H{"success": true})
}
