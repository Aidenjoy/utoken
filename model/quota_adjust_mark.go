package model

import (
	"errors"

	"github.com/QuantumNous/new-api/common"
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
	if mark == "" {
		// 显式改回测试额度：必须落一行空标记，而不是删行。调额时选择的性质
		// 记在审计日志 params 里，删行会回落到那份原始性质，撤销就失效了。
		return DB.Save(&QuotaAdjustMark{
			LogId:    logId,
			Mark:     "",
			MarkedBy: operator,
			MarkedAt: common.GetTimestamp(),
		}).Error
	}
	row := &QuotaAdjustMark{
		LogId:    logId,
		Mark:     mark,
		MarkedBy: operator,
		MarkedAt: common.GetTimestamp(),
	}
	return DB.Save(row).Error
}
