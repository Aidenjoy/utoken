package controller

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

// 渠道优惠（统一优惠记录）管理端：一条记录只能是两种互斥类型之一——
// 「未优惠时间」（window：起止成对必填，窗口内渠道应收按 100% 官方价）或
// 「充值/作废金额」（amount：必填、非 0、带符号，正=对方充值，负=对方
// 作废/扣回；带符号求和为渠道余额 B，下限 0，按日志顺序抵扣渠道应收得到
// 渠道实收，余额不过期）。互斥与取值前后端都校验，不依赖前端隐藏字段。
// 原始记录 append-only：编辑追加调整记录（原值→新值、原因、操作人），
// 删除走墓碑，复用 upstream_adjustment_records（target_type=channel_discount）。
// 金额入参为站点展示币种（生产为人民币元），内部按当前汇率换算 quota。
// 记录变更后 InitChannelCache 广播失效；历史日志金额修正只走显式「重算」。

// validateChannelDiscountWindow 未优惠时间必须成对必填（均 >0），
// 结束不早于开始；过去/未来均可。
func validateChannelDiscountWindow(startAt, endAt int64) error {
	if startAt <= 0 || endAt <= 0 {
		return errors.New("未优惠时间必须成对填写")
	}
	if endAt < startAt {
		return errors.New("未优惠时间结束不能早于开始")
	}
	return nil
}

// channelDiscountAmountToQuota 展示币种金额 → quota（带符号：正=充值，
// 负=作废/扣回；防御 NaN/Inf/0/超大值；汇率非法时拒绝，绝不产生错误口径
// 的余额）。换算后为 0 的极小金额同样拒绝（金额不能为 0）。
func channelDiscountAmountToQuota(amount float64) (int64, error) {
	if math.IsNaN(amount) || math.IsInf(amount, 0) || amount == 0 {
		return 0, errors.New("金额无效：必填且不能为 0")
	}
	if amount > 1e9 || amount < -1e9 {
		return 0, errors.New("金额超出上限")
	}
	rate := operation_setting.GetUsdToCurrencyRate(operation_setting.USDExchangeRate)
	if rate <= 0 {
		return 0, errors.New("站点汇率配置无效，无法换算优惠金额")
	}
	quota := decimal.NewFromFloat(amount).
		Div(decimal.NewFromFloat(rate)).
		Mul(decimal.NewFromFloat(common.QuotaPerUnit))
	// 优惠余额是 64 位累计口径（可远超单请求 int32 上限），走 int64 饱和换算。
	f, _ := quota.Round(0).Float64()
	converted := common.QuotaFromFloatInt64(f)
	if converted == 0 {
		return 0, errors.New("金额换算后为 0，请输入更大的金额")
	}
	return converted, nil
}

// validateChannelDiscountCreate 创建入参校验：record_type 明确二选一，
// 时间记录不能携带金额，金额记录不能携带时间；金额必填非 0 带符号。
func validateChannelDiscountCreate(req channelDiscountCreateRequest) error {
	switch req.RecordType {
	case model.ChannelDiscountKindWindow:
		if req.Amount != nil {
			return errors.New("未优惠时间记录不能携带金额")
		}
		return validateChannelDiscountWindow(req.StartAt, req.EndAt)
	case model.ChannelDiscountKindAmount:
		if req.StartAt != 0 || req.EndAt != 0 {
			return errors.New("金额记录不能携带未优惠时间")
		}
		if req.Amount == nil {
			return errors.New("金额必填")
		}
		_, err := channelDiscountAmountToQuota(*req.Amount)
		return err
	default:
		return errors.New("record_type 必须是 window（未优惠时间）或 amount（金额）")
	}
}

// validateChannelDiscountAdjustFields 编辑入参的类型互斥校验：记录类型
// 创建后不可变更，时间记录只能改起止时间/备注，金额记录只能改金额/备注。
func validateChannelDiscountAdjustFields(kind string, req channelDiscountAdjustRequest) error {
	if kind == model.ChannelDiscountKindWindow {
		if req.Amount != nil {
			return errors.New("未优惠时间记录只能修改起止时间与备注")
		}
		return nil
	}
	if req.StartAt != nil || req.EndAt != nil {
		return errors.New("金额记录只能修改金额与备注")
	}
	if req.Amount != nil {
		if _, err := channelDiscountAmountToQuota(*req.Amount); err != nil {
			return err
		}
	}
	return nil
}

