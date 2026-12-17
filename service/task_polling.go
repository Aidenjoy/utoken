package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"

	"github.com/MoeForge/moego/ojson"
	"github.com/bytedance/gopkg/util/gopool"
	"github.com/samber/lo"
)

// TaskPollingAdaptor 定义轮询所需的最小适配器接口，避免 service -> relay 的循环依赖
type TaskPollingAdaptor interface {
	Init(info *relaycommon.RelayInfo)
	FetchTask(baseURL string, key string, task *model.Task, proxy string) (*http.Response, error)
	ParseTaskResult(task *model.Task, resp *http.Response, body []byte) (*relaycommon.TaskInfo, error)
	// AdjustBillingOnComplete 在任务到达终态（成功/失败）时由轮询循环调用。
	// 返回正数触发差额结算（补扣/退还），返回 0 保持预扣费金额不变。
	AdjustBillingOnComplete(task *model.Task, taskResult *relaycommon.TaskInfo) int64
}

type BatchTaskPollingAdaptor interface {
	TaskPollingAdaptor
	FetchMode() string
	FetchBatchTasks(baseURL, key string, tasks []*model.Task, proxy string) (*http.Response, error)
	ParseBatchResult(tasks []*model.Task, resp *http.Response, body []byte) (map[string]*BatchTaskResult, error)
}

const (
	pollClassOK           = "ok"
	pollClassOtherClient  = "other_client"
	pollClassNotFound     = "not_found"
	pollClassAuth         = "auth"
	pollClassTransient    = "transient"
	pollClassUnrecognized = "unrecognized"
	pollClassHookError    = "hook_error"
	pollClassTransport    = "transport_error"
)

type BatchTaskResult struct {
	TaskInfo   relaycommon.TaskInfo
	Action     string
	SubmitTime int64
	StartTime  int64
	FinishTime int64
	Data       any
}

// GetTaskAdaptorFunc 由 main 包注入，用于获取指定平台的任务适配器。
// 打破 service -> relay -> relay/channel -> service 的循环依赖。
var GetTaskAdaptorFunc func(platform constant.TaskPlatform) TaskPollingAdaptor

// ReportTaskFunc is injected by main: it hands a task that reached its final
// state to the request plugins' report hooks (requestplugin.ReportTask).
var ReportTaskFunc func(task *model.Task)

// reportFinalTask reports a task once, after its final state is stored and
// settled. A task no instance may report costs nothing.
func reportFinalTask(task *model.Task) {
	if ReportTaskFunc != nil && task.PrivateData.RequestPlugins != nil {
		ReportTaskFunc(task)
	}
}

// reportFailedTasks reports tasks failed in one bulk update with reason.
func reportFailedTasks(tasks []*model.Task, reason string) {
	now := time.Now().Unix()
	for _, task := range tasks {
		if task == nil || task.PrivateData.RequestPlugins == nil {
			continue
		}
		task.Status, task.Progress, task.FailReason = model.TaskStatusFailure, "100%", reason
		if task.FinishTime == 0 {
			task.FinishTime = now
		}
		reportFinalTask(task)
	}
}

// sweepTimedOutTasks 在主轮询之前独立处理超时任务。
// 每次最多处理 100 条，剩余的下个周期继续处理。
//
// 超时不再"盲判失败+退款"，而是三段式：
//  1. 先回源（复用补录链路 RefetchAndSettleTask）：上游给出终态就正常结算/退款
//     （计费恰好一次由 ApplyUpstreamTaskResult 的 CAS 保证）；
//  2. 解析不了（上游不可达/404过期/仍在途/空状态）→ 不退款、不标失败，按退避间隔重试；
//  3. 账龄超硬上限（或渠道被删除/旧系统遗留任务）→ CAS 迁到 TIMEOUT_UNRESOLVED 挂起标记：
//     保留预扣估值、不退款、停止自动轮询，等人工用"重新查询"按钮处理。
//
// 使用 per-task CAS (UpdateWithStatus) 防止覆盖被正常轮询/其他节点已推进的任务。
func sweepTimedOutTasks(ctx context.Context) {
	if constant.TaskTimeoutMinutes <= 0 {
		return
	}
	now := time.Now().Unix()
	cutoff := now - int64(constant.TaskTimeoutMinutes)*60
	tasks := model.GetTimedOutUnfinishedTasks(cutoff, 100)
	if len(tasks) == 0 {
		return
	}

	resolveIntervalSec := int64(constant.TaskTimeoutResolveIntervalMinutes) * 60
	if resolveIntervalSec <= 0 {
		resolveIntervalSec = 30 * 60
	}
	capSec := int64(constant.TaskTimeoutUnresolvedAfterHours) * 3600

	resolvedCount, flaggedCount, deferredCount := 0, 0, 0
	for _, task := range tasks {
		if ctx.Err() != nil {
			return
		}
		// 退避：未到下次可解析时刻则跳过，约束上游调用频率
		if task.NextResolveAt > now {
			deferredCount++
			continue
		}

		isLegacy := task.SubmitTime > 0 && task.SubmitTime < model.TaskRefundLegacyCutoff
		// 渠道被删除 → 物理上无法回源（丢失 key/base_url），直接挂起标记（保留预扣、不退款）
		_, chErr := model.GetChannelById(task.ChannelId, true)

		if isLegacy {
			// 旧系统遗留任务：不回源，直接挂起标记（沿用"不退款、联系管理员"原意）
			if flagTaskTimeoutUnresolved(ctx, task, "任务超时（旧系统遗留任务，未退款，请联系管理员核对）") {
				flaggedCount++
			}
			continue
		}
		if chErr != nil {
			if flagTaskTimeoutUnresolved(ctx, task, fmt.Sprintf("渠道 #%d 已删除，无法回源，待人工核对（未退款）", task.ChannelId)) {
				flaggedCount++
			}
			continue
		}

		// 阶段1：先回源解析（复用补录链路，CAS 保证计费恰好一次）
		_, err := RefetchAndSettleTask(ctx, task)
		// 回源后按 DB 实际状态分类（多节点安全）：已终态则结算/退款已由 ApplyUpstreamTaskResult 完成
		var reloaded model.Task
		reloadErr := model.DB.First(&reloaded, task.ID).Error
		if reloadErr == nil && (reloaded.Status == model.TaskStatusSuccess || reloaded.Status == model.TaskStatusFailure) {
			resolvedCount++
			continue
		}

		// 阶段2：未解析（上游不可达/404过期/仍在途/空状态/回源出错）→ 不退款、不标失败
		attempts := task.ResolveAttempts + 1
		lastErr := "上游未返回终态"
		if err != nil {
			lastErr = err.Error()
		} else if reloadErr != nil {
			lastErr = reloadErr.Error()
		}
		if len(lastErr) > 255 {
			lastErr = lastErr[:255]
		}

		// 阶段3：账龄超硬上限 → 挂起标记（保留预扣、不退款），停止自动轮询
		if capSec > 0 && task.SubmitTime > 0 && now-task.SubmitTime > capSec {
			task.ResolveAttempts = attempts
			task.LastResolveError = lastErr
			if flagTaskTimeoutUnresolved(ctx, task, fmt.Sprintf("超时回源 %d 次仍未解析，待人工核对（未退款）：%s", attempts, lastErr)) {
				flaggedCount++
			}
			continue
		}

		// 退避重试：仅更新元数据列（非计费、无需 CAS），下次到点再试
		if uerr := model.DB.Model(&model.Task{}).Where("id = ?", task.ID).Updates(map[string]any{
			"resolve_attempts":   attempts,
			"next_resolve_at":    now + resolveIntervalSec,
			"last_resolve_error": lastErr,
		}).Error; uerr != nil {
			logger.LogError(ctx, fmt.Sprintf("sweepTimedOutTasks: 更新回源退避元数据失败 task %s: %v", task.TaskID, uerr))
		} else {
			deferredCount++
		}
	}

	if resolvedCount+flaggedCount+deferredCount > 0 {
		logger.LogInfo(ctx, fmt.Sprintf("sweepTimedOutTasks: resolved=%d flagged=%d deferred=%d (of %d timed-out)",
			resolvedCount, flaggedCount, deferredCount, len(tasks)))
	}
}

