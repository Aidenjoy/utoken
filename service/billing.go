package service

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

const (
	BillingSourceWallet       = "wallet"
	BillingSourceSubscription = "subscription"
	// BillingSourceOrganization 表示本次消费扣的是企业（组织）额度池，
	// 而非成员个人钱包或订阅。
	BillingSourceOrganization = "organization"
	// BillingSourceCoupon 表示本次消费扣的是管理员发放的代金券。
	BillingSourceCoupon = "coupon"
)

// PreConsumeBilling 根据用户计费偏好创建 BillingSession 并执行预扣费。
// 会话存储在 relayInfo.Billing 上，供后续 Settle / Refund 使用。
// 会话已存在时（任务重试换到另一个渠道）把预扣补到 preConsumedQuota，
// 和首次预扣一样必须由余额覆盖。
func PreConsumeBilling(c *gin.Context, preConsumedQuota int64, relayInfo *relaycommon.RelayInfo) *types.NewAPIError {
	if relayInfo != nil && relayInfo.QuotaClamp != nil {
		return types.NewErrorWithStatusCode(
			relayInfo.QuotaClamp,
			types.ErrorCodeModelPriceError,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}
	if preConsumedQuota < 0 {
		return types.NewErrorWithStatusCode(
			fmt.Errorf("pre-consume quota cannot be negative: %d", preConsumedQuota),
			types.ErrorCodeModelPriceError,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}
	if relayInfo != nil && relayInfo.Billing != nil {
		if err := relayInfo.Billing.ReserveBeforeSubmit(preConsumedQuota); err != nil {
			var apiErr *types.NewAPIError
			if errors.As(err, &apiErr) {
				return apiErr
			}
			return types.NewErrorWithStatusCode(err, types.ErrorCodeInsufficientUserQuota, http.StatusForbidden, types.ErrOptionWithSkipRetry())
		}
		return nil
	}
	session, apiErr := NewBillingSession(c, relayInfo, preConsumedQuota)
	if apiErr != nil {
		return apiErr
	}
	relayInfo.Billing = session
	return nil
}

// ---------------------------------------------------------------------------
// SettleBilling — 后结算辅助函数
// ---------------------------------------------------------------------------

// SettleBilling 执行计费结算。如果 RelayInfo 上有 BillingSession 则通过 session 结算，
// 否则回退到旧的 PostConsumeQuota 路径（兼容按次计费等场景）。
func SettleBilling(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, actualQuota int64) error {
	if relayInfo.Billing != nil {
		preConsumed := relayInfo.Billing.GetPreConsumedQuota()
		if relayInfo.BillingSource == BillingSourceSubscription && relayInfo.SubscriptionGrossProfitPercent > 0 {
			logger.LogInfo(ctx, fmt.Sprintf("subscription markup settlement subscription=%d gross_profit_percent=%.2f charged_quota=%d preconsumed=%d", relayInfo.SubscriptionId, relayInfo.SubscriptionGrossProfitPercent, actualQuota, preConsumed))
		}
		delta := actualQuota - preConsumed

		if delta > 0 {
			logger.LogInfo(ctx, common.LogText("charging the difference after pre-consume: %s (actual %s, pre-consumed %s)",
				logger.FormatQuota(delta),
				logger.FormatQuota(actualQuota),
				logger.FormatQuota(preConsumed),
			))
		} else if delta < 0 {
			logger.LogInfo(ctx, common.LogText("refunding the difference after pre-consume: %s (actual %s, pre-consumed %s)",
				logger.FormatQuota(-delta),
				logger.FormatQuota(actualQuota),
				logger.FormatQuota(preConsumed),
			))
		} else {
			logger.LogInfo(ctx, common.LogText("pre-consumed quota matches the actual quota, no adjustment: %s (per-request billing)",
				logger.FormatQuota(actualQuota),
			))
		}

		if err := relayInfo.Billing.Settle(actualQuota); err != nil {
			return err
		}

		// 发送额度通知（订阅计费使用订阅剩余额度）
		if actualQuota != 0 {
			switch relayInfo.BillingSource {
			case BillingSourceSubscription:
				checkAndSendSubscriptionQuotaNotify(relayInfo)
			case BillingSourceOrganization:
				// 企业计费不动成员个人钱包，因此跳过基于钱包余额的提醒；
				// 企业池阈值/日用量预警由 checkAndSendOrgQuotaNotify 负责。
				checkAndSendOrgQuotaNotify(relayInfo)
			case BillingSourceCoupon:
				// 券计费不动钱包，跳过钱包余额提醒，避免误报。
			default:
				checkAndSendQuotaNotify(relayInfo)
			}
		}
		return nil
	}

	// 回退：无 BillingSession 时使用旧路径
	quotaDelta := actualQuota - relayInfo.FinalPreConsumedQuota
	if quotaDelta != 0 {
		return PostConsumeQuota(relayInfo, quotaDelta, relayInfo.FinalPreConsumedQuota, true)
	}
	return nil
}

// ApplySubscriptionMarkup 将本次基础消耗换成订阅实际消耗，供日志、统计和结算共同使用。
// 钱包、企业、退款不经过加价；退款使用已经扣过的原额，禁止再次乘倍率。
func ApplySubscriptionMarkup(info *relaycommon.RelayInfo, quota int64) int64 {
	if info == nil || info.BillingSource != BillingSourceSubscription {
		return quota
	}
	info.SubscriptionQuotaBeforeMarkup = quota
	charged, clamp := common.SubscriptionQuotaWithMarkup(quota, info.SubscriptionGrossProfitPercent, info.SubscriptionPointsRatio)
	noteQuotaClamp(info, clamp)
	return charged
}
