package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/shopspring/decimal"
)

// 渠道重算（异步后台任务）：按新口径从渠道第一条日志起按 id 升序重放
// 渠道应收/余额抵扣/渠道实收，写回日志 other.admin_info 快照、任务快照列
// 与 quota_data 聚合列，收尾把渠道行计数器重置为按序重建值。
// 绝不触碰下游用户计费金额（quota/subscription_quota 等）与日志原始内容。
//
// 口径：
//   - 渠道应收 = 官方价基准 × 因子；行时间落在渠道任一「未优惠时间」窗口内
//     因子 1（100% 官方价），否则按渠道当前进货折扣（缺失键的行不重定价，
//     按既有快照参与累计）；启用分时计价的模型按行时间判定忙闲，空闲时段
//     因子再乘 UpstreamOffpeakFactor（窗口内同样生效，与热路径同口径）；
//   - 官方价基准优先取日志自带 upstream_official_quota 快照（带符号）；
//     老日志无快照（或快照带 official_backfilled 标记，属可重推的估算值）时
//     按 tokens × 当前模型官方价反推（按次价优先，否则与实时计费同口径：
//     ((prompt−缓存读−缓存写) + 缓存读×缓存倍率 + 缓存写×缓存写入倍率
//     + completion×补全倍率)×模型倍率；Claude 语义 prompt 本就不含缓存不剔除；
//     忽略官方价历史变动，用户已确认）。反推快照打 official_backfilled 标记，
//     后续重算可重新反推修正；缺 tokens/价格的行留空并输出清单，绝不凭空补记；
//   - 余额抵扣按序重放：抵扣前余额 = max(0, B − 之前累计应收)，
//     本行抵扣 = min(应收, 余额)；退款冲销行按原消费行快照精确回补抵扣；
//   - 每行从基准重算（非增量叠加），天然幂等：重复执行结果一致。
//
// 限流与断点：id 游标分批（250 行/批 + 批间 100ms），单次运行连续重放到
// 渠道最后一条日志，无行数上限、无需前端反复续跑；每批落库断点（累计应收/
// 已抵扣/游标），暂停/取消/进程重启均从断点继续（租约过期的重算任务自动
// 重排队续跑）。累计始终从渠道第一条日志起（UI 时间范围只限制写回）。
// 同渠道活动任务去重（active_key + per-channel 锁组）；跨渠道最多同时
// 运行 channelRecalcMaxConcurrent 个重算，保护日志库负载。
// 收尾在渠道行锁内重置计数器，并宽限重读游标之后的新增行快照合计，
// 覆盖运行期间热路径写入的行（不重不漏）。ClickHouse 日志库无稳定主键，
// 不支持重算（创建任务时拒绝）。

const (
	channelRecalcBatchSize     = 250
	channelRecalcBatchPause    = 100 * time.Millisecond
	channelRecalcSkippedLimit  = 200
	channelRecalcFinalizeGrace = 2 * time.Second
	channelRecalcMaxConcurrent = 2

	ChannelRecalcControlRun    = "run"
	ChannelRecalcControlPause  = "pause"
	ChannelRecalcControlCancel = "cancel"

	ChannelRecalcPhaseRunning    = "running"
	ChannelRecalcPhasePaused     = "paused"
	ChannelRecalcPhaseCancelled  = "cancelled"
	ChannelRecalcPhaseIncomplete = "incomplete" // 历史断点（旧版单次限额产物），仍可续跑
	ChannelRecalcPhaseCompleted  = "completed"
)

type channelRecalcHandler struct{}

func (channelRecalcHandler) Type() string { return model.SystemTaskTypeChannelRecalc }

// MaxRunning 跨渠道全局并发上限：同一时刻最多重算两个渠道。
func (channelRecalcHandler) MaxRunning() int { return channelRecalcMaxConcurrent }

// LockGroupForTask 每渠道一把锁：同渠道跨节点互斥，不同渠道可并行。
func (channelRecalcHandler) LockGroupForTask(task *model.SystemTask) string {
	payload := ChannelRecalcPayload{}
	if err := task.DecodePayload(&payload); err == nil && payload.ChannelId > 0 {
		return fmt.Sprintf("channel_recalc:%d", payload.ChannelId)
	}
	return model.SystemTaskTypeChannelRecalc
}

func (channelRecalcHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	// 结束后立即唤醒 runner 认领排队中的下一个渠道重算（不必等空闲轮询）。
	defer notifySystemTaskRunner()
	runChannelRecalcTask(ctx, task, runnerID)
}