// flagTaskTimeoutUnresolved 把超时且无法解析的任务 CAS 迁移到 TIMEOUT_UNRESOLVED 挂起态：
// 不退款、保留预扣估值、停止自动轮询，等待人工用"重新查询"按钮处理。
// 返回是否由本次调用完成迁移（CAS 失败说明已被其他进程推进，跳过）。
func flagTaskTimeoutUnresolved(ctx context.Context, task *model.Task, reason string) bool {
	oldStatus := task.Status
	task.Status = model.TaskStatusTimeoutUnresolved
	task.FailReason = reason
	won, err := task.UpdateWithStatus(oldStatus)
	if err != nil {
		logger.LogError(ctx, fmt.Sprintf("sweepTimedOutTasks: 挂起标记 CAS 失败 task %s: %v", task.TaskID, err))
		return false
	}
	if !won {
		logger.LogInfo(ctx, fmt.Sprintf("sweepTimedOutTasks: task %s 已被其他进程推进，跳过挂起标记", task.TaskID))
		return false
	}
	logger.LogWarn(ctx, fmt.Sprintf("sweepTimedOutTasks: task %s 超时未解析，挂起待人工核对（未退款）：%s", task.TaskID, reason))
	return true
}

// TaskPollSummary is the result recorded on an async_task_poll system task row,
// summarizing one polling pass.
type TaskPollSummary struct {
	UnfinishedTasks  int `json:"unfinished_tasks"`
	PlatformsScanned int `json:"platforms_scanned"`
	NullTasksFailed  int `json:"null_tasks_failed"`
}

// RunTaskPollingOnce performs one async-task (Suno/video) polling pass
// synchronously. It honors ctx cancellation (the system-task runner cancels it
// when the lease is lost) and, when report is non-nil, reports progress as
// (processedPlatforms, totalPlatforms). It returns immediately if the task
// adaptor factory has not been wired yet, to avoid a nil call during startup.
func RunTaskPollingOnce(ctx context.Context, report func(processed, total int)) TaskPollSummary {
	summary := TaskPollSummary{}
	if GetTaskAdaptorFunc == nil {
		return summary
	}
	if ctx == nil {
		ctx = context.Background()
	}

	common.SysLog(common.LogText("task progress polling started"))
	sweepTimedOutTasks(ctx)
	allTasks := model.GetAllUnFinishSyncTasks(constant.TaskQueryLimit)
	summary.UnfinishedTasks = len(allTasks)
	platformTask := make(map[constant.TaskPlatform][]*model.Task)
	for _, t := range allTasks {
		platformTask[t.Platform] = append(platformTask[t.Platform], t)
	}

	totalPlatforms := len(platformTask)
	processedPlatforms := 0
	for platform, tasks := range platformTask {
		if ctx.Err() != nil {
			break
		}
		if report != nil {
			report(processedPlatforms, totalPlatforms)
		}
		processedPlatforms++
		if len(tasks) == 0 {
			continue
		}
		summary.PlatformsScanned++
		taskChannelM := make(map[int][]string)
		taskM := make(map[string]*model.Task)
		nullTaskIds := make([]int64, 0)
		var nullTasks []*model.Task
		for _, task := range tasks {
			upstreamID := task.GetUpstreamTaskID()
			if upstreamID == "" {
				// 统计失败的未完成任务
				nullTaskIds = append(nullTaskIds, task.ID)
				nullTasks = append(nullTasks, task)
				continue
			}
			taskM[upstreamID] = task
			taskChannelM[task.ChannelId] = append(taskChannelM[task.ChannelId], upstreamID)
		}
		if len(nullTaskIds) > 0 {
			summary.NullTasksFailed += len(nullTaskIds)
			err := model.TaskBulkUpdateByID(nullTaskIds, map[string]any{
				"status":   "FAILURE",
				"progress": "100%",
			})
			if err != nil {
				logger.LogError(ctx, common.LogText("Fix null task_id task error: %v", err))
			} else {
				logger.LogInfo(ctx, common.LogText("Fix null task_id task success: %v", nullTaskIds))
				reportFailedTasks(nullTasks, "")
			}
		}
		if len(taskChannelM) == 0 {
			continue
		}

		DispatchPlatformUpdate(ctx, platform, taskChannelM, taskM)
	}
	if report != nil && ctx.Err() == nil {
		report(totalPlatforms, totalPlatforms)
	}
	common.SysLog(common.LogText("task progress polling finished"))
	return summary
}

// DispatchPlatformUpdate 按平台分发轮询更新
func DispatchPlatformUpdate(ctx context.Context, platform constant.TaskPlatform, taskChannelM map[int][]string, taskM map[string]*model.Task) {
	if ctx == nil {
		ctx = context.Background()
	}
	if platform == constant.TaskPlatformMidjourney {
		// MJ 轮询由其自身处理，这里预留入口
		return
	}
	adaptor := GetTaskAdaptorFunc(platform)
	if batchAdaptor, ok := adaptor.(BatchTaskPollingAdaptor); ok && batchAdaptor.FetchMode() == "batch" {
		if err := UpdateBatchTasks(ctx, batchAdaptor, taskChannelM, taskM); err != nil {
			common.SysLog(common.LogText("UpdateBatchTasks fail: %s", err))
		}
		return
	}
	if err := UpdateVideoTasks(ctx, platform, taskChannelM, taskM); err != nil {
		common.SysLog(common.LogText("UpdateVideoTasks fail: %s", err))
	}
}

