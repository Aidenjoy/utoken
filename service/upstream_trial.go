package service

import (
	"errors"
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/shopspring/decimal"
)

// 渠道级测试期转正引擎：挂在 upstreamPaidSnapshot 热路径。渠道存在生效中的
// 渠道级测试计划（或覆盖当前时刻的渠道级优惠窗口）时，该渠道所有模型上游
// 成本按 0 计；用量按官方价金额累计到计划（测试期实付恒 0，按实付计永远
// 不会耗尽）。到期/额度触达即 CAS 转正留档。转正不再写入任何折扣：优惠期
// 结束后上游计费自然回落到用户在渠道上配置的进货折扣（缺失键不记录快照、
// 显式 0 维持 0 成本，均按既有规则）。边界请求本身按转正后的渠道配置计价。
// 转正只影响之后的请求，已落库的调用日志金额绝不回溯改写。
// 历史按模型创建的计划（折扣 map 显式 0 的模型）保留原模型范围累计与转正，
// 同样不再落地折扣。

// resolveChannelTrialGraduation 判定渠道级计划此刻是否已结束。仍在测试期：
// 累计官方价用量并返回 false（本请求维持 0 成本）；到期/额度触达：CAS 转正
// 留档并返回 true，边界请求回落到渠道配置折扣计价。读取失败保守返回 false
//（维持 0 成本），只记日志不阻断计费。
func resolveChannelTrialGraduation(channelId int, planId int, officialQuota decimal.Decimal) bool {
	plan, err := model.GetUpstreamTrialPlan(planId)
	if err != nil {
		common.SysError(fmt.Sprintf("读取测试计划失败: channel_id=%d plan_id=%d error=%v", channelId, planId, err))
		return false
	}
	if plan.Status != model.UpstreamTrialPlanActive {
		return true // 已被其他请求/节点转正
	}
	return advanceTrialPlan(plan, officialQuota)
}

// resolveTrialGraduation 兼容历史按模型计划：折扣 map 显式 0 的模型仍按
// 官方价累计用量、到期/额度自动转正（只留档，不写折扣）。新计划均为渠道级，
// 走 resolveChannelTrialGraduation。
func resolveTrialGraduation(channelId int, modelName string, officialQuota decimal.Decimal) {
	plan, err := model.GetActiveUpstreamTrialPlan(channelId, modelName)
	if err != nil {
		common.SysError(fmt.Sprintf("读取测试计划失败: channel_id=%d model=%s error=%v", channelId, modelName, err))
		return
	}
	if plan == nil {
		return
	}
	advanceTrialPlan(plan, officialQuota)
}

// advanceTrialPlan 累计官方价用量并判定结束条件，触达即 CAS 转正留档。
// 返回计划是否已不再 active（转正）。累计失败只记日志，按既有累计值判定。
func advanceTrialPlan(plan *model.UpstreamTrialPlan, officialQuota decimal.Decimal) bool {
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
			graduateTrialPlan(plan, model.UpstreamTrialEndExpire, used, 0, "system")
			return true
		}
	case model.UpstreamTrialEndQuota:
		if plan.QuotaLimit > 0 && used >= plan.QuotaLimit {
			graduateTrialPlan(plan, model.UpstreamTrialEndQuota, used, 0, "system")
			return true
		}
	}
	return false
}

// graduateTrialPlan CAS 认领转正：胜者写转正记录并广播渠道缓存；败者
//（并发触达）不重复写记录。转正不写任何折扣，优惠期结束后按渠道当前
// 配置的进货折扣计费。写记录失败只记 [UPSTREAM_TRIAL] 错误日志，计划状态
// 已 graduated，不会重复触发。
func graduateTrialPlan(plan *model.UpstreamTrialPlan, trigger string, quotaUsed int64, operatorId int, operatorName string) {
	now := time.Now().Unix()
	won, err := model.ClaimUpstreamTrialPlanGraduation(plan.Id, now)
	if err != nil {
		common.SysError(fmt.Sprintf("认领转正失败: plan_id=%d error=%v", plan.Id, err))
		return
	}
	if !won {
		return
	}
	record := &model.UpstreamGraduationRecord{
		ChannelId:      plan.ChannelId,
		ModelName:      plan.ModelName,
		PlanId:         plan.Id,
		Trigger:        trigger,
		QuotaUsed:      quotaUsed,
		DiscountBefore: 0,
		DiscountAfter:  0,
		OperatorId:     operatorId,
		OperatorName:   operatorName,
	}
	if err := model.CreateUpstreamGraduationRecord(record); err != nil {
		common.SysError(fmt.Sprintf("[UPSTREAM_TRIAL] 写转正记录失败: plan_id=%d error=%v", plan.Id, err))
	}
	model.InitChannelCache()
}

// GraduateTrialChannel 手动转正（渠道级）：把渠道全部生效中的计划（含历史
// 按模型计划）逐一 CAS 置为 graduated 并留档；不写任何折扣，转正后上游计费
// 回落到渠道配置的进货折扣。无生效计划拒绝。
func GraduateTrialChannel(channelId int, operatorId int, operatorName string) error {
	plans, err := model.ListUpstreamTrialPlans(channelId)
	if err != nil {
		return err
	}
	activeFound := false
	for i := range plans {
		plan := &plans[i]
		if plan.Status != model.UpstreamTrialPlanActive {
			continue
		}
		activeFound = true
		quotaUsed := plan.QuotaUsed
		if latest, err := model.GetUpstreamTrialPlan(plan.Id); err == nil {
			quotaUsed = latest.QuotaUsed
		}
		graduateTrialPlan(plan, model.UpstreamTrialEndManual, quotaUsed, operatorId, operatorName)
	}
	if !activeFound {
		return errors.New("该渠道没有生效中的测试计划")
	}
	return nil
}

// SweepChannelTrialExpiry 惰性清扫（GET 测试数据时调用）：到期计划即使没有
// 新请求也立即转正留档（渠道级与历史按模型计划同口径）。转正不再写折扣，
// 无自愈补写；失败只记日志，不阻断读取。
func SweepChannelTrialExpiry(channelId int) {
	plans, err := model.ListUpstreamTrialPlans(channelId)
	if err != nil || len(plans) == 0 {
		return
	}
	now := time.Now().Unix()
	for i := range plans {
		plan := &plans[i]
		if plan.Status == model.UpstreamTrialPlanActive &&
			plan.EndCondition == model.UpstreamTrialEndExpire &&
			plan.ExpireAt > 0 && now >= plan.ExpireAt {
			graduateTrialPlan(plan, model.UpstreamTrialEndExpire, plan.QuotaUsed, 0, "system")
		}
	}
}