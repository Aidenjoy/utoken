package service

import (
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
)

// ---------------------------------------------------------------------------
// CouponFunding — 优惠券资金来源实现
// ---------------------------------------------------------------------------

// CouponFunding 用管理员发放的代金券抵扣本次消耗。
// 整笔判定在 model.PreConsumeCoupon 内完成：单张券剩余余额不足时返回
// model.ErrCouponNotApplicable，由 newBillingSession 无感回退到订阅/钱包。
type CouponFunding struct {
	requestId   string
	userId      int
	modelName   string
	relayInfo   *relaycommon.RelayInfo
	couponId    int
	preConsumed int64
}

func (c *CouponFunding) Source() string { return BillingSourceCoupon }

func (c *CouponFunding) PreConsume(amount int) error {
	if amount <= 0 {
		return nil
	}
	res, err := model.PreConsumeCoupon(c.requestId, c.userId, c.modelName, int64(amount))
	if err != nil {
		return err
	}
	c.couponId = res.CouponId
	c.preConsumed = res.PreConsumed
	return nil
}

func (c *CouponFunding) Settle(delta int) error {
	if delta == 0 {
		return nil
	}
	clamp, err := model.SettleCouponDelta(c.couponId, c.requestId, int64(delta))
	noteQuotaClamp(c.relayInfo, clamp)
	return err
}

func (c *CouponFunding) Refund() error {
	if c.preConsumed <= 0 {
		return nil
	}
	return refundWithRetry(func() error {
		return model.RefundCouponPreConsume(c.requestId)
	})
}