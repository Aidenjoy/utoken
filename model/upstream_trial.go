package model

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

// 渠道×模型测试期转正：upstream_discounts 里显式 0（测试渠道）的模型可配置
// 结束条件（手动/到期/额度），触达后自动把该模型折扣改为预填值（默认 1.0）。
// 额度按官方价金额累计（测试期实付为 0，按实付计永远不会耗尽）。
// 转正事件 append-only 留档；对历史值的修改以调整记录追加（原值→新值），
// 展示取链上最新值，绝不覆写原始记录。已转商渠道可「手工补录」历史优惠
//（trigger=retro：优惠金额 + 历史转商时间 + 转正折扣），补录优惠与返利同口径
// 在读时抵扣「上游实收」净值。删除走调整链墓碑（deleted 标记），保留变更痕迹。
// 计费热路径永不回溯改写日志；历史日志的上游成本修正只走显式「重新计算」
//（service/upstream_recalc.go，按渠道当前折扣重算上游实付快照）。

// 测试计划结束条件。
const (
	UpstreamTrialEndManual = "manual"
	UpstreamTrialEndExpire = "expire"
	UpstreamTrialEndQuota  = "quota"
)

// 转正记录触发方式补充：手工补录（已转商渠道补录历史优惠，不走测试计划引擎）。
const UpstreamGraduationTriggerRetro = "retro"

// 测试计划状态。
const (
	UpstreamTrialPlanActive    = "active"
	UpstreamTrialPlanGraduated = "graduated"
)

// 调整记录目标类型：转正记录修改 / 上游优惠返利。
const (
	UpstreamAdjustTargetGraduation = "graduation"
	UpstreamAdjustTargetRebate     = "rebate"
)

// UpstreamTrialPlan 渠道×模型的测试期配置。同一渠道×模型仅一行（唯一索引），
// 重新配置视为新一轮测试：状态回到 active、累计用量清零；历史在转正记录里。
type UpstreamTrialPlan struct {
	Id               int     `json:"id" gorm:"primaryKey"`
	ChannelId        int     `json:"channel_id" gorm:"uniqueIndex:idx_upstream_trial_channel_model,priority:1"`
	ModelName        string  `json:"model_name" gorm:"uniqueIndex:idx_upstream_trial_channel_model,priority:2;size:128"`
	EndCondition     string  `json:"end_condition" gorm:"type:varchar(16)"`
	ExpireAt         int64   `json:"expire_at" gorm:"bigint"`
	QuotaLimit       int64   `json:"quota_limit" gorm:"bigint"`
	GraduateDiscount float64 `json:"graduate_discount"`
	Status           string  `json:"status" gorm:"type:varchar(16);index"`
	QuotaUsed        int64   `json:"quota_used" gorm:"bigint"`
	GraduatedAt      int64   `json:"graduated_at" gorm:"bigint"`
	CreatedAt        int64   `json:"created_at" gorm:"bigint"`
	UpdatedAt        int64   `json:"updated_at" gorm:"bigint"`
}

// UpstreamGraduationRecord 转正事件（append-only 原始记录）。
// QuotaUsed 是转正时刻的官方价累计用量；DiscountBefore 恒 0（测试渠道），
// DiscountAfter 是转正落到的折扣。后续修改走 UpstreamAdjustmentRecord。
// 手工补录（Trigger=retro）面向已转商渠道：DiscountBefore 记录补录时渠道
// 当前折扣，CreditQuota/EffectiveAt/CreditEndAt 描述历史优惠窗口，
// 不触碰渠道折扣 map（商用折扣以渠道配置为准）。
type UpstreamGraduationRecord struct {
	Id             int     `json:"id" gorm:"primaryKey"`
	ChannelId      int     `json:"channel_id" gorm:"index"`
	ModelName      string  `json:"model_name" gorm:"size:128"`
	PlanId         int     `json:"plan_id"`
	Trigger        string  `json:"trigger" gorm:"type:varchar(16)"`
	QuotaUsed      int64   `json:"quota_used" gorm:"bigint"`
	DiscountBefore float64 `json:"discount_before"`
	DiscountAfter  float64 `json:"discount_after"`
	CreditQuota    int64   `json:"credit_quota" gorm:"bigint"`
	EffectiveAt    int64   `json:"effective_at" gorm:"bigint"`
	CreditEndAt    int64   `json:"credit_end_at" gorm:"bigint"`
	OperatorId     int     `json:"operator_id"`
	OperatorName   string  `json:"operator_name" gorm:"size:64"`
	CreatedAt      int64   `json:"created_at" gorm:"bigint"`
}