// channelDiscountChain 从渠道调整记录（id 升序）中取目标记录的链。
func channelDiscountChain(adjustments []model.UpstreamAdjustmentRecord, recordId int) []model.UpstreamAdjustmentRecord {
	chain := make([]model.UpstreamAdjustmentRecord, 0)
	for _, adjustment := range adjustments {
		if adjustment.TargetId == recordId {
			chain = append(chain, adjustment)
		}
	}
	return chain
}

// GetChannelDiscounts 渠道优惠列表：逐条平铺展示生效中的记录（原始值叠加
// 调整链），不按渠道/模型/类型合并；删除墓碑记录不再出现在列表（档案留痕
// 保留在调整链）。附带渠道余额实时状态（剩余额度 = max(0, B − 累计应收)）。
func GetChannelDiscounts(c *gin.Context) {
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
	records, err := model.ListChannelDiscountRecords(channelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	adjustments, err := model.ListChannelDiscountAdjustments(channelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	type discountView struct {
		model.ChannelDiscountRecord
		RecordType           string                           `json:"record_type"` // window/amount（互斥）
		EffectiveStartAt     int64                            `json:"effective_start_at"`
		EffectiveEndAt       int64                            `json:"effective_end_at"`
		EffectiveAmountQuota int64                            `json:"effective_amount_quota"`
		EffectiveNote        string                           `json:"effective_note"`
		Status               string                           `json:"status"` // none/pending/active/ended
		Adjustments          []model.UpstreamAdjustmentRecord `json:"adjustments"`
	}
	now := time.Now().Unix()
	views := make([]discountView, 0, len(records))
	for i := range records {
		record := &records[i]
		chain := channelDiscountChain(adjustments, record.Id)
		effective := model.ResolveChannelDiscountEffective(record, chain)
		if effective.Deleted {
			continue
		}
		status := "none"
		if effective.Kind() == model.ChannelDiscountKindWindow && effective.StartAt > 0 && effective.EndAt >= effective.StartAt {
			switch {
			case now < effective.StartAt:
				status = "pending"
			case now > effective.EndAt:
				status = "ended"
			default:
				status = "active"
			}
		}
		views = append(views, discountView{
			ChannelDiscountRecord: *record,
			RecordType:            effective.Kind(),
			EffectiveStartAt:      effective.StartAt,
			EffectiveEndAt:        effective.EndAt,
			EffectiveAmountQuota:  effective.AmountQuota,
			EffectiveNote:         effective.Note,
			Status:                status,
			Adjustments:           chain,
		})
	}
	credit, err := model.GetChannelCreditStatus(channelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"channel_id":   channelId,
			"channel_name": channel.Name,
			"records":      views,
			"credit":       credit,
		},
	})
}

