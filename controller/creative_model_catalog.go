package controller

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"github.com/gin-gonic/gin"
)

// CreativeListAvailableModels 按当前用户和能力列出可选模型，不向浏览器分发渠道凭据。
func CreativeListAvailableModels(c *gin.Context) {
	category := modelclient.NormalizeCategory(c.Query("category"))
	if raw := strings.TrimSpace(c.Query("category")); raw != "" && category == "" {
		common.ApiErrorMsg(c, "模型能力类型无效，仅支持 text、image、video、audio")
		return
	}
	catalog, err := model.BuildCreativeModelCatalog(c.GetInt("id"), category)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, catalog)
}

// CreativeSetModelCategory 手动纠正某个模型的分类；category 传空串表示撤销纠正。
func CreativeSetModelCategory(c *gin.Context) {
	if err := model.RequirePersonalModels(c.Request.Context()); err != nil {
		common.ApiError(c, err)
		return
	}
	var req struct {
		ServiceID int    `json:"serviceId"`
		Model     string `json:"model"`
		Category  string `json:"category"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	raw := strings.TrimSpace(req.Category)
	if raw != "" && modelclient.NormalizeCategory(raw) == "" {
		common.ApiErrorMsg(c, "模型能力类型无效，仅支持 text、image、video、audio")
		return
	}
	if err := model.UpsertCreativeModelCategoryOverride(c.GetInt("id"), req.ServiceID, req.Model, raw); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

// creativeServiceUsage 汇总删除模型服务前需要提示的绑定与未完成任务。
func creativeServiceUsage(userID, serviceID int) (boundCapabilities []string, pendingTasks int, err error) {
	settings, err := model.GetDirectorModelSettings(userID)
	if err != nil {
		return nil, 0, err
	}
	// 始终返回空数组而非 null，前端可直接遍历；按固定顺序遍历，提示文案稳定。
	boundCapabilities = []string{}
	for _, item := range []struct {
		capability string
		serviceID  int
	}{
		{"text", settings.TextServiceID},
		{"image", settings.ImageServiceID},
		{"video", settings.VideoServiceID},
		{"audio", settings.AudioServiceID},
	} {
		if item.serviceID == serviceID {
			boundCapabilities = append(boundCapabilities, model.DirectorServiceLabel(item.capability))
		}
	}
	pendingTasks, err = model.CountPendingVideoGenerationsByService(userID, serviceID)
	if err != nil {
		return nil, 0, err
	}
	return boundCapabilities, pendingTasks, nil
}

// CreativeCheckModelServiceUsage 删除前预检：返回绑定与未完成任务，避免静默留下无效绑定。
func CreativeCheckModelServiceUsage(c *gin.Context) {
	serviceID, err := creativeModelServiceID(c)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if _, err = model.GetCreativeModelService(c.GetInt("id"), serviceID); err != nil {
		common.ApiError(c, err)
		return
	}
	bound, pending, err := creativeServiceUsage(c.GetInt("id"), serviceID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{
		"boundCapabilities": bound,
		"pendingTasks":      pending,
	})
}

// CreativeDeleteModelService 删除模型服务并吊销其全部凭证版本。
// force=false 时，存在能力绑定或未完成异步任务会拒绝删除并说明原因；
// force=true 时才继续，此时绑定会被清空、未完成任务将无法继续查询上游。
func CreativeDeleteModelService(c *gin.Context) {
	serviceID, err := creativeModelServiceID(c)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	userID := c.GetInt("id")
	if _, err = model.GetCreativeModelService(userID, serviceID); err != nil {
		common.ApiError(c, err)
		return
	}
	bound, pending, err := creativeServiceUsage(userID, serviceID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	force := strings.EqualFold(strings.TrimSpace(c.Query("force")), "true")
	if !force && (len(bound) > 0 || pending > 0) {
		message := "该模型服务仍被使用，无法直接删除："
		if len(bound) > 0 {
			message += "已绑定「" + strings.Join(bound, "、") + "」"
		}
		if pending > 0 {
			if len(bound) > 0 {
				message += "，"
			}
			message += "仍有 " + itoa(pending) + " 个未完成的视频任务"
		}
		message += "。删除后这些任务将无法继续查询上游结果，请确认后强制删除。"
		common.ApiErrorMsg(c, message)
		return
	}
	if err = model.DeleteCreativeModelService(userID, serviceID); err != nil {
		common.ApiError(c, err)
		return
	}
	// 清空指向该服务的能力绑定，避免留下指向已删除服务的无效绑定。
	if err = model.ClearDirectorModelServiceBinding(userID, serviceID); err != nil {
		common.SysError("clear director binding after service delete: " + err.Error())
	}
	common.ApiSuccess(c, nil)
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	var buf [20]byte
	index := len(buf)
	for value > 0 {
		index--
		buf[index] = byte('0' + value%10)
		value /= 10
	}
	if negative {
		index--
		buf[index] = '-'
	}
	return string(buf[index:])
}

// creativeTestModelServiceRequest 区分「探测未保存凭证」与「使用已保存凭证」。
type creativeTestModelServiceRequest struct {
	ServiceID int    `json:"serviceId"`
	BaseURL   string `json:"baseUrl"`
	APIKey    string `json:"apiKey"`
}

// CreativeTestModelService 使用未保存或已保存的凭证测试连接并返回可用模型。
// 修改 Base URL 后必须同时提供对应 API Key，避免把旧服务凭证发送到新地址。
func CreativeTestModelService(c *gin.Context) {
	var req creativeTestModelServiceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	userID := c.GetInt("id")
	baseURL := strings.TrimSpace(req.BaseURL)
	apiKey := strings.TrimSpace(req.APIKey)

	var cfg modelclient.Config
	var err error
	switch {
	case baseURL != "" && apiKey != "":
		cfg, err = model.ProbeModelService(baseURL, apiKey)
	case baseURL != "" && apiKey == "":
		// 地址变了却没给新 Key：不能把已保存的旧 Key 发到新地址。
		if req.ServiceID <= 0 {
			common.ApiErrorMsg(c, "新增模型服务必须填写 Base URL 和 API Key")
			return
		}
		saved, savedErr := model.GetCreativeModelService(userID, req.ServiceID)
		if savedErr != nil {
			common.ApiError(c, savedErr)
			return
		}
		normalized, normalizeErr := modelclient.NormalizeBaseURL(baseURL)
		if normalizeErr != nil {
			common.ApiError(c, normalizeErr)
			return
		}
		if normalized != saved.BaseURL {
			common.ApiErrorMsg(c, "修改了 Base URL，必须重新填写该地址对应的 API Key")
			return
		}
		cfg, err = model.CreativeModelServiceConfig(userID, req.ServiceID)
	case baseURL == "" && apiKey != "":
		if req.ServiceID <= 0 {
			common.ApiErrorMsg(c, "请先填写 Base URL")
			return
		}
		saved, savedErr := model.GetCreativeModelService(userID, req.ServiceID)
		if savedErr != nil {
			common.ApiError(c, savedErr)
			return
		}
		cfg, err = model.ProbeModelService(saved.BaseURL, apiKey)
	default:
		if req.ServiceID <= 0 {
			common.ApiErrorMsg(c, "请先填写 Base URL 和 API Key")
			return
		}
		cfg, err = model.CreativeModelServiceConfig(userID, req.ServiceID)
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
	// 连接成功但模型列表为空必须与连接失败明确区分。
	common.ApiSuccess(c, gin.H{"models": models, "empty": len(models) == 0})
}

// CreativeListServiceModels 从用户配置的外部服务获取可用模型列表。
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

// CreativeListServiceModelsWithCategory 返回单个服务的模型及其自动分类，
// 供视频工厂按能力筛选该服务下可用的模型。
func CreativeListServiceModelsWithCategory(c *gin.Context) {
	serviceID, err := creativeModelServiceID(c)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	userID := c.GetInt("id")
	cfg, err := model.CreativeModelServiceConfig(userID, serviceID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	models, err := listExternalModels(cfg)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	entries, err := model.CategorizeServiceModels(userID, serviceID, models)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"models": entries, "empty": len(entries) == 0})
}