func UpdateBatchTasks(ctx context.Context, adaptor BatchTaskPollingAdaptor, taskChannelM map[int][]string, taskM map[string]*model.Task) error {
	for channelId, taskIds := range taskChannelM {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := updateBatchTasks(ctx, adaptor, channelId, taskIds, taskM)
		if err != nil {
			logger.LogError(ctx, common.LogText("channel #%d failed to update async tasks: %s", channelId, err.Error()))
		}
	}
	return nil
}

func updateBatchTasks(ctx context.Context, adaptor BatchTaskPollingAdaptor, channelId int, taskIds []string, taskM map[string]*model.Task) error {
	logger.LogInfo(ctx, common.LogText("channel #%d has %d unfinished tasks", channelId, len(taskIds)))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(taskIds) == 0 {
		return nil
	}
	ch, err := model.CacheGetChannel(channelId)
	if err != nil {
		// D1 回退：缓存未命中时按主键直读，禁用渠道也能取到凭证继续回源
		ch, err = model.GetChannelById(channelId, true)
	}
	if err != nil {
		// D2：渠道确已删除，无法回源。挂起标记 TIMEOUT_UNRESOLVED（保留预扣、不退款），
		// 不再"标 FAILURE 且不退款"。
		common.SysLog(fmt.Sprintf("channel %d not found (deleted): %v", channelId, err))
		var flagIDs []int64
		for _, upstreamID := range taskIds {
			if t, ok := taskM[upstreamID]; ok {
				flagIDs = append(flagIDs, t.ID)
			}
		}
		if errUpdate := model.TaskBulkUpdateByID(flagIDs, map[string]any{
			"status":      model.TaskStatusTimeoutUnresolved,
			"fail_reason": fmt.Sprintf("渠道 #%d 已删除，无法回源，待人工核对（未退款）", channelId),
		}); errUpdate != nil {
			common.SysLog(fmt.Sprintf("UpdateSunoTask flag unresolved error: %v", errUpdate))
		}
		return err
	}
	proxy := ch.GetSetting().Proxy
	baseURL := ch.GetBaseURL()
	if baseURL == "" {
		baseURL = constant.GetChannelBaseURL(ch.Type)
	}
	tasks := make([]*model.Task, 0, len(taskIds))
	for _, upstreamID := range taskIds {
		if task := taskM[upstreamID]; task != nil {
			tasks = append(tasks, task)
		}
	}
	// The channel type tells plugin adaptors whether the upstream is another
	// New API gateway, the same signal submission derives from the request.
	info := &relaycommon.RelayInfo{}
	info.ChannelMeta = &relaycommon.ChannelMeta{
		ChannelType:     ch.Type,
		ChannelId:       ch.Id,
		ChannelBaseUrl:  baseURL,
		ChannelSetting:  ch.GetSetting(),
		HeadersOverride: ch.GetHeaderOverride(),
	}
	info.ApiKey = ch.Key
	adaptor.Init(info)
	// A batch query carries one credential, so it holds only the tasks one
	// credential account submitted: another account's answer could report a
	// finished task missing and refund it.
	var accounts []string
	batches := make(map[string][]*model.Task)
	for _, task := range tasks {
		account := task.PrivateData.CredentialAccount
		if _, ok := batches[account]; !ok {
			accounts = append(accounts, account)
		}
		batches[account] = append(batches[account], task)
	}
	var errs []error
	for _, account := range accounts {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := pollTaskBatch(ctx, adaptor, channelId, baseURL, ch.Key, proxy, batches[account]); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// pollTaskBatch sends one batch query for tasks and applies the results it
// returns for them.
func pollTaskBatch(ctx context.Context, adaptor BatchTaskPollingAdaptor, channelId int, baseURL, key, proxy string, tasks []*model.Task) error {
	resp, err := adaptor.FetchBatchTasks(baseURL, key, tasks, proxy)
	if err != nil {
		common.SysLog(common.LogText("Get Task Do req error: %v", err))
		return recordPollFailureForTasks(ctx, adaptor, tasks, pollClassTransport, 0, err.Error())
	}
	defer resp.Body.Close()
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		common.SysLog(common.LogText("Get Suno Task parse body error: %v", err))
		return recordPollFailureForTasks(ctx, adaptor, tasks, pollClassTransport, resp.StatusCode, err.Error())
	}
	switch classifyPollHTTP(resp.StatusCode) {
	case pollClassNotFound:
		for _, task := range tasks {
			if task != nil {
				logger.LogWarn(ctx, common.LogText("task %s poll %s (failures=%d, http=%d): %s", task.TaskID, pollClassNotFound, task.PrivateData.PollFailures, resp.StatusCode, unrecognizedPollDetail("", responseBody)))
			}
		}
		return failTasksFromPoll(ctx, adaptor, tasks, "Upstream task not found")
	case pollClassAuth:
		logger.LogWarn(ctx, common.LogText("task poll auth failure channel_id=%d http=%d", channelId, resp.StatusCode))
		return recordPollFailureForTasks(ctx, adaptor, tasks, pollClassAuth, resp.StatusCode, "")
	case pollClassTransient:
		return recordPollFailureForTasks(ctx, adaptor, tasks, pollClassTransient, resp.StatusCode, "")
	}
	responseItems, err := adaptor.ParseBatchResult(tasks, resp, responseBody)
	if err != nil {
		return recordPollFailureForTasks(ctx, adaptor, tasks, pollClassHookError, resp.StatusCode, err.Error())
	}
	batch := make(map[string]*model.Task, len(tasks))
	for _, task := range tasks {
		batch[task.GetUpstreamTaskID()] = task
	}
	for upstreamID, responseItem := range responseItems {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		task := batch[upstreamID]
		if task == nil {
			logger.LogWarn(ctx, common.LogText("Batch task response ignored: unknown task_id=%s", upstreamID))
			continue
		}
		snap := task.Snapshot()
		httpClass := classifyPollHTTP(resp.StatusCode)
		parsedStatus := model.TaskStatus(responseItem.TaskInfo.Status)
		if parsedStatus == model.TaskStatusUnknown || parsedStatus == "" || !knownPollStatus(parsedStatus) {
			if err := recordPollFailure(ctx, adaptor, task, snap.Status, pollClassUnrecognized, resp.StatusCode, responseItem.TaskInfo.Reason); err != nil {
				common.SysLog(common.LogText("UpdateSunoTask task error: %s", err.Error()))
			}
			continue
		}
		if httpClass == pollClassOtherClient && isNonTerminalPollStatus(parsedStatus) {
			if err := recordPollFailure(ctx, adaptor, task, snap.Status, pollClassUnrecognized, resp.StatusCode, responseItem.TaskInfo.Reason); err != nil {
				common.SysLog(common.LogText("UpdateSunoTask task error: %s", err.Error()))
			}
			continue
		}
		if isNonTerminalPollStatus(parsedStatus) {
			task.PrivateData.PollFailures = 0
		}
		if len(responseItem.TaskInfo.PluginState) > 0 {
			task.PrivateData.PluginState = responseItem.TaskInfo.PluginState
		}
		task.Status = lo.If(parsedStatus != "", parsedStatus).Else(task.Status)
		task.FailReason = lo.If(responseItem.TaskInfo.Reason != "", responseItem.TaskInfo.Reason).Else(task.FailReason)
		task.SubmitTime = lo.If(responseItem.SubmitTime != 0, responseItem.SubmitTime).Else(task.SubmitTime)
		task.StartTime = lo.If(responseItem.StartTime != 0, responseItem.StartTime).Else(task.StartTime)
		task.FinishTime = lo.If(responseItem.FinishTime != 0, responseItem.FinishTime).Else(task.FinishTime)
		if responseItem.TaskInfo.Progress != "" {
			task.Progress = responseItem.TaskInfo.Progress
		}
		if responseItem.TaskInfo.Reason != "" || task.Status == model.TaskStatusFailure {
			logger.LogInfo(ctx, common.LogText("%s failed: %s", task.TaskID, task.FailReason))
			task.Status = model.TaskStatusFailure
			task.Progress = "100%"
		}
		if responseItem.TaskInfo.Status == model.TaskStatusSuccess {
			task.Progress = "100%"
		}
		if responseItem.Data != nil {
			task.SetData(responseItem.Data)
		} else if task.Status == model.TaskStatusSuccess || task.Status == model.TaskStatusFailure {
			logger.LogWarn(ctx, common.LogText(
				"Batch task %s reached terminal status without data; preserving existing task data",
				task.TaskID,
			))
		}
		if responseItem.TaskInfo.Url != "" {
			task.PrivateData.ResultURL = responseItem.TaskInfo.Url
		}

		isDone := task.Status == model.TaskStatusSuccess || task.Status == model.TaskStatusFailure
		terminalTransition := isDone && snap.Status != task.Status
		won, updateErr := task.UpdateWithStatus(snap.Status)
		if updateErr != nil {
			common.SysLog(common.LogText("UpdateSunoTask task error: %s", updateErr.Error()))
			continue
		}
		if !won {
			logger.LogWarn(ctx, common.LogText("Batch task %s already transitioned by another process, skip billing", task.TaskID))
			continue
		}
		if terminalTransition {
			finalizeTerminalTask(ctx, adaptor, task, &responseItem.TaskInfo)
		}
	}
	return nil
}

// UpdateVideoTasks 按渠道更新所有视频任务
func UpdateVideoTasks(ctx context.Context, platform constant.TaskPlatform, taskChannelM map[int][]string, taskM map[string]*model.Task) error {
	channelIDs := make([]int, 0, len(taskChannelM))
	for channelID := range taskChannelM {
		channelIDs = append(channelIDs, channelID)
	}
	sort.Ints(channelIDs)

	var wg sync.WaitGroup
	for _, channelId := range channelIDs {
		taskIds := taskChannelM[channelId]
		if len(taskIds) == 0 {
			continue
		}
		taskIds = append([]string(nil), taskIds...)

		wg.Add(1)
		gopool.Go(func() {
			defer wg.Done()
			if err := updateVideoTasks(ctx, platform, channelId, taskIds, taskM); err != nil {
				logger.LogError(ctx, common.LogText("Channel #%d failed to update video async tasks: %s", channelId, err.Error()))
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return nil
}

func updateVideoTasks(ctx context.Context, platform constant.TaskPlatform, channelId int, taskIds []string, taskM map[string]*model.Task) error {
	logger.LogInfo(ctx, common.LogText("Channel #%d pending video tasks: %d", channelId, len(taskIds)))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(taskIds) == 0 {
		return nil
	}
	cacheGetChannel, err := model.CacheGetChannel(channelId)
	if err != nil {
		// D1 回退：缓存未命中（如缓存尚未同步）时按主键直读，禁用渠道也能取到凭证继续回源
		cacheGetChannel, err = model.GetChannelById(channelId, true)
	}
	if err != nil {
		// D2：渠道确已删除，物理上无法回源。不再"标 FAILURE 且不退款"（最糟组合：用户被扣、
		// 任务显示失败、又没查过上游），改为挂起标记 TIMEOUT_UNRESOLVED：保留预扣、不退款、
		// 停止自动轮询，待人工核对。
		var flagIDs []int64
		for _, upstreamID := range taskIds {
			if t, ok := taskM[upstreamID]; ok {
				flagIDs = append(flagIDs, t.ID)
			}
		}
		if errUpdate := model.TaskBulkUpdateByID(flagIDs, map[string]any{
			"status":      model.TaskStatusTimeoutUnresolved,
			"fail_reason": fmt.Sprintf("渠道 #%d 已删除，无法回源，待人工核对（未退款）", channelId),
		}); errUpdate != nil {
			common.SysLog(fmt.Sprintf("UpdateVideoTask flag unresolved error: %v", errUpdate))
		}
		return fmt.Errorf("channel %d not found (deleted): %w", channelId, err)
	}
	adaptor := GetTaskAdaptorFunc(platform)
	if adaptor == nil {
		return fmt.Errorf("video adaptor not found")
	}
	info := &relaycommon.RelayInfo{}
	info.ChannelMeta = &relaycommon.ChannelMeta{
		ChannelType:     cacheGetChannel.Type,
		ChannelId:       cacheGetChannel.Id,
		ChannelBaseUrl:  cacheGetChannel.GetBaseURL(),
		ChannelSetting:  cacheGetChannel.GetSetting(),
		HeadersOverride: cacheGetChannel.GetHeaderOverride(),
	}
	info.ApiKey = cacheGetChannel.Key
	adaptor.Init(info)
	disablePollingSleep := cacheGetChannel.GetOtherSettings().DisableTaskPollingSleep
	for i, taskId := range taskIds {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := updateVideoSingleTask(ctx, adaptor, cacheGetChannel, taskId, taskM); err != nil {
			logger.LogError(ctx, common.LogText("Failed to update video task %s: %s", taskId, err.Error()))
		}
		if disablePollingSleep || i == len(taskIds)-1 {
			continue
		}

		// sleep 1 second between tasks for this channel only.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(1 * time.Second):
		}
	}
	return nil
}

// RefetchAndSettleTask 供管理员手动补录：对单个任务重新回源上游并结算。
// 组装与后台轮询相同的 adaptor/渠道上下文后复用 updateVideoSingleTask，
// 计费恰好一次由 ApplyUpstreamTaskResult 的 CAS 保证；对已终态任务同样适用
// （用于找回被超时清扫丢弃的上游成功结果）。
func RefetchAndSettleTask(ctx context.Context, task *model.Task) (string, error) {
	if task == nil {
		return "", errors.New("task is nil")
	}
	if GetTaskAdaptorFunc == nil {
		return "", errors.New("task adaptor not initialized")
	}
	adaptor := GetTaskAdaptorFunc(task.Platform)
	if adaptor == nil {
		return "", fmt.Errorf("no adaptor for platform %s", task.Platform)
	}
	ch, err := model.GetChannelById(task.ChannelId, true)
	if err != nil {
		return "", fmt.Errorf("load channel %d: %w", task.ChannelId, err)
	}
	upstreamID := task.GetUpstreamTaskID()
	if upstreamID == "" {
		return "", errors.New("task has no upstream id")
	}
	beforeStatus := task.Status
	beforeQuota := task.Quota
	if err := updateVideoSingleTask(ctx, adaptor, ch, upstreamID, map[string]*model.Task{upstreamID: task}); err != nil {
		return "", err
	}
	latest, exist, err := model.GetByOnlyTaskId(task.TaskID)
	if err != nil || !exist || latest == nil {
		latest = task
	}
	switch {
	case beforeStatus == model.TaskStatusCancelled:
		// 用户取消：预扣已退还，ApplyUpstreamTaskResult 会拦截上游结果，补录不产生资金变动。
		// 必须单独返回，否则会落到 no_terminal 让管理员误以为上游还没跑完、退款还挂着。
		return "cancelled_no_settle", nil
	case latest.Status == model.TaskStatusFailure && beforeStatus != model.TaskStatusFailure:
		return "refunded", nil
	case beforeStatus == model.TaskStatusSuccess && latest.Status == model.TaskStatusSuccess:
		return "already_settled", nil
	case latest.Status == model.TaskStatusSuccess && latest.Quota != beforeQuota:
		return "settled_adjusted", nil
	case latest.Status == model.TaskStatusSuccess:
		return "settled_exact", nil
	case latest.Status == beforeStatus:
		return "no_terminal", nil
	default:
		return "status_changed", nil
	}
}

func updateVideoSingleTask(ctx context.Context, adaptor TaskPollingAdaptor, ch *model.Channel, taskId string, taskM map[string]*model.Task) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	baseURL := constant.GetChannelBaseURL(ch.Type)
	if ch.GetBaseURL() != "" {
		baseURL = ch.GetBaseURL()
	}
	proxy := ch.GetSetting().Proxy

	task := taskM[taskId]
	if task == nil {
		logger.LogError(ctx, common.LogText("Task %s not found in taskM", taskId))
		return fmt.Errorf("task %s not found", taskId)
	}
	key := ch.Key

	privateData := task.PrivateData
	if privateData.Key != "" {
		key = privateData.Key
	}
	snap := task.Snapshot()
	resp, err := adaptor.FetchTask(baseURL, key, task, proxy)
	if err != nil {
		return recordPollFailure(ctx, adaptor, task, snap.Status, pollClassTransport, 0, err.Error())
	}
	defer resp.Body.Close()
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return recordPollFailure(ctx, adaptor, task, snap.Status, pollClassTransport, resp.StatusCode, err.Error())
	}

	// 上游明确返回 404/410（记录不存在/已过期）：无法判定任务真实成败，按"未解析"处理——
	// 不进入 ApplyUpstreamTaskResult（避免空状态被误判为 FAILURE 并退款），交由超时回源
	// 退避重试，最终挂起标记待人工核对。
	switch classifyPollHTTP(resp.StatusCode) {
	case pollClassNotFound:
		logger.LogWarn(ctx, common.LogText("task %s poll %s (failures=%d, http=%d): %s", task.TaskID, pollClassNotFound, task.PrivateData.PollFailures, resp.StatusCode, unrecognizedPollDetail("", responseBody)))
		return fmt.Errorf("upstream task record not found (HTTP %d) for task %s", resp.StatusCode, taskId)
	case pollClassAuth:
		logger.LogWarn(ctx, common.LogText("task poll auth failure channel_id=%d task=%s http=%d", ch.Id, task.TaskID, resp.StatusCode))
		return recordPollFailure(ctx, adaptor, task, snap.Status, pollClassAuth, resp.StatusCode, "")
	case pollClassTransient:
		return recordPollFailure(ctx, adaptor, task, snap.Status, pollClassTransient, resp.StatusCode, "")
	}

	// 文件日志只记元信息：上游响应正文已落 tasks.data，不再双写。
	logger.LogDebug(ctx, "updateVideoSingleTask upstream response: %d bytes", len(responseBody))

	// 按用户 token 费率缩放上游响应中的 usage token 数（仅「按 seedance 计费」的
	// 任务会被改写，其余原样返回）；必须在 ParseTaskResult / ApplyUpstreamTaskResult
	// 之前执行，使计费结算、task.Data 快照与客户端可见 JSON 自动跟随缩放后的值。
	responseBody = ScaleSeedanceTaskUsageByUserRate(responseBody, task, "[TaskPolling]")

	taskResult := &relaycommon.TaskInfo{}
	// try parse as New API response format
	var responseItems taskdto.TaskResponse[model.Task]
	if err = common.Unmarshal(responseBody, &responseItems); err == nil && responseItems.IsSuccess() {
		t := responseItems.Data
		logger.LogDebug(ctx, "updateVideoSingleTask parsed as new api response format: task_id=%s status=%s", t.TaskID, t.Status)
		taskResult.TaskID = t.TaskID
		taskResult.Status = string(t.Status)
		taskResult.Url = t.GetResultURL()
		taskResult.Progress = t.Progress
		taskResult.Reason = t.FailReason
		taskResult.FinishTime = t.FinishTime
	} else if taskResult, err = adaptor.ParseTaskResult(task, resp, responseBody); err != nil {
		return recordPollFailure(ctx, adaptor, task, snap.Status, pollClassHookError, resp.StatusCode, err.Error())
	}

	logger.LogDebug(ctx, "updateVideoSingleTask taskResult: %+v", taskResult)

	// 其他 4xx（非鉴权/非 404）且解析出非终态：上游响应不可信，按未识别计数，
	// 避免把错误页里的状态误当任务进展。
	parsedStatus := model.TaskStatus(taskResult.Status)
	if classifyPollHTTP(resp.StatusCode) == pollClassOtherClient && isNonTerminalPollStatus(parsedStatus) {
		return recordPollFailure(ctx, adaptor, task, snap.Status, pollClassUnrecognized, resp.StatusCode, unrecognizedPollDetail(taskResult.Reason, responseBody))
	}

	return ApplyUpstreamTaskResult(ctx, adaptor, task, taskResult, responseBody)
}

// ApplyUpstreamTaskResult 把上游查询结果 taskResult 写回本地任务并做 CAS 状态迁移，
// 进入终态时执行计费处理（成功 → 差额结算，失败 → 全额退款）。
// 后台轮询与客户端实时查询旁路（relay 的 arkNativePassthroughFetch / tryRealtimeFetch）
// 共用本函数：任务一旦进入终态就不再被 GetAllUnFinishSyncTasks 捞起，谁先把任务
// 推进到终态谁负责结算，另一方 CAS 失败即跳过，保证计费恰好执行一次。
// responseBody 为上游原始查询响应，用于 task.Data 快照与空状态错误探测。
func ApplyUpstreamTaskResult(ctx context.Context, adaptor TaskPollingAdaptor, task *model.Task, taskResult *relaycommon.TaskInfo, responseBody []byte) error {
	snap := task.Snapshot()

	// 用户取消是计费终态（预扣已全额退还）：上游稍后报成功也不得再结算，否则同一
	// 任务先退款后扣费。实时透传查询与管理员补录都会走到这里，统一在此拦截。
	if snap.Status == model.TaskStatusCancelled {
		logger.LogInfo(ctx, fmt.Sprintf("Task %s cancelled by user, ignore upstream result %q", task.TaskID, taskResult.Status))
		return nil
	}

	if taskResult.Status == "" {
		//taskResult = relaycommon.FailTaskInfo("upstream returned empty status")
		errorResult := &dto.GeneralErrorResponse{}
		if err := common.Unmarshal(responseBody, &errorResult); err == nil {
			openaiError := errorResult.TryToOpenAIError()
			if openaiError != nil {
				// 返回规范的 OpenAI 错误格式，提取错误信息，判断错误是否为任务失败
				if openaiError.Code == "429" {
					// 429 错误通常表示请求过多或速率限制，暂时不认为是任务失败，保持原状态等待下一轮轮询
					return nil
				}

				// 其他错误认为是任务失败，记录错误信息并更新任务状态
				taskResult = relaycommon.FailTaskInfo("upstream returned error")
			} else {
				// unknown error format, log original response
				logger.LogError(ctx, fmt.Sprintf("Task %s returned empty status with unrecognized error format, response: %s", task.TaskID, common.LocalLogPreview(string(responseBody))))
				taskResult = relaycommon.FailTaskInfo("upstream returned unrecognized message")
			}
		}
	}
	parsedStatus := model.TaskStatus(taskResult.Status)
	if parsedStatus == model.TaskStatusUnknown || parsedStatus == "" || !knownPollStatus(parsedStatus) {
		return recordPollFailure(ctx, adaptor, task, snap.Status, pollClassUnrecognized, 0, unrecognizedPollDetail(taskResult.Reason, responseBody))
	}

	task.Data = redactVideoResponseBody(responseBody)
	if len(taskResult.PluginState) > 0 {
		task.PrivateData.PluginState = taskResult.PluginState
	}
	if isNonTerminalPollStatus(parsedStatus) {
		task.PrivateData.PollFailures = 0
	}

	now := time.Now().Unix()
	// 完成时间优先采用上游报告的终态时刻（漏结算任务被很久后的查询补结算时，
	// 本地检测时刻会严重偏离真实完成时间）；拒绝异常时钟（未来时间/早于提交
	// 时间）并回退到本地检测时刻。
	finishAt := now
	if ts := taskResult.FinishTime; ts > 0 && ts <= now && ts >= task.SubmitTime {
		finishAt = ts
	}
	shouldFinalizeBilling := false

	task.Status = parsedStatus
	switch parsedStatus {
	case model.TaskStatusSubmitted:
		task.Progress = taskcommon.ProgressSubmitted
	case model.TaskStatusQueued:
		task.Progress = taskcommon.ProgressQueued
	case model.TaskStatusInProgress:
		task.Progress = taskcommon.ProgressInProgress
		if task.StartTime == 0 {
			task.StartTime = now
		}
	case model.TaskStatusSuccess:
		task.Progress = taskcommon.ProgressComplete
		if task.FinishTime == 0 {
			task.FinishTime = finishAt
		}
		if strings.HasPrefix(taskResult.Url, "data:") {
			// data: URI (e.g. Vertex base64 encoded video) — keep in Data, not in ResultURL
			task.PrivateData.ResultURL = taskcommon.BuildProxyURL(task.TaskID)
		} else if taskResult.Url != "" {
			// Direct upstream URL (e.g. Kling, Ali, Doubao, etc.)
			task.PrivateData.ResultURL = taskResult.Url
		} else {
			// No URL from adaptor — construct proxy URL using public task ID
			task.PrivateData.ResultURL = taskcommon.BuildProxyURL(task.TaskID)
		}
		// 记录上游终态返回的视频计费时长（wan usage.duration / seedance duration），
		// 供结算/退款/预扣回填日志的 other.video_seconds 展示。时长属上游可控输入：
		// NaN/负值不记录（NaN > 0 为 false），荒谬值钳制到与计费相同的上限。
		if d := taskResult.Duration; d > 0 && !math.IsInf(d, 0) {
			task.PrivateData.VideoSeconds = math.Min(d, float64(common.MaxTaskDurationSeconds))
		}
		shouldFinalizeBilling = true
	case model.TaskStatusFailure:
		task.Status = model.TaskStatusFailure
		task.Progress = taskcommon.ProgressComplete
		if task.FinishTime == 0 {
			task.FinishTime = finishAt
		}
		task.FailReason = taskResult.Reason
		logger.LogInfo(ctx, common.LogText("Task %s failed: %s", task.TaskID, task.FailReason))
		taskResult.Progress = taskcommon.ProgressComplete
		shouldFinalizeBilling = true
	}
	if taskResult.Progress != "" {
		task.Progress = taskResult.Progress
	}

	// 幂等防回退：已成功结算（SUCCESS）的任务是计费终态。后续重放（重复补录、实时
	// 旁路、上游记录过期/查询报错被解析为 FAILURE）不得把它改判 FAILURE 触发全额
	// 退款，否则会产生错误退款数据。SUCCESS→SUCCESS 的漏结算补偿不受影响，仍走
	// RecalculateTaskQuota 的 delta=0 幂等路径（重复应用不产生第二笔日志/资金变动）。
	if snap.Status == model.TaskStatusSuccess && task.Status == model.TaskStatusFailure {
		logger.LogWarn(ctx, fmt.Sprintf("Task %s already settled as SUCCESS, ignore regression to FAILURE", task.TaskID))
		return nil
	}

	isDone := task.Status == model.TaskStatusSuccess || task.Status == model.TaskStatusFailure
	if isDone && snap.Status != task.Status {
		won, err := task.UpdateWithStatus(snap.Status)
		if err != nil {
			logger.LogError(ctx, common.LogText("UpdateWithStatus failed for task %s: %s", task.TaskID, err.Error()))
			shouldFinalizeBilling = false
		} else if !won {
			logger.LogWarn(ctx, common.LogText("Task %s CAS lost or no-op update, skip billing", task.TaskID))
			shouldFinalizeBilling = false
		}
	} else if !snap.Equal(task.Snapshot()) {
		if _, err := task.UpdateWithStatus(snap.Status); err != nil {
			logger.LogError(ctx, common.LogText("Failed to update task %s: %s", task.TaskID, err.Error()))
		}
	} else {
		// No changes, skip update
		logger.LogDebug(ctx, "No update needed for task %s", task.TaskID)
	}

	if shouldFinalizeBilling {
		finalizeTerminalTask(ctx, adaptor, task, taskResult)
	}

	return nil
}

// finalizeTerminalTask 终态统一收尾（状态 CAS 赢家调用，恰好一次）：采样 + 结算 + 失败兜底退款。
func finalizeTerminalTask(ctx context.Context, adaptor TaskPollingAdaptor, task *model.Task, taskResult *relaycommon.TaskInfo) {
	perfmetrics.RecordTaskResult(task, taskResult)
	billingSettled := settleTaskBillingOnComplete(ctx, adaptor, task, taskResult)
	if task.Status == model.TaskStatusFailure && !billingSettled && task.Quota != 0 {
		// 传入上游真实用量：整单退款日志负向冲销预扣回填行，
		// 上游对账才能把失败任务的 tokens 净额归零。
		refundPrompt, refundCompletion := splitTaskUsageTokens(taskResult)
		RefundTaskQuota(ctx, task, task.FailReason, refundPrompt, refundCompletion)
	}
	reportFinalTask(task)
}

func redactVideoResponseBody(body []byte) []byte {
	// Only the redacted members change; the rest keeps the upstream bytes.
	if !ojson.ValidBytes(body) || !ojson.GetBytesNoCopy(body, "@this").IsObject() {
		return body
	}
	doc := ojson.NewDoc(body)
	if resp := ojson.GetBytesNoCopy(body, "response"); resp.IsObject() {
		_ = doc.Delete("response.bytesBase64Encoded")
		if video := resp.Get("video"); video.Type == ojson.String {
			_ = doc.Set("response.video", truncateBase64(video.Str))
		}
		if videos := resp.Get("videos"); videos.IsArray() {
			for i, video := range videos.Array() {
				if video.IsObject() {
					_ = doc.Delete(fmt.Sprintf("response.videos.%d.bytesBase64Encoded", i))
				}
			}
		}
	}
	if steps := ojson.GetBytesNoCopy(body, "steps"); steps.IsArray() {
		for i, step := range steps.Array() {
			parts := step.Get("content")
			if !parts.IsArray() {
				continue
			}
			for j, part := range parts.Array() {
				if part.Get("type").String() == "video" {
					_ = doc.Delete(fmt.Sprintf("steps.%d.content.%d.data", i, j))
				}
			}
		}
	}
	return doc.Bytes()
}

func truncateBase64(s string) string {
	const maxKeep = 256
	if len(s) <= maxKeep {
		return s
	}
	return s[:maxKeep] + "..."
}

// splitTaskUsageTokens 把上游任务用量拆成 prompt/completion 用于日志展示：
// 上游只给 total（如方舟视频 completion=total）时全部按 completion 记录；
// 给了 completion 时 prompt = total - completion（负值兜底为 0）。
func splitTaskUsageTokens(taskResult *relaycommon.TaskInfo) (promptTokens, completionTokens int) {
	if taskResult == nil || taskResult.TotalTokens <= 0 {
		return 0, 0
	}
	completionTokens = taskResult.CompletionTokens
	if completionTokens <= 0 || completionTokens > taskResult.TotalTokens {
		return 0, taskResult.TotalTokens
	}
	return taskResult.TotalTokens - completionTokens, completionTokens
}

// settleTaskBillingOnComplete 任务完成时的统一计费调整（仅成功任务）。
// 返回 true 表示用量结算路径已接管最终计费；失败任务仅在返回 false 时补做全额退款。
// 优先级：1. tiered snapshot → 2. adaptor 调整 → 3. token 重算。
//
// 表达式求值失败会保留预扣额度，因此也视为已接管，避免错误全退。
func settleTaskBillingOnComplete(ctx context.Context, adaptor TaskPollingAdaptor, task *model.Task, taskResult *relaycommon.TaskInfo) bool {
	// 失败任务不做差额结算，由调用方全额退款（也不回填预扣日志）。
	if task.Status == model.TaskStatusFailure {
		return false
	}
	// 按次计费的成功任务保持预扣；失败任务由调用方全额退款。
	if bc := task.PrivateData.BillingContext; bc != nil && bc.PerCallBilling {
		logger.LogInfo(ctx, common.LogText("task %s is billed per request, skipping difference settlement", task.TaskID))
		return false
	}
	// 回填预扣消费日志的真实 tokens/耗时：差额为 0（预扣准确）时
	// RecalculateTaskQuota 不写差额行，tokens 会完全丢失；差额非 0 时原预扣行
	// 也仍是 0。统一在此补展示字段（不改资金），使日志页原行反映真实消耗。
	backfillPreConsumeLogUsage(ctx, task, taskResult)
	// 上游支付快照必须在 adaptor 调整 BillingContext 与差额结算之后计算
	// （seedance 会按响应分辨率覆盖快照倍率），defer 保证各结算路径都覆盖。
	defer backfillTaskUpstreamPaid(ctx, task, taskResult)
	if bc := task.PrivateData.BillingContext; bc != nil && bc.TieredSnapshot != nil {
		result, usageFacts, err := EvaluateTaskCompletionUsage(bc.TieredSnapshot, taskResult.UsageFacts)
		if err != nil {
			logger.LogWarn(ctx, common.LogText("task %s expression settlement failed, keeping the pre-consumed quota: %v", task.TaskID, err))
			return true
		}
		if result.Clamp != nil {
			logger.LogWarn(ctx, common.LogText("task %s expression settlement quota was clamped: %+v", task.TaskID, result.Clamp))
		}
		bc.TieredSnapshot.UsageFacts = usageFacts
		bc.TieredSnapshot.EstimatedTier = result.MatchedTier
		promptTokens, completionTokens := splitTaskUsageTokens(taskResult)
		RecalculateTaskQuotaWithUsage(ctx, task, result.ActualQuotaAfterGroup, common.NewMessage("Settled by the task usage expression"), promptTokens, completionTokens, result.Clamp)
		return true
	}
	// 优先让 adaptor 决定最终额度。
	if actualQuota := adaptor.AdjustBillingOnComplete(task, taskResult); actualQuota > 0 {
		promptTokens, completionTokens := splitTaskUsageTokens(taskResult)
		RecalculateTaskQuotaWithUsage(ctx, task, actualQuota, common.NewMessage("Adjusted by the channel adaptor"), promptTokens, completionTokens)
		return true
	}
	// 回退到 token 重算。
	tokens := taskResult.TotalTokens
	if tokens == 0 && taskResult.CompletionTokens > 0 {
		tokens = taskResult.CompletionTokens
	}
	if tokens > 0 {
		RecalculateTaskQuotaByTokens(ctx, task, tokens)
		return true
	}
	return false
}

func classifyPollHTTP(statusCode int) string {
	switch {
	case statusCode >= 200 && statusCode < 300:
		return pollClassOK
	case statusCode == http.StatusNotFound || statusCode == http.StatusGone:
		return pollClassNotFound
	case statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden:
		return pollClassAuth
	case statusCode == http.StatusTooManyRequests || statusCode >= 500:
		return pollClassTransient
	case statusCode >= 400 && statusCode < 500:
		return pollClassOtherClient
	default:
		return pollClassTransient
	}
}

func knownPollStatus(status model.TaskStatus) bool {
	switch status {
	case model.TaskStatusNotStart, model.TaskStatusSubmitted, model.TaskStatusQueued, model.TaskStatusInProgress, model.TaskStatusSuccess, model.TaskStatusFailure:
		return true
	default:
		return false
	}
}

func isNonTerminalPollStatus(status model.TaskStatus) bool {
	switch status {
	case model.TaskStatusNotStart, model.TaskStatusSubmitted, model.TaskStatusQueued, model.TaskStatusInProgress:
		return true
	default:
		return false
	}
}

// unrecognizedPollDetail pairs the plugin's reason with a bounded copy of the
// upstream body so the WARN line is enough to diagnose a parser gap.
func unrecognizedPollDetail(reason string, body []byte) string {
	const maxBodyChars = 512
	redacted := string(redactVideoResponseBody(body))
	if len(redacted) > maxBodyChars {
		redacted = redacted[:maxBodyChars] + "…"
	}
	if strings.TrimSpace(reason) == "" {
		return "body=" + redacted
	}
	return reason + "; body=" + redacted
}

func recordPollFailure(ctx context.Context, adaptor TaskPollingAdaptor, task *model.Task, fromStatus model.TaskStatus, class string, statusCode int, detail string) error {
	task.PrivateData.PollFailures++
	// TASK_POLL_MAX_FAILURES <= 0 disables the consecutive-failure cutoff, matching
	// TASK_TIMEOUT_MINUTES semantics; the 72h sweep (TASK_TIMEOUT_MINUTES default
	// 4320) remains the only backstop.
	giveUp := constant.TaskPollMaxFailures > 0 && task.PrivateData.PollFailures >= constant.TaskPollMaxFailures
	if giveUp || class == pollClassUnrecognized || class == pollClassHookError {
		// The redacted body is intentionally not persisted to Task.Data on these
		// paths, and the fail reason of a task that is given up is a fixed
		// sentence, so the WARN line is the only operator-visible copy of the
		// class, the status and what the plugin could not interpret.
		logger.LogWarn(ctx, common.LogText("task %s poll %s (failures=%d, http=%d): %s", task.TaskID, class, task.PrivateData.PollFailures, statusCode, detail))
	}
	if giveUp {
		return failTaskFromPoll(ctx, adaptor, task, fromStatus, "Failed to query the upstream task status")
	}
	if _, err := task.UpdateWithStatus(fromStatus); err != nil {
		return err
	}
	return nil
}

func recordPollFailureForTasks(ctx context.Context, adaptor TaskPollingAdaptor, tasks []*model.Task, class string, statusCode int, detail string) error {
	var firstErr error
	for _, task := range tasks {
		if task == nil {
			continue
		}
		if err := recordPollFailure(ctx, adaptor, task, task.Status, class, statusCode, detail); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func failTaskFromPoll(ctx context.Context, adaptor TaskPollingAdaptor, task *model.Task, fromStatus model.TaskStatus, reason string) error {
	now := time.Now().Unix()
	task.Status = model.TaskStatusFailure
	task.Progress = taskcommon.ProgressComplete
	if task.FinishTime == 0 {
		task.FinishTime = now
	}
	task.FailReason = reason
	won, err := task.UpdateWithStatus(fromStatus)
	if err != nil {
		return err
	}
	if !won {
		return nil
	}
	finalizeTerminalTask(ctx, adaptor, task, relaycommon.FailTaskInfo(reason))
	return nil
}

func failTasksFromPoll(ctx context.Context, adaptor TaskPollingAdaptor, tasks []*model.Task, reason string) error {
	var firstErr error
	for _, task := range tasks {
		if task == nil {
			continue
		}
		if err := failTaskFromPoll(ctx, adaptor, task, task.Status, reason); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// backfillPreConsumeLogUsage 把上游终态的真实 tokens 与耗时回填到提交时的预扣
// 消费日志行，仅补展示字段。耗时优先采用上游终态时刻与提交时刻之差。
// 日志库不可用时降级跳过并留痕：本函数只补展示字段，不影响结算；gopool 会吞掉
// goroutine 的 panic，缺库若不显式记录就完全看不出来。
func backfillPreConsumeLogUsage(ctx context.Context, task *model.Task, taskResult *relaycommon.TaskInfo) {
	if model.LOG_DB == nil {
		logger.LogWarn(ctx, fmt.Sprintf("跳过回填预扣消费日志 task %s: 日志库不可用", task.TaskID))
		return
	}
	promptTokens, completionTokens := splitTaskUsageTokens(taskResult)
	now := time.Now().Unix()
	finishAt := now
	if ts := taskResult.FinishTime; ts > 0 && ts <= now && ts >= task.SubmitTime {
		finishAt = ts
	}
	useTime := int(finishAt - task.SubmitTime)
	if useTime < 0 {
		useTime = 0
	}
	videoSeconds := task.PrivateData.VideoSeconds
	if promptTokens+completionTokens <= 0 && useTime <= 0 && videoSeconds <= 0 {
		return
	}
	// 预扣回填行是上游对账唯一计入行：被用户费率缩放过的任务（seedance）
	// 需额外写入缩放前的原始 tokens，其余链路传 0 走回退口径。
	upstreamPrompt, upstreamCompletion := 0, 0
	if scale := task.TokenRateScale; scale != nil {
		upstreamPrompt = int(scale.OriginalTotalTokens - scale.OriginalCompletionTokens)
		if upstreamPrompt < 0 {
			upstreamPrompt = 0
		}
		upstreamCompletion = int(scale.OriginalCompletionTokens)
	}
	n, err := model.UpdateTaskConsumeLogUsage(task.TaskID, promptTokens, completionTokens, useTime, upstreamPrompt, upstreamCompletion, videoSeconds, task.TokenRateScale)
	if err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("回填预扣消费日志失败 task %s: %s", task.TaskID, err.Error()))
		return
	}
	if n > 0 {
		logger.LogInfo(ctx, fmt.Sprintf("任务 %s 回填预扣消费日志 tokens=%d+%d 耗时=%ds 视频秒数=%.2f", task.TaskID, promptTokens, completionTokens, useTime, videoSeconds))
		// 首次回填才累计上游测试期成本（重放时 n=0），tokens 口径与账单聚合
		// 一致：upstream 列非 0 优先，否则回退计费 tokens。失败任务从不回填，
		// 退款/差额结算行不重复累计。
		costPrompt, costCompletion := promptTokens, completionTokens
		if upstreamPrompt > 0 {
			costPrompt = upstreamPrompt
		}
		if upstreamCompletion > 0 {
			costCompletion = upstreamCompletion
		}
		model.AccumulateChannelUpstreamCost(task.ChannelId, taskModelName(task), costPrompt, costCompletion)
	}
}