func init() {
	RegisterSystemTaskHandler(channelRecalcHandler{})
}

// ChannelRecalcPayload 任务参数兼控制通道（每批重读，暂停/取消立即响应）。
// StartAt/EndAt 只限制写回范围（0=不限）；累计始终从渠道第一条日志起。
type ChannelRecalcPayload struct {
	ChannelId int    `json:"channel_id"`
	StartAt   int64  `json:"start_at"`
	EndAt     int64  `json:"end_at"`
	Control   string `json:"control"`
	CreatedBy string `json:"created_by"`
}

// ChannelRecalcSkippedRow 无法重定价的行（留空，绝不凭空补记）。
type ChannelRecalcSkippedRow struct {
	LogId     int    `json:"log_id"`
	RequestId string `json:"request_id,omitempty"`
	TaskId    string `json:"task_id,omitempty"`
	ModelName string `json:"model_name,omitempty"`
	Reason    string `json:"reason"`
}

// ChannelRecalcState 每批落库的断点：LastId（游标 cursor）之前的行已重放，
// SourceMaxId（cutoff）是发起时刻的日志最大 id（进度基准，不限制重放范围），
// ReceivableCum/DeductedCum 是按序重建的累计值，续跑据此继续。
// Total 为发起时刻 cutoff 内的日志总行数（进度分母，续跑保持不变）。
type ChannelRecalcState struct {
	Phase         string                    `json:"phase"`
	ChannelId     int                       `json:"channel_id"`
	LastId        int                       `json:"last_id"`
	SourceMaxId   int                       `json:"source_max_id"`
	Total         int                       `json:"total"`
	Processed     int                       `json:"processed"`
	Updated       int                       `json:"updated"`
	TasksUpdated  int                       `json:"tasks_updated"`
	StatsUpdated  int                       `json:"stats_updated"`
	ReceivableCum int64                     `json:"receivable_cum"`
	DeductedCum   int64                     `json:"deducted_cum"`
	Skipped       []ChannelRecalcSkippedRow `json:"skipped"`
	SkippedTotal  int                       `json:"skipped_total"`
	Progress      int                       `json:"progress"`
	LastError     string                    `json:"last_error"`
	CreatedBy     string                    `json:"created_by"`
	StartedAt     int64                     `json:"started_at"`
	FinishedAt    int64                     `json:"finished_at"`
}

type ChannelRecalcResult struct {
	Phase         string                    `json:"phase"`
	HasMore       bool                      `json:"has_more"`
	ChannelId     int                       `json:"channel_id"`
	LastId        int                       `json:"last_id"`
	Total         int                       `json:"total"`
	Processed     int                       `json:"processed"`
	Updated       int                       `json:"updated"`
	TasksUpdated  int                       `json:"tasks_updated"`
	StatsUpdated  int                       `json:"stats_updated"`
	ReceivableCum int64                     `json:"receivable_cum"`
	DeductedCum   int64                     `json:"deducted_cum"`
	Skipped       []ChannelRecalcSkippedRow `json:"skipped"`
	SkippedTotal  int                       `json:"skipped_total"`
	LastError     string                    `json:"last_error"`
	CreatedBy     string                    `json:"created_by"`
	StartedAt     int64                     `json:"started_at"`
	FinishedAt    int64                     `json:"finished_at"`
}

// channelRecalcStatKey quota_data 聚合行键（与 LogQuotaData 落桶口径一致）。
type channelRecalcStatKey struct {
	userID   int
	username string
	model    string
	hour     int64
	group    string
	tokenID  int
}

// channelRecalcTaskUpdate 任务快照列同步值（以预扣消费行为准）。
type channelRecalcTaskUpdate struct {
	paid       int64
	ratio      float64
	receivable int64
	deducted   int64
}

