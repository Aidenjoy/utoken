package service

import (
	"time"

	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
)

// ---------------------------------------------------------------------------
// FundingSource — 资金来源接口（钱包 or 订阅）
// ---------------------------------------------------------------------------

// FundingSource 抽象了预扣费的资金来源。
type FundingSource interface {
	// Source 返回资金来源标识："wallet" 或 "subscription"
	Source() string
	// PreConsume 从该资金来源预扣 amount 额度
	PreConsume(amount int) error
	// Settle 根据差额调整资金来源（正数补扣，负数退还）
	Settle(delta int) error
	// Refund 退还所有预扣费
	Refund() error
}

// ---------------------------------------------------------------------------
// WalletFunding — 钱包资金来源实现
// ---------------------------------------------------------------------------

type WalletFunding struct {
	userId   int
	consumed int // 实际预扣的用户额度
	// testConsumed / balanceConsumed 是已扣减净额在两个子池间的拆分（均为非负），
	// 供日志写入时直接落 funding_source + test_quota。
	testConsumed    int
	balanceConsumed int
}

func (w *WalletFunding) Source() string { return BillingSourceWallet }

// Split 返回已扣减净额在测试额度与余额两个子池间的拆分。
func (w *WalletFunding) Split() (test int, balance int) { return w.testConsumed, w.balanceConsumed }

func (w *WalletFunding) PreConsume(amount int) error {
	if amount <= 0 {
		return nil
	}
	split, err := model.ChargeUserWallet(w.userId, amount, false)
	if err != nil {
		return err
	}
	w.consumed += amount
	w.testConsumed += split.Test
	w.balanceConsumed += split.Balance
	return nil
}

func (w *WalletFunding) Settle(delta int) error {
	if delta == 0 {
		return nil
	}
	if delta > 0 {
		split, err := model.ChargeUserWallet(w.userId, delta, false)
		if err != nil {
			return err
		}
		w.consumed += delta
		w.testConsumed += split.Test
		w.balanceConsumed += split.Balance
		return nil
	}
	return w.refund(-delta)
}

// refund 按原扣减拆分对称回补：先回测试额度（不超过本请求已由测试额度承担的净额），
// 其余回余额池，绝不凭空创造测试额度。
func (w *WalletFunding) refund(amount int) error {
	if amount <= 0 {
		return nil
	}
	restoreTest := amount
	if restoreTest > w.testConsumed {
		restoreTest = w.testConsumed
	}
	if err := model.RefundUserWallet(w.userId, amount, restoreTest, false); err != nil {
		return err
	}
	w.consumed -= amount
	w.testConsumed -= restoreTest
	w.balanceConsumed -= amount - restoreTest
	if w.consumed < 0 {
		w.consumed = 0
	}
	if w.testConsumed < 0 {
		w.testConsumed = 0
	}
	if w.balanceConsumed < 0 {
		w.balanceConsumed = 0
	}
	return nil
}

func (w *WalletFunding) Refund() error {
	if w.consumed <= 0 {
		return nil
	}
	// RefundUserWallet 是 quota += N 的非幂等操作，不能重试，否则会多退额度。
	// 订阅的 RefundSubscriptionPreConsume 有 requestId 幂等保护所以可以重试。
	amount, restoreTest := w.consumed, w.testConsumed
	if err := model.RefundUserWallet(w.userId, amount, restoreTest, false); err != nil {
		return err
	}
	w.consumed = 0
	w.testConsumed = 0
	w.balanceConsumed = 0
	return nil
}

// ---------------------------------------------------------------------------
// SubscriptionFunding — 订阅资金来源实现
// ---------------------------------------------------------------------------

type SubscriptionFunding struct {
	requestId          string
	userId             int
	modelName          string
	amount             int64 // 预扣的订阅额度（subConsume）
	subscriptionId     int
	PointsRatio        float64
	GrossProfitPercent float64
	preConsumed        int64
	// 以下字段在 PreConsume 成功后填充，供 RelayInfo 同步使用
	AmountTotal     int64
	AmountUsedAfter int64
	PlanId          int
	PlanTitle       string
}

