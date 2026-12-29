package service

import (
	"context"
	"errors"
	"math"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/shopspring/decimal"
)

// GetUsageCost 按原消费快照生成一页人民币实收。只做单位换算，不重新计价或抵扣渠道余额。
func GetUsageCost(ctx context.Context, userID, tokenID int, q dto.UsageCostQuery) ([]dto.UsageCost, int64, error) {
	// 步骤1。同一页统一使用查询时的人民币汇率，不随管理端切换展示币种。
	unit, rate := common.QuotaPerUnit, operation_setting.USDExchangeRate
	if unit <= 0 || rate <= 0 || math.IsNaN(unit) || math.IsNaN(rate) || math.IsInf(unit, 0) || math.IsInf(rate, 0) {
		return nil, 0, errors.New("invalid usage cost currency configuration")
	}
	quotaUnit, cnyRate := decimal.NewFromFloat(unit), decimal.NewFromFloat(rate)
	amount := func(quota int64) *string {
		value := decimal.NewFromInt(quota).Mul(cnyRate).DivRound(quotaUnit, 8).StringFixed(8)
		return &value
	}
	rows, total, err := model.GetUsageCostRecords(ctx, userID, tokenID, q)
	if err != nil {
		return nil, 0, err
	}

	// 步骤2。按次任务在提交时就可能有预扣快照，仍须等任务终态。未确认的金额保持空值。
	items := make([]dto.UsageCost, len(rows))
	for i, row := range rows {
		item := &items[i]
		item.ClientRequestID, item.RequestID, item.TaskID = row.ClientRequestID, row.RequestID, row.Snapshot.TaskID
		item.ModelName, item.CreatedAt = row.ModelName, row.CreatedAt
		paid := row.Snapshot.Admin.Paid
		switch {
		case row.Conflict:
			item.Status = "conflict"
			continue
		case row.Refund != nil:
			item.Status = "refunded"
			// 历史按次任务可能只有独立的冲销快照，原消费金额缺失时仍可展示该笔冲销。
			if reversal := row.Refund.Admin.Paid; reversal != nil && *reversal <= 0 {
				item.RefundChannelPaid = amount(*reversal)
			}
		case row.Snapshot.IsTask || row.Snapshot.TaskID != "":
			switch row.TaskStatus {
			case model.TaskStatusSuccess:
				item.Status = "settled"
			case "", model.TaskStatusFailure, model.TaskStatusCancelled:
				// 退款必须以冲销日志为准，终态缺失凭据时不推定已退款或继续计费。
				item.Status = "missing"
				continue
			default:
				item.Status = "pending"
				continue
			}
		default:
			item.Status = "settled"
		}
		if paid == nil || *paid < 0 || row.Snapshot.CacheHit {
			if row.Refund == nil {
				item.Status = "missing"
			}
			continue
		}
		item.UpstreamPaidQuota = paid
		item.ChannelPaid = amount(*paid)
		if row.Refund == nil {
			item.NetChannelPaid = item.ChannelPaid
			continue
		}

		// 步骤3。退款快照已带负号，缺少冲销数据时不能把净额假定为零。
		if item.RefundChannelPaid != nil {
			item.NetChannelPaid = amount(*paid + *row.Refund.Admin.Paid)
		}
	}
	return items, total, nil
}
