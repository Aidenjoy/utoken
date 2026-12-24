package controller

import (
	"bytes"
	"encoding/json"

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
	for _, key := range []string{"id", "kind", "cycle", "name", "tag", "rank", "price_cents", "original_cents", "renew_cents", "paid_points", "bonus_points", "valid_years", "period_points", "concurrency", "storage_gb", "models"} {
		if fields[key] == nil || key != "renew_cents" && bytes.Equal(fields[key], []byte("null")) {
			return model.ErrPointInput
		}
	}
	for _, key := range []string{"price_yuan", "original_yuan", "renew_yuan", "off_sale", "description"} {
		if bytes.Equal(fields[key], []byte("null")) {
			return model.ErrPointInput
		}
	}
	return common.Unmarshal(raw, &p.CanvasProduct)
}

// CanvasShop 管理端由路由校验实时管理员权限，用户端只使用会话身份。无客户端确认收款入口。
func CanvasShop(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, uid := c.Request.Context(), c.GetInt("id")
		var store model.CanvasStore
		if action != "products" && action != "save_products" {
			store = service.CanvasEpayStore(ctx)
		}
		var result any
		var err error
		switch action {
		case "shop":
			result, err = store.ReadCanvasShopCatalog(ctx, uid)
		case "quote":
			in := model.CanvasSelection{Revision: -1}
			if !canvasDecode(c, &in) {
				return
			}
			result, err = store.QuoteCanvasPurchase(ctx, uid, in)
		case "create":
			in := model.CanvasCheckout{CanvasSelection: model.CanvasSelection{Revision: -1}}
			if !canvasDecode(c, &in) {
				return
			}
			if len(c.Request.Header.Values("Idempotency-Key")) != 1 {
				canvasError(c, model.ErrPointInput)
				return
			}
			result, err = store.CreateOrder(ctx, uid, c.GetHeader("Idempotency-Key"), in)
		case "order":
			result, err = store.ReadCanvasOrder(ctx, uid, c.Param("id"))
		case "cancel":
			if !canvasDecode(c, &struct{}{}) {
				return
			}
			result, err = store.CancelOrder(ctx, uid, c.Param("id"))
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
