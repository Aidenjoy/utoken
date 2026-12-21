package controller

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/director"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// CreativeImageGeneration 图片工作台（模特穿搭/爆款主图/爆款设计）生成入口。
// 按服务和图片目录解析真实型号，服务端选择图片专用密钥，不经过积分订单。
func CreativeImageGeneration(c *gin.Context) {
	userID := c.GetInt("id")
	module := c.Param("module")
	if module != "" && !model.WorkbenchModule(module) {
		creativeImageError(c, http.StatusBadRequest, "无效工作台")
		return
	}
	var body map[string]any
	if err := common.DecodeJson(c.Request.Body, &body); err != nil || body == nil {
		creativeImageError(c, http.StatusBadRequest, "请求体不是合法的 JSON")
		return
	}
	requestedModel := ""
	if raw, exists := body["model"]; exists {
		requested, ok := raw.(string)
		if !ok {
			creativeImageError(c, http.StatusBadRequest, "图片型号无效")
			return
		}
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
	var resolvedBody json.RawMessage
	if cfg.ServiceID == model.ChannelServiceID {
		// 只接收工作台约定的字段，禁止大小写别名、嵌套参数或回调覆盖站点选定的模型。
		for key, value := range body {
			switch key {
			case "model", "n", "image":
				continue
			case "prompt", "size", "quality", "response_format", "style", "output_format", "background":
				if _, ok := value.(string); ok {
					continue
				}
			case "watermark":
				if _, ok := value.(bool); ok {
					continue
				}
			}
			creativeImageError(c, http.StatusBadRequest, "不支持的图片请求参数")
			return
		}
		if input, ok := body["image"]; ok {
			refs, err := service.ResolveChannelImages(userID, input)
			if err != nil {
				creativeImageError(c, http.StatusBadRequest, "图片引用无效或素材不可用")
				return
			}
			if len(refs) == 1 {
				body["image"] = refs[0]
			} else {
				body["image"] = refs
			}
		}
		resolvedBody, err = common.Marshal(body)
	} else {
		resolvedBody, err = service.ResolveSourceAssetURLs(body, userID)
	}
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
	// 旧入口沿用客户端原有归档路径（包括独立库状态未加载时的兼容请求），服务端不可再保存一份或转存内联图片。
	if model.SharedCreativeDB() || module == "" {
		c.Data(http.StatusOK, "application/json; charset=utf-8", data)
		return
	}
	// 上游已生成结果时原样返回。归档失败显式告警，不能引导客户端重新调用模型。
	task := uuid.NewString()
	if key := c.GetHeader("Idempotency-Key"); key != "" {
		task = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d/%s/%s", serviceID, key, resolvedBody))))
	}
	ids, archiveErr := director.ArchiveWorkbenchImages(userID, module, task, cfg.Model, data)
	if archiveErr != nil {
		c.Header("X-Asset-Archive", "failed")
		common.SysError(fmt.Sprintf("workbench archive failed user=%d task=%s cause=%T", userID, task, archiveErr))
	} else if len(ids) > 0 {
		values := make([]string, len(ids))
		for i, id := range ids {
			values[i] = strconv.Itoa(id)
		}
		c.Header("X-Asset-Ids", strings.Join(values, ","))
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", data)
}

func creativeImageError(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{"error": gin.H{"message": message}})
}