func runChannelRecalcTask(ctx context.Context, task *model.SystemTask, runnerID string) {
	payload := ChannelRecalcPayload{}
	if err := task.DecodePayload(&payload); err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	if payload.ChannelId <= 0 {
		failSystemTask(task, runnerID, errors.New("channel_id 无效"))
		return
	}
	if payload.StartAt > 0 && payload.EndAt > 0 && payload.EndAt < payload.StartAt {
		failSystemTask(task, runnerID, errors.New("结束时间不能早于开始时间"))
		return
	}
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		failSystemTask(task, runnerID, errors.New("ClickHouse 日志库无稳定主键，暂不支持渠道重算"))
		return
	}
	state := ChannelRecalcState{}
	if err := task.DecodeState(&state); err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	if state.StartedAt == 0 {
		state.StartedAt = common.GetTimestamp()
	}
	if state.Skipped == nil {
		state.Skipped = make([]ChannelRecalcSkippedRow, 0)
	}
	state.ChannelId = payload.ChannelId
	if payload.CreatedBy != "" {
		state.CreatedBy = payload.CreatedBy
	}
	state.Phase = ChannelRecalcPhaseRunning
	state.LastError = ""

	credit := model.GetChannelDiscountCredit(payload.ChannelId)
	discounts, err := model.GetChannelUpstreamDiscountsRaw(payload.ChannelId)
	if err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	offpeakList, err := model.GetChannelUpstreamOffpeakModelsRaw(payload.ChannelId)
	if err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	offpeakModels := make(map[string]bool, len(offpeakList))
	for _, name := range offpeakList {
		offpeakModels[name] = true
	}
	if len(discounts) == 0 && len(offpeakModels) == 0 && credit.TotalQuota == 0 && len(credit.Windows) == 0 {
		// 渠道无任何折扣/优惠配置：无快照可重算，直接完成（不触碰计数器）。
		finishChannelRecalc(ctx, task, runnerID, &state, ChannelRecalcPhaseCompleted, false)
		return
	}
	if state.SourceMaxId == 0 {
		if err := model.LOG_DB.Model(&model.Log{}).
			Where("channel_id = ? AND type IN (?, ?)", payload.ChannelId, model.LogTypeConsume, model.LogTypeRefund).
			Select("COALESCE(MAX(id), 0)").Scan(&state.SourceMaxId).Error; err != nil {
			failSystemTask(task, runnerID, err)
			return
		}
	}
	if state.Total == 0 && state.SourceMaxId > 0 {
		// 进度分母：发起时刻 cutoff 内的日志总行数（channel_id 索引计数，
		// 一次性成本；续跑保持原值，processed/total 即真实进度）。
		var total int64
		if err := model.LOG_DB.Model(&model.Log{}).
			Where("channel_id = ? AND type IN (?, ?) AND id <= ?", payload.ChannelId, model.LogTypeConsume, model.LogTypeRefund, state.SourceMaxId).
			Count(&total).Error; err != nil {
			failSystemTask(task, runnerID, err)
			return
		}
		state.Total = int(total)
	}
	if err := model.UpdateSystemTaskState(task.TaskID, runnerID, state); err != nil {
		logSystemTaskLockError(ctx, task, err)
		return
	}

	deltas := make(map[channelRecalcStatKey]int64)
	taskUpdates := make(map[string]channelRecalcTaskUpdate)

	for {
		if err := ctx.Err(); err != nil {
			failSystemTask(task, runnerID, err)
			return
		}
		// 每批重读任务行：响应暂停/取消控制（主键查询，成本可忽略）。
		latest, err := model.GetSystemTaskByTaskID(task.TaskID)
		if err != nil || latest == nil {
			failSystemTask(task, runnerID, fmt.Errorf("重读重算任务失败: %v", err))
			return
		}
		if err := latest.DecodePayload(&payload); err != nil {
			failSystemTask(task, runnerID, err)
			return
		}
		switch payload.Control {
		case ChannelRecalcControlPause:
			applyChannelRecalcSideEffects(&state, payload.ChannelId, deltas, taskUpdates)
			finishChannelRecalc(ctx, task, runnerID, &state, ChannelRecalcPhasePaused, false)
			return
		case ChannelRecalcControlCancel:
			applyChannelRecalcSideEffects(&state, payload.ChannelId, deltas, taskUpdates)
			finishChannelRecalc(ctx, task, runnerID, &state, ChannelRecalcPhaseCancelled, false)
			return
		}

		logs := make([]*model.Log, 0, channelRecalcBatchSize)
		if err := model.LOG_DB.Model(&model.Log{}).
			Where("channel_id = ? AND type IN (?, ?) AND id > ?", payload.ChannelId, model.LogTypeConsume, model.LogTypeRefund, state.LastId).
			Order("id").Limit(channelRecalcBatchSize).Find(&logs).Error; err != nil {
			failSystemTask(task, runnerID, err)
			return
		}
		if len(logs) == 0 {
			break
		}
		for _, log := range logs {
			state.LastId = log.Id
			state.Processed++
			// 差额结算行与缓存命中行不产生上游成本：不参与累计、不写回。
			if log.TaskSettle || log.CacheHit {
				continue
			}
			other := map[string]interface{}{}
			if err := common.UnmarshalJsonStr(log.Other, &other); err != nil {
				continue
			}
			// 历史行 other 无 money_unit marker，金额键是整数 quota；归一化为 micro 视图
			// 后再读快照，写回时整段 other 已是 micro（marker 随 NormalizeLogMoney 落盘）。
			model.NormalizeLogMoney(other)
			adminInfo, _ := other["admin_info"].(map[string]interface{})
			if adminInfo == nil {
				adminInfo = map[string]interface{}{}
				other["admin_info"] = adminInfo
			}
			taskID, _ := other["task_id"].(string)
			inRange := (payload.StartAt == 0 || log.CreatedAt >= payload.StartAt) &&
				(payload.EndAt == 0 || log.CreatedAt <= payload.EndAt)

			oldPaid, hasOldPaid := channelRecalcQuotaValue(adminInfo, "upstream_paid_quota")
			oldReceivable, hasOldReceivable := channelRecalcQuotaValue(adminInfo, "channel_receivable_quota")
			if !hasOldReceivable {
				oldReceivable = oldPaid // 老快照无应收列：实收即应收
			}
			oldDeducted, _ := channelRecalcQuotaValue(adminInfo, "channel_credit_deducted")
			oldRatio := channelRecalcRatioValue(adminInfo["upstream_discount"])
			oldFullPrice, _ := adminInfo["channel_full_price"].(bool)
			oldOffpeak, _ := adminInfo["upstream_offpeak"].(bool)

			official, hasOfficial := channelRecalcQuotaValue(adminInfo, "upstream_official_quota")
			oldOfficial := official
			// official_backfilled 标记表示该官方价是反推估算值（非计费时实时快照），
			// 允许重算时按当前口径重新反推修正；实时快照无此标记，保持权威不被重写。
			_, markedBackfill := adminInfo["official_backfilled"].(bool)
			backfilled := false
			if (!hasOfficial || official == 0 || markedBackfill) && log.Type == model.LogTypeConsume {
				if backfill, ok := channelRecalcBackfillOfficial(log); ok {
					official, hasOfficial, backfilled = backfill, true, true
					adminInfo["official_backfilled"] = true
				}
			}
			if !hasOfficial || official == 0 {
				// 无官方价基准（老退款行无快照/缺 tokens 与价格）：留空 + 清单。
				if inRange && log.Quota != 0 {
					state.SkippedTotal++
					if len(state.Skipped) < channelRecalcSkippedLimit {
						reason := "缺少官方价快照且无法按 tokens 反推（缺 tokens 或当前价格）"
						if log.Type == model.LogTypeRefund {
							reason = "退款行无上游快照，无法冲销"
						}
						state.Skipped = append(state.Skipped, ChannelRecalcSkippedRow{
							LogId: log.Id, RequestId: log.RequestId, TaskId: taskID, ModelName: log.ModelName, Reason: reason,
						})
					}
				}
				continue
			}

			fullPrice := credit.FullPriceAt(log.CreatedAt)
			offpeak := offpeakModels[log.ModelName] && operation_setting.UpstreamOffpeakAt(log.CreatedAt)
			var newRatio float64
			if fullPrice {
				newRatio = 1
			} else if ratio, configured := discounts[log.ModelName]; configured {
				newRatio = ratio
			} else {
				// 当前折扣缺失键：不重定价，按既有快照参与累计（保持计数器与行一致）。
				if hasOldPaid {
					state.ReceivableCum += oldReceivable
					state.DeductedCum += oldDeducted
				} else if inRange && log.Quota != 0 {
					state.SkippedTotal++
					if len(state.Skipped) < channelRecalcSkippedLimit {
						state.Skipped = append(state.Skipped, ChannelRecalcSkippedRow{
							LogId: log.Id, RequestId: log.RequestId, TaskId: taskID, ModelName: log.ModelName,
							Reason: "渠道当前未配置该模型进货折扣",
						})
					}
				}
				continue
			}
			if offpeak {
				newRatio *= operation_setting.UpstreamOffpeakFactor
			}
			// 与下游用户折扣同基数同取整（QuotaScale 作用于落库整数官方价），
			// 同折扣且非空闲时应收与下游扣费逐 quota 相等，利润恒 0。
			newReceivable := official
			if newRatio != 1 {
				newReceivable = common.QuotaScale(official, newRatio)
			}

			// 按序重放余额抵扣（余额 B 不过期；退款行按原消费行快照精确回补）。
			var deducted int64
			if newReceivable > 0 {
				balance := credit.TotalQuota - state.ReceivableCum
				if balance < 0 {
					balance = 0
				}
				deducted = newReceivable
				if deducted > balance {
					deducted = balance
				}
			} else if newReceivable < 0 {
				var restore int64
				if taskID != "" {
					if original, err := model.GetTaskConsumeLogUpstreamPaid(taskID); err == nil && original.Present {
						restore = original.Deducted
					}
				}
				if restore > 0 {
					deducted = -restore
				}
				if -deducted > state.DeductedCum {
					deducted = -state.DeductedCum
				}
				if deducted < newReceivable {
					deducted = newReceivable
				}
			}
			state.ReceivableCum += newReceivable
			state.DeductedCum += deducted
			newPaid := newReceivable - deducted

			if !inRange {
				continue // 时间范围只限制写回；累计照常推进
			}
			// 值与标记均未变化时不写回（含已标记行重新反推结果一致），保证幂等零写入。
			markerAdded := backfilled && !markedBackfill
			if !markerAdded && newPaid == oldPaid && newRatio == oldRatio &&
				newReceivable == oldReceivable && deducted == oldDeducted && fullPrice == oldFullPrice &&
				offpeak == oldOffpeak && official == oldOfficial {
				continue
			}
			model.MergeUpstreamSnapshotIntoAdminInfo(adminInfo, newPaid, newRatio, official, newReceivable, deducted, fullPrice, offpeak)
			data, err := common.Marshal(other)
			if err != nil {
				continue
			}
			if err := model.LOG_DB.Model(&model.Log{}).Where("id = ?", log.Id).
				Update("other", string(data)).Error; err != nil {
				state.LastError = fmt.Sprintf("重算写回日志 %d 失败: %s", log.Id, err.Error())
				failSystemTask(task, runnerID, errors.New(state.LastError))
				return
			}
			state.Updated++
			key := channelRecalcStatKey{
				userID:   log.UserId,
				username: log.Username,
				model:    log.ModelName,
				hour:     log.CreatedAt - log.CreatedAt%3600,
				group:    log.Group,
				tokenID:  log.TokenId,
			}
			deltas[key] += newPaid - oldPaid
			// 任务快照以预扣消费行为准（差额结算行/退款冲销行不回写任务列）。
			if log.Type == model.LogTypeConsume && taskID != "" {
				taskUpdates[taskID] = channelRecalcTaskUpdate{paid: newPaid, ratio: newRatio, receivable: newReceivable, deducted: deducted}
			}
		}

		if state.Total > 0 {
			state.Progress = state.Processed * 100 / state.Total
		} else if state.SourceMaxId > 0 {
			state.Progress = state.LastId * 100 / state.SourceMaxId
		}
		if state.Progress > 100 {
			state.Progress = 100
		}
		if err := model.UpdateSystemTaskState(task.TaskID, runnerID, state); err != nil {
			logSystemTaskLockError(ctx, task, err)
			return
		}
		if len(logs) < channelRecalcBatchSize {
			break
		}
		select {
		case <-ctx.Done():
			failSystemTask(task, runnerID, ctx.Err())
			return
		case <-time.After(channelRecalcBatchPause):
		}
	}

	// 全量重放完成：行锁内重置计数器 = 按序重建值 + 游标后新增行快照合计。
	// 宽限重读覆盖「计数器已加、日志未落库」的在途请求（热路径先加计数后插日志）。
	err = model.FinalizeChannelCreditReset(payload.ChannelId, state.ReceivableCum, state.DeductedCum, func() (int64, int64, error) {
		time.Sleep(channelRecalcFinalizeGrace)
		return model.SumChannelUpstreamSnapshotTail(payload.ChannelId, state.LastId)
	})
	if err != nil {
		failSystemTask(task, runnerID, fmt.Errorf("重算收尾重置渠道计数器失败: %w", err))
		return
	}
	applyChannelRecalcSideEffects(&state, payload.ChannelId, deltas, taskUpdates)
	state.Progress = 100
	finishChannelRecalc(ctx, task, runnerID, &state, ChannelRecalcPhaseCompleted, false)
}

