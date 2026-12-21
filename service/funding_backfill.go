package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// 历史资金来源清洗（异步后台任务）：把改造前只记「钱包扣了多少」的 consume/refund
// 日志补齐 logs.funding_source + logs.test_quota，并把历史订阅行的 quota 迁到
// subscription_quota 真列、quota_data.test_quota 聚合回填，最后在行锁内把
// users.test_quota 对齐为重放所得的测试额度子池余额。
//
// 口径与限制见 model/funding_backfill.go 顶部注释。任务特性：
//   - 管理员触发，只建任务行立即返回，绝不在请求内处理数据；
//   - 用户 id 游标分批（250 用户/批 + 批间 100ms），断点续跑，暂停/取消/进程重启
//     均从断点继续（租约过期的任务自动重排队）；
//   - 每行从基准重算，写回幂等，重跑只补差；
//   - ClickHouse 日志库无稳定主键，直接拒绝（保留 other JSON 兜底）。
const (
	fundingBackfillUserBatchSize = 250
	fundingBackfillBatchPause    = 100 * time.Millisecond
	fundingBackfillReportLimit   = 200

	FundingBackfillControlRun    = "run"
	FundingBackfillControlPause  = "pause"
	FundingBackfillControlCancel = "cancel"

	FundingBackfillPhaseRunning   = "running"
	FundingBackfillPhasePaused    = "paused"
	FundingBackfillPhaseCancelled = "cancelled"
	FundingBackfillPhaseCompleted = "completed"
)

type fundingBackfillHandler struct{}

func (fundingBackfillHandler) Type() string { return model.SystemTaskTypeFundingBackfill }

func (fundingBackfillHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	// 结束后立即唤醒 runner 认领排队中的下一个任务（不必等空闲轮询）。
	defer notifySystemTaskRunner()
	runFundingBackfillTask(ctx, task, runnerID)
}

func init() {
	RegisterSystemTaskHandler(fundingBackfillHandler{})
}

// FundingBackfillPayload 任务参数兼控制通道（每批重读，暂停/取消立即响应）。
type FundingBackfillPayload struct {
	Control   string `json:"control"`
	CreatedBy string `json:"created_by"`
	// Restart 为 true 时忽略旧断点，从第一个用户全量重跑（写回幂等，重跑只补差）。
	Restart bool `json:"restart"`
}

// FundingBackfillState 每批落库的断点：LastUserId 之前的用户已重放，
// Scope 在首次运行时冻结（续跑保持不变），保证重跑刷新的历史行集合一致。
type FundingBackfillState struct {
	Phase          string                               `json:"phase"`
	Scope          model.FundingBackfillScope           `json:"scope"`
	LastUserId     int                                  `json:"last_user_id"`
	TotalUsers     int                                  `json:"total_users"`
	ProcessedUsers int                                  `json:"processed_users"`
	LogsUpdated    int                                  `json:"logs_updated"`
	LogsSkipped    int                                  `json:"logs_skipped"`
	LogsBlank      int                                  `json:"logs_blank"`
	LogsNotWallet  int                                  `json:"logs_not_wallet"`
	ClampedUsers   int                                  `json:"clamped_users"`
	Clamped        []model.FundingBackfillUserResult    `json:"clamped"`
	QuotaData      model.FundingBackfillQuotaDataResult `json:"quota_data"`
	QuotaDataDone  bool                                 `json:"quota_data_done"`
	Progress       int                                  `json:"progress"`
	LastError      string                               `json:"last_error"`
	Notes          []string                             `json:"notes"`
	CreatedBy      string                               `json:"created_by"`
	StartedAt      int64                                `json:"started_at"`
	FinishedAt     int64                                `json:"finished_at"`
}

