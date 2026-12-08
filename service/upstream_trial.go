package service

import (
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/shopspring/decimal"
)

// 测试渠道转正引擎：挂在 upstreamPaidSnapshot 热路径，仅当折扣=0（测试中）
// 且官方价为正时才查计划。累计用量按官方价金额计（测试期实付恒 0，按实付
// 计永远不会耗尽）；到期/额度触达即 CAS 转正，胜者写转正记录并把渠道折扣
// map 的该模型改为预填值（默认 1.0），随后广播渠道缓存。边界请求本身按
// 转正后的折扣计费（先转正后计价，口径简单且并发安全）。
// 转正只影响之后的请求，已落库的调用日志金额绝不回溯改写。

// resolveTrialGraduation 返回该模型此刻生效的折扣：仍在测试期返回 0，
// 触达结束条件则转正并返回预填折扣。任何读取失败都保守返回 0（维持测试期），
// 只记日志不阻断计费。
func resolveTrialGraduation(channelId int, modelName string, officialQuota decimal.Decimal) float64 {
	plan, err := model.GetActiveUpstreamTrialPlan(channelId, modelName)
	if err != nil {
		common.SysError(fmt.Sprintf("读取测试计划失败: channel_id=%d model=%s error=%v", channelId, modelName, err))
		return 0
	}
	if plan == nil {
		return 0
	}
	official, _ := common.QuotaFromDecimalChecked(officialQuota)
	used, err := model.AddUpstreamTrialPlanUsage(plan.Id, int64(official))
	if err != nil {
		common.SysError(fmt.Sprintf("累计测试用量失败: plan_id=%d error=%v", plan.Id, err))
		used = plan.QuotaUsed
	}
	now := time.Now().Unix()
	switch plan.EndCondition {
	case model.UpstreamTrialEndExpire:
		if plan.ExpireAt > 0 && now >= plan.ExpireAt {
			return graduateTrialPlan(plan, model.UpstreamTrialEndExpire, used, 0, "system")
		}
	case model.UpstreamTrialEndQuota:
		if plan.QuotaLimit > 0 && used >= plan.QuotaLimit {
			return graduateTrialPlan(plan, model.UpstreamTrialEndQuota, used, 0, "system")
		}
	}
	return 0
}

// graduateTrialPlan CAS 认领转正：胜者写转正记录 + 落地折扣 + 广播缓存；
// 败者（并发触达）直接读库取已落地的折扣，不重复写记录。
// 落地失败时计划已 graduated 而折扣仍为 0，记 [UPSTREAM_TRIAL] 错误日志，
// GET 测试数据的清扫会自愈补写。
func graduateTrialPlan(plan *model.UpstreamTrialPlan, trigger string, quotaUsed int64, operatorId int, operatorName string) float64 {
	now := time.Now().Unix()
	won, err := model.ClaimUpstreamTrialPlanGraduation(plan.Id, now)
	if err != nil {
		common.SysError(fmt.Sprintf("认领转正失败: plan_id=%d error=%v", plan.Id, err))
		return 0
	}
	if !won {
		discounts, err := model.GetChannelUpstreamDiscountsRaw(plan.ChannelId)
		if err == nil {
			if ratio, ok := discounts[plan.ModelName]; ok {
				return ratio
			}
		}
		return plan.GraduateDiscount
	}
	record := &model.UpstreamGraduationRecord{
		ChannelId:      plan.ChannelId,
		ModelName:      plan.ModelName,
		PlanId:         plan.Id,
		Trigger:        trigger,
		QuotaUsed:      quotaUsed,
		DiscountBefore: 0,
		DiscountAfter:  plan.GraduateDiscount,
		OperatorId:     operatorId,
		OperatorName:   operatorName,
	}
	if err := model.CreateUpstreamGraduationRecord(record); err != nil {
		common.SysError(fmt.Sprintf("[UPSTREAM_TRIAL] 写转正记录失败: plan_id=%d error=%v", plan.Id, err))
	}
	if err := model.UpdateChannelUpstreamDiscountEntry(plan.ChannelId, plan.ModelName, plan.GraduateDiscount); err != nil {
		common.SysError(fmt.Sprintf("[UPSTREAM_TRIAL] 转正落地折扣失败（清扫将自愈）: plan_id=%d error=%v", plan.Id, err))
		return plan.GraduateDiscount
	}
	model.InitChannelCache()
	return plan.GraduateDiscount
}

