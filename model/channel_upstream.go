package model

import (
	"database/sql"
	"fmt"
	"math"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"

	"gorm.io/gorm"
)

// 渠道上游测试期：上游赠送测试额度（quota 模式）或免费测试期（time 模式）。
// 只影响上游成本核算，用户侧扣费完全不变。累计消耗持久化在 channels 行的
// upstream_trial_cost / upstream_paid_cost 计数器上（日志有清理与聚合行数
// 上限，不能承担累计职责），对账以计数器为权威、账单中心展示为近似。

// 上游额度阶段。
const (
	UpstreamPhaseDisabled   = "disabled"
	UpstreamPhaseTrial      = "trial"
	UpstreamPhaseCommercial = "commercial"
)

// ChannelUpstreamRecharge 转商用后运营者录入的给上游的充值流水。
type ChannelUpstreamRecharge struct {
	Id          int    `json:"id" gorm:"primaryKey"`
	ChannelId   int    `json:"channel_id" gorm:"index"`
	UserId      int    `json:"user_id"`
	AmountQuota int64  `json:"amount_quota" gorm:"bigint"`
	Note        string `json:"note" gorm:"type:varchar(512)"`
	CreatedAt   int64  `json:"created_at" gorm:"bigint"`
}

// ChannelUpstreamReconciliation 对账（盘点）流水：录入上游真实余额与本地推算
// 余额对比，容差按近期消耗速率估算，超容差必须填写备注。
type ChannelUpstreamReconciliation struct {
	Id                   int    `json:"id" gorm:"primaryKey"`
	ChannelId            int    `json:"channel_id" gorm:"index"`
	UserId               int    `json:"user_id"`
	CreatedAt            int64  `json:"created_at" gorm:"bigint"`
	ActualBalanceQuota   int64  `json:"actual_balance_quota" gorm:"bigint"`
	ExpectedBalanceQuota int64  `json:"expected_balance_quota" gorm:"bigint"`
	DiffQuota            int64  `json:"diff_quota" gorm:"bigint"`
	ToleranceQuota       int64  `json:"tolerance_quota" gorm:"bigint"`
	Note                 string `json:"note" gorm:"type:varchar(512)"`
	Phase                string `json:"phase" gorm:"type:varchar(16)"`
}

// AccumulateChannelUpstreamCost 结算钩子：按渠道费率卡估算一次请求的上游成本，
// 依测试期配置计入持久计数器。估算口径与账单中心一致（美元/百万 tokens ×
// 上游真实 tokens，未配价模型跳过）；未启用测试期的渠道零开销直接返回。
// 失败只记日志不阻断结算（与 UpdateChannelUsedQuota 同口径）。
func AccumulateChannelUpstreamCost(channelId int, modelName string, promptTokens, completionTokens int) {
	if channelId <= 0 || (promptTokens == 0 && completionTokens == 0) {
		return
	}
	channel, err := CacheGetChannel(channelId)
	if err != nil || channel == nil {
		return
	}
	cfg := channel.GetOtherSettings().UpstreamTest
	if cfg.Mode != dto.UpstreamTestModeQuota && cfg.Mode != dto.UpstreamTestModeTime {
		return
	}
	prices, err := GetChannelUpstreamPricesRaw(channelId)
	if err != nil || len(prices) == 0 {
		return
	}
	price, ok := prices[modelName]
	if !ok {
		return
	}
	usd := float64(promptTokens)/1e6*price.Input + float64(completionTokens)/1e6*price.Output
	cost := int64(common.QuotaFromFloat(usd * common.QuotaPerUnit))
	if cost <= 0 {
		return
	}
	if err := accumulateChannelUpstreamCost(channelId, cfg, cost); err != nil {
		common.SysError(fmt.Sprintf("failed to accumulate channel upstream cost: channel_id=%d, cost=%d, error=%v", channelId, cost, err))
	}
}

