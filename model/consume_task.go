package model

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// dueConsumption 统一调度探测与事务内领取的候选范围。探测不能赋予执行权。
func dueConsumption(tx *gorm.DB, now int64) *gorm.DB {
	return tx.Model(&ConsumeOrder{}).Where("status IN ? AND next_check<=?", []string{"queued", "submitting", "accepted", "generating", "unknown"}, now)
}

// ConsumptionDue 只读取首条符合条件的主键，空队列不锁计费配置。
func ConsumptionDue(ctx context.Context) (bool, error) {
	var row ConsumeOrder
	q := dueConsumption(DB.WithContext(ctx), time.Now().Unix()).Select("id").Limit(1).Find(&row)
	return q.RowsAffected > 0, q.Error
}

// ClaimConsumption 单次领取提交权或查询租约。过期的提交租约只能进入未知，禁止重发。
func ClaimConsumption(ctx context.Context) (ConsumeOrder, error) {
	return claimConsumption(ctx, true)
}

// ClaimHistoricalConsumption 在渠道接管后仅处理已受理和已过期的旧任务。
func ClaimHistoricalConsumption(ctx context.Context) (ConsumeOrder, error) {
	return claimConsumption(ctx, false)
}

// claimConsumption 依据当前模式决定是否允许派发，未派发的旧任务仍可取消或按原规则到期。
func claimConsumption(ctx context.Context, dispatch bool) (ConsumeOrder, error) {
	var o ConsumeOrder
	err := billingTx(ctx, func(tx *gorm.DB, _ *BillingConfig) error {
		now := time.Now().Unix()
		q := dueConsumption(tx, now).Order("next_check,id").Limit(1).Find(&o)
		if q.Error != nil || o.ID == 0 {
			return q.Error
		}
		o.UpdateBy = "system"
		if o.Status == "queued" {
			if now < o.Deadline {
				if !dispatch {
					o.NextCheck = o.Deadline
					return tx.Save(&o).Error
				}
				o.NextCheck = now + 300
				return o.transition(tx, "submitting")
			}
			// 只释放完整日志可证尚未派发的排队单。缺少证据与受理未知均保留冻结。
			var states []string
			if err := tx.Model(&ConsumeLog{}).Where("consume_order_id=?", o.ID).Order("id").Pluck("status", &states).Error; err != nil {
				return err
			}
			if o.FreezeID > 0 && o.RecordID == 0 && o.Upstream == "" && o.TaskRef == nil && slices.Equal(states, []string{"pending", "frozen", "queued"}) {
				o.Issue = "expired before dispatch"
				return o.finish(tx, false)
			}
		}
		if o.Status == "submitting" {
			o.NextCheck = o.Deadline
			o.Issue = "submission interrupted"
			return o.transition(tx, "unknown")
		}
		if now >= o.Deadline {
			o.Issue = "reconciliation required"
			common.SysError(fmt.Sprintf("billing reconciliation required order=%d", o.ID))
			return o.transition(tx, "review")
		}
		if o.Status == "unknown" {
			o.NextCheck = o.Deadline
			return tx.Save(&o).Error
		}
		o.NextCheck = now + 60
		if o.Status == "accepted" {
			return o.transition(tx, "generating")
		}
		return tx.Save(&o).Error
	})
	return o, err
}

// RecordConsumption 仅供后台使用，按当前提交权核对结果，不接受客户端成功信号。
func RecordConsumption(ctx context.Context, job ConsumeOrder, state, task string, urls []string) error {
	return recordConsumption(ctx, job, state, task, urls, false, -1, -1)
}

// RecordCanvasConsumption 仅由服务端工作流适配器回传结果，未提供可信用量时传入 -1。
func RecordCanvasConsumption(ctx context.Context, job ConsumeOrder, state, task string, outputs []string, inputTokens, outputTokens int64) error {
	return recordConsumption(ctx, job, state, task, outputs, true, inputTokens, outputTokens)
}

