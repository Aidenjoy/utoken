// Package payment 定义供应商交互边界。渠道返回的同步结果和异步通知必须同样验签。
package payment

import "context"

// Request 由服务端从订单生成，重复调用以订单号作为渠道幂等键。
type Request struct {
	OrderID         int64 `json:",string"`
	Amount          int64
	Currency, Trade string
}

// Notice 是渠道校验时必须覆盖的交易事实，退款沿用原支付交易号。
type Notice struct {
	Request
	Event, Merchant, Status string
}

// Signed 对应上游签名载荷，严禁将签名和密钥写入审计日志。
type Signed struct {
	Notice
	Signature string
}

// Channel 由受信适配器校验商户和完整报文，不能由客户端指定适配器或回调地址。
type Channel interface {
	Pay(context.Context, Request) (Signed, error)
	Query(context.Context, Request) (Signed, error)
	Refund(context.Context, Request) (Signed, error)
	Verify(Signed) bool
}
