package model

import (
	"context"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"gorm.io/gorm"
)

// CanvasBillingEnabled 控制受管渠道新任务准入。已冻结的任务按快照结算，不受开关切换影响。
func CanvasBillingEnabled() bool {
	return common.GetEnvOrDefaultBool("CANVAS_POINTS_BILLING", false)
}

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

// tokenBudget 按最贵的输入分量预留整个输入额度。命中、写入和普通输入互斥，不能重复冻结。
func (p CanvasPrice) tokenBudget(kind string, requested int64) (CanvasUsage, error) {
	var budget CanvasUsage
	if p.Input == nil || p.Output == nil {
		return budget, ErrCanvasPrice
	}
	input, err := CanvasTokenLimit(kind, "INPUT")
	if err != nil {
		return budget, err
	}
	output, err := CanvasTokenLimit(kind, "OUTPUT")
	if err != nil {
		return budget, err
	}
	if kind == "text" {
		if requested <= 0 || requested > output {
			return budget, ErrPointInput
		}
		output = requested
	}
	worst := &budget.Input
	maxPrice := new(big.Rat)
	for _, column := range []struct {
		rate  *string
		count *int64
	}{{p.Input, &budget.Input}, {p.CacheRead, &budget.CacheRead}, {p.CacheWrite, &budget.CacheWrite}} {
		if column.rate == nil {
			continue
		}
		value, err := canvasMoney(*column.rate, false)
		if err != nil {
			return budget, err
		}
		if value.Cmp(maxPrice) > 0 {
			worst = column.count
			maxPrice = value
		}
	}
	*worst, budget.Output = input, output
	return budget, nil
}

// canvasTerms 与任务共同入库，不在客户端协议中公开单价、冻结流水和利润信息。
type canvasTerms struct {
	Price          CanvasPrice
	Estimate       CanvasEstimate
	Batches        []canvasBatchPrice
	Actual         *CanvasEstimate `json:",omitempty"`
	FreezeRecordID int64
}

