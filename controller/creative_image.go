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
// 受管渠道开启积分后使用同一套冻结、幂等和终态结算。个人凭证仍按原方式调用。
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
	// 步骤1。先按本人和提交时原文回查。计费开关、渠道或参考素材变化后仍可取回已支付的结果。
	key := c.GetHeader("Idempotency-Key")
	request := model.CompatRequest{UserID: userID, Kind: "image", Model: requestedModel, Path: c.Request.URL.Path}
	if key != "" && c.GetHeader("X-Operation") == "1" {
		if len(key) > 180 || strings.TrimSpace(key) != key || len(c.Request.Header.Values("Idempotency-Key")) != 1 ||
			c.ContentType() != "application/json" || http.NewCrossOriginProtection().Check(c.Request) != nil {
			creativeImageError(c, http.StatusBadRequest, "图片请求标识或来源无效")
			return
		}
		raw, err := common.Marshal(body)
		if err != nil {
			creativeImageError(c, http.StatusBadRequest, "图片请求无效")
			return
		}
		request.RequestHash = model.CompatDigest(fmt.Sprintf("workbench/%d/%s", userID, key))
		request.Digest = model.CompatDigest(request.Path + "\x00" + string(raw))
		if prior, found, err := model.LookupCompatRequest(c.Request.Context(), userID, 0, request.RequestHash); err != nil {
			creativeImageError(c, http.StatusServiceUnavailable, "暂时无法查询图片任务")
			return
		} else if found {
			if prior.Digest != request.Digest {
				protocolError(c, 409, "request_conflict", "同一幂等键的参数不同")
				return
			}
			sendProtocolResult(c, prior, false)
			return
		}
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
	// 步骤2。本站受管渠道启用积分计费后，先校验授权和请求标识，再冻结积分。
	if cfg.ServiceID == model.ChannelServiceID && model.CanvasBillingEnabled() {
		if c.GetInt64("compat_credential_id") > 0 && !c.GetBool("desktop_canvas_consent") {
			protocolError(c, 403, "points_consent_required", "画布积分计费已开启，请重新授权桌面应用")
			return
		}
		if request.RequestHash == "" {
			protocolError(c, 400, "invalid_key", "请刷新页面后重新提交图片任务")
			return
		}
		if request.Model == "" {
			request.Model = cfg.Model
		}
		request.Spec, _ = body["size"].(string)
		request.ServiceID, request.CredentialVersion = cfg.ServiceID, cfg.CredentialVersion
		p := service.ProtocolInput{Path: "/v1/images/generations", Name: request.Model, Kind: request.Kind, Spec: request.Spec,
			Body: resolvedBody, Fields: body, ContentType: "application/json"}
		request.MeterModel, request.MeterProject = cfg.Model, module
		request.Meter, err = p.CanvasMeter()
		if err == nil {
			prompt, _ := body["prompt"].(string)
			request.PromptTokens, err = service.CanvasInputTokens(request.Model, prompt)
		}
		if err != nil {
			canvasProtocolError(c, err)
			return
		}
		row, created, err := model.BeginCompatRequest(c.Request.Context(), request)
		if errors.Is(err, model.ErrPointConflict) {
			protocolError(c, 409, "request_conflict", "同一幂等键的参数不同")
			return
		}
		if err != nil {
			canvasProtocolError(c, err)
			return
		}
		if !created {
			sendProtocolResult(c, row, false)
			return
		}
		executeProtocol(c, row, p, cfg, nil, true)
		return
	}
	data, err := modelclient.PostBytes(ctx, cfg, "/v1/images/generations", resolvedBody, "")
	if err != nil {
		var upstream *modelclient.UpstreamError
		if errors.As(err, &upstream) {
			creativeImageError(c, upstream.StatusCode, upstream.Message)
			return
		}
		if cfg.ServiceID == model.ChannelServiceID {
			creativeImageError(c, http.StatusBadGateway, "图片请求状态未确认，请勿重复提交")
			return
		}
		creativeImageError(c, http.StatusBadGateway, err.Error())
		return
	}
	// 非计费的站点渠道也可能以 HTTP 200 返回业务错误，不能透传原文或当成图片归档。
	if cfg.ServiceID == model.ChannelServiceID {
		response, decodeErr := readModelResponseStatus(data, true)
		if decodeErr != nil {
			creativeImageError(c, http.StatusBadGateway, "图片响应无效，请先核对任务结果")
			return
		}
		if response.hasError() {
			detail := response.failure(data)
			common.SysLog(fmt.Sprintf("工作台图片生成失败 user=%d source_code=%s code=%s", userID, detail.SourceCode, detail.Code))
			c.JSON(http.StatusOK, gin.H{"error": detail})
			return
		}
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
	archiveWorkbenchResult(c, userID, module, task, cfg.Model, data)
	c.Data(http.StatusOK, "application/json; charset=utf-8", data)
}

// archiveWorkbenchResult 仅按确定的工作台任务号归档，重复读取命中原素材，归档失败不触发重生。
func archiveWorkbenchResult(c *gin.Context, userID int, module, task, modelName string, data []byte) {
	ids, archiveErr := director.ArchiveWorkbenchImages(userID, module, task, modelName, data)
	if archiveErr != nil {
		c.Header("X-Asset-Archive", "failed")
		if errors.Is(archiveErr, model.ErrCanvasStorageFull) || errors.Is(archiveErr, model.ErrCanvasStorageUnknown) {
			c.Header("X-Asset-Archive-Reason", "storage_limit")
		}
		common.SysError(fmt.Sprintf("workbench archive failed user=%d task=%s cause=%T", userID, task, archiveErr))
	} else if len(ids) > 0 {
		values := make([]string, len(ids))
		for i, id := range ids {
			values[i] = strconv.Itoa(id)
		}
		c.Header("X-Asset-Ids", strings.Join(values, ","))
	}
}

func creativeImageError(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{"error": gin.H{"message": message}})
}