// EffectiveUpstreamGraduation 转正记录的生效值（原始值叠加调整链最新值）。
// Deleted 为 true 表示链上最新调整是删除墓碑：档案保留留痕，不再生效。
type EffectiveUpstreamGraduation struct {
	DiscountAfter float64
	QuotaUsed     int64
	CreditQuota   int64
	EffectiveAt   int64
	CreditEndAt   int64
	Deleted       bool
}

// ResolveUpstreamGraduationEffective 按调整链（id 升序）逐字段叠加生效值。
// 快照键缺失表示该次调整未修改此字段；deleted 墓碑只看链上最新一条。
func ResolveUpstreamGraduationEffective(record *UpstreamGraduationRecord, chainAsc []UpstreamAdjustmentRecord) EffectiveUpstreamGraduation {
	effective := EffectiveUpstreamGraduation{
		DiscountAfter: record.DiscountAfter,
		QuotaUsed:     record.QuotaUsed,
		CreditQuota:   record.CreditQuota,
		EffectiveAt:   record.EffectiveAt,
		CreditEndAt:   record.CreditEndAt,
	}
	for i := range chainAsc {
		adjustment := &chainAsc[i]
		var value struct {
			DiscountAfter *float64 `json:"discount_after"`
			QuotaUsed     *int64   `json:"quota_used"`
			CreditQuota   *int64   `json:"credit_quota"`
			EffectiveAt   *int64   `json:"effective_at"`
			CreditEndAt   *int64   `json:"credit_end_at"`
			Deleted       *bool    `json:"deleted"`
		}
		if err := common.UnmarshalJsonStr(adjustment.NewValue, &value); err != nil {
			continue
		}
		if value.DiscountAfter != nil {
			effective.DiscountAfter = *value.DiscountAfter
		}
		if value.QuotaUsed != nil {
			effective.QuotaUsed = *value.QuotaUsed
		}
		if value.CreditQuota != nil {
			effective.CreditQuota = *value.CreditQuota
		}
		if value.EffectiveAt != nil {
			effective.EffectiveAt = *value.EffectiveAt
		}
		if value.CreditEndAt != nil {
			effective.CreditEndAt = *value.CreditEndAt
		}
		effective.Deleted = value.Deleted != nil && *value.Deleted
	}
	return effective
}

// UpstreamAdjustmentRecord 追加式调整链：
//   - target_type=graduation：target_id=转正记录 id，Old/NewValue 为
//     {discount_after, quota_used, credit_quota, effective_at, credit_end_at}
//     快照（键缺失=该次未修改），最新一条即生效值；NewValue={"deleted":true}
//     为删除墓碑，记录档案保留留痕但不再生效；
//   - target_type=rebate 且 target_id=0：记录本身即一条「上游优惠/返利」，
//     NewValue 为 {amount_quota, start_at, end_at}；target_id>0 表示对某条
//     返利的修改，同样取链上最新值生效。
//
// 返利/补录优惠只影响读时展示的「上游实收」净值，不改写任何已落库的调用日志金额。
type UpstreamAdjustmentRecord struct {
	Id           int    `json:"id" gorm:"primaryKey"`
	ChannelId    int    `json:"channel_id" gorm:"index"`
	TargetType   string `json:"target_type" gorm:"type:varchar(16);index:idx_upstream_adj_target,priority:1"`
	TargetId     int    `json:"target_id" gorm:"index:idx_upstream_adj_target,priority:2"`
	OldValue     string `json:"old_value" gorm:"type:text"`
	NewValue     string `json:"new_value" gorm:"type:text"`
	Reason       string `json:"reason" gorm:"type:varchar(512)"`
	OperatorId   int    `json:"operator_id"`
	OperatorName string `json:"operator_name" gorm:"size:64"`
	CreatedAt    int64  `json:"created_at" gorm:"bigint"`
}

