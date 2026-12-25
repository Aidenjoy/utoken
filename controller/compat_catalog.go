package controller

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func protocolError(c *gin.Context, status int, code, msg string) {
	kind := "invalid_request_error"
	if status >= 500 {
		kind = "upstream_error"
	}
	c.AbortWithStatusJSON(status, gin.H{"error": gin.H{"message": msg, "type": kind, "code": code}})
}

// compatCatalog 保持目录和实际调用使用相同的授权范围、分类和服务版本。
func compatCatalog(c *gin.Context) ([]model.CreativeAvailableModel, bool) {
	scope := middleware.CompatServiceID(c)
	if id := c.GetHeader("X-Model-Service-Id"); id != "" {
		if n, err := strconv.Atoi(id); err != nil || n <= 0 || strconv.Itoa(n) != id || scope != "" && scope != id {
			protocolError(c, 403, "service_forbidden", "无权使用此服务")
			return nil, false
		}
		scope = id
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	catalog, err := model.CompatCatalog(ctx, c.GetInt("id"), scope)
	if err != nil {
		protocolError(c, 503, "catalog_error", "模型目录暂不可用")
		return nil, false
	}
	available := false
	for _, s := range catalog.Services {
		available = available || s.Reachable
	}
	if len(catalog.Services) > 0 && !available {
		protocolError(c, 502, "catalog_unreachable", "模型服务不可用")
		return nil, false
	}
	out := make([]model.CreativeAvailableModel, 0, len(catalog.Models))
	for _, m := range catalog.Models {
		if middleware.CompatModelAllowed(c, m.Model) && middleware.CompatKindAllowed(c, m.Category) {
			out = append(out, m)
		}
	}
	return out, true
}

func CompatModels(c *gin.Context) {
	canvas := c.FullPath() == "/v1/modelsinfo/canvas"
	category := strings.ToLower(strings.TrimSpace(c.DefaultQuery("type", "all")))
	if canvas && category != "all" && category != "text" && category != "image" && category != "video" {
		protocolError(c, http.StatusBadRequest, "invalid_type", "type 仅支持 all、text、image、video")
		return
	}
	models, ok := compatCatalog(c)
	if !ok {
		return
	}
	// 标签只缩小已授权目录。不能用价表中的名称扩展上游能力或改变模型的协议类型。
	tag := strings.TrimSpace(c.Query("tag"))
	rates := make(map[string]model.CanvasRate)
	if canvas && model.CanvasMembershipReady() && slices.ContainsFunc(models, func(m model.CreativeAvailableModel) bool {
		return m.ServiceID == model.ChannelServiceID
	}) {
		price, err := model.ReadCanvasRates(c.Request.Context())
		if err != nil {
			protocolError(c, 503, "catalog_error", "画布价目暂不可用")
			return
		}
		for _, rate := range price.Items {
			rates[rate.Model] = rate
		}
	}
	data := []gin.H{}
	seen := map[string]bool{}
	anthropic := !canvas && c.GetHeader("X-Api-Key") != "" && c.GetHeader("Anthropic-Version") != ""
	gemini := !canvas && c.GetHeader("X-Goog-Api-Key") != ""
	for _, m := range models {
		if seen[m.Model] {
			continue
		}
		// compatCatalog 已校验令牌绑定型号、白名单与能力，画布只进一步按请求类型筛选。
		if canvas && category != "all" && category != m.Category {
			continue
		}
		rate, published := rates[m.Model]
		managed := canvas && m.ServiceID == model.ChannelServiceID && published
		if canvas && tag != "" && (!managed || !slices.Contains(rate.Tags, tag)) {
			continue
		}
		seen[m.Model] = true
		item := gin.H{"id": m.Model, "object": "model", "created": m.Metadata.Created, "owned_by": m.OwnedBy, "service_id": m.ServiceID}
		switch {
		case canvas:
			item["type"] = m.Category
			if managed {
				item["multiplier"], item["pricing_mode"] = rate.Multiplier, rate.Mode
				if len(rate.Tags) > 0 {
					item["tags"] = rate.Tags
				}
			}
			if m.Category == "text" {
				input := m.InputModalities
				if len(input) == 0 {
					input = m.Metadata.Input
				}
				if len(input) == 0 {
					input = []string{"text"}
				}
				item["input"], item["input_modalities"] = input, input
				if m.Metadata.ContextWindow > 0 && m.Metadata.ContextWindow <= 100000000 {
					item["context_window"] = m.Metadata.ContextWindow
				}
				if m.Metadata.MaxOutputTokens > 0 && m.Metadata.MaxOutputTokens <= 100000000 {
					item["max_output_tokens"] = m.Metadata.MaxOutputTokens
				}
			}
		case anthropic:
			item = gin.H{"type": "model", "id": m.Model, "display_name": m.Model, "created_at": time.Unix(m.Metadata.Created, 0).UTC().Format(time.RFC3339)}
		case gemini:
			item = gin.H{"name": m.Model, "displayName": m.Model}
		default:
			available := []string{}
			for _, endpoint := range m.Endpoints {
				switch endpoint {
				case "openai", "openai-response", "anthropic", "image-generation", "openai-video":
					available = append(available, endpoint)
				}
			}
			if len(available) == 0 {
				switch m.Category {
				case "image":
					available = append(available, "image-generation")
				case "video":
					available = append(available, "openai-video")
				case "text":
					available = append(available, "openai")
				}
			}
			item["supported_endpoint_types"] = available
		}
		data = append(data, item)
	}
	if anthropic {
		var first, last any = "", ""
		if len(data) > 0 {
			first = data[0]["id"]
			last = data[len(data)-1]["id"]
		}
		c.JSON(200, gin.H{"data": data, "first_id": first, "last_id": last, "has_more": false})
		return
	}
	if gemini {
		c.JSON(200, gin.H{"models": data, "nextPageToken": nil})
		return
	}
	c.JSON(200, gin.H{"success": true, "object": "list", "data": data})
}

// CompatPricing 单渠道仅提供模型目录。旧部署保留本地积分价目的响应格式。
func CompatPricing(c *gin.Context) {
	channel, err := model.ReadChannel(c.Request.Context())
	if err != nil {
		c.JSON(503, gin.H{"success": false, "message": "渠道配置暂不可用"})
		return
	}
	if channel.Managed() {
		c.Header("Cache-Control", "private, no-store")
		c.JSON(200, gin.H{"success": true, "data": []any{}, "vendors": []any{}, "group_ratio": gin.H{}, "usable_group": gin.H{}, "supported_endpoint": gin.H{}, "auto_groups": []string{}, "public_model_discounts": gin.H{}})
		return
	}
	offers, err := model.BillingOffers(c.Request.Context(), c.GetInt("id"))
	if err != nil {
		c.JSON(503, gin.H{"success": false, "message": "价格暂不可用"})
		return
	}
	data := []gin.H{}
	for _, p := range offers {
		data = append(data, gin.H{"model_name": p.Model, "model_price": p.Price, "quota_type": 1, "model_ratio": 0, "completion_ratio": 0, "enable_groups": []string{"default"}, "price_unit": "points", "billing_unit": p.Unit, "business": p.Business, "capability": p.Capability, "spec": p.Spec, "code": p.Code, "minimum": p.Minimum, "maximum": p.Maximum, "input_price": p.InputPrice, "revision": p.Revision, "canvas_mode": p.CanvasMode})
	}
	raw, _ := common.Marshal(data)
	c.Header("Cache-Control", "private, no-store")
	c.JSON(200, gin.H{"success": true, "data": data, "pricing_version": fmt.Sprintf("%.32s", model.CompatDigest(string(raw))), "vendors": []any{}, "group_ratio": gin.H{"default": 1}, "usable_group": gin.H{"default": "积分"}, "supported_endpoint": gin.H{}, "auto_groups": []string{}, "public_model_discounts": gin.H{}})
}
