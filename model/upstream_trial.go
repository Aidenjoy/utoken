package model

import (
	"errors"
	"math"
	"time"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

// 渠道级测试期转正：上游中转站的折扣/优惠券针对渠道全部模型，测试计划
// 按渠道配置（ModelName 为空串），优惠期内该渠道所有模型上游成本按 0 计。
// 结束条件（手动/到期/额度）触达后自动转正留档；转正不再写入任何折扣，
// 优惠期结束后上游计费自然回落到用户在渠道上配置的进货折扣。
// 额度按官方价金额累计（测试期实付为 0，按实付计永远不会耗尽）。
// 转正事件 append-only 留档；对历史值的修改以调整记录追加（原值→新值），
// 展示取链上最新值，绝不覆写原始记录。已转商渠道可「手工补录」历史优惠
//（trigger=retro：优惠窗口 + 可选优惠金额），补录窗口内上游成本同样按 0 计，
// 金额仅存档不参与计费。删除走调整链墓碑（deleted 标记），保留变更痕迹。
// 历史按模型创建的计划/补录记录（ModelName 非空）保留原模型范围生效。
// 计费热路径永不回溯改写日志；历史日志的上游成本修正只走显式「重新计算」
//（service/upstream_recalc.go，窗口内 0、窗口外按渠道当前折扣重算快照）。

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

// UpstreamTrialPlan 渠道级测试期配置（ModelName 空串 = 全部模型）。
// 同一渠道×模型仅一行（唯一索引），重新配置视为新一轮测试：状态回到 active、
// 累计用量清零；历史在转正记录里。历史按模型创建的行（ModelName 非空）
// 保留只读兼容，仍按原模型范围累计与转正。GraduateDiscount 为历史预填字段，
// 仅存档展示，转正不再落地任何折扣。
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
// QuotaUsed 是转正时刻的官方价累计用量；DiscountBefore/DiscountAfter 为
// 历史存档字段：新记录恒 0（转正不再写入折扣，优惠期结束后按渠道配置的
// 进货折扣计费）。后续修改走 UpstreamAdjustmentRecord。
// 手工补录（Trigger=retro）面向已转商渠道：EffectiveAt/CreditEndAt 描述
// 历史优惠窗口（窗口内上游成本按 0 计），CreditQuota 仅存档不参与计费，
// 不触碰渠道折扣 map。ModelName 空串 = 渠道级（全部模型）。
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
// 返利只影响读时展示的「上游实收」净值，不改写任何已落库的调用日志金额；
// 转正/补录上的优惠窗口走 0 成本口径（见 UpstreamZeroCostWindow），不再
// 参与返利的金额分摊。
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

// ListEffectiveUpstreamRebates 解析全部生效中的返利窗口：
// 返利原始记录（target_type=rebate, target_id=0）叠加各自调整链最新值。
// 转正/补录上的优惠窗口走 0 成本口径（UpstreamZeroCostWindow），不再
// 参与返利的金额分摊。脏数据（非法 JSON/金额/区间）跳过，不阻断展示。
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
	return windows, nil
}

// UpstreamZeroCostWindow 优惠期/测试期上游 0 成本窗口。
// ModelName 空串 = 渠道全部模型（新渠道级记录）；非空 = 历史按模型记录，
// 仅对该模型生效。EndAt=0 表示开放窗口（至今）。
type UpstreamZeroCostWindow struct {
	ChannelId int
	ModelName string
	StartAt   int64
	EndAt     int64
}

// ChannelUpstreamZeroCost 渠道级上游 0 成本状态（计费热路径只读）。
// PlanId>0：存在生效中的渠道级测试计划（全部模型 0 成本，用量累计到该计划）；
// CreditUntil>0：渠道级优惠窗口覆盖当前时刻（unix 秒，开放窗口为 MaxInt64），
// 热路径按当前时间比较，窗口到期不依赖缓存重建。
// ModelCreditUntil：历史按模型优惠窗口（仅对该模型生效），同口径时间比较。
type ChannelUpstreamZeroCost struct {
	PlanId           int
	CreditUntil      int64
	ModelCreditUntil map[string]int64
}

// applyWindow 把覆盖 now 的优惠窗口折叠进渠道 0 成本状态：渠道级窗口取
// CreditUntil 最大值，历史按模型窗口记入 ModelCreditUntil（仅对该模型生效）。
// 开放窗口记 MaxInt64，到期判定交给热路径时间比较，不依赖缓存重建。
func (s *ChannelUpstreamZeroCost) applyWindow(window UpstreamZeroCostWindow, now int64) {
	if window.StartAt > now {
		return
	}
	if window.EndAt > 0 && window.EndAt < now {
		return
	}
	endAt := window.EndAt
	if endAt <= 0 {
		endAt = math.MaxInt64
	}
	if window.ModelName == "" {
		if endAt > s.CreditUntil {
			s.CreditUntil = endAt
		}
		return
	}
	if s.ModelCreditUntil == nil {
		s.ModelCreditUntil = make(map[string]int64)
	}
	if endAt > s.ModelCreditUntil[window.ModelName] {
		s.ModelCreditUntil[window.ModelName] = endAt
	}
}