func (s *SubscriptionFunding) Source() string { return BillingSourceSubscription }

func (s *SubscriptionFunding) PreConsume(_ int) error {
	// amount 参数被忽略，使用内部 s.amount（已在构造时根据 preConsumedQuota 计算）
	res, err := model.PreConsumeUserSubscription(s.requestId, s.userId, s.modelName, 0, s.amount)
	if err != nil {
		return err
	}
	s.subscriptionId = res.UserSubscriptionId
	s.preConsumed = res.PreConsumed
	s.GrossProfitPercent = res.GrossProfitPercent
	s.PointsRatio = res.PointsRatio
	s.AmountTotal = res.AmountTotal
	s.AmountUsedAfter = res.AmountUsedAfter
	// 获取订阅计划信息
	if planInfo, err := model.GetSubscriptionPlanInfoByUserSubscriptionId(res.UserSubscriptionId); err == nil && planInfo != nil {
		s.PlanId = planInfo.PlanId
		s.PlanTitle = planInfo.PlanTitle
	}
	return nil
}

func (s *SubscriptionFunding) Settle(delta int) error {
	if delta == 0 {
		return nil
	}
	return model.PostConsumeUserSubscriptionDelta(s.subscriptionId, int64(delta))
}

func (s *SubscriptionFunding) Refund() error {
	if s.preConsumed <= 0 {
		return nil
	}
	return refundWithRetry(func() error {
		return model.RefundSubscriptionPreConsume(s.requestId)
	})
}

// refundWithRetry 尝试多次执行退款操作以提高成功率，只能用于基于事务的退款函数！！！！！！
// try to refund with retries, only for refund functions based on transactions!!!
func refundWithRetry(fn func() error) error {
	if fn == nil {
		return nil
	}
	const maxAttempts = 3
	var lastErr error
	for i := 0; i < maxAttempts; i++ {
		if err := fn(); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if i < maxAttempts-1 {
			time.Sleep(time.Duration(200*(i+1)) * time.Millisecond)
		}
	}
	return lastErr
}

// ---------------------------------------------------------------------------
// 日志资金来源打标
// ---------------------------------------------------------------------------

// RelayLogFunding 派生一次请求日志行的 funding_source 与 test_quota。
//
// 必须在 SettleBilling / PostConsumeQuota 之后调用：那时 relayInfo 上累计的
// WalletTestConsumed 才是本请求的最终拆分。
func RelayLogFunding(info *relaycommon.RelayInfo, quota int) (string, int) {
	if info == nil {
		return "", 0
	}
	return RelayLogFundingWithTest(info.BillingSource, quota, info.WalletTestConsumed)
}

// RelayLogFundingWithTest 按显式的测试额度承担额派生日志行的 funding_source 与 test_quota。
// 用于「本次日志只对应本请求的一部分扣款」的场景（如违规扣费、任务差额结算），
// 调用方必须自己算出该行对应的拆分增量，不能直接传累计值。
//
// 非钱包来源直接由 billingSource 映射（test_quota 恒 0）；钱包来源把 test 钳制到
// [0, quota] 后派生 balance / test_quota / mixed。金额为 0 的钱包行（缓存命中等）
// 不涉及任何池，按余额口径记账。
func RelayLogFundingWithTest(billingSource string, quota int, test int) (string, int) {
	switch billingSource {
	case BillingSourceSubscription:
		return model.FundingSourceSubscription, 0
	case BillingSourceOrganization:
		return model.FundingSourceOrganization, 0
	case BillingSourceCoupon:
		return model.FundingSourceCoupon, 0
	}
	if test < 0 {
		test = 0
	}
	if test > quota {
		test = quota
	}
	return model.DeriveWalletFundingSource(quota, test), test
}