// profit 按实际使用的付费批次核算收入，免费领取和人工发放的折算价不计入实收。
func (t canvasTerms) profit(channelPaid string) (string, error) {
	cost, err := canvasMoney(channelPaid, false)
	if err != nil {
		return "", err
	}
	bill := t.Estimate
	if t.Actual != nil {
		bill = *t.Actual
	}
	actual, err := canvasComputedAmount(bill.billingAmount())
	if err != nil {
		return "", err
	}
	var usedFree bool
	paid := new(big.Rat)
	left := bill.Points
	for _, part := range t.Batches {
		if left == 0 {
			break
		}
		used := min(left, part.Points)
		if used <= 0 {
			return "", ErrPointInput
		}
		left -= used
		if part.Source == "register" || part.Source == "login" || part.Source == "admin" {
			usedFree = true
			continue
		}
		unit, ok := new(big.Rat).SetString(part.UnitPrice)
		if !ok || unit.Sign() <= 0 {
			return "", ErrPointInput
		}
		paid.Add(paid, unit.Mul(unit, big.NewRat(used, 1)))
	}
	if left != 0 {
		return "", ErrPointInput
	}
	if usedFree {
		actual = paid
	}
	return actual.Sub(actual, cost).FloatString(8), nil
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

// freezeCanvasCharge 在受理事务中按可信固定量或服务器指定的可执行 token 上限锁价。
func (r *CompatRequest) freezeCanvasCharge(tx *gorm.DB, usage CanvasUsage) error {
	if !CanvasMembershipReady() {
		return ErrDatabase
	}
	// 步骤1：先核实价格与可计量上限。未知用量等待确认，不调用上游。
	cfg, err := canvasPricing(tx)
	if err != nil {
		return err
	}
	price, err := cfg.rate(r.Model, r.Spec)
	if err != nil {
		return err
	}
	// 本地别名仍按其配置报价，但不得借别名把实际按 token 结算的模型改按秒冻结。
	if r.MeterModel != "" && r.MeterModel != r.Model {
		target, e := cfg.rate(r.MeterModel, r.Spec)
		if e != nil || target.Unit != price.Unit {
			return ErrCanvasPrice
		}
	}
	if r.ServiceID != ChannelServiceID || r.CredentialVersion > maxSiteChannelVersion || r.Kind != "image" && r.Kind != "video" && r.Kind != "text" {
		return ErrCanvasPending
	}
	detail := fmt.Sprintf("%d秒", usage.Output)
	if r.Kind == "image" {
		if usage.Output != 1 || usage.Input < 0 || usage.Input > dto.MaxImageN {
			return ErrPointInput
		}
		detail = fmt.Sprintf("输入%d张 · 输出%d张", usage.Input, usage.Output)
	}
	if r.Kind == "video" && price.Unit == "million_tokens" {
		// 输入视频标记只决定计价列。秒数和客户端提交的 token 数都不可作为上限。
		limit, e := CanvasTokenLimit("video", "")
		if e != nil {
			return e
		}
		if usage.Output < 1 || usage.Output > dto.MaxTaskDurationSeconds || usage.Input != 0 || usage.CacheRead != 0 || usage.CacheWrite != 0 ||
			usage.VideoWithoutInput != 0 || usage.VideoWithInput < 0 || usage.VideoWithInput > 1 {
			return ErrPointInput
		}
		if usage.VideoWithInput == 1 {
			usage = CanvasUsage{VideoWithInput: limit}
		} else {
			usage = CanvasUsage{VideoWithoutInput: limit}
		}
	} else if price.Unit == "million_tokens" {
		usage, err = price.tokenBudget(r.Kind, usage.Output)
		if err != nil {
			return err
		}
		if r.Kind == "text" {
			detail = fmt.Sprintf("文本生成 · 输出上限%d token", usage.Output)
		}
	} else if r.Kind == "video" && price.Unit == "second" && usage.VideoWithInput != 0 {
		return ErrCanvasPending
	} else if r.Kind == "text" || r.Kind == "image" && price.Unit != "image" || r.Kind == "video" && price.Unit != "second" {
		return ErrCanvasPrice
	}
	// 步骤2：先按订单补发到期权益，再锁定账户和有效批次，避免与定时补发逆序争锁。
	batches, err := canvasPricingBatches(tx, r.UserID, true)
	if err != nil {
		return err
	}
	batches = canvasModelBatches(batches, r.Model)
	terms, err := cfg.estimate(CanvasEstimateRequest{Model: r.Model, Spec: r.Spec, Usage: usage}, batches)
	if err != nil {
		return err
	}
	if !terms.Estimate.Sufficient {
		return ErrPointBalance
	}
	// 步骤3：冻结时账本复核到期余额。过期边界若批次已切换则整体回滚。
	if r.Spec != "" {
		detail = r.Spec + " · " + detail
	}
	cmd := PointCommand{Canvas: true, Action: "freeze", RequestKey: "canvas_hold_" + r.PublicID(),
		TaskID: r.PublicID(), TaskType: r.Kind, Model: r.Model, Project: r.MeterProject, Detail: detail,
		PricedBatches: batches[:len(terms.Batches)], Amount: terms.Estimate.Points}
	result, err := ledgerOn(tx).Apply(r.UserID, r.UserID, cmd)
	if err != nil {
		return err
	}
	// 步骤4：与原请求一起写入不可变快照。在途任务和重试都不会重算。
	terms.FreezeRecordID = result.Entry.ID
	// 实耗可能把一列预算分散到三列。为分量的额外位数预留空间，避免 MySQL TEXT 结算时截断。
	final := terms
	final.Actual = &terms.Estimate
	raw, err := common.Marshal(final)
	if err != nil || len(raw) > 65535-64 {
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
	case "release":
		out.Status, out.ReturnedPoints = "refunded", terms.Estimate.Points
	case "settle":
		out.Status, out.ChargedPoints = "settled", rec.Amount
		if terms.Price.Unit == "million_tokens" {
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