// GraduateTrialModel 手动转正：仅对当前折扣显式为 0（测试中）的模型有效。
// 有 active 计划则一并 CAS 置为 graduated（阻止自动触发再写记录）；
// 无计划也允许手动转正（记录 plan_id=0）。折扣落地值以操作人输入为准，
// 可覆盖计划预填值。
func GraduateTrialModel(channelId int, modelName string, discount float64, operatorId int, operatorName string) error {
	discounts, err := model.GetChannelUpstreamDiscountsRaw(channelId)
	if err != nil {
		return err
	}
	ratio, ok := discounts[modelName]
	if !ok {
		return fmt.Errorf("模型 %s 未配置进货折扣", modelName)
	}
	if ratio != 0 {
		return fmt.Errorf("模型 %s 不在测试期（折扣非 0），无需转正", modelName)
	}
	quotaUsed := int64(0)
	planId := 0
	plan, err := model.GetActiveUpstreamTrialPlan(channelId, modelName)
	if err != nil {
		return err
	}
	if plan != nil {
		planId = plan.Id
		if latest, err := model.GetUpstreamTrialPlan(plan.Id); err == nil {
			quotaUsed = latest.QuotaUsed
		}
		if _, err := model.ClaimUpstreamTrialPlanGraduation(plan.Id, time.Now().Unix()); err != nil {
			return err
		}
	}
	record := &model.UpstreamGraduationRecord{
		ChannelId:      channelId,
		ModelName:      modelName,
		PlanId:         planId,
		Trigger:        model.UpstreamTrialEndManual,
		QuotaUsed:      quotaUsed,
		DiscountBefore: 0,
		DiscountAfter:  discount,
		OperatorId:     operatorId,
		OperatorName:   operatorName,
	}
	if err := model.CreateUpstreamGraduationRecord(record); err != nil {
		return err
	}
	if err := model.UpdateChannelUpstreamDiscountEntry(channelId, modelName, discount); err != nil {
		return err
	}
	model.InitChannelCache()
	return nil
}

// SweepChannelTrialExpiry 惰性清扫（GET 测试数据时调用）：
//  1. 到期计划即使没有新请求也立即转正留档；
//  2. 自愈：已 graduated 但折扣落地失败的计划补写折扣。
//
// 失败只记日志，不阻断读取。
func SweepChannelTrialExpiry(channelId int) {
	plans, err := model.ListUpstreamTrialPlans(channelId)
	if err != nil || len(plans) == 0 {
		return
	}
	now := time.Now().Unix()
	discounts, err := model.GetChannelUpstreamDiscountsRaw(channelId)
	if err != nil {
		return
	}
	healed := false
	for i := range plans {
		plan := &plans[i]
		if plan.Status == model.UpstreamTrialPlanActive &&
			plan.EndCondition == model.UpstreamTrialEndExpire &&
			plan.ExpireAt > 0 && now >= plan.ExpireAt {
			graduateTrialPlan(plan, model.UpstreamTrialEndExpire, plan.QuotaUsed, 0, "system")
			healed = true
			continue
		}
		if plan.Status == model.UpstreamTrialPlanGraduated {
			if ratio, ok := discounts[plan.ModelName]; ok && ratio == 0 {
				if err := model.UpdateChannelUpstreamDiscountEntry(channelId, plan.ModelName, plan.GraduateDiscount); err != nil {
					common.SysError(fmt.Sprintf("[UPSTREAM_TRIAL] 自愈补写折扣失败: plan_id=%d error=%v", plan.Id, err))
					continue
				}
				healed = true
			}
		}
	}
	if healed {
		model.InitChannelCache()
	}
}
