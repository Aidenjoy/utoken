package controller

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

// 上游充值管理：记录运营者给渠道充值的金额流水，仅作档案，不参与任何
// 计费、余额或抵扣计算。金额按站点展示币种录入（不写死币种），内部按
// 当前汇率换算 quota 存储；充值时间由运营者填写，备注用于备忘。

// channelTopupAmountToQuota 站点展示币种金额 → quota。充值金额必须为正、
// 最多两位小数、不超上限；汇率非法时拒绝，绝不产生错误口径的记录。
func channelTopupAmountToQuota(amount float64) (int64, error) {
	if math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 {
		return 0, errors.New("充值金额必须大于 0")
	}
	if amount > 1e9 {
		return 0, errors.New("充值金额超出上限")
	}
	value := decimal.NewFromFloat(amount)
	if !value.Equal(value.Round(2)) {
		return 0, errors.New("充值金额最多保留两位小数")
	}
	rate := operation_setting.GetUsdToCurrencyRate(operation_setting.USDExchangeRate)
	if rate <= 0 {
		return 0, errors.New("站点汇率配置无效，无法换算充值金额")
	}
	quota := value.Div(decimal.NewFromFloat(rate)).Mul(decimal.NewFromFloat(common.QuotaPerUnit))
	f, _ := quota.Round(0).Float64()
	converted := common.QuotaFromFloatInt64(f)
	if converted == 0 {
		return 0, errors.New("充值金额换算后为 0，请输入更大的金额")
	}
	return converted, nil
}

type channelTopupRequest struct {
	Id         int     `json:"id"`
	ChannelId  int     `json:"channel_id"`
	Amount     float64 `json:"amount"`
	ToppedUpAt int64   `json:"topped_up_at"`
	Note       string  `json:"note"`
}

// channelTopupFields 校验并归一化可编辑字段（金额换算、充值时间必填、备注裁剪）。
func channelTopupFields(req channelTopupRequest) (int64, string, error) {
	amountQuota, err := channelTopupAmountToQuota(req.Amount)
	if err != nil {
		return 0, "", err
	}
	if req.ToppedUpAt <= 0 {
		return 0, "", errors.New("充值时间必填")
	}
	note := strings.TrimSpace(req.Note)
	if len(note) > 512 {
		return 0, "", errors.New("备注过长")
	}
	return amountQuota, note, nil
}

// GetChannelTopups 单渠道充值记录列表（按充值时间倒序）与累计。
func GetChannelTopups(c *gin.Context) {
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
	records, err := model.ListChannelTopups(channelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var totalQuota int64
	for i := range records {
		totalQuota += records[i].AmountQuota
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"channel_id":   channelId,
			"channel_name": channel.Name,
			"records":      records,
			"total_quota":  totalQuota,
			"count":        len(records),
		},
	})
}

// GetChannelTopupSummary 全部渠道的充值累计（列表页展示用）。
func GetChannelTopupSummary(c *gin.Context) {
	summaries, err := model.SummarizeChannelTopups()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": summaries})
}

// CreateChannelTopup 新增充值记录。
func CreateChannelTopup(c *gin.Context) {
	var req channelTopupRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	if req.ChannelId <= 0 {
		common.ApiErrorMsg(c, "channel_id 无效")
		return
	}
	if _, err := model.GetChannelById(req.ChannelId, false); err != nil {
		common.ApiErrorMsg(c, "渠道不存在")
		return
	}
	amountQuota, note, err := channelTopupFields(req)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	record := &model.ChannelTopup{
		ChannelId:    req.ChannelId,
		AmountQuota:  amountQuota,
		ToppedUpAt:   req.ToppedUpAt,
		Note:         note,
		OperatorId:   c.GetInt("id"),
		OperatorName: c.GetString("username"),
	}
	if err := model.CreateChannelTopup(record); err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": record})
}

// UpdateChannelTopup 编辑充值记录：金额 / 充值时间 / 备注可直接覆写，
// 渠道归属不可变更。
func UpdateChannelTopup(c *gin.Context) {
	var req channelTopupRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	if req.Id <= 0 {
		common.ApiErrorMsg(c, "id 无效")
		return
	}
	record, err := model.GetChannelTopup(req.Id)
	if err != nil {
		common.ApiErrorMsg(c, "充值记录不存在")
		return
	}
	amountQuota, note, err := channelTopupFields(req)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	record.AmountQuota = amountQuota
	record.ToppedUpAt = req.ToppedUpAt
	record.Note = note
	record.OperatorId = c.GetInt("id")
	record.OperatorName = c.GetString("username")
	if err := model.UpdateChannelTopup(record); err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": record})
}

// DeleteChannelTopup 删除充值记录（物理删除，不留调整链）。
func DeleteChannelTopup(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "id 无效")
		return
	}
	if _, err := model.GetChannelTopup(id); err != nil {
		common.ApiErrorMsg(c, "充值记录不存在")
		return
	}
	if err := model.DeleteChannelTopup(id); err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
}