// FundingBackfillResult 终态结果（与 state 同构，供前端展示清洗报告）。
type FundingBackfillResult struct {
	Phase          string                               `json:"phase"`
	Scope          model.FundingBackfillScope           `json:"scope"`
	LastUserId     int                                  `json:"last_user_id"`
	TotalUsers     int                                  `json:"total_users"`
	ProcessedUsers int                                  `json:"processed_users"`
	LogsUpdated    int                                  `json:"logs_updated"`
	LogsSkipped    int                                  `json:"logs_skipped"`
	LogsBlank      int                                  `json:"logs_blank"`
	LogsNotWallet  int                                  `json:"logs_not_wallet"`
	ClampedUsers   int                                  `json:"clamped_users"`
	Clamped        []model.FundingBackfillUserResult    `json:"clamped"`
	QuotaData      model.FundingBackfillQuotaDataResult `json:"quota_data"`
	QuotaDataDone  bool                                 `json:"quota_data_done"`
	Progress       int                                  `json:"progress"`
	LastError      string                               `json:"last_error"`
	Notes          []string                             `json:"notes"`
	CreatedBy      string                               `json:"created_by"`
	StartedAt      int64                                `json:"started_at"`
	FinishedAt     int64                                `json:"finished_at"`
}

// fundingBackfillKnownLimits 如实写入清洗报告的已知限制。
func fundingBackfillKnownLimits(truncated bool) []string {
	notes := []string{
		"「日志写了但钱包扣减失败/被跳过」的路径（MJ、SettleBilling 失败、批量刷写余额不足跳过）在 logs 内不可判别，重放按日志视为已扣。",
		"WSS 分段多扣的部分无法从日志还原。",
		"以上两者靠收尾把测试池钳制到 [0, users.quota] 与重跑收敛，钳制用户清单见 clamped。",
		"企业池计费行与任务行查不到任务的行既不改写也不计入钱包池（见 logs_not_wallet）：企业池的测试/充值拆分取决于企业资金各自来源（管理员发放/用户转入/线上充值），需按企业整体重放。",
	}
	if truncated {
		notes = append(notes,
			"检测到早期日志已被清理（logs 最小 id > 1）：测试池起点不可知，钱包行 funding_source 一律留空（由读取侧回退 other JSON 兜底），且不写 users.test_quota。")
	}
	return notes
}

