package controller

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// 测试渠道转正 + 转正记录 + 调整记录 + 上游优惠/返利。
// 全部挂在进货折扣菜单权限下；金额一律 quota 口径（前端按展示币种换算）。
// 原始记录 append-only：修改以调整记录追加（原值→新值、原因、操作人、时间），
// 展示取链上最新值；绝不回溯改写已发生的调用日志金额。

// GetUpstreamTrialData 返回渠道的测试计划、转正记录（含生效值与调整链）、
// 返利（含生效窗口与调整链）。读取前惰性清扫到期计划（无新请求也按时转正留档）。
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
	service.SweepChannelTrialExpiry(channelId)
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
		Adjustments            []model.UpstreamAdjustmentRecord `json:"adjustments"`
	}
	graduationViews := make([]graduationView, 0, len(graduations))
	for _, record := range graduations {
		view := graduationView{
			UpstreamGraduationRecord: record,
			EffectiveDiscountAfter:   record.DiscountAfter,
			EffectiveQuotaUsed:       record.QuotaUsed,
			Adjustments:              graduationChains[record.Id],
		}
		if view.Adjustments == nil {
			view.Adjustments = make([]model.UpstreamAdjustmentRecord, 0)
		}
		for _, adjustment := range view.Adjustments {
			var value struct {
				DiscountAfter *float64 `json:"discount_after"`
				QuotaUsed     *int64   `json:"quota_used"`
			}
			if err := common.UnmarshalJsonStr(adjustment.NewValue, &value); err != nil {
				continue
			}
			if value.DiscountAfter != nil {
				view.EffectiveDiscountAfter = *value.DiscountAfter
			}
			if value.QuotaUsed != nil {
				view.EffectiveQuotaUsed = *value.QuotaUsed
			}
		}
		graduationViews = append(graduationViews, view)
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

type saveUpstreamTrialPlanRequest struct {
	ChannelId        int     `json:"channel_id"`
	ModelName        string  `json:"model_name"`
	EndCondition     string  `json:"end_condition"`
	ExpireAt         int64   `json:"expire_at"`
	QuotaLimit       int64   `json:"quota_limit"`
	GraduateDiscount float64 `json:"graduate_discount"`
}

// SaveUpstreamTrialPlan 保存渠道×模型测试计划（重新保存=新一轮测试，用量清零）。
// 仅对已配置进货折扣的模型可建计划；转正预填折扣必须是 (0,1] 的有限数
// （0 意味着转正后仍是测试渠道，语义矛盾）。
func SaveUpstreamTrialPlan(c *gin.Context) {
	var req saveUpstreamTrialPlanRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	if req.ChannelId <= 0 || strings.TrimSpace(req.ModelName) == "" {
		common.ApiErrorMsg(c, "channel_id 或 model_name 无效")
		return
	}
	switch req.EndCondition {
	case model.UpstreamTrialEndManual:
	case model.UpstreamTrialEndExpire:
		if req.ExpireAt <= 0 {
			common.ApiErrorMsg(c, "到期时间无效")
			return
		}
	case model.UpstreamTrialEndQuota:
		if req.QuotaLimit <= 0 {
			common.ApiErrorMsg(c, "测试额度必须大于 0")
			return
		}
	default:
		common.ApiErrorMsg(c, "结束条件无效")
		return
	}
	if err := validateGraduateDiscount(req.GraduateDiscount); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	discounts, err := model.GetChannelUpstreamDiscountsRaw(req.ChannelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if _, ok := discounts[req.ModelName]; !ok {
		common.ApiErrorMsg(c, "该模型未配置进货折扣，请先设为测试渠道（0%）")
		return
	}
	plan := &model.UpstreamTrialPlan{
		ChannelId:        req.ChannelId,
		ModelName:        req.ModelName,
		EndCondition:     req.EndCondition,
		ExpireAt:         req.ExpireAt,
		QuotaLimit:       req.QuotaLimit,
		GraduateDiscount: req.GraduateDiscount,
	}
	if err := model.UpsertUpstreamTrialPlan(plan); err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": plan})
}

func validateGraduateDiscount(discount float64) error {
	if math.IsNaN(discount) || math.IsInf(discount, 0) || discount <= 0 || discount > 1 {
		return errors.New("转正后折扣必须是 0~100% 之间的比例（不含 0）")
	}
	return nil
}

type graduateTrialModelRequest struct {
	ChannelId int     `json:"channel_id"`
	ModelName string  `json:"model_name"`
	Discount  float64 `json:"discount"`
}

// GraduateUpstreamTrialModel 手动转正：折扣落地值以操作人输入为准（可覆盖预填）。
func GraduateUpstreamTrialModel(c *gin.Context) {
	var req graduateTrialModelRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	if req.ChannelId <= 0 || strings.TrimSpace(req.ModelName) == "" {
		common.ApiErrorMsg(c, "channel_id 或 model_name 无效")
		return
	}
	if err := validateGraduateDiscount(req.Discount); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	if err := service.GraduateTrialModel(req.ChannelId, req.ModelName, req.Discount, c.GetInt("id"), c.GetString("username")); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": nil})
}

type graduationAdjustmentRequest struct {
	RecordId      int      `json:"record_id"`
	DiscountAfter *float64 `json:"discount_after"`
	QuotaUsed     *int64   `json:"quota_used"`
	Reason        string   `json:"reason"`
}

// AdjustUpstreamGraduation 修改转正记录：追加调整记录（原值→新值），不覆写原始行。
// 若修改了转正后折扣且该值仍是渠道当前生效折扣，同步落地到折扣 map
// （之后的请求按修正值计费）；模型已重新配置（如新一轮测试）则只修正档案。
// 已发生的调用日志金额绝不回溯改写。
func AdjustUpstreamGraduation(c *gin.Context) {
	var req graduationAdjustmentRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	if req.RecordId <= 0 || strings.TrimSpace(req.Reason) == "" {
		common.ApiErrorMsg(c, "record_id 无效或修改原因为空")
		return
	}
	if req.DiscountAfter == nil && req.QuotaUsed == nil {
		common.ApiErrorMsg(c, "未指定任何修改项")
		return
	}
	if req.DiscountAfter != nil {
		if err := validateGraduateDiscount(*req.DiscountAfter); err != nil {
			common.ApiErrorMsg(c, err.Error())
			return
		}
	}
	if req.QuotaUsed != nil && *req.QuotaUsed < 0 {
		common.ApiErrorMsg(c, "额度使用量不能为负")
		return
	}
	record, err := model.GetUpstreamGraduationRecord(req.RecordId)
	if err != nil {
		common.ApiErrorMsg(c, "转正记录不存在")
		return
	}
	// 生效值 = 原始值叠加既有调整链最新值。
	effectiveDiscount := record.DiscountAfter
	effectiveQuotaUsed := record.QuotaUsed
	adjustments, err := model.ListUpstreamAdjustments(record.ChannelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	for i := len(adjustments) - 1; i >= 0; i-- {
		adjustment := adjustments[i]
		if adjustment.TargetType != model.UpstreamAdjustTargetGraduation || adjustment.TargetId != record.Id {
			continue
		}
		var value struct {
			DiscountAfter *float64 `json:"discount_after"`
			QuotaUsed     *int64   `json:"quota_used"`
		}
		if err := common.UnmarshalJsonStr(adjustment.NewValue, &value); err != nil {
			continue
		}
		if value.DiscountAfter != nil {
			effectiveDiscount = *value.DiscountAfter
		}
		if value.QuotaUsed != nil {
			effectiveQuotaUsed = *value.QuotaUsed
		}
	}
	newDiscount := effectiveDiscount
	newQuotaUsed := effectiveQuotaUsed
	if req.DiscountAfter != nil {
		newDiscount = *req.DiscountAfter
	}
	if req.QuotaUsed != nil {
		newQuotaUsed = *req.QuotaUsed
	}
	oldValue, err := common.Marshal(map[string]any{
		"discount_after": effectiveDiscount,
		"quota_used":     effectiveQuotaUsed,
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	newValue, err := common.Marshal(map[string]any{
		"discount_after": newDiscount,
		"quota_used":     newQuotaUsed,
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	adjustment := &model.UpstreamAdjustmentRecord{
		ChannelId:    record.ChannelId,
		TargetType:   model.UpstreamAdjustTargetGraduation,
		TargetId:     record.Id,
		OldValue:     string(oldValue),
		NewValue:     string(newValue),
		Reason:       strings.TrimSpace(req.Reason),
		OperatorId:   c.GetInt("id"),
		OperatorName: c.GetString("username"),
	}
	if err := model.CreateUpstreamAdjustmentRecord(adjustment); err != nil {
		common.ApiError(c, err)
		return
	}
	if req.DiscountAfter != nil && newDiscount != effectiveDiscount {
		discounts, err := model.GetChannelUpstreamDiscountsRaw(record.ChannelId)
		if err == nil {
			if current, ok := discounts[record.ModelName]; ok && current == effectiveDiscount {
				if err := model.UpdateChannelUpstreamDiscountEntry(record.ChannelId, record.ModelName, newDiscount); err != nil {
					common.SysError(fmt.Sprintf("转正修正落地折扣失败: record_id=%d error=%v", record.Id, err))
				} else {
					model.InitChannelCache()
				}
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": adjustment})
}

type upstreamRebateRequest struct {
	ChannelId   int    `json:"channel_id"`
	RecordId    int    `json:"record_id"` // >0 表示修改既有返利（追加调整链）
	AmountQuota int64  `json:"amount_quota"`
	StartAt     int64  `json:"start_at"`
	EndAt       int64  `json:"end_at"`
	Reason      string `json:"reason"`
}

// SaveUpstreamRebate 记录「上游优惠/返利」（金额 + 适用时间段），或修改既有返利。
// 返利只影响读时展示的「上游实收」净值（按窗口内上游实付占比分摊），
// 不改写任何已落库的调用日志金额。修改必须填原因，追加调整链不覆写原始记录。
func SaveUpstreamRebate(c *gin.Context) {
	var req upstreamRebateRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	if req.AmountQuota <= 0 || req.StartAt <= 0 || req.EndAt < req.StartAt {
		common.ApiErrorMsg(c, "返利金额必须大于 0，且适用时间段无效")
		return
	}
	value, err := common.Marshal(map[string]any{
		"amount_quota": req.AmountQuota,
		"start_at":     req.StartAt,
		"end_at":       req.EndAt,
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	operatorId := c.GetInt("id")
	operatorName := c.GetString("username")
	if req.RecordId == 0 {
		if req.ChannelId <= 0 {
			common.ApiErrorMsg(c, "channel_id 无效")
			return
		}
		if _, err := model.GetChannelById(req.ChannelId, false); err != nil {
			common.ApiErrorMsg(c, "渠道不存在")
			return
		}
		record := &model.UpstreamAdjustmentRecord{
			ChannelId:    req.ChannelId,
			TargetType:   model.UpstreamAdjustTargetRebate,
			TargetId:     0,
			NewValue:     string(value),
			Reason:       strings.TrimSpace(req.Reason),
			OperatorId:   operatorId,
			OperatorName: operatorName,
		}
		if err := model.CreateUpstreamAdjustmentRecord(record); err != nil {
			common.ApiError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": record})
		return
	}
	if strings.TrimSpace(req.Reason) == "" {
		common.ApiErrorMsg(c, "修改原因不能为空")
		return
	}
	original, err := model.GetUpstreamAdjustmentRecord(req.RecordId)
	if err != nil || original.TargetType != model.UpstreamAdjustTargetRebate || original.TargetId != 0 {
		common.ApiErrorMsg(c, "返利记录不存在")
		return
	}
	// 原值 = 生效中的最新值（原始记录叠加既有调整链）。
	effective := original.NewValue
	adjustments, err := model.ListUpstreamAdjustments(original.ChannelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	for i := len(adjustments) - 1; i >= 0; i-- {
		adjustment := adjustments[i]
		if adjustment.TargetType == model.UpstreamAdjustTargetRebate && adjustment.TargetId == original.Id {
			effective = adjustment.NewValue
		}
	}
	record := &model.UpstreamAdjustmentRecord{
		ChannelId:    original.ChannelId,
		TargetType:   model.UpstreamAdjustTargetRebate,
		TargetId:     original.Id,
		OldValue:     effective,
		NewValue:     string(value),
		Reason:       strings.TrimSpace(req.Reason),
		OperatorId:   operatorId,
		OperatorName: operatorName,
	}
	if err := model.CreateUpstreamAdjustmentRecord(record); err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": record})
}