// applyChannelRecalcSideEffects 把本次运行已写回行的差额同步到 quota_data
// 聚合与任务快照列（每次运行只写回一次，天然幂等）。失败记入 LastError
// 但不阻断收尾：日志快照是权威口径，聚合可再次重算修复。
func applyChannelRecalcSideEffects(state *ChannelRecalcState, channelId int, deltas map[channelRecalcStatKey]int64, taskUpdates map[string]channelRecalcTaskUpdate) {
	for key, delta := range deltas {
		updated, err := model.ApplyUpstreamPaidDelta(key.userID, key.username, key.model, key.hour, key.group, key.tokenID, channelId, delta)
		if err != nil {
			state.LastError = fmt.Sprintf("重算同步聚合统计失败: %s", err.Error())
			continue
		}
		state.StatsUpdated += updated
	}
	for taskID, update := range taskUpdates {
		updated, err := model.UpdateTaskUpstreamPaidByTaskID(taskID, update.paid, update.ratio, update.receivable, update.deducted)
		if err != nil {
			state.LastError = fmt.Sprintf("重算同步任务快照失败: %s", err.Error())
			continue
		}
		state.TasksUpdated += int(updated)
	}
}

func finishChannelRecalc(ctx context.Context, task *model.SystemTask, runnerID string, state *ChannelRecalcState, phase string, hasMore bool) {
	state.Phase = phase
	state.FinishedAt = common.GetTimestamp()
	if err := model.UpdateSystemTaskState(task.TaskID, runnerID, state); err != nil {
		logSystemTaskLockError(ctx, task, err)
		return
	}
	result := ChannelRecalcResult{
		Phase:         phase,
		HasMore:       hasMore,
		ChannelId:     state.ChannelId,
		LastId:        state.LastId,
		Total:         state.Total,
		Processed:     state.Processed,
		Updated:       state.Updated,
		TasksUpdated:  state.TasksUpdated,
		StatsUpdated:  state.StatsUpdated,
		ReceivableCum: state.ReceivableCum,
		DeductedCum:   state.DeductedCum,
		Skipped:       state.Skipped,
		SkippedTotal:  state.SkippedTotal,
		LastError:     state.LastError,
		CreatedBy:     state.CreatedBy,
		StartedAt:     state.StartedAt,
		FinishedAt:    state.FinishedAt,
	}
	if err := model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, result, ""); err != nil {
		logSystemTaskLockError(ctx, task, err)
	}
}