func runFundingBackfillTask(ctx context.Context, task *model.SystemTask, runnerID string) {
	payload := FundingBackfillPayload{}
	if err := task.DecodePayload(&payload); err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		failSystemTask(task, runnerID, errors.New("ClickHouse 日志库无稳定主键，暂不支持资金来源清洗"))
		return
	}
	state := FundingBackfillState{}
	if err := task.DecodeState(&state); err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	if state.StartedAt == 0 {
		state.StartedAt = common.GetTimestamp()
	}
	if state.Clamped == nil {
		state.Clamped = make([]model.FundingBackfillUserResult, 0)
	}
	if payload.CreatedBy != "" {
		state.CreatedBy = payload.CreatedBy
	}
	state.Phase = FundingBackfillPhaseRunning
	state.LastError = ""
	if state.Scope.SourceMaxLogId == 0 {
		scope, err := model.NewFundingBackfillScope()
		if err != nil {
			failSystemTask(task, runnerID, err)
			return
		}
		state.Scope = scope
		state.Notes = fundingBackfillKnownLimits(scope.LogsTruncated)
		if err := model.SetFundingBackfillOption(fmt.Sprintf("pending:source_max_log_id=%d", scope.SourceMaxLogId)); err != nil {
			common.SysLog("failed to record funding backfill option: " + err.Error())
		}
	}
	if state.TotalUsers == 0 {
		var total int64
		if err := model.DB.Model(&model.User{}).Count(&total).Error; err != nil {
			failSystemTask(task, runnerID, err)
			return
		}
		state.TotalUsers = int(total)
	}
	if err := model.UpdateSystemTaskState(task.TaskID, runnerID, state); err != nil {
		logSystemTaskLockError(ctx, task, err)
		return
	}

	for {
		if err := ctx.Err(); err != nil {
			failSystemTask(task, runnerID, err)
			return
		}
		// 每批重读任务行：响应暂停/取消控制（主键查询，成本可忽略）。
		latest, err := model.GetSystemTaskByTaskID(task.TaskID)
		if err != nil || latest == nil {
			failSystemTask(task, runnerID, fmt.Errorf("重读清洗任务失败: %v", err))
			return
		}
		if err := latest.DecodePayload(&payload); err != nil {
			failSystemTask(task, runnerID, err)
			return
		}
		switch payload.Control {
		case FundingBackfillControlPause:
			finishFundingBackfill(ctx, task, runnerID, &state, FundingBackfillPhasePaused)
			return
		case FundingBackfillControlCancel:
			finishFundingBackfill(ctx, task, runnerID, &state, FundingBackfillPhaseCancelled)
			return
		}

		userIds, err := model.FundingBackfillUserIds(state.LastUserId, fundingBackfillUserBatchSize)
		if err != nil {
			failSystemTask(task, runnerID, err)
			return
		}
		if len(userIds) == 0 {
			break
		}
		for _, userId := range userIds {
			if err := ctx.Err(); err != nil {
				failSystemTask(task, runnerID, err)
				return
			}
			result, err := model.BackfillUserFunding(userId, state.Scope)
			if err != nil {
				state.LastError = fmt.Sprintf("重放用户 %d 失败: %s", userId, err.Error())
				failSystemTask(task, runnerID, errors.New(state.LastError))
				return
			}
			state.LastUserId = userId
			state.ProcessedUsers++
			state.LogsUpdated += result.LogUpdated
			state.LogsSkipped += result.LogSkipped
			state.LogsBlank += result.LogBlank
			state.LogsNotWallet += result.LogNotWallet
			if result.Clamped {
				state.ClampedUsers++
				if len(state.Clamped) < fundingBackfillReportLimit {
					state.Clamped = append(state.Clamped, result)
				}
			}
		}
		if state.TotalUsers > 0 {
			state.Progress = state.ProcessedUsers * 100 / state.TotalUsers
		}
		if state.Progress > 100 {
			state.Progress = 100
		}
		if err := model.UpdateSystemTaskState(task.TaskID, runnerID, state); err != nil {
			logSystemTaskLockError(ctx, task, err)
			return
		}
		if len(userIds) < fundingBackfillUserBatchSize {
			break
		}
		select {
		case <-ctx.Done():
			failSystemTask(task, runnerID, ctx.Err())
			return
		case <-time.After(fundingBackfillBatchPause):
		}
	}

	// 阶段 C：quota_data.test_quota 聚合回填（依赖阶段 A 已写回的 logs.test_quota）。
	if !state.QuotaDataDone {
		quotaData, err := model.BackfillQuotaDataTestQuota(state.Scope)
		if err != nil {
			state.LastError = fmt.Sprintf("回填 quota_data 失败: %s", err.Error())
			failSystemTask(task, runnerID, errors.New(state.LastError))
			return
		}
		state.QuotaData = quotaData
		state.QuotaDataDone = true
	}
	if err := model.SetFundingBackfillOption("done"); err != nil {
		common.SysLog("failed to record funding backfill option: " + err.Error())
	}
	state.Progress = 100
	finishFundingBackfill(ctx, task, runnerID, &state, FundingBackfillPhaseCompleted)
}

func finishFundingBackfill(ctx context.Context, task *model.SystemTask, runnerID string, state *FundingBackfillState, phase string) {
	state.Phase = phase
	state.FinishedAt = common.GetTimestamp()
	if err := model.UpdateSystemTaskState(task.TaskID, runnerID, state); err != nil {
		logSystemTaskLockError(ctx, task, err)
		return
	}
	result := FundingBackfillResult{
		Phase:          phase,
		Scope:          state.Scope,
		LastUserId:     state.LastUserId,
		TotalUsers:     state.TotalUsers,
		ProcessedUsers: state.ProcessedUsers,
		LogsUpdated:    state.LogsUpdated,
		LogsSkipped:    state.LogsSkipped,
		LogsBlank:      state.LogsBlank,
		LogsNotWallet:  state.LogsNotWallet,
		ClampedUsers:   state.ClampedUsers,
		Clamped:        state.Clamped,
		QuotaData:      state.QuotaData,
		QuotaDataDone:  state.QuotaDataDone,
		Progress:       state.Progress,
		LastError:      state.LastError,
		Notes:          state.Notes,
		CreatedBy:      state.CreatedBy,
		StartedAt:      state.StartedAt,
		FinishedAt:     state.FinishedAt,
	}
	if err := model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, result, ""); err != nil {
		logSystemTaskLockError(ctx, task, err)
	}
}

