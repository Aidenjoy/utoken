package model

import (
	"fmt"

	"github.com/QuantumNous/new-api/common"
)

// 渠道优惠数据迁移 v2（幂等，随 migrateDB 执行）：旧表数据保留不物理删除，
// 旧记录全部拆成两种互斥的逐条记录写入 channel_discount_records
// （legacy_type/legacy_id 留痕，一条旧记录可拆出多条新记录）：
//
//  1. 手工补录（upstream_graduation_records，trigger=retro 且渠道级）：
//     生效值（叠加调整链、跳过删除墓碑）拆分——优惠窗口
//     [effective_at, credit_end_at] → 一条未优惠时间记录（retro_window），
//     credit_quota → 一条金额记录（retro_amount，带符号保留）。
//     effective_at 缺失回退记录创建时间；区间脏（end<start）时窗口不映射
//     并写迁移日志。注意口径反转：旧窗口内上游 0 成本，新窗口内按 100%
//     官方价计应收、金额按日志顺序抵扣实收；历史日志只在显式「重算」后修正。
//  2. 测试计划（upstream_trial_plans，渠道级 model_name=''）：
//     有效期 → 一条未优惠时间记录（trial_window）：end_condition=expire
//     且 expire_at>0 取 [created_at, expire_at]，否则已转正取
//     [created_at, graduated_at]，再否则无窗口；quota_limit（额度上限）
//     → 一条金额记录（trial_amount）。旧已用额度（quota_used）不结转。
//  3. 上游优惠返利（upstream_adjustment_records，target_type=rebate 且
//     target_id=0，生效值取链上最新 NewValue）：amount_quota → 一条金额
//     记录（rebate_amount）；返利的旧窗口不参与新口径。
//  4. v1 合并记录兼容：早期迁移/手工创建的「窗口+金额」合并记录（含
//     legacy_type=retro/trial 的 v1 产物）追加删除墓碑后拆成两条互斥记录，
//     生效值取拆分时刻的链上最新值，档案与变更痕迹保留。
//  5. 按模型的补录/测试计划、非 retro 转正事件无法等价映射为渠道级口径，
//     删除墓碑不迁移；全部保留在原表，跳过原因写迁移日志，不在 UI 单列。
//
// 幂等守卫：legacy_type+legacy_id（含 v1 旧标记与 v2 部分标记）已存在即
// 跳过；合并记录拆分后 original 已墓碑、新记录互斥，不会重复拆分。
// 迁移只写新表与拆分墓碑，不触碰渠道计数器、不触发重算。