// channelRecalcBackfillOfficial 老日志官方价反推：按次价优先，否则与实时计费
// （service/text_quota.go）同口径——缓存读取按 cache_ratio 折价、缓存写入按
// cache_creation_ratio 计价，二者从 prompt 剔除（Claude 语义 prompt 本就不含
// 缓存，不剔除），再加 completion×补全倍率，整体乘模型倍率（当前配置，忽略
// 历史价格变动）。缓存倍率取日志 other 记录值（计费时口径）。漏算缓存折扣会把
// 缓存密集型流量官方价放大数量级（历史缺陷：应收虚高十倍），故必须含缓存项。
// 缺 tokens 或缺价格配置时 ok=false，调用方留空 + 清单，绝不凭空补记。
func channelRecalcBackfillOfficial(log *model.Log) (int64, bool) {
	if price, ok := ratio_setting.GetModelPrice(log.ModelName, false); ok && price > 0 {
		return common.QuotaFromFloat(price * common.QuotaPerUnit), true
	}
	prompt, completion := log.UpstreamTokenUsage()
	if prompt <= 0 && completion <= 0 {
		return 0, false
	}
	modelRatio, ok, _ := ratio_setting.GetModelRatio(log.ModelName)
	if !ok || modelRatio <= 0 {
		return 0, false
	}
	completionRatio := ratio_setting.GetCompletionRatio(log.ModelName)

	other := map[string]interface{}{}
	_ = common.UnmarshalJsonStr(log.Other, &other)
	isClaude, _ := other["claude"].(bool)
	if semantic, _ := other["usage_semantic"].(string); semantic == "anthropic" {
		isClaude = true
	}
	cacheRead := channelRecalcOtherInt(other, "cache_tokens")
	cacheWrite := channelRecalcOtherInt(other, "cache_write_tokens")
	if cacheWrite == 0 {
		// 与 text_quota.go cacheWriteTokensTotal 同规则：总量与 5m/1h 拆分取较大者。
		creation := channelRecalcOtherInt(other, "cache_creation_tokens")
		split := channelRecalcOtherInt(other, "cache_creation_tokens_5m") + channelRecalcOtherInt(other, "cache_creation_tokens_1h")
		cacheWrite = max(creation, split)
	}
	cacheRatio := 1.0
	if v, present := other["cache_ratio"]; present {
		cacheRatio = channelRecalcRatioValue(v)
	}
	creationRatio := 1.0
	if v, present := other["cache_creation_ratio"]; present {
		creationRatio = channelRecalcRatioValue(v)
	}

	dCacheRead := decimal.NewFromInt(int64(cacheRead))
	base := decimal.NewFromInt(int64(prompt))
	var creationQuota decimal.Decimal
	if isClaude {
		// Claude 语义：prompt 本就不含缓存；写入按 剩余×基础倍率 + 5m/1h 拆分×各自倍率
		// （与 text_quota.go Claude 分支同口径，拆分倍率缺失时退回基础写入倍率）。
		write5m := channelRecalcOtherInt(other, "cache_creation_tokens_5m")
		write1h := channelRecalcOtherInt(other, "cache_creation_tokens_1h")
		remaining := max(0, cacheWrite-write5m-write1h)
		ratio5m, ratio1h := creationRatio, creationRatio
		if v, present := other["cache_creation_ratio_5m"]; present {
			ratio5m = channelRecalcRatioValue(v)
		}
		if v, present := other["cache_creation_ratio_1h"]; present {
			ratio1h = channelRecalcRatioValue(v)
		}
		creationQuota = decimal.NewFromInt(int64(remaining)).Mul(decimal.NewFromFloat(creationRatio)).
			Add(decimal.NewFromInt(int64(write5m)).Mul(decimal.NewFromFloat(ratio5m))).
			Add(decimal.NewFromInt(int64(write1h)).Mul(decimal.NewFromFloat(ratio1h)))
	} else {
		// 非 Claude：缓存读/写已含在 prompt 内，剔除后按各自倍率计价。
		// base 钳到 0：历史脏数据（缓存数大于 prompt）不得推出负官方价进入退款分支。
		base = decimal.NewFromInt(int64(max(0, prompt-cacheRead-cacheWrite)))
		creationQuota = decimal.NewFromInt(int64(cacheWrite)).Mul(decimal.NewFromFloat(creationRatio))
	}
	promptQuota := base.
		Add(dCacheRead.Mul(decimal.NewFromFloat(cacheRatio))).
		Add(creationQuota)
	official := promptQuota.
		Add(decimal.NewFromInt(int64(completion)).Mul(decimal.NewFromFloat(completionRatio))).
		Mul(decimal.NewFromFloat(modelRatio))
	if official.IsNegative() {
		// 计费安全不变量：反推绝不出负价；异常行留空 + 清单。
		return 0, false
	}
	return common.QuotaFromDecimal(official), true
}