// UpstreamRebateWindow 生效中的返利窗口（原始记录或调整链最新值解析结果）。
type UpstreamRebateWindow struct {
	ChannelId   int   `json:"channel_id"`
	RecordId    int   `json:"record_id"`
	AmountQuota int64 `json:"amount_quota"`
	StartAt     int64 `json:"start_at"`
	EndAt       int64 `json:"end_at"`
}

// UpsertUpstreamTrialPlan 保存测试计划：已有行则重置为新一轮 active 测试
// （用量清零），没有则新建。配置校验在 controller 层完成。
func UpsertUpstreamTrialPlan(plan *UpstreamTrialPlan) error {
	now := time.Now().Unix()
	return DB.Transaction(func(tx *gorm.DB) error {
		var existing UpstreamTrialPlan
		err := tx.Where("channel_id = ? AND model_name = ?", plan.ChannelId, plan.ModelName).
			First(&existing).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if existing.Id > 0 {
			return tx.Model(&UpstreamTrialPlan{}).Where("id = ?", existing.Id).
				Updates(map[string]any{
					"end_condition":     plan.EndCondition,
					"expire_at":         plan.ExpireAt,
					"quota_limit":       plan.QuotaLimit,
					"graduate_discount": plan.GraduateDiscount,
					"status":            UpstreamTrialPlanActive,
					"quota_used":        0,
					"graduated_at":      0,
					"updated_at":        now,
				}).Error
		}
		plan.Status = UpstreamTrialPlanActive
		plan.QuotaUsed = 0
		plan.GraduatedAt = 0
		plan.CreatedAt = now
		plan.UpdatedAt = now
		return tx.Create(plan).Error
	})
}

// GetActiveUpstreamTrialPlan 读取渠道×模型生效中的测试计划，无则返回 nil。
func GetActiveUpstreamTrialPlan(channelId int, modelName string) (*UpstreamTrialPlan, error) {
	var plan UpstreamTrialPlan
	err := DB.Where("channel_id = ? AND model_name = ? AND status = ?",
		channelId, modelName, UpstreamTrialPlanActive).First(&plan).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &plan, nil
}

// GetUpstreamTrialPlan 按 id 读取计划（转正时取最新累计用量）。
func GetUpstreamTrialPlan(id int) (*UpstreamTrialPlan, error) {
	var plan UpstreamTrialPlan
	if err := DB.First(&plan, id).Error; err != nil {
		return nil, err
	}
	return &plan, nil
}

func ListUpstreamTrialPlans(channelId int) ([]UpstreamTrialPlan, error) {
	plans := make([]UpstreamTrialPlan, 0)
	err := DB.Where("channel_id = ?", channelId).Order("model_name").Find(&plans).Error
	return plans, err
}

// AddUpstreamTrialPlanUsage 原子累加官方价用量并返回累加后的值。
// 行锁保证并发请求的边界判定精确（同 accumulateChannelUpstreamCost 口径）。
func AddUpstreamTrialPlanUsage(planId int, delta int64) (int64, error) {
	if delta <= 0 {
		var plan UpstreamTrialPlan
		if err := DB.First(&plan, planId).Error; err != nil {
			return 0, err
		}
		return plan.QuotaUsed, nil
	}
	var used int64
	err := DB.Transaction(func(tx *gorm.DB) error {
		var state struct {
			QuotaUsed int64 `gorm:"column:quota_used"`
		}
		if err := lockForUpdate(tx).Model(&UpstreamTrialPlan{}).Where("id = ?", planId).
			Select("quota_used").Scan(&state).Error; err != nil {
			return err
		}
		used = state.QuotaUsed + delta
		if used < state.QuotaUsed { // int64 溢出防御（正常计费量远不会触达）
			used = math.MaxInt64
		}
		return tx.Model(&UpstreamTrialPlan{}).Where("id = ?", planId).
			Update("quota_used", used).Error
	})
	return used, err
}

