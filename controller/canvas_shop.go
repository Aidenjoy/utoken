package controller

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// canvasProductEdit 仅用于整组替换。区分明确填 0 的赠分、权益与漏传字段，防止覆盖旧配置。
type canvasProductEdit struct{ model.CanvasProduct }

// UnmarshalJSON 校验产品卡编辑字段，只有续费价可显式为 null。
func (p *canvasProductEdit) UnmarshalJSON(raw []byte) error {
	var fields map[string]json.RawMessage
	if err := common.Unmarshal(raw, &fields); err != nil {
		return err
	}
	for _, key := range []string{"id", "kind", "cycle", "name", "tag", "rank", "price_cents", "original_cents", "renew_cents", "paid_points", "bonus_points", "period_points", "concurrency", "storage_gb", "models"} {
		if fields[key] == nil || key != "renew_cents" && bytes.Equal(fields[key], []byte("null")) {
			return model.ErrPointInput
		}
	}
	if fields["valid_years"] == nil && fields["valid_months"] == nil {
		return model.ErrPointInput
	}
	for _, key := range []string{"valid_months", "valid_years", "price_yuan", "original_yuan", "renew_yuan", "off_sale", "description"} {
		if bytes.Equal(fields[key], []byte("null")) {
			return model.ErrPointInput
		}
	}
	return common.Unmarshal(raw, &p.CanvasProduct)
}

// CanvasShop 仅从管理端路由取得代办身份，用户端请求体不能启用测试额度。
func CanvasShop(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, uid := c.Request.Context(), c.GetInt("id")
		actor := uid
		if target := c.Param("user"); target != "" {
			id, e := strconv.Atoi(target)
			if e != nil || id < 1 {
				canvasError(c, model.ErrPointInput)
				return
			}
			uid = id
			if action == "order" || action == "cancel" {
				kind, e := model.CanvasOrderForActor(ctx, actor, uid, c.Param("id"))
				if e != nil {
					canvasError(c, e)
					return
				}
				if !canPurchaseCanvas(c, kind) {
					return
				}
			}
		}
		var store model.CanvasStore
		if action != "products" && action != "save_products" {
			store = service.CanvasEpayStore(ctx)
			store.Admin = c.Param("user") != ""
		}
		var result any
		var err error
		switch action {
		case "shop":
			var catalog model.CanvasShopCatalog
			catalog, err = store.ReadCanvasShopCatalog(ctx, uid)
			if c.Param("user") != "" {
				catalog.AutoRenew = false
				catalog.Items = slices.DeleteFunc(catalog.Items, func(o model.CanvasOffer) bool {
					return o.Kind == "pack" && !c.GetBool("canvas.shop.write") || o.Kind == "plan" && !c.GetBool("canvas.members.write")
				})
			}
			result = catalog
		case "quote":
			in := model.CanvasSelection{Revision: -1}
			if !canvasDecode(c, &in) {
				return
			}
			if !canPurchaseCanvas(c, in.Kind) {
				return
			}
			result, err = store.QuoteCanvasPurchaseFor(ctx, actor, uid, in)
		case "create":
			in := model.CanvasCheckout{CanvasSelection: model.CanvasSelection{Revision: -1}, PayableCents: -1}
			if !canvasDecode(c, &in) {
				return
			}
			if !canPurchaseCanvas(c, in.Kind) {
				return
			}
			if len(c.Request.Header.Values("Idempotency-Key")) != 1 {
				canvasError(c, model.ErrPointInput)
				return
			}
			result, err = store.CreateOrderFor(ctx, actor, uid, c.GetHeader("Idempotency-Key"), in)
		case "order":
			result, err = store.ReadCanvasOrder(ctx, uid, c.Param("id"))
		case "cancel":
			if !canvasDecode(c, &struct{}{}) {
				return
			}
			result, err = store.CancelOrderFor(ctx, actor, uid, c.Param("id"))
		case "renew":
			var in model.CanvasCancelRenewal
			if !canvasDecode(c, &in) {
				return
			}
			result, err = store.CancelRenewal(ctx, uid, in)
		case "products":
			result, err = model.ReadCanvasProducts(ctx)
		case "save_products":
			var in struct {
				FormatVersion int                 `json:"format_version"`
				Revision      int64               `json:"revision"`
				Items         []canvasProductEdit `json:"items"`
			}
			if !canvasDecode(c, &in) {
				return
			}
			if in.Items == nil {
				canvasError(c, model.ErrPointInput)
				return
			}
			products := model.CanvasProducts{FormatVersion: in.FormatVersion, Revision: in.Revision, Items: make([]model.CanvasProduct, len(in.Items))}
			for i, item := range in.Items {
				products.Items[i] = item.CanvasProduct
			}
			result, err = model.SaveCanvasProducts(ctx, uid, products)
		default:
			err = model.ErrPointInput
		}
		if err != nil {
			canvasError(c, err)
			return
		}
		common.ApiSuccess(c, result)
	}
}

// CanvasShopRecords 读取指定用户的会员变更或超市购买明细，不提供修改积分的命令。
func CanvasShopRecords(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var filter model.CanvasShopFilter
		if c.ShouldBindQuery(&filter) != nil {
			canvasError(c, model.ErrPointInput)
			return
		}
		ctx := c.Request.Context()
		uid, _ := strconv.Atoi(c.Param("user"))
		var out any
		var err error
		switch action {
		case "members":
			out, err = model.CanvasMembers(ctx, filter)
		case "changes":
			out, err = model.CanvasMemberChanges(ctx, uid, filter)
		case "customers":
			out, err = model.CanvasCustomers(ctx, filter)
		case "purchases":
			out, err = model.CanvasPurchases(ctx, uid, filter)
		default:
			err = model.ErrPointInput
		}
		if err != nil {
			canvasError(c, err)
			return
		}
		common.ApiSuccess(c, out)
	}
}

// canPurchaseCanvas 管理员代购不能借超市权限处理会员订单，反向同理。
func canPurchaseCanvas(c *gin.Context, kind string) bool {
	if c.Param("user") == "" || kind == "plan" && c.GetBool("canvas.members.write") || kind == "pack" && c.GetBool("canvas.shop.write") {
		return true
	}
	canvasError(c, model.ErrCanvasForbidden)
	return false
}

// CanvasPurchaseHistory 仅接受分页参数。积分订阅按本人已到账批次查，购买记录按本人订单查。
func CanvasPurchaseHistory(pointsOnly bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		for key, values := range c.Request.URL.Query() {
			if len(values) != 1 || key != "page" && key != "page_size" {
				canvasError(c, model.ErrPointInput)
				return
			}
		}
		page, e1 := strconv.Atoi(c.DefaultQuery("page", "1"))
		size, e2 := strconv.Atoi(c.DefaultQuery("page_size", "20"))
		if e1 != nil || e2 != nil || page < 1 || size < 1 {
			canvasError(c, model.ErrPointInput)
			return
		}
		ctx, uid := c.Request.Context(), c.GetInt("id")
		filter := model.CanvasShopFilter{Page: page, PageSize: size}
		if pointsOnly {
			rows, err := model.CanvasPointPurchases(ctx, uid, filter)
			if err != nil {
				canvasError(c, err)
				return
			}
			common.ApiSuccess(c, rows)
			return
		}
		rows, err := model.CanvasOrderHistory(ctx, uid, filter)
		if err != nil {
			canvasError(c, err)
			return
		}
		common.ApiSuccess(c, rows)
	}
}