// channelRecalcOtherInt 读取 other JSON 里的整数字段（兼容 float64/json.Number/int）。
func channelRecalcOtherInt(other map[string]interface{}, key string) int {
	switch v := other[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case json.Number:
		f, err := v.Float64()
		if err != nil {
			return 0
		}
		return int(f)
	}
	return 0
}

// channelRecalcQuotaValue 读取 admin_info 里的金额快照值（带符号，micro 口径）。
// adminInfo 须已是 micro 视图（调用方先经 model.NormalizeLogMoney 归一化）；
// 键不存在返回 ok=false，绝不把缺失当 0。
func channelRecalcQuotaValue(adminInfo map[string]interface{}, key string) (int64, bool) {
	switch v := adminInfo[key].(type) {
	case int:
		return int64(v), true
	case int64:
		return v, true
	case float64:
		return int64(math.Round(v)), true
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return int64(math.Round(f)), true
		}
	}
	return 0, false
}

// channelRecalcRatioValue 读取快照因子；缺失/非法按 0。
func channelRecalcRatioValue(raw interface{}) float64 {
	switch v := raw.(type) {
	case float64:
		return v
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return f
		}
	case int:
		return float64(v)
	}
	return 0
}

// StartChannelRecalc 创建/续跑渠道重算任务（只建任务行，立即返回，绝不
// 在请求内处理数据）。同渠道已有活动任务时原样返回（幂等）。restart=false
// 时从同渠道同范围最近一次未完成/暂停任务的断点续传；restart=true 从渠道
// 第一条日志全量重跑（写回幂等，重跑只补差）。
func StartChannelRecalc(channelId int, startAt, endAt int64, restart bool, createdBy string) (*model.SystemTask, error) {
	if channelId <= 0 {
		return nil, errors.New("channel_id 无效")
	}
	if startAt < 0 || endAt < 0 || (startAt > 0 && endAt > 0 && endAt < startAt) {
		return nil, errors.New("时间范围无效")
	}
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		return nil, errors.New("ClickHouse 日志库无稳定主键，暂不支持渠道重算")
	}
	activeKey := fmt.Sprintf("channel_recalc:%d", channelId)
	activeTask, err := model.GetActiveSystemTaskByActiveKey(activeKey)
	if err != nil {
		return nil, err
	}
	if activeTask != nil {
		return activeTask, nil
	}
	payload := ChannelRecalcPayload{ChannelId: channelId, StartAt: startAt, EndAt: endAt, Control: ChannelRecalcControlRun, CreatedBy: createdBy}
	state := ChannelRecalcState{}
	if !restart {
		if seed := latestChannelRecalcCheckpoint(channelId, startAt, endAt); seed != nil {
			state = *seed
			state.Phase = ChannelRecalcPhaseRunning
			state.LastError = ""
		}
	}
	task, err := model.CreateSystemTaskWithActiveKey(model.SystemTaskTypeChannelRecalc, activeKey, payload, state)
	if err != nil {
		activeTask, activeErr := model.GetActiveSystemTaskByActiveKey(activeKey)
		if activeErr == nil && activeTask != nil {
			return activeTask, nil
		}
		return nil, err
	}
	notifySystemTaskRunner()
	return task, nil
}

