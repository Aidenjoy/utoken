package service

import (
	"context"
	"strings"

	"github.com/QuantumNous/new-api/model"
)

// canvasEpay 复用桌面易支付配置与表单协议，订单和发放归属由画布快照决定。
type canvasEpay struct{ gateway *CompatEpay }

// CanvasEpayStore 在每次请求时重新读取有效配置。缺少合规确认或密钥时仍可查看商品和订单。
func CanvasEpayStore(ctx context.Context) model.CanvasStore {
	gateway := LoadCompatEpay(ctx)
	if gateway == nil {
		return model.CanvasStore{}
	}
	return model.CanvasStore{Channel: canvasEpay{gateway: gateway}}
}

// Merchant 返回当前验签使用的商户标识。
func (c canvasEpay) Merchant() string { return c.gateway.merchant }

// Methods 返回站点批准的付款方式，商品价格由画布报价决定。
func (c canvasEpay) Methods() []string { return c.gateway.Methods }

// PaymentForm 只生成一次性托管支付表单。商品名中的分隔符不能进入易支付的签名原文。
func (c canvasEpay) PaymentForm(order model.CanvasOrder) model.CanvasPaymentForm {
	name := strings.ReplaceAll(order.Quote.Offer.Name, "&", "＆")
	return model.CanvasPaymentForm{
		Message: "success", URL: c.gateway.address + "/submit.php",
		Data: c.gateway.paymentFields(model.CanvasEpayTradePrefix+order.OrderID, order.Method, name, order.Quote.PayableCents),
	}
}

// CloseOrder 现有协议不能确认远端关单，保留本地订单等候收款通知或到期。
func (canvasEpay) CloseOrder(context.Context, string) error { return model.ErrCanvasPayment }

// StopRenewal 托管收银台没有签约解约能力，不能返回虚假解约成功。
func (canvasEpay) StopRenewal(context.Context, string) error { return model.ErrCanvasPayment }