func accumulateChannelUpstreamCost(channelId int, cfg dto.UpstreamTestSettings, cost int64) error {
	if cfg.Mode == dto.UpstreamTestModeTime {
		column := "upstream_paid_cost"
		if time.Now().Unix() < cfg.CommercialAt {
			column = "upstream_trial_cost"
		}
		return DB.Model(&Channel{}).Where("id = ?", channelId).
			Update(column, gorm.Expr(column+" + ?", cost)).Error
	}
	// 额度模式：短事务 + 行锁读当前已耗额度，边界请求精确拆分
	//（额度内部分记测试消耗，超出部分记正式消耗），扣完自动记录转正时刻。
	trialTotal := common.QuotaFromFloatInt64(cfg.TrialQuotaUSD * common.QuotaPerUnit)
	return DB.Transaction(func(tx *gorm.DB) error {
		var state struct {
			UpstreamTrialCost    int64 `gorm:"column:upstream_trial_cost"`
			UpstreamCommercialAt int64 `gorm:"column:upstream_commercial_at"`
		}
		if err := lockForUpdate(tx).Model(&Channel{}).Where("id = ?", channelId).
			Select("upstream_trial_cost", "upstream_commercial_at").Scan(&state).Error; err != nil {
			return err
		}
		remaining := trialTotal - state.UpstreamTrialCost
		if remaining < 0 {
			remaining = 0
		}
		trialPart := cost
		if trialPart > remaining {
			trialPart = remaining
		}
		paidPart := cost - trialPart
		updates := map[string]any{}
		if trialPart > 0 {
			updates["upstream_trial_cost"] = gorm.Expr("upstream_trial_cost + ?", trialPart)
		}
		if paidPart > 0 {
			updates["upstream_paid_cost"] = gorm.Expr("upstream_paid_cost + ?", paidPart)
		}
		// 恰好耗尽与超额都在本次请求转正；已转正不重复写（避免额度调大后时刻漂移）。
		if state.UpstreamCommercialAt == 0 && (paidPart > 0 || state.UpstreamTrialCost+trialPart >= trialTotal) {
			updates["upstream_commercial_at"] = time.Now().Unix()
		}
		if len(updates) == 0 {
			return nil
		}
		return tx.Model(&Channel{}).Where("id = ?", channelId).Updates(updates).Error
	})
}

// ChannelUpstreamBillingStatus 渠道上游额度状态（对账基准）。
type ChannelUpstreamBillingStatus struct {
	ChannelId            int     `json:"channel_id"`
	Mode                 string  `json:"mode"`
	TrialQuotaUSD        float64 `json:"trial_quota_usd"`
	TrialQuotaQuota      int64   `json:"trial_quota_quota"`
	CommercialAt         int64   `json:"commercial_at"`  // 时间模式配置的转商用时刻
	ConvertedAt          int64   `json:"converted_at"`   // 额度模式实际转正时刻（0=未转正）
	TrialCostQuota       int64   `json:"trial_cost_quota"`
	PaidCostQuota        int64   `json:"paid_cost_quota"`
	RechargeTotalQuota   int64   `json:"recharge_total_quota"`
	ExpectedBalanceQuota int64   `json:"expected_balance_quota"`
	Phase                string  `json:"phase"`
	PriceConfigured      bool    `json:"price_configured"`
}

// GetChannelUpstreamBillingStatus 汇总渠道测试期配置、累计消耗与推算余额。
// 推算余额 = 测试额度(仅额度模式) + Σ充值 − 测试消耗(仅额度模式) − 正式消耗；
// 时间模式测试期内上游免费，不扣减余额。
func GetChannelUpstreamBillingStatus(channelId int) (*ChannelUpstreamBillingStatus, error) {
	channel, err := GetChannelById(channelId, true)
	if err != nil {
		return nil, err
	}
	cfg := channel.GetOtherSettings().UpstreamTest
	prices, err := GetChannelUpstreamPricesRaw(channelId)
	if err != nil {
		return nil, err
	}
	rechargeTotal, err := SumChannelUpstreamRecharges(channelId)
	if err != nil {
		return nil, err
	}
	status := &ChannelUpstreamBillingStatus{
		ChannelId:          channelId,
		Mode:               cfg.Mode,
		TrialQuotaUSD:      cfg.TrialQuotaUSD,
		TrialQuotaQuota:    common.QuotaFromFloatInt64(cfg.TrialQuotaUSD * common.QuotaPerUnit),
		CommercialAt:       cfg.CommercialAt,
		ConvertedAt:        channel.UpstreamCommercialAt,
		TrialCostQuota:     channel.UpstreamTrialCost,
		PaidCostQuota:      channel.UpstreamPaidCost,
		RechargeTotalQuota: rechargeTotal,
		Phase:              UpstreamPhaseDisabled,
		PriceConfigured:    len(prices) > 0,
	}
	switch cfg.Mode {
	case dto.UpstreamTestModeQuota:
		status.Phase = UpstreamPhaseCommercial
		if channel.UpstreamTrialCost < status.TrialQuotaQuota {
			status.Phase = UpstreamPhaseTrial
		}
		status.ExpectedBalanceQuota = status.TrialQuotaQuota + rechargeTotal - channel.UpstreamTrialCost - channel.UpstreamPaidCost
	case dto.UpstreamTestModeTime:
		status.Phase = UpstreamPhaseCommercial
		if time.Now().Unix() < cfg.CommercialAt {
			status.Phase = UpstreamPhaseTrial
		}
		status.ExpectedBalanceQuota = rechargeTotal - channel.UpstreamPaidCost
	default:
		status.ExpectedBalanceQuota = rechargeTotal - channel.UpstreamTrialCost - channel.UpstreamPaidCost
	}
	return status, nil
}