// latestChannelRecalcCheckpoint 找同渠道同写回范围最近一个可续跑断点
// （incomplete/paused 且游标非零）。范围变化意味着新一轮写回，从头重放。
func latestChannelRecalcCheckpoint(channelId int, startAt, endAt int64) *ChannelRecalcState {
	tasks, err := model.ListSystemTasksByType(model.SystemTaskTypeChannelRecalc, 50)
	if err != nil {
		return nil
	}
	for _, task := range tasks {
		payload := ChannelRecalcPayload{}
		if err := task.DecodePayload(&payload); err != nil {
			continue
		}
		if payload.ChannelId != channelId || payload.StartAt != startAt || payload.EndAt != endAt {
			continue
		}
		state := ChannelRecalcState{}
		if err := task.DecodeState(&state); err != nil || state.LastId <= 0 {
			continue
		}
		if state.Phase != ChannelRecalcPhaseIncomplete && state.Phase != ChannelRecalcPhasePaused {
			continue
		}
		return &state
	}
	return nil
}

// ControlChannelRecalc 暂停/取消活动任务，或从断点续跑。
func ControlChannelRecalc(taskID string, action string, operator string) (*model.SystemTask, error) {
	task, err := model.GetSystemTaskByTaskID(taskID)
	if err != nil {
		return nil, err
	}
	if task == nil || task.Type != model.SystemTaskTypeChannelRecalc {
		return nil, errors.New("重算任务不存在")
	}
	switch action {
	case ChannelRecalcControlPause, ChannelRecalcControlCancel:
		if task.Status != model.SystemTaskStatusPending && task.Status != model.SystemTaskStatusRunning {
			return nil, errors.New("任务已结束")
		}
		payload := ChannelRecalcPayload{}
		if err := task.DecodePayload(&payload); err != nil {
			return nil, err
		}
		payload.Control = action
		if err := model.UpdateSystemTaskPayload(taskID, payload); err != nil {
			return nil, err
		}
		return task, nil
	case "resume":
		payload := ChannelRecalcPayload{}
		if err := task.DecodePayload(&payload); err != nil {
			return nil, err
		}
		return StartChannelRecalc(payload.ChannelId, payload.StartAt, payload.EndAt, false, operator)
	default:
		return nil, fmt.Errorf("未知重算控制动作: %s", action)
	}
}

// ListChannelRecalcTasks 返回渠道最近的重算任务（任意状态，倒序）。
func ListChannelRecalcTasks(channelId int, limit int) ([]*model.SystemTask, error) {
	tasks, err := model.ListSystemTasksByType(model.SystemTaskTypeChannelRecalc, 100)
	if err != nil {
		return nil, err
	}
	result := make([]*model.SystemTask, 0, limit)
	for _, task := range tasks {
		payload := ChannelRecalcPayload{}
		if err := task.DecodePayload(&payload); err != nil || payload.ChannelId != channelId {
			continue
		}
		result = append(result, task)
		if len(result) >= limit {
			break
		}
	}
	return result, nil
}