// StartFundingBackfill 创建/续跑资金来源清洗任务（只建任务行，立即返回，绝不在
// 请求内处理数据）。已有活动任务时原样返回（幂等）。restart=false 时从最近一次
// 暂停/未完成任务的断点续传；restart=true 从第一个用户全量重跑（写回幂等）。
func StartFundingBackfill(createdBy string, restart bool) (*model.SystemTask, error) {
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		return nil, errors.New("ClickHouse 日志库无稳定主键，暂不支持资金来源清洗")
	}
	activeTask, err := model.GetActiveSystemTaskByActiveKey(model.SystemTaskTypeFundingBackfill)
	if err != nil {
		return nil, err
	}
	if activeTask != nil {
		return activeTask, nil
	}
	payload := FundingBackfillPayload{
		Control:   FundingBackfillControlRun,
		CreatedBy: createdBy,
		Restart:   restart,
	}
	state := FundingBackfillState{}
	if !restart {
		if seed := latestFundingBackfillCheckpoint(); seed != nil {
			state = *seed
			state.Phase = FundingBackfillPhaseRunning
			state.LastError = ""
			state.FinishedAt = 0
		}
	}
	task, err := model.CreateSystemTaskWithActiveKey(
		model.SystemTaskTypeFundingBackfill, model.SystemTaskTypeFundingBackfill, payload, state)
	if err != nil {
		activeTask, activeErr := model.GetActiveSystemTaskByActiveKey(model.SystemTaskTypeFundingBackfill)
		if activeErr == nil && activeTask != nil {
			return activeTask, nil
		}
		return nil, err
	}
	notifySystemTaskRunner()
	return task, nil
}

// latestFundingBackfillCheckpoint 找最近一个可续跑断点（暂停/取消且游标非零）。
func latestFundingBackfillCheckpoint() *FundingBackfillState {
	tasks, err := model.ListSystemTasksByType(model.SystemTaskTypeFundingBackfill, 50)
	if err != nil {
		return nil
	}
	for _, task := range tasks {
		state := FundingBackfillState{}
		if err := task.DecodeState(&state); err != nil || state.LastUserId <= 0 {
			continue
		}
		if state.Phase != FundingBackfillPhasePaused && state.Phase != FundingBackfillPhaseCancelled {
			continue
		}
		return &state
	}
	return nil
}

// ControlFundingBackfill 暂停/取消活动任务，或从断点续跑。
func ControlFundingBackfill(taskID string, action string, operator string) (*model.SystemTask, error) {
	task, err := model.GetSystemTaskByTaskID(taskID)
	if err != nil {
		return nil, err
	}
	if task == nil || task.Type != model.SystemTaskTypeFundingBackfill {
		return nil, errors.New("清洗任务不存在")
	}
	switch action {
	case FundingBackfillControlPause, FundingBackfillControlCancel:
		if task.Status != model.SystemTaskStatusPending && task.Status != model.SystemTaskStatusRunning {
			return nil, errors.New("任务已结束")
		}
		payload := FundingBackfillPayload{}
		if err := task.DecodePayload(&payload); err != nil {
			return nil, err
		}
		payload.Control = action
		if err := model.UpdateSystemTaskPayload(taskID, payload); err != nil {
			return nil, err
		}
		return task, nil
	case "resume":
		return StartFundingBackfill(operator, false)
	default:
		return nil, fmt.Errorf("未知清洗控制动作: %s", action)
	}
}

// ListFundingBackfillTasks 返回最近的清洗任务（任意状态，倒序）。
func ListFundingBackfillTasks(limit int) ([]*model.SystemTask, error) {
	if limit <= 0 {
		limit = 20
	}
	return model.ListSystemTasksByType(model.SystemTaskTypeFundingBackfill, limit)
}
