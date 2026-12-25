package model

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"gorm.io/gorm"
)

// canvasImageClass 对齐工作台 lib/image-size.ts 的像素预算和 8 像素取整。
// 只识别能还原的规格。4K 非方图会受最长边 4096 限制，原尺寸仍为发往渠道的实际参数。
func canvasImageClass(spec string) string {
	width, height, ok := strings.Cut(strings.ToLower(spec), "x")
	if !ok {
		return ""
	}
	w, e1 := strconv.Atoi(width)
	h, e2 := strconv.Atoi(height)
	if e1 != nil || e2 != nil || w < 512 || h < 512 || w > 4096 || h > 4096 || w%8 != 0 || h%8 != 0 {
		return ""
	}
	if max(w, h) == 4096 {
		return "4K"
	}
	for _, side := range []int{1024, 1536, 2048, 3072} {
		if (w-4)*(h-4) <= side*side && side*side <= (w+4)*(h+4) {
			if side == 1536 {
				return "1.5K"
			}
			return strconv.Itoa(side/1024) + "K"
		}
	}
	return ""
}

// CanvasTokenLimit 读取运营已核实的渠道硬上限，不能从客户端自报用量推断。非法配置不降级。
func CanvasTokenLimit(kind, column string) (int64, error) {
	if column != "" {
		column += "_"
	}
	key := "CANVAS_" + strings.ToUpper(kind) + "_MAX_" + column + "TOKENS"
	limit, err := strconv.ParseUint(common.GetEnvOrDefaultString(key, ""), 10, 30)
	if err != nil || limit == 0 {
		return 0, ErrCanvasPending
	}
	return int64(limit), nil
}

// canvasTerms 与任务共同入库，不在客户端协议中公开单价、冻结流水和利润信息。
type canvasTerms struct {
	Async          bool            `json:",omitempty"`
	ReferenceVideo bool            `json:",omitempty"`
	TextMinimum    bool            `json:",omitempty"` // 仅新文本任务锁定最低一分，历史快照仍按原规则结算。
	Prices         []CanvasPrice   `json:",omitempty"`
	Parts          []CanvasPortion `json:",omitempty"`
	Price          CanvasPrice
	Estimate       CanvasEstimate
	Batches        []canvasBatchPrice
	Actual         *CanvasEstimate `json:",omitempty"`
	FreezeRecordID int64
}

// CanvasCharge 展示本人单镜头任务的冻结、实扣或退回，不接受手动结算。
type CanvasCharge struct {
	TaskID         string          `json:"task_id"`
	Status         string          `json:"status"`
	ChargedPoints  int64           `json:"charged_points,string"`
	ReturnedPoints int64           `json:"returned_points,string"`
	Estimate       CanvasEstimate  `json:"estimate"`
	Actual         *CanvasEstimate `json:"actual,omitempty"`
}

