package model

import (
	"errors"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

// 超管调额记录的线下性质标记：性质在调额时随审计日志 params 落库（见 adjustMarkFromParams），
// 本表是事后更正的覆盖层，以审计日志行 ID 为键落在主库。有行即以其为准（空 mark = 显式改回
// 测试额度增减），无行则沿用日志内记录的原始性质。
const (
	QuotaAdjustMarkOfflineRecharge = "offline_recharge"
	QuotaAdjustMarkOfflineRefund   = "offline_refund"
)

type QuotaAdjustMark struct {
	LogId    int    `json:"log_id" gorm:"primaryKey"`
	Mark     string `json:"mark" gorm:"type:varchar(20)"`
	MarkedBy string `json:"marked_by" gorm:"type:varchar(64)"`
	MarkedAt int64  `json:"marked_at" gorm:"bigint"`
}

func GetQuotaAdjustMarks(logIds []int) (map[int]*QuotaAdjustMark, error) {
	result := make(map[int]*QuotaAdjustMark, len(logIds))
	if len(logIds) == 0 {
		return result, nil
	}
	var marks []*QuotaAdjustMark
	if err := DB.Where("log_id IN ?", logIds).Find(&marks).Error; err != nil {
		return nil, err
	}
	for _, mark := range marks {
		result[mark.LogId] = mark
	}
	return result, nil
}

// MarkQuotaAdjustOffline 给一条调额审计日志打/撤线下标记。mark 为空串表示显式改回
// 测试额度增减（覆盖日志内记录的原始性质）。符号校验保证线下充值只落在调增行、
// 线下退款只落在调减行。
func MarkQuotaAdjustOffline(logId int, mark string, operator string) error {
	if logId <= 0 {
		return errors.New("invalid log id")
	}
	switch mark {
	case "", QuotaAdjustMarkOfflineRecharge, QuotaAdjustMarkOfflineRefund:
	default:
		return errors.New("invalid mark")
	}
	record, quota, err := LookupQuotaAdjustRecord(logId)
	if err != nil {
		return err
	}
	if record == nil {
		return errors.New("quota adjust record not found")
	}
	if mark != "" {
		if quota > 0 && mark != QuotaAdjustMarkOfflineRecharge {
			return errors.New("positive adjust can only be marked as offline recharge")
		}
		if quota < 0 && mark != QuotaAdjustMarkOfflineRefund {
			return errors.New("negative adjust can only be marked as offline refund")
		}
	}
	// 改标前的生效性质：覆盖层有行以覆盖层为准，否则沿用审计日志 params 里记录的性质。
	before := record.Mark
	var existing QuotaAdjustMark
	if err := DB.Where("log_id = ?", logId).First(&existing).Error; err == nil {
		before = existing.Mark
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if mark == "" {
		// 显式改回测试额度：必须落一行空标记，而不是删行。调额时选择的性质
		// 记在审计日志 params 里，删行会回落到那份原始性质，撤销就失效了。
		if err := DB.Save(&QuotaAdjustMark{
			LogId:    logId,
			Mark:     "",
			MarkedBy: operator,
			MarkedAt: common.GetTimestamp(),
		}).Error; err != nil {
			return err
		}
	} else {
		row := &QuotaAdjustMark{
			LogId:    logId,
			Mark:     mark,
			MarkedBy: operator,
			MarkedAt: common.GetTimestamp(),
		}
		if err := DB.Save(row).Error; err != nil {
			return err
		}
	}
	return shiftTestQuotaOnRemark(record, quota, before, mark)
}

// shiftTestQuotaOnRemark 在调额性质翻转时同步平移钱包的测试额度子池。
//
// 改标只改「授予侧」性质，不回溯已写日志行（历史行由清洗任务重跑刷新），但
// users.test_quota 必须当场对齐，否则测试池余额会与授予记录长期背离。
// 未标记 = 测试额度、标记为线下 = 余额池，两个方向按带符号额度对称平移：
//   - 未标记 → 线下：调增行从测试池移出（-quota），调减行把扣掉的移回余额池（-quota）
//   - 线下 → 未标记：调增行进测试池（+quota），调减行从测试池移出（+quota）
//
// ShiftUserTestQuota 自带 [0, quota] 钳制，平移量超出当前池余额时不会破坏不变式。
func shiftTestQuotaOnRemark(record *BillingRechargeRecord, quota int, before string, after string) error {
	if record == nil || record.UserId <= 0 || before == after || quota == 0 {
		return nil
	}
	shift := quota
	if before == "" {
		shift = -quota
	}
	return ShiftUserTestQuota(record.UserId, shift)
}