// GetChannelDiscountCreditStatus 渠道余额实时状态（列表轮询剩余额度用）。
func GetChannelDiscountCreditStatus(c *gin.Context) {
	channelId, err := strconv.Atoi(c.Query("channel_id"))
	if err != nil || channelId <= 0 {
		common.ApiErrorMsg(c, "channel_id 无效")
		return
	}
	credit, err := model.GetChannelCreditStatus(channelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": credit})
}

type channelDiscountCreateRequest struct {
	ChannelId  int      `json:"channel_id"`
	RecordType string   `json:"record_type"` // window=未优惠时间 / amount=充值作废金额（互斥）
	StartAt    int64    `json:"start_at"`
	EndAt      int64    `json:"end_at"`
	Amount     *float64 `json:"amount"`
	Note       string   `json:"note"`
}

// CreateChannelDiscount 添加优惠：两个明确入口二选一——未优惠时间
// （起止成对必填）或金额（必填、非 0、带符号），一条记录不能同时含两类
// 字段（后端强制校验，不依赖前端隐藏）。备注可选。
func CreateChannelDiscount(c *gin.Context) {
	var req channelDiscountCreateRequest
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
	if err := validateChannelDiscountCreate(req); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	var amountQuota int64
	if req.RecordType == model.ChannelDiscountKindAmount {
		quota, err := channelDiscountAmountToQuota(*req.Amount)
		if err != nil {
			common.ApiErrorMsg(c, err.Error())
			return
		}
		amountQuota = quota
	}
	note := strings.TrimSpace(req.Note)
	if len(note) > 512 {
		common.ApiErrorMsg(c, "备注过长")
		return
	}
	record := &model.ChannelDiscountRecord{
		ChannelId:    req.ChannelId,
		StartAt:      req.StartAt,
		EndAt:        req.EndAt,
		AmountQuota:  amountQuota,
		Note:         note,
		OperatorId:   c.GetInt("id"),
		OperatorName: c.GetString("username"),
	}
	if err := model.CreateChannelDiscountRecord(record); err != nil {
		common.ApiError(c, err)
		return
	}
	model.InitChannelCache()
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": record})
}

type channelDiscountAdjustRequest struct {
	RecordId int      `json:"record_id"`
	Reason   string   `json:"reason"`
	StartAt  *int64   `json:"start_at"`
	EndAt    *int64   `json:"end_at"`
	Amount   *float64 `json:"amount"`
	Note     *string  `json:"note"`
}

// AdjustChannelDiscount 编辑优惠：追加调整记录（原值→新值、原因、操作人），
// 不覆写原始行。记录类型创建后不可变更：时间记录只能改起止时间/备注，
// 金额记录只能改正负金额/备注（后端强制）。修正后刷新渠道缓存，影响之后
// 请求的口径；历史日志金额的回溯修正只走显式「重算」。
func AdjustChannelDiscount(c *gin.Context) {
	var req channelDiscountAdjustRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	if req.RecordId <= 0 || strings.TrimSpace(req.Reason) == "" {
		common.ApiErrorMsg(c, "record_id 无效或修改原因为空")
		return
	}
	if req.StartAt == nil && req.EndAt == nil && req.Amount == nil && req.Note == nil {
		common.ApiErrorMsg(c, "未指定任何修改项")
		return
	}
	record, err := model.GetChannelDiscountRecord(req.RecordId)
	if err != nil {
		common.ApiErrorMsg(c, "优惠记录不存在")
		return
	}
	kind := model.ChannelDiscountKindWindow
	if record.AmountQuota != 0 {
		kind = model.ChannelDiscountKindAmount
	}
	if err := validateChannelDiscountAdjustFields(kind, req); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	adjustments, err := model.ListChannelDiscountAdjustments(record.ChannelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	effective := model.ResolveChannelDiscountEffective(record, channelDiscountChain(adjustments, record.Id))
	if effective.Deleted {
		common.ApiErrorMsg(c, "记录已删除，不能修改")
		return
	}
	newStartAt, newEndAt := effective.StartAt, effective.EndAt
	if req.StartAt != nil {
		newStartAt = *req.StartAt
	}
	if req.EndAt != nil {
		newEndAt = *req.EndAt
	}
	if kind == model.ChannelDiscountKindWindow {
		if err := validateChannelDiscountWindow(newStartAt, newEndAt); err != nil {
			common.ApiErrorMsg(c, err.Error())
			return
		}
	}
	newAmountQuota := effective.AmountQuota
	if req.Amount != nil {
		quota, err := channelDiscountAmountToQuota(*req.Amount)
		if err != nil {
			common.ApiErrorMsg(c, err.Error())
			return
		}
		newAmountQuota = quota
	}
	newNote := effective.Note
	if req.Note != nil {
		newNote = strings.TrimSpace(*req.Note)
		if len(newNote) > 512 {
			common.ApiErrorMsg(c, "备注过长")
			return
		}
	}
	oldValue, err := common.Marshal(map[string]any{
		"start_at":     effective.StartAt,
		"end_at":       effective.EndAt,
		"amount_quota": effective.AmountQuota,
		"note":         effective.Note,
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	// 新值只携带本次修改的字段（指针叠加语义：缺失键=未修改）。
	newFields := map[string]any{}
	if req.StartAt != nil {
		newFields["start_at"] = newStartAt
	}
	if req.EndAt != nil {
		newFields["end_at"] = newEndAt
	}
	if req.Amount != nil {
		newFields["amount_quota"] = newAmountQuota
	}
	if req.Note != nil {
		newFields["note"] = newNote
	}
	newValue, err := common.Marshal(newFields)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	adjustment := &model.UpstreamAdjustmentRecord{
		ChannelId:    record.ChannelId,
		TargetType:   model.UpstreamAdjustTargetChannelDiscount,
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
	model.InitChannelCache()
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": adjustment})
}

type channelDiscountDeleteRequest struct {
	RecordId int    `json:"record_id"`
	Reason   string `json:"reason"`
}

// DeleteChannelDiscount 删除优惠：追加删除墓碑调整记录（NewValue={"deleted":true}），
// 档案与变更痕迹保留，生效值即刻失效（刷新渠道缓存）。历史日志如需修正走「重算」。
func DeleteChannelDiscount(c *gin.Context) {
	var req channelDiscountDeleteRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	if req.RecordId <= 0 || strings.TrimSpace(req.Reason) == "" {
		common.ApiErrorMsg(c, "record_id 无效或删除原因为空")
		return
	}
	record, err := model.GetChannelDiscountRecord(req.RecordId)
	if err != nil {
		common.ApiErrorMsg(c, "优惠记录不存在")
		return
	}
	adjustments, err := model.ListChannelDiscountAdjustments(record.ChannelId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	effective := model.ResolveChannelDiscountEffective(record, channelDiscountChain(adjustments, record.Id))
	if effective.Deleted {
		common.ApiErrorMsg(c, "记录已删除")
		return
	}
	oldValue, err := common.Marshal(map[string]any{
		"start_at":     effective.StartAt,
		"end_at":       effective.EndAt,
		"amount_quota": effective.AmountQuota,
		"note":         effective.Note,
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	newValue, err := common.Marshal(map[string]any{"deleted": true})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	adjustment := &model.UpstreamAdjustmentRecord{
		ChannelId:    record.ChannelId,
		TargetType:   model.UpstreamAdjustTargetChannelDiscount,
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
	model.InitChannelCache()
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": adjustment})
}

type channelDiscountRecalcRequest struct {
	ChannelId int   `json:"channel_id"`
	StartAt   int64 `json:"start_at"`
	EndAt     int64 `json:"end_at"`
	Restart   bool  `json:"restart"`
}

// StartChannelDiscountRecalc 发起异步重算：只创建任务行并立即返回 202 +
// 任务 id，绝不在请求内处理数据。累计始终从渠道第一条日志起，时间范围只
// 限制写回。同渠道已有活动任务时幂等返回；restart=true 全量重跑。
func StartChannelDiscountRecalc(c *gin.Context) {
	var req channelDiscountRecalcRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	task, err := service.StartChannelRecalc(req.ChannelId, req.StartAt, req.EndAt, req.Restart, c.GetString("username"))
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"success": true, "message": "", "data": task.ToResponse()})
}

// ListChannelDiscountRecalcJobs 渠道重算任务列表（进度/断点/跳过清单可查询）。
func ListChannelDiscountRecalcJobs(c *gin.Context) {
	channelId, err := strconv.Atoi(c.Query("channel_id"))
	if err != nil || channelId <= 0 {
		common.ApiErrorMsg(c, "channel_id 无效")
		return
	}
	tasks, err := service.ListChannelRecalcTasks(channelId, 20)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	responses := make([]model.SystemTaskResponse, 0, len(tasks))
	for _, task := range tasks {
		responses = append(responses, task.ToResponse())
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": responses})
}

type channelDiscountRecalcControlRequest struct {
	TaskId string `json:"task_id"`
	Action string `json:"action"` // pause/cancel/resume
}

// ControlChannelDiscountRecalc 暂停/取消/续跑重算任务。
func ControlChannelDiscountRecalc(c *gin.Context) {
	var req channelDiscountRecalcControlRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	task, err := service.ControlChannelRecalc(req.TaskId, req.Action, c.GetString("username"))
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": task.ToResponse()})
}