func CreateChannelUpstreamRecharge(recharge *ChannelUpstreamRecharge) error {
	recharge.CreatedAt = time.Now().Unix()
	return DB.Create(recharge).Error
}

func ListChannelUpstreamRecharges(channelId int) ([]ChannelUpstreamRecharge, error) {
	var recharges []ChannelUpstreamRecharge
	err := DB.Where("channel_id = ?", channelId).Order("id desc").Limit(200).Find(&recharges).Error
	return recharges, err
}

func SumChannelUpstreamRecharges(channelId int) (int64, error) {
	var total sql.NullInt64
	err := DB.Model(&ChannelUpstreamRecharge{}).Where("channel_id = ?", channelId).
		Select("COALESCE(SUM(amount_quota), 0)").Scan(&total).Error
	if err != nil {
		return 0, err
	}
	return total.Int64, nil
}

func CreateChannelUpstreamReconciliation(reconciliation *ChannelUpstreamReconciliation) error {
	reconciliation.CreatedAt = time.Now().Unix()
	return DB.Create(reconciliation).Error
}

func ListChannelUpstreamReconciliations(channelId int) ([]ChannelUpstreamReconciliation, error) {
	var reconciliations []ChannelUpstreamReconciliation
	err := DB.Where("channel_id = ?", channelId).Order("id desc").Limit(200).Find(&reconciliations).Error
	return reconciliations, err
}

// EstimateRecentChannelUpstreamCost 估算渠道最近 windowSeconds 内的上游成本
//（quota 口径），供对账容差按消耗速率推算时间差损耗。复用 SQL 侧聚合桶，
// 单价在渠道×模型内恒定，桶级合计乘单价与逐行累加等价。
func EstimateRecentChannelUpstreamCost(channelId int, windowSeconds int64) (int64, error) {
	buckets, err := fetchChannelBillingBuckets(ChannelBillingFilter{
		ChannelIds: []int{channelId},
		Start:      time.Now().Unix() - windowSeconds,
	})
	if err != nil {
		return 0, err
	}
	prices, err := GetChannelUpstreamPricesRaw(channelId)
	if err != nil {
		return 0, err
	}
	var totalUSD float64
	for _, bucket := range buckets {
		price, ok := prices[bucket.ModelName]
		if !ok {
			continue
		}
		totalUSD += float64(bucket.PromptTokens)/1e6*price.Input + float64(bucket.CompletionTokens)/1e6*price.Output
	}
	return int64(common.QuotaFromFloat(totalUSD * common.QuotaPerUnit)), nil
}

// channelBillingTrialCutoffs 返回各渠道「测试期免费成本」的时间截点：
// 行 created_at 早于截点记测试期免费成本，否则记正式成本。
// 额度模式用实际转正时刻（未转正=全部测试期）；时间模式用配置时刻；
// 未启用=全部正式。展示按时间近似，精确拆分以计数器为准。
// channelIds 为空表示全部渠道（聚合前构造截点 CASE 时渠道筛选可能缺省）。
func channelBillingTrialCutoffs(channelIds []int) (map[int]int64, error) {
	tx := DB.Table("channels").Select("id, settings, upstream_commercial_at")
	if len(channelIds) > 0 {
		tx = tx.Where("id IN ?", channelIds)
	}
	var rows []struct {
		Id                   int           `gorm:"column:id"`
		Settings             sql.NullString `gorm:"column:settings"`
		UpstreamCommercialAt int64         `gorm:"column:upstream_commercial_at"`
	}
	if err := tx.Find(&rows).Error; err != nil {
		return nil, err
	}
	cutoffs := make(map[int]int64, len(rows))
	for _, row := range rows {
		var cfg dto.UpstreamTestSettings
		if row.Settings.Valid && row.Settings.String != "" {
			var other dto.ChannelOtherSettings
			if err := common.UnmarshalJsonStr(row.Settings.String, &other); err == nil {
				cfg = other.UpstreamTest
			}
		}
		switch cfg.Mode {
		case dto.UpstreamTestModeQuota:
			if row.UpstreamCommercialAt > 0 {
				cutoffs[row.Id] = row.UpstreamCommercialAt
			} else {
				cutoffs[row.Id] = math.MaxInt64
			}
		case dto.UpstreamTestModeTime:
			cutoffs[row.Id] = cfg.CommercialAt
		default:
			cutoffs[row.Id] = 0
		}
	}
	return cutoffs, nil
}