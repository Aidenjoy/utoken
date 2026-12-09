package model

import (
	"time"

	"github.com/QuantumNous/new-api/common"
)

// 旧「测试期转正 / 手工补录 / 上游优惠返利」档案模型（只读留存）。
// 新口径统一为「渠道优惠」（model/channel_discount.go）：未优惠时间窗口内
// 按官方价 100% 计渠道应收，优惠金额累加为余额 B 抵扣渠道实收。旧表数据
// 不物理删除：可映射记录由数据迁移写入新表（legacy_type/legacy_id 标记），
// 其余（按模型记录、返利）仅档案留存，经只读接口追溯。写入口已全部下线。

// 测试计划结束条件（历史档案字段）。
const (
	UpstreamTrialEndManual = "manual"
	UpstreamTrialEndExpire = "expire"
	UpstreamTrialEndQuota  = "quota"
)

// 转正记录触发方式：手工补录（已转商渠道补录历史优惠，不走测试计划引擎）。
const UpstreamGraduationTriggerRetro = "retro"

// 测试计划状态（历史档案字段）。
const (
	UpstreamTrialPlanActive    = "active"
	UpstreamTrialPlanGraduated = "graduated"
)

// 调整记录目标类型：转正记录修改 / 上游优惠返利（历史档案）。
// 新口径的渠道优惠调整链复用本表，目标类型见 UpstreamAdjustTargetChannelDiscount。
const (
	UpstreamAdjustTargetGraduation = "graduation"
	UpstreamAdjustTargetRebate     = "rebate"
)

// UpstreamTrialPlan 渠道级测试期配置（历史档案，ModelName 空串 = 全部模型）。
// 同一渠道×模型仅一行（唯一索引）。GraduateDiscount 为历史预填字段，仅存档。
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

// UpstreamGraduationRecord 转正事件（append-only 历史档案）。
// QuotaUsed 是转正时刻的官方价累计用量；DiscountBefore/DiscountAfter 为
// 历史存档字段。手工补录（Trigger=retro）的 EffectiveAt/CreditEndAt 描述
// 历史优惠窗口，CreditQuota 为优惠金额。ModelName 空串 = 渠道级（全部模型）。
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

// UpstreamAdjustmentRecord 追加式调整链（append-only，绝不覆写原始记录）：
//   - target_type=channel_discount：target_id=渠道优惠记录 id，新口径的
//     修改/删除墓碑（见 model/channel_discount.go）；
//   - target_type=graduation：target_id=转正记录 id，Old/NewValue 为
//     {discount_after, quota_used, credit_quota, effective_at, credit_end_at}
//     快照（键缺失=该次未修改），最新一条即生效值；NewValue={"deleted":true}
//     为删除墓碑（历史档案）；
//   - target_type=rebate 且 target_id=0：记录本身即一条「上游优惠/返利」，
//     NewValue 为 {amount_quota, start_at, end_at}；target_id>0 表示对某条
//     返利的修改（历史档案，返利口径已停用，仅留存可查）。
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

func ListUpstreamTrialPlans(channelId int) ([]UpstreamTrialPlan, error) {
	plans := make([]UpstreamTrialPlan, 0)
	err := DB.Where("channel_id = ?", channelId).Order("model_name").Find(&plans).Error
	return plans, err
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

// ListUpstreamAdjustments 返回渠道全部调整链记录（含返利原始记录），倒序。
func ListUpstreamAdjustments(channelId int) ([]UpstreamAdjustmentRecord, error) {
	records := make([]UpstreamAdjustmentRecord, 0)
	err := DB.Where("channel_id = ?", channelId).Order("id desc").Limit(500).Find(&records).Error
	return records, err
}