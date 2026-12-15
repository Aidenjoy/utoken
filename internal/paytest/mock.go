// Package paytest 只由测试程序导入。进程内模拟商户，不支持任何网络支付。
package paytest

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/internal/payment"
)

// Mock 独立维护模拟供应商的交易状态，测试主动查询和重复通知。
type Mock struct {
	mu     sync.Mutex
	secret []byte
	states map[int64]payment.Signed
}

// New 在测试中注入独立的签名材料。
func New(key []byte) *Mock {
	if !testing.Testing() || len(key) < 16 {
		panic("isolated payment test required")
	}
	return &Mock{secret: key, states: make(map[int64]payment.Signed)}
}

// Sign 模拟渠道对完整订单、金额、商户及事件的签名。
func (m *Mock) Sign(n payment.Notice) payment.Signed {
	raw, err := common.Marshal(n)
	if err != nil {
		panic(err)
	}
	mac := hmac.New(sha256.New, m.secret)
	mac.Write(raw)
	return payment.Signed{Notice: n, Signature: hex.EncodeToString(mac.Sum(nil))}
}

// Verify 同时检查商户归属和消息完整性。
func (m *Mock) Verify(s payment.Signed) bool {
	return s.Merchant == "test-merchant" && hmac.Equal([]byte(s.Signature), []byte(m.Sign(s.Notice).Signature))
}

// Result 允许测试控制成功、超时和失败的先后顺序。
func (m *Mock) Result(r payment.Request, status string) payment.Signed {
	m.mu.Lock()
	defer m.mu.Unlock()
	r.Trade = fmt.Sprintf("trade-%d", r.OrderID)
	signed := m.Sign(payment.Notice{Request: r, Merchant: "test-merchant", Status: status, Event: fmt.Sprintf("%s-%d", status, r.OrderID)})
	m.states[r.OrderID] = signed
	return signed
}

// Pay 返回已签名的模拟扣款通知。
func (m *Mock) Pay(_ context.Context, r payment.Request) (payment.Signed, error) {
	return m.Result(r, "paid"), nil
}

// Query 未知结果必须保持未决，不能据本地状态伪造成功。
func (m *Mock) Query(_ context.Context, r payment.Request) (payment.Signed, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.states[r.OrderID]
	if !ok {
		return s, fmt.Errorf("unknown test transaction")
	}
	return s, nil
}

// Refund 只确认与原交易匹配的模拟退款。
func (m *Mock) Refund(_ context.Context, r payment.Request) (payment.Signed, error) {
	if r.Trade != fmt.Sprintf("trade-%d", r.OrderID) {
		return payment.Signed{}, fmt.Errorf("unknown test payment")
	}
	return m.Result(r, "refunded"), nil
}
