package model

import (
	"fmt"

	"github.com/QuantumNous/new-api/common"
)

// 渠道优惠数据迁移（幂等，随 migrateDB 执行）：旧表数据保留不物理删除，
// 可映射的记录复制进 channel_discount_records（legacy_type/legacy_id 留痕）。
//
// 映射规则（文档化口径）：
//  1. 手工补录（upstream_graduation_records，trigger=retro 且渠道级）：
//     生效值（叠加调整链、跳过删除墓碑）直接映射——优惠窗口
//     [effective_at, credit_end_at] → 未优惠时间，credit_quota → 优惠金额。
//     effective_at 缺失回退记录创建时间；区间脏（end<start）时只保留金额。
//     注意口径反转：旧窗口内上游 0 成本，新窗口内按 100% 官方价计应收、
//     优惠金额按日志顺序抵扣实收；历史日志金额只在显式「重算」后修正。
//  2. 测试计划（upstream_trial_plans，渠道级 model_name=''）：
//     quota_limit（额度上限）→ 优惠金额；有效期 → 未优惠时间：
//     end_condition=expire 且 expire_at>0 取 [created_at, expire_at]，
//     否则已转正取 [created_at, graduated_at]，再否则无窗口（仅金额）。
//     旧已用额度（quota_used）不结转：重算按新口径从渠道第一条日志重放。
//  3. 按模型的补录/测试计划、转正事件（非 retro）、返利：不映射——
//     新表为渠道级口径，按模型记录无法等价映射；返利停用（映射会改变
//     余额 B）。全部保留在原表，经只读档案接口可查询。
//
// 幂等守卫：legacy_type+legacy_id 已存在即跳过。迁移只写新表，
// 不触碰渠道计数器、不触发重算（重算由管理端显式发起）。

func migrateChannelDiscountRecords() error {
	existing := make([]ChannelDiscountRecord, 0)
	if err := DB.Where("legacy_type <> ''").Find(&existing).Error; err != nil {
		return fmt.Errorf("load migrated channel discount records: %w", err)
	}
	migrated := make(map[string]bool, len(existing))
	for _, record := range existing {
		migrated[fmt.Sprintf("%s:%d", record.LegacyType, record.LegacyId)] = true
	}
	created := 0

	// 1) 渠道级手工补录：生效值直接映射（窗口 + 金额）。
	retros := make([]UpstreamGraduationRecord, 0)
	// trigger 是 MySQL 保留字：用 map 条件让 GORM 按方言加引号（三库兼容）。
	if err := DB.Where(map[string]interface{}{"trigger": UpstreamGraduationTriggerRetro, "model_name": ""}).Find(&retros).Error; err != nil {
		return fmt.Errorf("load retro graduations: %w", err)
	}
	if len(retros) > 0 {
		adjustments := make([]UpstreamAdjustmentRecord, 0)
		if err := DB.Where("target_type = ?", UpstreamAdjustTargetGraduation).Order("id asc").Find(&adjustments).Error; err != nil {
			return fmt.Errorf("load graduation adjustments: %w", err)
		}
		chains := make(map[int][]UpstreamAdjustmentRecord)
		for i := range adjustments {
			record := &adjustments[i]
			chains[record.TargetId] = append(chains[record.TargetId], *record)
		}
		for i := range retros {
			retro := &retros[i]
			if migrated[fmt.Sprintf("%s:%d", ChannelDiscountLegacyRetro, retro.Id)] {
				continue
			}
			effective := ResolveUpstreamGraduationEffective(retro, chains[retro.Id])
			if effective.Deleted {
				continue
			}
			startAt, endAt := effective.EffectiveAt, effective.CreditEndAt
			if startAt <= 0 {
				startAt = retro.CreatedAt
			}
			if endAt < startAt {
				startAt, endAt = 0, 0 // 脏区间：仅保留金额
			}
			amount := effective.CreditQuota
			if amount < 0 {
				amount = 0
			}
			if startAt == 0 && amount == 0 {
				continue
			}
			record := ChannelDiscountRecord{
				ChannelId:    retro.ChannelId,
				StartAt:      startAt,
				EndAt:        endAt,
				AmountQuota:  amount,
				Note:         fmt.Sprintf("迁移自手工补录记录 #%d", retro.Id),
				LegacyType:   ChannelDiscountLegacyRetro,
				LegacyId:     retro.Id,
				OperatorId:   retro.OperatorId,
				OperatorName: retro.OperatorName,
				CreatedAt:    retro.CreatedAt,
			}
			if err := DB.Create(&record).Error; err != nil {
				return fmt.Errorf("migrate retro graduation %d: %w", retro.Id, err)
			}
			migrated[fmt.Sprintf("%s:%d", ChannelDiscountLegacyRetro, retro.Id)] = true
			created++
		}
	}

	// 2) 渠道级测试计划：额度上限 → 优惠金额，有效期 → 未优惠时间。
	plans := make([]UpstreamTrialPlan, 0)
	if err := DB.Where("model_name = ''").Find(&plans).Error; err != nil {
		return fmt.Errorf("load channel trial plans: %w", err)
	}
	for i := range plans {
		plan := &plans[i]
		if migrated[fmt.Sprintf("%s:%d", ChannelDiscountLegacyTrial, plan.Id)] {
			continue
		}
		amount := plan.QuotaLimit
		if amount < 0 {
			amount = 0
		}
		startAt, endAt := plan.CreatedAt, int64(0)
		if plan.EndCondition == UpstreamTrialEndExpire && plan.ExpireAt > 0 {
			endAt = plan.ExpireAt
		} else if plan.GraduatedAt > 0 {
			endAt = plan.GraduatedAt
		}
		if endAt > 0 && endAt < startAt {
			startAt, endAt = 0, 0
		}
		if startAt == 0 && amount == 0 {
			continue
		}
		record := ChannelDiscountRecord{
			ChannelId:    plan.ChannelId,
			StartAt:      startAt,
			EndAt:        endAt,
			AmountQuota:  amount,
			Note:         fmt.Sprintf("迁移自测试计划 #%d（额度上限→优惠金额，旧已用额度不结转）", plan.Id),
			LegacyType:   ChannelDiscountLegacyTrial,
			LegacyId:     plan.Id,
			OperatorName: "系统迁移",
			CreatedAt:    plan.CreatedAt,
		}
		if err := DB.Create(&record).Error; err != nil {
			return fmt.Errorf("migrate trial plan %d: %w", plan.Id, err)
		}
		migrated[fmt.Sprintf("%s:%d", ChannelDiscountLegacyTrial, plan.Id)] = true
		created++
	}

	if created > 0 {
		common.SysLog(fmt.Sprintf("channel discount migration: %d legacy records mapped", created))
	}
	return nil
}