func migrateChannelDiscountRecords() error {
	existing := make([]ChannelDiscountRecord, 0)
	if err := DB.Order("id asc").Find(&existing).Error; err != nil {
		return fmt.Errorf("load channel discount records: %w", err)
	}
	migrated := make(map[string]bool, len(existing))
	for _, record := range existing {
		if record.LegacyType != "" {
			migrated[fmt.Sprintf("%s:%d", record.LegacyType, record.LegacyId)] = true
		}
	}
	created, split, skipped := 0, 0, 0

	// 0) v1 合并记录拆分：窗口+金额同存一条的记录追加墓碑后拆成两条。
	adjustments := make([]UpstreamAdjustmentRecord, 0)
	if err := DB.Where("target_type = ?", UpstreamAdjustTargetChannelDiscount).Order("id asc").Find(&adjustments).Error; err != nil {
		return fmt.Errorf("load channel discount adjustments: %w", err)
	}
	chains := make(map[int][]UpstreamAdjustmentRecord)
	for i := range adjustments {
		record := &adjustments[i]
		chains[record.TargetId] = append(chains[record.TargetId], *record)
	}
	for i := range existing {
		record := &existing[i]
		effective := ResolveChannelDiscountEffective(record, chains[record.Id])
		if effective.Deleted {
			continue
		}
		hasWindow := effective.StartAt > 0 && effective.EndAt >= effective.StartAt
		hasAmount := effective.AmountQuota != 0
		if !hasAmount || (effective.StartAt == 0 && effective.EndAt == 0) {
			continue // 已互斥（或纯脏窗口，保留原样由展示/汇总兜底）
		}
		if err := tombstoneChannelDiscountForSplit(record, effective); err != nil {
			return fmt.Errorf("tombstone combined channel discount %d: %w", record.Id, err)
		}
		windowLegacy, amountLegacy := "", ""
		switch record.LegacyType {
		case ChannelDiscountLegacyRetro:
			windowLegacy, amountLegacy = ChannelDiscountLegacyRetroWindow, ChannelDiscountLegacyRetroAmount
		case ChannelDiscountLegacyTrial:
			windowLegacy, amountLegacy = ChannelDiscountLegacyTrialWindow, ChannelDiscountLegacyTrialAmount
		}
		if hasWindow {
			part := ChannelDiscountRecord{
				ChannelId:    record.ChannelId,
				StartAt:      effective.StartAt,
				EndAt:        effective.EndAt,
				Note:         effective.Note,
				LegacyType:   windowLegacy,
				LegacyId:     record.LegacyId,
				OperatorId:   record.OperatorId,
				OperatorName: record.OperatorName,
				CreatedAt:    record.CreatedAt,
			}
			if err := DB.Create(&part).Error; err != nil {
				return fmt.Errorf("split window part of channel discount %d: %w", record.Id, err)
			}
			created++
		}
		amountPart := ChannelDiscountRecord{
			ChannelId:    record.ChannelId,
			AmountQuota:  effective.AmountQuota,
			Note:         effective.Note,
			LegacyType:   amountLegacy,
			LegacyId:     record.LegacyId,
			OperatorId:   record.OperatorId,
			OperatorName: record.OperatorName,
			CreatedAt:    record.CreatedAt,
		}
		if err := DB.Create(&amountPart).Error; err != nil {
			return fmt.Errorf("split amount part of channel discount %d: %w", record.Id, err)
		}
		created++
		split++
		if windowLegacy != "" {
			migrated[fmt.Sprintf("%s:%d", windowLegacy, record.LegacyId)] = true
			migrated[fmt.Sprintf("%s:%d", amountLegacy, record.LegacyId)] = true
		}
		common.SysLog(fmt.Sprintf("channel discount migration: split combined record #%d (channel %d) into window/amount parts", record.Id, record.ChannelId))
	}

	// 1) 渠道级手工补录：生效值拆成 窗口 + 金额 两条。
	retros := make([]UpstreamGraduationRecord, 0)
	// trigger 是 MySQL 保留字：用 map 条件让 GORM 按方言加引号（三库兼容）。
	if err := DB.Where(map[string]interface{}{"trigger": UpstreamGraduationTriggerRetro}).Find(&retros).Error; err != nil {
		return fmt.Errorf("load retro graduations: %w", err)
	}
	if len(retros) > 0 {
		graduationAdjustments := make([]UpstreamAdjustmentRecord, 0)
		if err := DB.Where("target_type = ?", UpstreamAdjustTargetGraduation).Order("id asc").Find(&graduationAdjustments).Error; err != nil {
			return fmt.Errorf("load graduation adjustments: %w", err)
		}
		graduationChains := make(map[int][]UpstreamAdjustmentRecord)
		for i := range graduationAdjustments {
			record := &graduationAdjustments[i]
			graduationChains[record.TargetId] = append(graduationChains[record.TargetId], *record)
		}
		for i := range retros {
			retro := &retros[i]
			if retro.ModelName != "" {
				skipped++
				common.SysLog(fmt.Sprintf("channel discount migration: skip per-model retro graduation #%d (channel %d, model %s): 按模型记录无法映射为渠道级口径", retro.Id, retro.ChannelId, retro.ModelName))
				continue
			}
			if migrated[fmt.Sprintf("%s:%d", ChannelDiscountLegacyRetro, retro.Id)] ||
				migrated[fmt.Sprintf("%s:%d", ChannelDiscountLegacyRetroWindow, retro.Id)] ||
				migrated[fmt.Sprintf("%s:%d", ChannelDiscountLegacyRetroAmount, retro.Id)] {
				continue
			}
			effective := ResolveUpstreamGraduationEffective(retro, graduationChains[retro.Id])
			if effective.Deleted {
				skipped++
				common.SysLog(fmt.Sprintf("channel discount migration: skip deleted retro graduation #%d (channel %d)", retro.Id, retro.ChannelId))
				continue
			}
			startAt, endAt := effective.EffectiveAt, effective.CreditEndAt
			if startAt <= 0 {
				startAt = retro.CreatedAt
			}
			parts := 0
			if startAt > 0 && endAt >= startAt {
				record := ChannelDiscountRecord{
					ChannelId:    retro.ChannelId,
					StartAt:      startAt,
					EndAt:        endAt,
					Note:         fmt.Sprintf("迁移自手工补录记录 #%d（未优惠时间）", retro.Id),
					LegacyType:   ChannelDiscountLegacyRetroWindow,
					LegacyId:     retro.Id,
					OperatorId:   retro.OperatorId,
					OperatorName: retro.OperatorName,
					CreatedAt:    retro.CreatedAt,
				}
				if err := DB.Create(&record).Error; err != nil {
					return fmt.Errorf("migrate retro graduation %d window: %w", retro.Id, err)
				}
				parts++
				created++
			} else if endAt > 0 || startAt > 0 {
				skipped++
				common.SysError(fmt.Sprintf("channel discount migration: retro graduation #%d (channel %d) dirty window [%d, %d], 窗口不映射", retro.Id, retro.ChannelId, startAt, endAt))
			}
			if effective.CreditQuota != 0 {
				record := ChannelDiscountRecord{
					ChannelId:    retro.ChannelId,
					AmountQuota:  effective.CreditQuota,
					Note:         fmt.Sprintf("迁移自手工补录记录 #%d（优惠金额）", retro.Id),
					LegacyType:   ChannelDiscountLegacyRetroAmount,
					LegacyId:     retro.Id,
					OperatorId:   retro.OperatorId,
					OperatorName: retro.OperatorName,
					CreatedAt:    retro.CreatedAt,
				}
				if err := DB.Create(&record).Error; err != nil {
					return fmt.Errorf("migrate retro graduation %d amount: %w", retro.Id, err)
				}
				parts++
				created++
			}
			if parts == 0 {
				skipped++
				common.SysError(fmt.Sprintf("channel discount migration: retro graduation #%d (channel %d) 无可映射内容（窗口与金额皆空）", retro.Id, retro.ChannelId))
			}
			migrated[fmt.Sprintf("%s:%d", ChannelDiscountLegacyRetroWindow, retro.Id)] = true
			migrated[fmt.Sprintf("%s:%d", ChannelDiscountLegacyRetroAmount, retro.Id)] = true
		}
	}

	// 2) 渠道级测试计划：有效期 → 时间记录，额度上限 → 金额记录。
	plans := make([]UpstreamTrialPlan, 0)
	if err := DB.Find(&plans).Error; err != nil {
		return fmt.Errorf("load trial plans: %w", err)
	}
	for i := range plans {
		plan := &plans[i]
		if plan.ModelName != "" {
			skipped++
			common.SysLog(fmt.Sprintf("channel discount migration: skip per-model trial plan #%d (channel %d, model %s): 按模型记录无法映射为渠道级口径", plan.Id, plan.ChannelId, plan.ModelName))
			continue
		}
		if migrated[fmt.Sprintf("%s:%d", ChannelDiscountLegacyTrial, plan.Id)] ||
			migrated[fmt.Sprintf("%s:%d", ChannelDiscountLegacyTrialWindow, plan.Id)] ||
			migrated[fmt.Sprintf("%s:%d", ChannelDiscountLegacyTrialAmount, plan.Id)] {
			continue
		}
		startAt, endAt := plan.CreatedAt, int64(0)
		if plan.EndCondition == UpstreamTrialEndExpire && plan.ExpireAt > 0 {
			endAt = plan.ExpireAt
		} else if plan.GraduatedAt > 0 {
			endAt = plan.GraduatedAt
		}
		parts := 0
		if startAt > 0 && endAt >= startAt {
			record := ChannelDiscountRecord{
				ChannelId:    plan.ChannelId,
				StartAt:      startAt,
				EndAt:        endAt,
				Note:         fmt.Sprintf("迁移自测试计划 #%d（有效期→未优惠时间）", plan.Id),
				LegacyType:   ChannelDiscountLegacyTrialWindow,
				LegacyId:     plan.Id,
				OperatorName: "系统迁移",
				CreatedAt:    plan.CreatedAt,
			}
			if err := DB.Create(&record).Error; err != nil {
				return fmt.Errorf("migrate trial plan %d window: %w", plan.Id, err)
			}
			parts++
			created++
		} else if endAt > 0 {
			skipped++
			common.SysError(fmt.Sprintf("channel discount migration: trial plan #%d (channel %d) dirty window [%d, %d], 窗口不映射", plan.Id, plan.ChannelId, startAt, endAt))
		}
		if plan.QuotaLimit > 0 {
			record := ChannelDiscountRecord{
				ChannelId:    plan.ChannelId,
				AmountQuota:  plan.QuotaLimit,
				Note:         fmt.Sprintf("迁移自测试计划 #%d（额度上限→优惠金额，旧已用额度不结转）", plan.Id),
				LegacyType:   ChannelDiscountLegacyTrialAmount,
				LegacyId:     plan.Id,
				OperatorName: "系统迁移",
				CreatedAt:    plan.CreatedAt,
			}
			if err := DB.Create(&record).Error; err != nil {
				return fmt.Errorf("migrate trial plan %d amount: %w", plan.Id, err)
			}
			parts++
			created++
		} else if plan.QuotaLimit < 0 {
			skipped++
			common.SysError(fmt.Sprintf("channel discount migration: trial plan #%d (channel %d) 额度上限为负（%d），金额不映射", plan.Id, plan.ChannelId, plan.QuotaLimit))
		}
		if parts == 0 {
			skipped++
			common.SysError(fmt.Sprintf("channel discount migration: trial plan #%d (channel %d) 无可映射内容（窗口与金额皆空）", plan.Id, plan.ChannelId))
		}
		migrated[fmt.Sprintf("%s:%d", ChannelDiscountLegacyTrialWindow, plan.Id)] = true
		migrated[fmt.Sprintf("%s:%d", ChannelDiscountLegacyTrialAmount, plan.Id)] = true
	}

	// 3) 上游优惠返利：生效金额 → 金额记录（旧窗口不参与新口径）。
	rebateAdjustments := make([]UpstreamAdjustmentRecord, 0)
	if err := DB.Where("target_type = ?", UpstreamAdjustTargetRebate).Order("id asc").Find(&rebateAdjustments).Error; err != nil {
		return fmt.Errorf("load rebate adjustments: %w", err)
	}
	rebateChains := make(map[int][]UpstreamAdjustmentRecord)
	rebateOriginals := make([]UpstreamAdjustmentRecord, 0)
	for i := range rebateAdjustments {
		record := &rebateAdjustments[i]
		if record.TargetId == 0 {
			rebateOriginals = append(rebateOriginals, *record)
		} else {
			rebateChains[record.TargetId] = append(rebateChains[record.TargetId], *record)
		}
	}
	for i := range rebateOriginals {
		original := &rebateOriginals[i]
		if migrated[fmt.Sprintf("%s:%d", ChannelDiscountLegacyRebateAmount, original.Id)] {
			continue
		}
		value := original.NewValue
		chain := rebateChains[original.Id]
		if len(chain) > 0 {
			value = chain[len(chain)-1].NewValue
		}
		var rebate struct {
			AmountQuota int64 `json:"amount_quota"`
			Deleted     bool  `json:"deleted"`
		}
		if err := common.UnmarshalJsonStr(value, &rebate); err != nil {
			skipped++
			common.SysError(fmt.Sprintf("channel discount migration: rebate #%d (channel %d) 生效值解析失败，不映射: %v", original.Id, original.ChannelId, err))
			continue
		}
		if rebate.Deleted {
			skipped++
			common.SysLog(fmt.Sprintf("channel discount migration: skip deleted rebate #%d (channel %d)", original.Id, original.ChannelId))
			continue
		}
		if rebate.AmountQuota == 0 {
			skipped++
			common.SysError(fmt.Sprintf("channel discount migration: rebate #%d (channel %d) 金额为 0，无可映射内容", original.Id, original.ChannelId))
			continue
		}
		note := original.Reason
		if note == "" {
			note = fmt.Sprintf("迁移自上游优惠返利 #%d", original.Id)
		}
		record := ChannelDiscountRecord{
			ChannelId:    original.ChannelId,
			AmountQuota:  rebate.AmountQuota,
			Note:         note,
			LegacyType:   ChannelDiscountLegacyRebateAmount,
			LegacyId:     original.Id,
			OperatorId:   original.OperatorId,
			OperatorName: original.OperatorName,
			CreatedAt:    original.CreatedAt,
		}
		if err := DB.Create(&record).Error; err != nil {
			return fmt.Errorf("migrate rebate %d: %w", original.Id, err)
		}
		created++
		migrated[fmt.Sprintf("%s:%d", ChannelDiscountLegacyRebateAmount, original.Id)] = true
	}

	if created > 0 || split > 0 || skipped > 0 {
		common.SysLog(fmt.Sprintf("channel discount migration v2: %d records created (%d combined split), %d legacy entries skipped (详见迁移日志)", created, split, skipped))
	}
	return nil
}

// tombstoneChannelDiscountForSplit 给合并记录追加删除墓碑（拆分迁移专用，
// 与手工删除同口径：档案与变更痕迹保留，生效值即刻失效）。
func tombstoneChannelDiscountForSplit(record *ChannelDiscountRecord, effective EffectiveChannelDiscount) error {
	oldValue, err := common.Marshal(map[string]any{
		"start_at":     effective.StartAt,
		"end_at":       effective.EndAt,
		"amount_quota": effective.AmountQuota,
		"note":         effective.Note,
	})
	if err != nil {
		return err
	}
	newValue, err := common.Marshal(map[string]any{"deleted": true})
	if err != nil {
		return err
	}
	return CreateUpstreamAdjustmentRecord(&UpstreamAdjustmentRecord{
		ChannelId:    record.ChannelId,
		TargetType:   UpstreamAdjustTargetChannelDiscount,
		TargetId:     record.Id,
		OldValue:     string(oldValue),
		NewValue:     string(newValue),
		Reason:       "迁移拆分：未优惠时间与金额互斥，原合并记录拆为两条",
		OperatorName: "系统迁移",
	})
}