// graduationZeroCostWindows 从转正/补录记录 + 调整链解析生效优惠窗口。
// 补录（retro）记录始终产生窗口（优惠金额仅存档）；非补录记录仅在显式
// 带优惠字段（金额>0 或生效/结束时间已设置）时产生窗口。
// 生效值 = 原始记录叠加调整链最新值；删除墓碑跳过；脏区间跳过。
func graduationZeroCostWindows(graduations []UpstreamGraduationRecord, chains map[int][]UpstreamAdjustmentRecord) []UpstreamZeroCostWindow {
	windows := make([]UpstreamZeroCostWindow, 0)
	for i := range graduations {
		record := &graduations[i]
		effective := ResolveUpstreamGraduationEffective(record, chains[record.Id])
		if effective.Deleted {
			continue
		}
		if record.Trigger != UpstreamGraduationTriggerRetro &&
			effective.CreditQuota <= 0 && effective.EffectiveAt <= 0 && effective.CreditEndAt <= 0 {
			continue
		}
		startAt := effective.EffectiveAt
		if startAt <= 0 {
			startAt = record.CreatedAt
		}
		if startAt <= 0 {
			continue
		}
		endAt := effective.CreditEndAt
		if endAt > 0 && endAt < startAt {
			continue
		}
		windows = append(windows, UpstreamZeroCostWindow{
			ChannelId: record.ChannelId,
			ModelName: record.ModelName,
			StartAt:   startAt,
			EndAt:     endAt,
		})
	}
	return windows
}

// listEffectiveGraduationZeroCostWindows 解析全部渠道的转正/补录优惠窗口
// （渠道缓存重建用）。记录量级为管理端档案，随全量同步刷新。
func listEffectiveGraduationZeroCostWindows() ([]UpstreamZeroCostWindow, error) {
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
	return graduationZeroCostWindows(graduations, chains), nil
}

// listChannelGraduationZeroCostWindows 解析单渠道转正/补录记录上的优惠窗口
//（不含测试计划窗口），查询按渠道限界。
func listChannelGraduationZeroCostWindows(channelId int) ([]UpstreamZeroCostWindow, error) {
	graduations, err := ListUpstreamGraduationRecords(channelId)
	if err != nil {
		return nil, err
	}
	if len(graduations) == 0 {
		return nil, nil
	}
	adjustments, err := ListUpstreamAdjustments(channelId)
	if err != nil {
		return nil, err
	}
	chains := make(map[int][]UpstreamAdjustmentRecord)
	for i := len(adjustments) - 1; i >= 0; i-- { // id desc → 反转为 asc，链上最后一条即生效值
		record := &adjustments[i]
		if record.TargetType == UpstreamAdjustTargetGraduation {
			chains[record.TargetId] = append(chains[record.TargetId], *record)
		}
	}
	return graduationZeroCostWindows(graduations, chains), nil
}

// ListChannelUpstreamZeroCostWindows 返回渠道全部上游 0 成本窗口：
// 测试计划轮次（active 计划从本轮 updated_at 起至今；graduated 计划从
// created_at 到 graduated_at）+ 转正/补录优惠窗口。「重新计算」据此逐行
// 判定日志是否落在优惠期内。历史按模型记录保留原模型范围。
func ListChannelUpstreamZeroCostWindows(channelId int) ([]UpstreamZeroCostWindow, error) {
	plans, err := ListUpstreamTrialPlans(channelId)
	if err != nil {
		return nil, err
	}
	windows := make([]UpstreamZeroCostWindow, 0, len(plans))
	for i := range plans {
		plan := &plans[i]
		startAt := plan.CreatedAt
		if plan.Status == UpstreamTrialPlanActive {
			startAt = plan.UpdatedAt // 重新保存 = 新一轮，本轮起点是 updated_at
		}
		if startAt <= 0 {
			continue
		}
		endAt := int64(0)
		if plan.Status == UpstreamTrialPlanGraduated && plan.GraduatedAt > 0 {
			endAt = plan.GraduatedAt
		}
		windows = append(windows, UpstreamZeroCostWindow{
			ChannelId: channelId,
			ModelName: plan.ModelName,
			StartAt:   startAt,
			EndAt:     endAt,
		})
	}
	graduationWindows, err := listChannelGraduationZeroCostWindows(channelId)
	if err != nil {
		return nil, err
	}
	return append(windows, graduationWindows...), nil
}
