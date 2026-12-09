package model

import (
	"math"
	"time"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

// 渠道优惠（统一优惠记录）：一条记录只能是两种互斥类型之一——
//   - 未优惠时间（window）：start_at/end_at 成对必填，无金额字段；
//     窗口内渠道应收按 100% 官方价计，窗口外按渠道进货折扣。
//   - 充值/作废金额（amount）：金额必填、非 0、带符号（正=对方充值，
//     负=对方作废/扣回），无时间字段；全部金额记录带符号求和为渠道
//     余额 B（下限 0），从渠道第一条日志起按序抵扣渠道应收得到渠道
//     实收，余额不过期。负数只减少可用余额，不产生负实收。
//
// 原始记录 append-only：编辑以调整记录追加（原值→新值、原因、操作人），
// 删除走调整链墓碑（deleted 标记），展示取链上最新值，绝不覆写原始记录。
// 调整链复用 upstream_adjustment_records（target_type=channel_discount）。
// 旧测试计划/手工补录/返利经迁移拆分为本表逐条记录（legacy_type/legacy_id
// 留痕），旧表数据保留不物理删除。

// UpstreamAdjustTargetChannelDiscount 调整链目标类型：渠道优惠记录。
const UpstreamAdjustTargetChannelDiscount = "channel_discount"

// 记录类型（互斥）：window=未优惠时间，amount=充值/作废金额。
const (
	ChannelDiscountKindWindow = "window"
	ChannelDiscountKindAmount = "amount"
)

// 迁移来源标记（legacy_type）。retro/trial 为 v1 合并记录兼容标记；
// v2 拆分迁移按部分留痕（*_window / *_amount），返利映射为金额记录。
const (
	ChannelDiscountLegacyRetro        = "retro"
	ChannelDiscountLegacyTrial        = "trial"
	ChannelDiscountLegacyRetroWindow  = "retro_window"
	ChannelDiscountLegacyRetroAmount  = "retro_amount"
	ChannelDiscountLegacyTrialWindow  = "trial_window"
	ChannelDiscountLegacyTrialAmount  = "trial_amount"
	ChannelDiscountLegacyRebateAmount = "rebate_amount"
)

// ChannelDiscountRecord 渠道优惠原始记录。两种互斥类型：
// window 记录 StartAt/EndAt 成对 >0 且 AmountQuota=0；
// amount 记录 AmountQuota≠0（正=充值，负=作废/扣回）且 StartAt=EndAt=0。
type ChannelDiscountRecord struct {
	Id           int    `json:"id" gorm:"primaryKey"`
	ChannelId    int    `json:"channel_id" gorm:"index"`
	StartAt      int64  `json:"start_at" gorm:"bigint"`
	EndAt        int64  `json:"end_at" gorm:"bigint"`
	AmountQuota  int64  `json:"amount_quota" gorm:"bigint"`
	Note         string `json:"note" gorm:"type:varchar(512)"`
	LegacyType   string `json:"legacy_type" gorm:"type:varchar(16)"`
	LegacyId     int    `json:"legacy_id"`
	OperatorId   int    `json:"operator_id"`
	OperatorName string `json:"operator_name" gorm:"size:64"`
	CreatedAt    int64  `json:"created_at" gorm:"bigint"`
}

// EffectiveChannelDiscount 优惠记录的生效值（原始值叠加调整链最新值）。
// Deleted 为 true 表示链上最新调整是删除墓碑：档案保留留痕，不再生效。
type EffectiveChannelDiscount struct {
	StartAt     int64
	EndAt       int64
	AmountQuota int64
	Note        string
	Deleted     bool
}

// Kind 记录类型（互斥）：金额非 0 即金额记录，否则为未优惠时间记录。
func (e EffectiveChannelDiscount) Kind() string {
	if e.AmountQuota != 0 {
		return ChannelDiscountKindAmount
	}
	return ChannelDiscountKindWindow
}

// ResolveChannelDiscountEffective 按调整链（id 升序）逐字段叠加生效值。
// 快照键缺失表示该次调整未修改此字段；deleted 墓碑只看链上最新一条。
func ResolveChannelDiscountEffective(record *ChannelDiscountRecord, chainAsc []UpstreamAdjustmentRecord) EffectiveChannelDiscount {
	effective := EffectiveChannelDiscount{
		StartAt:     record.StartAt,
		EndAt:       record.EndAt,
		AmountQuota: record.AmountQuota,
		Note:        record.Note,
	}
	for i := range chainAsc {
		adjustment := &chainAsc[i]
		var value struct {
			StartAt     *int64  `json:"start_at"`
			EndAt       *int64  `json:"end_at"`
			AmountQuota *int64  `json:"amount_quota"`
			Note        *string `json:"note"`
			Deleted     *bool   `json:"deleted"`
		}
		if err := common.UnmarshalJsonStr(adjustment.NewValue, &value); err != nil {
			continue
		}
		if value.StartAt != nil {
			effective.StartAt = *value.StartAt
		}
		if value.EndAt != nil {
			effective.EndAt = *value.EndAt
		}
		if value.AmountQuota != nil {
			effective.AmountQuota = *value.AmountQuota
		}
		if value.Note != nil {
			effective.Note = *value.Note
		}
		effective.Deleted = value.Deleted != nil && *value.Deleted
	}
	return effective
}

func CreateChannelDiscountRecord(record *ChannelDiscountRecord) error {
	record.CreatedAt = time.Now().Unix()
	return DB.Create(record).Error
}

func GetChannelDiscountRecord(id int) (*ChannelDiscountRecord, error) {
	var record ChannelDiscountRecord
	if err := DB.First(&record, id).Error; err != nil {
		return nil, err
	}
	return &record, nil
}

func ListChannelDiscountRecords(channelId int) ([]ChannelDiscountRecord, error) {
	records := make([]ChannelDiscountRecord, 0)
	err := DB.Where("channel_id = ?", channelId).Order("id desc").Limit(200).Find(&records).Error
	return records, err
}

// ListChannelDiscountAdjustments 返回渠道优惠记录的调整链（id 升序）。
func ListChannelDiscountAdjustments(channelId int) ([]UpstreamAdjustmentRecord, error) {
	records := make([]UpstreamAdjustmentRecord, 0)
	err := DB.Where("channel_id = ? AND target_type = ?", channelId, UpstreamAdjustTargetChannelDiscount).
		Order("id asc").Limit(500).Find(&records).Error
	return records, err
}

// ChannelDiscountWindow 生效中的「未优惠时间」窗口（闭区间，unix 秒）。
type ChannelDiscountWindow struct {
	StartAt int64 `json:"start_at"`
	EndAt   int64 `json:"end_at"`
}

// ChannelDiscountCredit 渠道优惠汇总状态（计费热路径只读）：
// TotalQuota 为全部有效金额记录带符号求和后下限取 0（余额 B，不过期）；
// Windows 为全部有效「未优惠时间」窗口（含过去/未来，重算按行时间判定，
// 热路径按当前时间）。
type ChannelDiscountCredit struct {
	TotalQuota int64
	Windows    []ChannelDiscountWindow
}

// FullPriceAt 判定时刻 at 是否落在任一「未优惠时间」窗口内（100% 官方价）。
func (c ChannelDiscountCredit) FullPriceAt(at int64) bool {
	for _, window := range c.Windows {
		if at >= window.StartAt && at <= window.EndAt {
			return true
		}
	}
	return false
}

// RemainingQuota 当前剩余可抵扣余额 = max(0, B − 累计渠道应收)。
func (c ChannelDiscountCredit) RemainingQuota(receivableTotal int64) int64 {
	remaining := c.TotalQuota - receivableTotal
	if remaining < 0 {
		return 0
	}
	return remaining
}

// resolveChannelDiscountCredits 把原始记录 + 调整链解析为各渠道汇总状态。
// 删除墓碑跳过；脏区间（end<start）跳过窗口；金额带符号累加（正=充值，
// 负=作废/扣回），溢出双向饱和，渠道余额 B 下限取 0（负数只减少可用余额）。
func resolveChannelDiscountCredits(records []ChannelDiscountRecord, chains map[int][]UpstreamAdjustmentRecord) map[int]ChannelDiscountCredit {
	credits := make(map[int]ChannelDiscountCredit)
	for i := range records {
		record := &records[i]
		effective := ResolveChannelDiscountEffective(record, chains[record.Id])
		if effective.Deleted {
			continue
		}
		credit := credits[record.ChannelId]
		if effective.AmountQuota > 0 {
			// 饱和判定用 MaxInt64−正数 / MinInt64−负数，判定式自身不溢出。
			if credit.TotalQuota > math.MaxInt64-effective.AmountQuota {
				credit.TotalQuota = math.MaxInt64
			} else {
				credit.TotalQuota += effective.AmountQuota
			}
		} else if effective.AmountQuota < 0 {
			if credit.TotalQuota < math.MinInt64-effective.AmountQuota {
				credit.TotalQuota = math.MinInt64
			} else {
				credit.TotalQuota += effective.AmountQuota
			}
		}
		if effective.StartAt > 0 && effective.EndAt >= effective.StartAt {
			credit.Windows = append(credit.Windows, ChannelDiscountWindow{
				StartAt: effective.StartAt,
				EndAt:   effective.EndAt,
			})
		}
		credits[record.ChannelId] = credit
	}
	for channelId, credit := range credits {
		if credit.TotalQuota < 0 {
			credit.TotalQuota = 0
			credits[channelId] = credit
		}
	}
	return credits
}

// listEffectiveChannelDiscountCredits 解析全部渠道的优惠汇总（渠道缓存重建用）。
// 记录量级为管理端档案，随全量同步刷新。
func listEffectiveChannelDiscountCredits() (map[int]ChannelDiscountCredit, error) {
	records := make([]ChannelDiscountRecord, 0)
	if err := DB.Order("id asc").Find(&records).Error; err != nil {
		return nil, err
	}
	adjustments := make([]UpstreamAdjustmentRecord, 0)
	if err := DB.Where("target_type = ?", UpstreamAdjustTargetChannelDiscount).
		Order("id asc").Find(&adjustments).Error; err != nil {
		return nil, err
	}
	chains := make(map[int][]UpstreamAdjustmentRecord)
	for i := range adjustments {
		record := &adjustments[i]
		chains[record.TargetId] = append(chains[record.TargetId], *record)
	}
	return resolveChannelDiscountCredits(records, chains), nil
}

// GetChannelDiscountCredit 返回渠道优惠汇总状态（计费快照热路径）。
// 缓存开启时读预构建 map（零 DB）；关闭时回退按渠道限界查询。
func GetChannelDiscountCredit(channelId int) ChannelDiscountCredit {
	if channelId <= 0 {
		return ChannelDiscountCredit{}
	}
	if common.MemoryCacheEnabled {
		channelSyncLock.RLock()
		credit := channel2discountCredit[channelId]
		channelSyncLock.RUnlock()
		return credit
	}
	records, err := ListChannelDiscountRecords(channelId)
	if err != nil {
		common.SysError("load channel discount records failed: " + err.Error())
		return ChannelDiscountCredit{}
	}
	adjustments, err := ListChannelDiscountAdjustments(channelId)
	if err != nil {
		common.SysError("load channel discount adjustments failed: " + err.Error())
		return ChannelDiscountCredit{}
	}
	chains := make(map[int][]UpstreamAdjustmentRecord)
	for i := range adjustments {
		record := &adjustments[i]
		chains[record.TargetId] = append(chains[record.TargetId], *record)
	}
	return resolveChannelDiscountCredits(records, chains)[channelId]
}

// ChannelCreditStatus 渠道余额状态（管理端展示/对账基准）。
type ChannelCreditStatus struct {
	ChannelId       int   `json:"channel_id"`
	TotalQuota      int64 `json:"total_quota"`      // 金额记录带符号求和，下限 0（余额 B）
	ReceivableTotal int64 `json:"receivable_total"` // 累计渠道应收（第一条日志起）
	CreditUsedTotal int64 `json:"credit_used_total"`
	RemainingQuota  int64 `json:"remaining_quota"` // 剩余额度（实时）
}

// GetChannelCreditStatus 汇总渠道优惠余额与已消耗状态。
func GetChannelCreditStatus(channelId int) (*ChannelCreditStatus, error) {
	var state struct {
		ChannelReceivableTotal int64 `gorm:"column:channel_receivable_total"`
		ChannelCreditUsedTotal int64 `gorm:"column:channel_credit_used_total"`
	}
	if err := DB.Model(&Channel{}).Where("id = ?", channelId).
		Select("channel_receivable_total", "channel_credit_used_total").Scan(&state).Error; err != nil {
		return nil, err
	}
	credit := GetChannelDiscountCredit(channelId)
	return &ChannelCreditStatus{
		ChannelId:       channelId,
		TotalQuota:      credit.TotalQuota,
		ReceivableTotal: state.ChannelReceivableTotal,
		CreditUsedTotal: state.ChannelCreditUsedTotal,
		RemainingQuota:  credit.RemainingQuota(state.ChannelReceivableTotal),
	}, nil
}

// ApplyChannelCredit 热路径余额抵扣（短事务 + 行锁，并发下不超扣不重复扣）：
// receivable>0：抵扣前余额 = max(0, B − 累计应收)，抵扣 = min(应收, 余额)，
// 累计应收/已抵扣同步累加；receivable<0 为退款冲销，restoreDeducted 传原行
// 抵扣额的负值（精确回补），缺失时不回补抵扣（保守）。返回本行抵扣额（带符号）。
// 失败只记日志由调用方兜底（与 AccumulateChannelUpstreamCost 同口径）。
func ApplyChannelCredit(channelId int, receivable int, restoreDeducted *int) (int, error) {
	if channelId <= 0 || receivable == 0 {
		return 0, nil
	}
	// 余额 B 是配置口径，事务外读取（行锁只保护计数器；事务内再查库
	// 会在单连接池/SQLite 场景自锁）。B 并发变更由下次重算对齐。
	total := GetChannelDiscountCredit(channelId).TotalQuota
	var deducted int
	err := DB.Transaction(func(tx *gorm.DB) error {
		var state struct {
			ChannelReceivableTotal int64 `gorm:"column:channel_receivable_total"`
			ChannelCreditUsedTotal int64 `gorm:"column:channel_credit_used_total"`
		}
		if err := lockForUpdate(tx).Model(&Channel{}).Where("id = ?", channelId).
			Select("channel_receivable_total", "channel_credit_used_total").Scan(&state).Error; err != nil {
			return err
		}
		if receivable > 0 {
			balance := total - state.ChannelReceivableTotal
			if balance < 0 {
				balance = 0
			}
			deducted = receivable
			if int64(deducted) > balance {
				deducted = int(balance)
			}
		} else {
			deducted = 0
			if restoreDeducted != nil {
				deducted = *restoreDeducted
			}
			if deducted > 0 {
				deducted = 0
			}
			if int64(-deducted) > state.ChannelCreditUsedTotal {
				deducted = -int(state.ChannelCreditUsedTotal)
			}
			if deducted < receivable {
				deducted = receivable
			}
		}
		newReceivable := state.ChannelReceivableTotal + int64(receivable)
		if receivable > 0 && newReceivable < state.ChannelReceivableTotal {
			newReceivable = math.MaxInt64 // int64 溢出防御（正常计费量远不会触达）
		}
		newUsed := state.ChannelCreditUsedTotal + int64(deducted)
		if newUsed < 0 {
			newUsed = 0
		}
		return tx.Model(&Channel{}).Where("id = ?", channelId).
			Updates(map[string]any{
				"channel_receivable_total": newReceivable,
				"channel_credit_used_total":  newUsed,
			}).Error
	})
	return deducted, err
}

// FinalizeChannelCreditReset 重算收尾：行锁内把累计应收/已抵扣重置为按序
// 重建值 + 游标之后新增日志行的快照合计（tail 回调读日志库，运行期间热路径
// 写入的行不重不漏）。行锁与热路径抵扣互斥；tail 在锁内执行，允许短暂宽限
// 重读以覆盖「计数器已加、日志未落库」的在途请求。
func FinalizeChannelCreditReset(channelId int, receivableCum, deductedCum int64, tail func() (int64, int64, error)) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var state struct {
			Id int `gorm:"column:id"`
		}
		if err := lockForUpdate(tx).Model(&Channel{}).Where("id = ?", channelId).
			Select("id").Scan(&state).Error; err != nil {
			return err
		}
		tailReceivable, tailDeducted, err := tail()
		if err != nil {
			return err
		}
		return tx.Model(&Channel{}).Where("id = ?", channelId).
			Updates(map[string]any{
				"channel_receivable_total": receivableCum + tailReceivable,
				"channel_credit_used_total":  deductedCum + tailDeducted,
			}).Error
	})
}