// freezeCanvasCharge 按实际请求类型和计量锁定预扣与结算规则，任一环节失败均由受理事务回滚。
func (r *CompatRequest) freezeCanvasCharge(tx *gorm.DB, usage CanvasUsage) error {
	if !CanvasMembershipReady() {
		return ErrDatabase
	}
	if r.ServiceID != ChannelServiceID || r.CredentialVersion > maxSiteChannelVersion {
		return ErrCanvasPending
	}
	cfg, err := canvasPricing(tx)
	if err != nil {
		return err
	}
	// 别名与真实模型必须同一计量模式，先于用户余额判断，避免将配置错误误报成余额不足。
	if r.MeterModel != "" && r.MeterModel != r.Model && r.Spec != "" {
		price, e := cfg.rate(r.Model, r.Spec)
		target, te := cfg.rate(r.MeterModel, r.Spec)
		if e != nil || te != nil || price.pricingMode() != target.pricingMode() {
			return ErrCanvasPrice
		}
	}
	pre := usage
	if r.Kind == "image" {
		// 图片模型也可以采用 Token 价表。参考图和出图张数不能混入文本 Token。
		price, e := cfg.rate(r.Model, r.Spec)
		if e != nil {
			return e
		}
		if price.pricingMode() == "token" {
			pre = CanvasUsage{Input: r.PromptTokens}
		}
	}
	// 步骤1：按同一时点和会员资格过滤，计算所有能补扣的批次。
	batches, err := canvasPricingBatches(tx, r.UserID, true)
	if err != nil {
		return err
	}
	terms, err := cfg.precharge(CanvasEstimateRequest{Model: r.Model, Spec: r.Spec, Usage: pre}, canvasModelBatches(batches, r.Model))
	if err != nil {
		return err
	}
	terms.ReferenceVideo = usage.VideoWithInput > 0
	terms.Async = r.Async
	mode := terms.Price.pricingMode()
	if r.Kind == "video" && (mode != "video_token" && mode != "second" && mode != "second_io") || r.Kind == "image" && mode != "image" && mode != "token" || r.Kind == "text" && mode != "token" || r.Kind != "text" && r.Kind != "video" && r.Kind != "image" {
		return ErrCanvasPrice
	}
	if r.MeterModel != "" && r.MeterModel != r.Model && r.Spec == "" {
		target, e := cfg.rate(r.MeterModel, terms.Price.Spec)
		if e != nil || target.pricingMode() != mode {
			return ErrCanvasPrice
		}
	}
	if r.Kind == "text" {
		roundedToZero := terms.Estimate.Points == 0
		terms.applyTextMinimum()
		if roundedToZero && terms.Estimate.Sufficient {
			common.SysLog(fmt.Sprintf("画布文本最低预扣试算 task=%s amount=%s points=%d", r.PublicID(), terms.Estimate.Amount, terms.Estimate.Points))
		}
	}
	if !terms.Estimate.Sufficient {
		return ErrPointBalance
	}
	// 步骤2：直接用各批分配结果过账，避免跳过的高单价批次被按积分总数重复分配。
	var account PointAccount
	if err = lockForUpdate(tx).Where("user_id=?", r.UserID).First(&account).Error; err != nil {
		return err
	}
	detail := fmt.Sprintf("%s · %d秒", terms.Price.Spec, usage.Output)
	switch r.Kind {
	case "image":
		detail = fmt.Sprintf("%s · 输入%d张 · 输出%d张", r.Spec, usage.Input, usage.Output)
	case "text":
		detail = fmt.Sprintf("文本生成 · 预扣%d token", terms.Estimate.Usage.Input)
	}
	rec := PointRecord{PointAudit: pointAudit(strconv.Itoa(r.UserID)), UserID: r.UserID, Action: "debit", RequestKey: "canvas_hold_" + r.PublicID(), TaskID: r.PublicID(), Async: r.Async, TaskType: r.Kind, Model: r.Model, Project: r.MeterProject, Detail: detail, Amount: terms.Estimate.Points, Delta: -terms.Estimate.Points}
	rec.CreateTime = tx.NowFunc().UTC()
	var flows []PointFlow
	for _, part := range terms.Parts {
		if part.ExpiresAt > 0 && part.ExpiresAt <= rec.CreateTime.Unix() {
			return ErrPointConflict
		}
		flows = append(flows, PointFlow{PointBatchID: part.BatchID, Delta: -part.Points, Due: part.Due, Paid: part.Paid})
	}
	if err = account.post(tx, &rec, flows); err != nil {
		return err
	}
	// 步骤3：金额、批次名单与所有规格一次持久化，给最终实际用量预留空间。
	terms.FreezeRecordID = rec.ID
	raw, err := common.Marshal(terms)
	if err != nil || len(raw) > 65535-2048 {
		return ErrPointInput
	}
	r.CanvasTerms = &ConfigJSON[canvasTerms]{Data: terms}
	return tx.Model(r).UpdateColumn("canvas_terms", r.CanvasTerms).Error
}