// recordConsumption 校验任务所属业务和本次租约，在同一事务保存成果与结算。
func recordConsumption(ctx context.Context, job ConsumeOrder, state, task string, urls []string, canvas bool, inputTokens, outputTokens int64) error {
	return billingTx(ctx, func(tx *gorm.DB, _ *BillingConfig) error {
		var o ConsumeOrder
		if err := tx.First(&o, job.ID).Error; err != nil {
			return err
		}
		if (o.Terms.Data.Business == "canvas") != canvas || o.Status != job.Status || o.NextCheck != job.NextCheck || o.Status != "submitting" && o.Status != "generating" {
			return ErrPointConflict
		}
		o.NextCheck = time.Now().Unix() + 3
		switch state {
		case "unknown":
			o.Issue = "acceptance unknown"
			o.NextCheck = o.Deadline
			common.SysError(fmt.Sprintf("billing status unknown order=%d", o.ID))
			return o.transition(tx, "unknown")
		case "waiting":
			if o.Status != "generating" {
				return ErrOperation
			}
			return tx.Save(&o).Error
		case "accepted":
			if o.Status != "submitting" || task == "" {
				return ErrOperation
			}
			ref := taskReference(o.Service, task)
			o.Upstream = task
			o.TaskRef = &ref
			return o.transition(tx, "accepted")
		case "failure":
			o.Issue = "upstream rejected or failed"
			return o.finish(tx, false)
		case "success":
			if len(urls) == 0 || o.Capability == "image" && int64(len(urls)) != o.Quantity || o.Capability == "video" && len(urls) != 1 {
				return ErrOperation
			}
			if canvas {
				if o.Capability != "image" && len(urls) != 1 {
					return ErrOperation
				}
				for _, item := range urls {
					if strings.TrimSpace(item) == "" {
						return ErrOperation
					}
				}
				if o.Capability == "audio" {
					var err error
					urls, err = persistCanvasAudio(tx, o, urls)
					if err != nil {
						return err
					}
				}
				body, err := common.Marshal(urls)
				if err != nil || len(body) > 65000 {
					o.Issue = "result exceeds storage limit"
					return o.transition(tx, "review")
				}
				o.Results.Data = urls
				if o.Terms.Data.Unit == "token" {
					o.InputTokens, o.OutputTokens = inputTokens, outputTokens
					if _, err := o.tokenSettlement(); err != nil {
						o.Issue = "missing or out of range token usage"
						common.SysError(fmt.Sprintf("billing usage review required order=%d", o.ID))
						return o.transition(tx, "review")
					}
				}
				return o.finish(tx, true)
			}
			// 与账本同事务写入导演结果。回滚时不会留下可被活动扫描的伪成功行。
			now := time.Now().Unix()
			for _, result := range urls {
				if o.Terms.Data.Business == "workbench" {
					break
				}
				if o.Capability == "image" {
					g := DirectorImageGeneration{UserID: o.UserID, CreatedAt: now, UpdatedAt: now, Status: DirectorGenStatusSuccess, Prompt: o.Prompt, Model: o.Model, ImageType: "text", Size: o.Terms.Data.Spec, ImageURL: result, CompletedAt: &now}
					if err := tx.Create(&g).Error; err != nil {
						return err
					}
					o.GenerationIDs.Data = append(o.GenerationIDs.Data, g.ID)
				} else {
					g := DirectorVideoGeneration{UserID: o.UserID, CreatedAt: now, UpdatedAt: now, Status: DirectorGenStatusSuccess, Prompt: o.Prompt, Model: o.Model, TaskID: o.Upstream, Duration: int(o.Quantity), Resolution: o.Terms.Data.Spec, VideoURL: result, CompletedAt: &now}
					if err := tx.Create(&g).Error; err != nil {
						return err
					}
					o.GenerationIDs.Data = append(o.GenerationIDs.Data, g.ID)
				}
			}
			o.Results.Data = urls
			return o.finish(tx, true)
		}
		return ErrOperation
	})
}

// taskReference 防止同服务同一上游任务被两张消费订单认领。
func taskReference(service, task string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(service+"|"+task)))
}

// OrderDecision 手工核账必须提供独立证据编号及原因，仅在异常状态允许。
type OrderDecision struct {
	InputTokens, OutputTokens   int64
	ID                          int64 `json:",string"`
	RequestID, Reason, Evidence string
	Confirm                     bool
}

// DecideOrder 用户仅可取消尚未提交的本人任务，管理端异常处理走相同结算事务。
func DecideOrder(ctx context.Context, actor *User, action string, d OrderDecision) error {
	if actor == nil || actor.Id <= 0 || d.ID <= 0 || !d.Confirm || !codePattern.MatchString(d.RequestID) || strings.TrimSpace(d.Reason) == "" || len(d.Reason) > 500 {
		return ErrOperation
	}
	return billingTx(ctx, func(tx *gorm.DB, _ *BillingConfig) error {
		if action != "cancel" {
			if err := operationActor(tx, actor, 10); err != nil {
				return err
			}
			if !codePattern.MatchString(d.Evidence) {
				return ErrOperation
			}
		}
		var o ConsumeOrder
		if err := tx.First(&o, d.ID).Error; err != nil {
			return err
		}
		prior := o.Status
		// 人工核实可能替代上游异常用量，审计同时保留核实前后的数字。
		var before any = prior
		if o.Terms.Data.Unit == "token" {
			before = struct {
				Status                    string
				InputTokens, OutputTokens int64
			}{prior, o.InputTokens, o.OutputTokens}
		}
		o.UpdateBy = strconv.Itoa(actor.Id)
		switch action {
		case "cancel":
			if actor.Id != o.UserID || prior != "queued" {
				return ErrOperation
			}
			o.Issue = "cancelled before dispatch"
			if err := o.finish(tx, false); err != nil {
				return err
			}
		case "query":
			if prior != "review" || o.Upstream == "" {
				return ErrOperation
			}
			o.NextCheck = 0
			o.Deadline = time.Now().Unix() + 1800
			o.Issue = ""
			if err := o.transition(tx, "accepted"); err != nil {
				return err
			}
		case "refund", "settle":
			if prior != "review" && prior != "unknown" {
				return ErrOperation
			}
			if action == "settle" && o.Terms.Data.Unit == "token" {
				o.InputTokens, o.OutputTokens = d.InputTokens, d.OutputTokens
			}
			o.Issue = "reconciled " + d.Evidence
			if err := o.finish(tx, action == "settle"); err != nil {
				return err
			}
		default:
			return ErrOperation
		}
		return auditOperation(tx, actor, "billing_"+action, fmt.Sprint("order/", o.ID), d.Reason, d.RequestID, before, struct {
			Status, Evidence                             string
			InputTokens, OutputTokens, Settled, Returned int64
		}{o.Status, d.Evidence, o.InputTokens, o.OutputTokens, o.Settled, o.Returned})
	})
}
