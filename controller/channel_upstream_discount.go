package controller

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

// 上游进货折扣：按渠道×模型配置进货价占官方价的比例（0~1 ratio，前端按百分比编辑）。
// 计费时按「纯模型官方价 × ratio」快照上游支付金额进日志 admin_info（仅管理员可见）。
// 属平台机密：渠道列表接口因 MaskedJSON 掩码拿不到本列，读写只走这两个专用接口。

// GetChannelUpstreamDiscounts 返回渠道进货折扣，附带渠道名与模型列表，
// 使详情页不依赖渠道菜单权限的 GET /api/channel/:id。
func GetChannelUpstreamDiscounts(c *gin.Context) {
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
	discounts, err := model.GetChannelUpstreamDiscountsRaw(channelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if discounts == nil {
		discounts = model.ChannelUpstreamDiscounts{}
	}
	offpeakModels, err := model.GetChannelUpstreamOffpeakModelsRaw(channelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if offpeakModels == nil {
		offpeakModels = make([]string, 0)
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
			"channel_id":     channelId,
			"channel_name":   channel.Name,
			"models":         models,
			"discounts":      discounts,
			"offpeak_models": offpeakModels,
		},
	})
}

// GetUpstreamDiscountsStatus 返回已配置进货折扣的渠道 id 集合，供折扣列表
// 打「已配置/未配置」标签；trial_channel_ids 额外标注显式「测试渠道」
// （折扣全为 0，上游 0 成本）。渠道列表接口因 MaskedJSON 掩码拿不到配置状态，
// 这里只暴露 id 集合，不携带任何折扣值。
func GetUpstreamDiscountsStatus(c *gin.Context) {
	ids, err := model.GetUpstreamDiscountConfiguredChannelIds()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	trialIds, err := model.GetUpstreamDiscountTrialChannelIds()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"configured_channel_ids": ids,
			"trial_channel_ids":      trialIds,
		},
	})
}

type saveChannelUpstreamDiscountsRequest struct {
	ChannelId     int                            `json:"channel_id"`
	Discounts     model.ChannelUpstreamDiscounts `json:"discounts"`
	OffpeakModels []string                       `json:"offpeak_models"`
}

// validateChannelUpstreamDiscounts 校验进货折扣：ratio 必须是 [0,1] 的有限数。
// 0 = 显式「测试渠道」（上游 0 成本，快照记 0）；负值会让上游成本倒贴，
// >1 意味着进货价高于官方价（口径错误），NaN/Inf 会污染计费快照
// （同 PriceData.AddOtherRatio 的防御口径）。
// 空 map 合法，表示清空配置（此后日志不再记录上游金额）。
func validateChannelUpstreamDiscounts(discounts model.ChannelUpstreamDiscounts) error {
	for modelName, ratio := range discounts {
		if strings.TrimSpace(modelName) == "" {
			return errors.New("模型名不能为空")
		}
		if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio < 0 || ratio > 1 {
			return fmt.Errorf("模型 %s 的折扣必须是 0~100%% 之间的比例", modelName)
		}
	}
	return nil
}

// SaveChannelUpstreamDiscounts 保存渠道进货折扣与分时计价模型集合。折扣在
// 计费热路径走渠道缓存，保存后必须 InitChannelCache 广播失效，否则多节点
// 会用旧折扣快照。启用分时的模型必须有折扣键（否则空闲半价无从记录），
// 缺失时服务端自动补 1.0（与前端「勾选行 100% 也提交」同口径）。
func SaveChannelUpstreamDiscounts(c *gin.Context) {
	var req saveChannelUpstreamDiscountsRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	if req.ChannelId <= 0 {
		common.ApiErrorMsg(c, "channel_id 无效")
		return
	}
	if err := validateChannelUpstreamDiscounts(req.Discounts); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	offpeakModels := make([]string, 0, len(req.OffpeakModels))
	seen := make(map[string]bool, len(req.OffpeakModels))
	for _, name := range req.OffpeakModels {
		name = strings.TrimSpace(name)
		if name == "" {
			common.ApiErrorMsg(c, "分时计价模型名不能为空")
			return
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		offpeakModels = append(offpeakModels, name)
	}
	sort.Strings(offpeakModels)
	if len(offpeakModels) > 0 && req.Discounts == nil {
		req.Discounts = model.ChannelUpstreamDiscounts{}
	}
	for _, name := range offpeakModels {
		if _, ok := req.Discounts[name]; !ok {
			req.Discounts[name] = 1
		}
	}
	if err := model.SaveChannelUpstreamDiscounts(req.ChannelId, req.Discounts); err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.SaveChannelUpstreamOffpeakModels(req.ChannelId, offpeakModels); err != nil {
		common.ApiError(c, err)
		return
	}
	model.InitChannelCache()
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": nil})
}