// finishCanvasCharge 只在赢得终态更新后执行，未计费的历史记录始终不动账。
func (r CompatRequest) finishCanvasCharge(tx *gorm.DB, success bool, actual ...*CanvasUsage) error {
	if r.CanvasTerms == nil {
		return nil
	}
	terms := r.CanvasTerms.Data
	if len(terms.Prices) > 0 {
		return r.settleCanvas(tx, success, actual...)
	}
	cmd := PointCommand{Canvas: true, Action: "release", RequestKey: "canvas_return_" + r.PublicID(), DebitRecordID: terms.FreezeRecordID}
	if success {
		if len(actual) > 1 {
			return ErrPointInput
		}
		cmd.Action, cmd.RequestKey, cmd.Amount = "settle", "canvas_settle_"+r.PublicID(), terms.Estimate.Points
		if len(actual) == 1 && actual[0] != nil {
			if terms.Price.Unit != "million_tokens" {
				return ErrPointInput
			}
			usage, upper := *actual[0], terms.Estimate.Usage
			// 普通输入与缓存共用一个上限，先逐列校验再相加，杜绝上游伪大整数引起的溢出。
			ceiling := upper.Input + upper.CacheRead + upper.CacheWrite
			if usage.Input < 0 || usage.CacheRead < 0 || usage.CacheWrite < 0 ||
				usage.Input > ceiling || usage.CacheRead > ceiling || usage.CacheWrite > ceiling ||
				usage.Input+usage.CacheRead+usage.CacheWrite > ceiling || usage.Output > upper.Output ||
				usage.VideoWithInput > upper.VideoWithInput || usage.VideoWithoutInput > upper.VideoWithoutInput {
				return ErrPointConflict
			}
			// 先锁定真实计量和最终金额，再按原批次前缀实扣，末批起的多余冻结由账本原路释放。
			final := terms.Estimate
			final.Usage = usage
			amount, err := terms.Price.amount(usage)
			if err != nil {
				return err
			}
			final.setAmount(amount, terms.Estimate.ExactAmount != "")
			points, _, sufficient, err := canvasCost(final.billingAmount(), terms.Batches)
			if err != nil {
				return err
			}
			if !sufficient || points > terms.Estimate.Points {
				return ErrPointConflict
			}
			final.Points = points
			cmd.Amount, terms.Actual = points, &final
			if err := tx.Model(&r).UpdateColumn("canvas_terms", &ConfigJSON[canvasTerms]{Data: terms}).Error; err != nil {
				return err
			}
		} else if terms.Price.Unit == "million_tokens" {
			return ErrCanvasPending
		}
	}
	_, err := ledgerOn(tx).Apply(r.UserID, r.UserID, cmd)
	return err
}

// ReadCanvasCharge 仅查本人任务快照及唯一结算凭证。网络中断且上游受理未知时保留冻结，禁止重复派单。
func ReadCanvasCharge(ctx context.Context, uid int, id int64) (CanvasCharge, error) {
	var r CompatRequest
	db := DB.WithContext(ctx)
	res := db.Select("id", "create_time", "state", "canvas_terms").Where("id=? AND user_id=? AND deleted=0", id, uid).Limit(1).Find(&r)
	if res.Error != nil {
		return CanvasCharge{}, res.Error
	}
	if res.RowsAffected == 0 || r.CanvasTerms == nil {
		return CanvasCharge{}, ErrCanvasNotFound
	}
	terms := r.CanvasTerms.Data
	out := CanvasCharge{TaskID: r.PublicID(), Status: "frozen", Estimate: terms.Estimate}
	var rec PointRecord
	if err := db.Select("action", "amount").Where("user_id=? AND debit_record_id=?", uid, terms.FreezeRecordID).Limit(1).Find(&rec).Error; err != nil {
		return CanvasCharge{}, err
	}
	switch rec.Action {
	case "release", "refund":
		out.Status, out.ReturnedPoints = "refunded", terms.Estimate.Points
	case "settle":
		out.Status, out.ChargedPoints = "settled", rec.Amount
		if terms.Actual != nil {
			out.Actual = terms.Actual
		}
		if rec.Amount < terms.Estimate.Points {
			out.Status, out.ReturnedPoints = "partial", terms.Estimate.Points-rec.Amount
		}
	default:
		if r.State != "accepted" && (r.State != "running" || time.Since(r.CreateTime) > modelclient.Timeout()+time.Minute) {
			out.Status = "review"
		}
	}
	return out, nil
}