// ClaimUpstreamTrialPlanGraduation CAS 认领转正：active→graduated 恰好一次，
// 并发触达（额度边界/到期瞬间多请求）只有胜者写转正记录。
func ClaimUpstreamTrialPlanGraduation(planId int, at int64) (bool, error) {
	res := DB.Model(&UpstreamTrialPlan{}).
		Where("id = ? AND status = ?", planId, UpstreamTrialPlanActive).
		Updates(map[string]any{"status": UpstreamTrialPlanGraduated, "graduated_at": at, "updated_at": at})
	return res.RowsAffected == 1, res.Error
}

func CreateUpstreamGraduationRecord(record *UpstreamGraduationRecord) error {
	record.CreatedAt = time.Now().Unix()
	return DB.Create(record).Error
}

func GetUpstreamGraduationRecord(id int) (*UpstreamGraduationRecord, error) {
	var record UpstreamGraduationRecord
	if err := DB.First(&record, id).Error; err != nil {
		return nil, err
	}
	return &record, nil
}

func ListUpstreamGraduationRecords(channelId int) ([]UpstreamGraduationRecord, error) {
	records := make([]UpstreamGraduationRecord, 0)
	err := DB.Where("channel_id = ?", channelId).Order("id desc").Limit(200).Find(&records).Error
	return records, err
}

func CreateUpstreamAdjustmentRecord(record *UpstreamAdjustmentRecord) error {
	record.CreatedAt = time.Now().Unix()
	return DB.Create(record).Error
}

func GetUpstreamAdjustmentRecord(id int) (*UpstreamAdjustmentRecord, error) {
	var record UpstreamAdjustmentRecord
	if err := DB.First(&record, id).Error; err != nil {
		return nil, err
	}
	return &record, nil
}

// ListUpstreamAdjustments 返回渠道全部调整链记录（含返利原始记录），倒序。
func ListUpstreamAdjustments(channelId int) ([]UpstreamAdjustmentRecord, error) {
	records := make([]UpstreamAdjustmentRecord, 0)
	err := DB.Where("channel_id = ?", channelId).Order("id desc").Limit(500).Find(&records).Error
	return records, err
}

// ListEffectiveUpstreamRebates 解析全部生效中的优惠窗口：
//  1. 返利原始记录（target_type=rebate, target_id=0）叠加各自调整链最新值；
//  2. 转正/补录记录上生效优惠金额>0 且未删除的优惠窗口
//     （start=effective_at，缺省回退记录创建时刻；end=credit_end_at，缺省至今）。
//
// 脏数据（非法 JSON/金额/区间）跳过，不阻断展示。
func ListEffectiveUpstreamRebates() ([]UpstreamRebateWindow, error) {
	records := make([]UpstreamAdjustmentRecord, 0)
	err := DB.Where("target_type = ?", UpstreamAdjustTargetRebate).
		Order("id asc").Find(&records).Error
	if err != nil {
		return nil, err
	}
	type rebateState struct {
		channelId int
		value     string
	}
	latest := make(map[int]*rebateState)
	for i := range records {
		record := &records[i]
		if record.TargetId == 0 {
			latest[record.Id] = &rebateState{channelId: record.ChannelId, value: record.NewValue}
			continue
		}
		if state, ok := latest[record.TargetId]; ok {
			state.value = record.NewValue // id asc：最后一条即最新
		}
	}
	windows := make([]UpstreamRebateWindow, 0, len(latest))
	for id, state := range latest {
		var value struct {
			AmountQuota int64 `json:"amount_quota"`
			StartAt     int64 `json:"start_at"`
			EndAt       int64 `json:"end_at"`
		}
		if err := common.UnmarshalJsonStr(state.value, &value); err != nil {
			continue
		}
		if value.AmountQuota <= 0 || value.StartAt <= 0 || value.EndAt < value.StartAt {
			continue
		}
		windows = append(windows, UpstreamRebateWindow{
			ChannelId:   state.channelId,
			RecordId:    id,
			AmountQuota: value.AmountQuota,
			StartAt:     value.StartAt,
			EndAt:       value.EndAt,
		})
	}
	graduationWindows, err := listEffectiveGraduationCreditWindows()
	if err != nil {
		return nil, err
	}
	return append(windows, graduationWindows...), nil
}

