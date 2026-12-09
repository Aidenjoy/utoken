package controller

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

// 旧「测试计划 / 转正记录 / 手工补录 / 上游优惠返利」档案只读视图。
// 新口径统一走「渠道优惠」（controller/channel_discount.go）；旧表数据
// 保留不物理删除，可迁移的记录已由数据迁移映射进新表（legacy 标记），
// 此处仅供历史追溯，全部写入口已下线。

// GetUpstreamTrialData 返回渠道的测试计划、转正记录（含生效值与调整链）、
// 返利（含生效窗口与调整链）的历史档案，只读。
func GetUpstreamTrialData(c *gin.Context) {
	channelId, err := strconv.Atoi(c.Query("channel_id"))
	if err != nil || channelId <= 0 {
		common.ApiErrorMsg(c, "channel_id 无效")
		return
	}
	channel, err := model.GetChannelById(channelId, false)
	if err != nil || channel == nil {
		common.ApiErrorMsg(c, "渠道不存在")
		return
	}
	plans, err := model.ListUpstreamTrialPlans(channelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	graduations, err := model.ListUpstreamGraduationRecords(channelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	adjustments, err := model.ListUpstreamAdjustments(channelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	// 调整链按目标分组（id desc → 反转为 asc，链上最后一条即生效值）。
	graduationChains := make(map[int][]model.UpstreamAdjustmentRecord)
	rebateChains := make(map[int][]model.UpstreamAdjustmentRecord)
	rebateOriginals := make([]model.UpstreamAdjustmentRecord, 0)
	for i := len(adjustments) - 1; i >= 0; i-- {
		record := adjustments[i]
		switch record.TargetType {
		case model.UpstreamAdjustTargetGraduation:
			graduationChains[record.TargetId] = append(graduationChains[record.TargetId], record)
		case model.UpstreamAdjustTargetRebate:
			if record.TargetId == 0 {
				rebateOriginals = append(rebateOriginals, record)
			} else {
				rebateChains[record.TargetId] = append(rebateChains[record.TargetId], record)
			}
		}
	}
	type graduationView struct {
		model.UpstreamGraduationRecord
		EffectiveDiscountAfter float64                          `json:"effective_discount_after"`
		EffectiveQuotaUsed     int64                            `json:"effective_quota_used"`
		EffectiveCreditQuota   int64                            `json:"effective_credit_quota"`
		EffectiveEffectiveAt   int64                            `json:"effective_effective_at"`
		EffectiveCreditEndAt   int64                            `json:"effective_credit_end_at"`
		Deleted                bool                             `json:"deleted"`
		Adjustments            []model.UpstreamAdjustmentRecord `json:"adjustments"`
	}
	graduationViews := make([]graduationView, 0, len(graduations))
	for _, record := range graduations {
		chain := graduationChains[record.Id]
		if chain == nil {
			chain = make([]model.UpstreamAdjustmentRecord, 0)
		}
		effective := model.ResolveUpstreamGraduationEffective(&record, chain)
		graduationViews = append(graduationViews, graduationView{
			UpstreamGraduationRecord: record,
			EffectiveDiscountAfter:   effective.DiscountAfter,
			EffectiveQuotaUsed:       effective.QuotaUsed,
			EffectiveCreditQuota:     effective.CreditQuota,
			EffectiveEffectiveAt:     effective.EffectiveAt,
			EffectiveCreditEndAt:     effective.CreditEndAt,
			Deleted:                  effective.Deleted,
			Adjustments:              chain,
		})
	}
	type rebateView struct {
		Id           int                              `json:"id"`
		ChannelId    int                              `json:"channel_id"`
		Reason       string                           `json:"reason"`
		OperatorId   int                              `json:"operator_id"`
		OperatorName string                           `json:"operator_name"`
		CreatedAt    int64                            `json:"created_at"`
		AmountQuota  int64                            `json:"amount_quota"`
		StartAt      int64                            `json:"start_at"`
		EndAt        int64                            `json:"end_at"`
		Adjustments  []model.UpstreamAdjustmentRecord `json:"adjustments"`
	}
	rebateViews := make([]rebateView, 0, len(rebateOriginals))
	for _, original := range rebateOriginals {
		view := rebateView{
			Id:           original.Id,
			ChannelId:    original.ChannelId,
			Reason:       original.Reason,
			OperatorId:   original.OperatorId,
			OperatorName: original.OperatorName,
			CreatedAt:    original.CreatedAt,
			Adjustments:  rebateChains[original.Id],
		}
		if view.Adjustments == nil {
			view.Adjustments = make([]model.UpstreamAdjustmentRecord, 0)
		}
		value := original.NewValue
		if len(view.Adjustments) > 0 {
			value = view.Adjustments[len(view.Adjustments)-1].NewValue
		}
		var window struct {
			AmountQuota int64 `json:"amount_quota"`
			StartAt     int64 `json:"start_at"`
			EndAt       int64 `json:"end_at"`
		}
		if err := common.UnmarshalJsonStr(value, &window); err != nil {
			continue
		}
		view.AmountQuota = window.AmountQuota
		view.StartAt = window.StartAt
		view.EndAt = window.EndAt
		rebateViews = append(rebateViews, view)
	}
	models := make([]string, 0)
	for _, name := range strings.Split(channel.Models, ",") {
		if name = strings.TrimSpace(name); name != "" {
			models = append(models, name)
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"channel_id":   channelId,
			"channel_name": channel.Name,
			"models":       models,
			"plans":        plans,
			"graduations":  graduationViews,
			"rebates":      rebateViews,
		},
	})
}