// listEffectiveGraduationCreditWindows 解析转正/补录记录上的生效优惠窗口。
// 生效值 = 原始记录叠加 graduation 调整链最新值；删除墓碑记录跳过。
func listEffectiveGraduationCreditWindows() ([]UpstreamRebateWindow, error) {
	graduations := make([]UpstreamGraduationRecord, 0)
	if err := DB.Order("id asc").Find(&graduations).Error; err != nil {
		return nil, err
	}
	if len(graduations) == 0 {
		return nil, nil
	}
	adjustments := make([]UpstreamAdjustmentRecord, 0)
	if err := DB.Where("target_type = ?", UpstreamAdjustTargetGraduation).
		Order("id asc").Find(&adjustments).Error; err != nil {
		return nil, err
	}
	chains := make(map[int][]UpstreamAdjustmentRecord)
	for i := range adjustments {
		record := &adjustments[i]
		chains[record.TargetId] = append(chains[record.TargetId], *record)
	}
	now := time.Now().Unix()
	windows := make([]UpstreamRebateWindow, 0)
	for i := range graduations {
		record := &graduations[i]
		effective := ResolveUpstreamGraduationEffective(record, chains[record.Id])
		if effective.Deleted || effective.CreditQuota <= 0 {
			continue
		}
		startAt := effective.EffectiveAt
		if startAt <= 0 {
			startAt = record.CreatedAt
		}
		endAt := effective.CreditEndAt
		if endAt <= 0 {
			endAt = now
		}
		if startAt <= 0 || endAt < startAt {
			continue
		}
		windows = append(windows, UpstreamRebateWindow{
			ChannelId:   record.ChannelId,
			RecordId:    record.Id,
			AmountQuota: effective.CreditQuota,
			StartAt:     startAt,
			EndAt:       endAt,
		})
	}
	return windows, nil
}

// UpdateChannelUpstreamDiscountEntry 定向修改渠道折扣 map 的单个模型键
// （转正落地），行锁读改写避免并发覆盖其他模型的折扣；不触碰其他列。
func UpdateChannelUpstreamDiscountEntry(channelId int, modelName string, ratio float64) error {
	err := DB.Transaction(func(tx *gorm.DB) error {
		var raw *string
		row := struct {
			UpstreamDiscounts *string `gorm:"column:upstream_discounts"`
		}{}
		if err := lockForUpdate(tx).Table("channels").Select("upstream_discounts").
			Where("id = ?", channelId).Scan(&row).Error; err != nil {
			return err
		}
		raw = row.UpstreamDiscounts
		discounts := ChannelUpstreamDiscounts{}
		if raw != nil && *raw != "" {
			if err := common.UnmarshalJsonStr(*raw, &discounts); err != nil {
				return fmt.Errorf("渠道 %d 进货折扣数据损坏: %w", channelId, err)
			}
		}
		discounts[modelName] = ratio
		data, err := common.Marshal(discounts)
		if err != nil {
			return err
		}
		return tx.Table("channels").Where("id = ?", channelId).
			Update("upstream_discounts", string(data)).Error
	})
	return err
}
