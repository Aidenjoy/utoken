package service

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

// 日志异步导出：使用日志/任务日志按当前筛选条件生成 CSV（UTF-8 BOM，
// Excel 可直接打开），文件落盘 upload/exports/<taskID>.csv，下载链接 24h
// 有效，过期文件与陈旧任务行由定时清理任务回收。
// 金额列为纯数字（6 位小数）、币种单位放表头：带符号单元格会被 Excel
// 自动识别为货币格式（仅 2 位小数），0.009146 显示成 ¥0.00。
// tokens 按原始/计费 × 输入/输出/缓存拆六列，中间缀费率列（同日志页「费率」），
// 否则看不出原始与计费 tokens 的缩放关系。
// 渠道应收/实收取日志 other.admin_info 快照（老快照无应收列时回退实收），
// 利润 = 费用 − 渠道实收；退款行费用取负、快照本身带符号。
// 表头列名与使用日志/任务日志页表格列名一致（费用/渠道应收/渠道实收/利润等），
// 拆分列以页面列名为前缀（如「原始 Tokens 输入」），便于逐列对照。
// 无快照的行金额留空（「—」），绝不按当前配置现算。
//
// 排队与限流：每次导出独立 active_key（FIFO 排队），与清理任务共用
// log_export 锁组（同一时刻只跑一个导出，保护日志库负载）。
// id 游标分批（500 行/批 + 批间 50ms）流式写盘；ClickHouse 日志库无稳定
// 主键，改用 offset 分页（稳定排序）。每批重读 payload 响应取消控制。

const (
	logExportBatchSize  = 500
	logExportBatchPause = 50 * time.Millisecond
	logExportMaxRows    = 1000000
	logExportTTL        = 24 * time.Hour
	logExportRowPrune   = 7 * 24 * time.Hour

	LogExportKindUsage = "usage"
	LogExportKindTask  = "task"

	LogExportControlCancel = "cancel"

	LogExportPhaseRunning   = "running"
	LogExportPhaseCompleted = "completed"
)

// LogExportDir 导出文件落盘目录（相对进程工作目录，同 upload/local 先例）。
const LogExportDir = "upload/exports"

// LogExportFilePath 导出文件磁盘路径。taskID 由系统生成（systask_+随机串），
// 下载入口只按任务行 TaskID 拼路径，不接受客户端传入文件名，杜绝路径穿越。
func LogExportFilePath(taskID string) string {
	return filepath.Join(LogExportDir, taskID+".csv")
}

type logExportHandler struct{}

func (logExportHandler) Type() string { return model.SystemTaskTypeLogExport }

// LockGroup 导出与导出清理共用一把锁：串行执行，限制日志库并发负载。
func (logExportHandler) LockGroup() string { return model.SystemTaskTypeLogExport }

func (logExportHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	runLogExportTask(ctx, task, runnerID)
}

type logExportCleanupHandler struct{}

func (logExportCleanupHandler) Type() string { return model.SystemTaskTypeLogExportCleanup }

func (logExportCleanupHandler) LockGroup() string { return model.SystemTaskTypeLogExport }

func (logExportCleanupHandler) Enabled() bool { return true }

func (logExportCleanupHandler) Interval() time.Duration { return time.Hour }

func (logExportCleanupHandler) NewPayload() any { return &LogExportCleanupPayload{} }

func (logExportCleanupHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	runLogExportCleanupTask(ctx, task, runnerID)
}

func init() {
	RegisterSystemTaskHandler(logExportHandler{})
	RegisterSystemTaskHandler(logExportCleanupHandler{})
}

// LogExportPayload 导出参数兼控制通道（每批重读，取消立即响应）。
// LogFilter/TaskFilter 与列表接口筛选口径完全一致（按 Kind 二选一）。
type LogExportPayload struct {
	Kind            string                    `json:"kind"`
	LogFilter       model.LogListFilter       `json:"log_filter"`
	TaskFilter      model.SyncTaskQueryParams `json:"task_filter"`
	Filename        string                    `json:"filename"`
	RequestedByName string                    `json:"requested_by_name"`
	Control         string                    `json:"control"`
}

// LogExportState 每批落库的进度断点（导出不可续跑，重试=新任务从头生成）。
type LogExportState struct {
	Phase     string `json:"phase"`
	Processed int    `json:"processed"`
	LastId    int64  `json:"last_id"`
	Offset    int    `json:"offset"`
	StartedAt int64  `json:"started_at"`
	LastError string `json:"last_error"`
}

// LogExportResult 完成结果：File 为磁盘文件名（<taskID>.csv），
// ExpiresAt 之后下载入口拒绝（文件由清理任务回收）。
type LogExportResult struct {
	Phase     string `json:"phase"`
	File      string `json:"file"`
	Filename  string `json:"filename"`
	Size      int64  `json:"size"`
	Rows      int    `json:"rows"`
	ExpiresAt int64  `json:"expires_at"`
}

type LogExportCleanupPayload struct{}

type LogExportCleanupResult struct {
	RemovedFiles int `json:"removed_files"`
	RemovedTasks int `json:"removed_tasks"`
}

func runLogExportTask(ctx context.Context, task *model.SystemTask, runnerID string) {
	payload := LogExportPayload{}
	if err := task.DecodePayload(&payload); err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	if payload.Kind != LogExportKindUsage && payload.Kind != LogExportKindTask {
		failSystemTask(task, runnerID, errors.New("导出类型无效"))
		return
	}
	state := LogExportState{Phase: LogExportPhaseRunning, StartedAt: common.GetTimestamp()}
	if err := model.UpdateSystemTaskState(task.TaskID, runnerID, state); err != nil {
		logSystemTaskLockError(ctx, task, err)
		return
	}

	if err := os.MkdirAll(LogExportDir, 0o755); err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	path := LogExportFilePath(task.TaskID)
	file, err := os.Create(path)
	if err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	// 失败/取消时回收半成品文件；成功路径 close 后保留供下载。
	succeeded := false
	defer func() {
		_ = file.Close()
		if !succeeded {
			_ = os.Remove(path)
		}
	}()
	// UTF-8 BOM：Excel 直接打开不乱码（同账单中心 writeBillingCSV 先例）。
	if _, err := file.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	writer := csv.NewWriter(file)
	if payload.Kind == LogExportKindUsage {
		err = writer.Write([]string{"请求 ID", "上游请求 ID", "时间", "渠道", "模型", "原始 Tokens 输入", "原始 Tokens 输出", "原始 Tokens 缓存", "原始 Tokens 缓存写入", "费率", "Tokens 输入", "Tokens 输出", "Tokens 缓存", "Tokens 缓存写入", logExportAmountHeader("费用"), logExportAmountHeader("渠道应收"), logExportAmountHeader("渠道实收"), logExportAmountHeader("利润"), "优惠状态"})
	} else {
		err = writer.Write([]string{"提交时间", "任务 ID", "平台", "操作", "渠道", "模型", "状态", logExportAmountHeader("费用"), logExportAmountHeader("渠道应收"), logExportAmountHeader("渠道实收"), logExportAmountHeader("利润"), "优惠状态"})
	}
	if err != nil {
		failSystemTask(task, runnerID, err)
		return
	}

	for {
		if err := ctx.Err(); err != nil {
			failSystemTask(task, runnerID, err)
			return
		}
		// 每批重读任务行：响应取消控制（主键查询，成本可忽略）。
		latest, err := model.GetSystemTaskByTaskID(task.TaskID)
		if err != nil || latest == nil {
			failSystemTask(task, runnerID, fmt.Errorf("重读导出任务失败: %v", err))
			return
		}
		if err := latest.DecodePayload(&payload); err != nil {
			failSystemTask(task, runnerID, err)
			return
		}
		if payload.Control == LogExportControlCancel {
			failSystemTask(task, runnerID, errors.New("导出已取消"))
			return
		}

		var rows [][]string
		batchLen := 0
		if payload.Kind == LogExportKindUsage {
			logs, scanErr := model.ScanLogsForExport(payload.LogFilter, state.LastId, state.Offset, logExportBatchSize)
			if scanErr != nil {
				failSystemTask(task, runnerID, scanErr)
				return
			}
			if len(logs) == 0 {
				break
			}
			rows = make([][]string, 0, len(logs))
			for _, log := range logs {
				rows = append(rows, logExportUsageRow(log))
			}
			state.LastId = int64(logs[len(logs)-1].Id)
			state.Offset += len(logs)
			batchLen = len(logs)
		} else {
			tasks, scanErr := model.TaskScanForExport(payload.TaskFilter, state.LastId, logExportBatchSize)
			if scanErr != nil {
				failSystemTask(task, runnerID, scanErr)
				return
			}
			if len(tasks) == 0 {
				break
			}
			rows = make([][]string, 0, len(tasks))
			for _, t := range tasks {
				rows = append(rows, logExportTaskRow(t))
			}
			state.LastId = tasks[len(tasks)-1].ID
			batchLen = len(tasks)
		}
		state.Processed += batchLen
		if err := writeLogExportBatch(writer, rows); err != nil {
			failSystemTask(task, runnerID, err)
			return
		}
		if err := model.UpdateSystemTaskState(task.TaskID, runnerID, state); err != nil {
			logSystemTaskLockError(ctx, task, err)
			return
		}
		if batchLen < logExportBatchSize {
			break
		}
		if state.Processed >= logExportMaxRows {
			failSystemTask(task, runnerID, fmt.Errorf("导出行数超过上限 %d，请缩小筛选范围", logExportMaxRows))
			return
		}
		select {
		case <-ctx.Done():
			failSystemTask(task, runnerID, ctx.Err())
			return
		case <-time.After(logExportBatchPause):
		}
	}

	writer.Flush()
	if err := writer.Error(); err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	if err := file.Close(); err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	succeeded = true
	state.Phase = LogExportPhaseCompleted
	if err := model.UpdateSystemTaskState(task.TaskID, runnerID, state); err != nil {
		logSystemTaskLockError(ctx, task, err)
		return
	}
	result := LogExportResult{
		Phase:     LogExportPhaseCompleted,
		File:      task.TaskID + ".csv",
		Filename:  payload.Filename,
		Size:      info.Size(),
		Rows:      state.Processed,
		ExpiresAt: common.GetTimestamp() + int64(logExportTTL.Seconds()),
	}
	if err := model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, result, ""); err != nil {
		logSystemTaskLockError(ctx, task, err)
	}
}

func writeLogExportBatch(writer *csv.Writer, rows [][]string) error {
	for _, row := range rows {
		if err := writer.Write(row); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

// logExportAmount 金额列纯数字（8 位小数，TOKENS 展示为整数额度）。
// 带货币符号的单元格会被 Excel 自动转成货币格式（仅 2 位小数），
// 小额费用全显示成 0.00；符号改放表头，单元格保留全精度且可直接求和。
func logExportAmount(quota int) string {
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		return strconv.Itoa(quota)
	}
	usd := float64(quota) / common.QuotaPerUnit
	return strconv.FormatFloat(usd*operation_setting.GetUsdToCurrencyRate(operation_setting.USDExchangeRate), 'f', 8, 64)
}

// logExportAmountHeader 金额表头缀当前展示币种单位（TOKENS 展示为额度）。
func logExportAmountHeader(name string) string {
	if symbol := operation_setting.GetCurrencySymbol(); symbol != "" {
		return name + "(" + symbol + ")"
	}
	return name + "(tokens)"
}

// logExportUsageRow 使用日志导出行。费用列（下游实付）按类型带符号（退款为负），
// 渠道应收/实收/利润取快照原值；无快照留空，绝不现算。
// tokens 八列口径同日志页：原始取 upstream_* 列（缺失回退缩放快照与计费值），
// 缓存读/写取 other.cache_tokens 与 cache_creation_*（费率缩放只作用于输出，缓存不被缩放），
// 写入取 max(总量, 5m+1h) 同页面子行；
// 费率列取 admin_info.token_rate_scale.rate（无缩放为 1），纯数字便于核算。
func logExportUsageRow(log *model.Log) []string {
	channel := usageLogChannelName(log)
	other, adminInfo := parseUsageLogOther(log)
	originalPrompt, originalCompletion, cacheRead, cacheWrite, rate := usageLogTokenFields(log, other, adminInfo)
	row := []string{
		log.RequestId,
		log.UpstreamRequestId,
		time.Unix(log.CreatedAt, 0).Format("2006-01-02 15:04:05"),
		channel,
		log.ModelName,
		strconv.Itoa(originalPrompt),
		strconv.Itoa(originalCompletion),
		strconv.Itoa(cacheRead),
		strconv.Itoa(cacheWrite),
		strconv.FormatFloat(rate, 'f', -1, 64),
		strconv.Itoa(log.PromptTokens),
		strconv.Itoa(log.CompletionTokens),
		strconv.Itoa(cacheRead),
		strconv.Itoa(cacheWrite),
		"", "", "", "", "—",
	}
	billing := usageLogBillingType(log)
	if billing {
		row[14] = logExportAmount(usageLogCostQuota(log))
	}
	receivable, paid, hasSnapshot := usageLogChannelSnapshot(adminInfo)
	if !hasSnapshot {
		return row
	}
	row[15] = logExportAmount(receivable)
	row[16] = logExportAmount(paid)
	if billing {
		row[17] = logExportAmount(usageLogCostQuota(log) - paid)
	}
	row[18] = usageLogDiscountStatus(adminInfo, hasSnapshot)
	return row
}

// usageLogChannelName 渠道展示名：优先渠道表名称，缺失时回退渠道 ID。
func usageLogChannelName(log *model.Log) string {
	channel := log.ChannelName
	if channel == "" && log.ChannelId != 0 {
		channel = strconv.Itoa(log.ChannelId)
	}
	return channel
}

// parseUsageLogOther 解析日志 other JSON 及其 admin_info 子对象。
func parseUsageLogOther(log *model.Log) (map[string]interface{}, map[string]interface{}) {
	other := map[string]interface{}{}
	_ = common.UnmarshalJsonStr(log.Other, &other)
	adminInfo, _ := other["admin_info"].(map[string]interface{})
	return other, adminInfo
}

// usageLogTokenFields 解析导出用的 tokens 与费率：原始值取 upstream_* 列
// （缺失回退缩放快照与计费值），缓存读/写取 other.cache_tokens 与
// cache_creation_*（费率缩放只作用于输出，缓存不被缩放），写入取
// max(总量, 5m+1h)，费率取 admin_info.token_rate_scale.rate（无缩放为 1）。
func usageLogTokenFields(log *model.Log, other, adminInfo map[string]interface{}) (originalPrompt, originalCompletion, cacheRead, cacheWrite int, rate float64) {
	cacheRead, _ = channelRecalcQuotaValue(other, "cache_tokens")
	cacheCreation, _ := channelRecalcQuotaValue(other, "cache_creation_tokens")
	cacheWrite5m, _ := channelRecalcQuotaValue(other, "cache_creation_tokens_5m")
	cacheWrite1h, _ := channelRecalcQuotaValue(other, "cache_creation_tokens_1h")
	cacheWrite = max(cacheCreation, cacheWrite5m+cacheWrite1h)
	scale, _ := adminInfo["token_rate_scale"].(map[string]interface{})
	originalPrompt, originalCompletion = log.PromptTokens, log.CompletionTokens
	if log.UpstreamPromptTokens > 0 {
		originalPrompt = log.UpstreamPromptTokens
	}
	if log.UpstreamCompletionTokens > 0 {
		originalCompletion = log.UpstreamCompletionTokens
	} else if scale != nil {
		if v, present := channelRecalcQuotaValue(scale, "original_completion_tokens"); present {
			originalCompletion = v
		}
	}
	rate = 1.0
	if scale != nil {
		if r, ok := scale["rate"].(float64); ok && r > 0 {
			rate = r
		}
	}
	return originalPrompt, originalCompletion, cacheRead, cacheWrite, rate
}

// usageLogBillingType 是否为计费行（消耗/退款）；只有计费行才有费用与渠道成本口径。
func usageLogBillingType(log *model.Log) bool {
	return log.Type == model.LogTypeConsume || log.Type == model.LogTypeRefund
}

// usageLogCostQuota 费用（下游实付）带符号：退款行取负；非计费行返回 0。
func usageLogCostQuota(log *model.Log) int {
	if !usageLogBillingType(log) {
		return 0
	}
	if log.Type == model.LogTypeRefund {
		return -log.Quota
	}
	return log.Quota
}

// usageLogChannelSnapshot 读取 other.admin_info 的渠道快照（带符号）：老快照无
// 应收列时回退实收；无 upstream_paid_quota 键（含充值/审计日志的 admin_info）
// 视为无快照，绝不现算。
func usageLogChannelSnapshot(adminInfo map[string]interface{}) (receivable, paid int, ok bool) {
	if adminInfo == nil {
		return 0, 0, false
	}
	paid, present := channelRecalcQuotaValue(adminInfo, "upstream_paid_quota")
	if !present {
		return 0, 0, false
	}
	receivable, found := channelRecalcQuotaValue(adminInfo, "channel_receivable_quota")
	if !found {
		receivable = paid // 老快照无应收列：实收即应收
	}
	return receivable, paid, true
}

// usageLogDiscountStatus 优惠状态列：无快照返回「—」，有快照时给出窗口内原价/余额抵扣/回补。
func usageLogDiscountStatus(adminInfo map[string]interface{}, hasSnapshot bool) string {
	if !hasSnapshot {
		return "—"
	}
	deducted, _ := channelRecalcQuotaValue(adminInfo, "channel_credit_deducted")
	fullPrice, _ := adminInfo["channel_full_price"].(bool)
	return logExportDiscountStatus(fullPrice, deducted)
}

// logExportTaskRow 任务日志导出行（任务维度快照列，口径同任务日志页）。
func logExportTaskRow(task *model.Task) []string {
	channel := task.ChannelName
	if channel == "" && task.ChannelId != 0 {
		channel = strconv.Itoa(task.ChannelId)
	}
	row := []string{
		time.Unix(task.SubmitTime, 0).Format("2006-01-02 15:04:05"),
		task.TaskID,
		string(task.Platform),
		task.Action,
		channel,
		taskModelName(task),
		string(task.Status),
		logExportAmount(task.Quota),
		"", "", "", "—",
	}
	snapshotted := task.UpstreamSnapshotted || task.UpstreamPaidQuota != 0 || task.UpstreamDiscount != 0
	if !snapshotted {
		return row
	}
	receivable := task.UpstreamReceivableQuota
	if receivable == 0 {
		receivable = task.UpstreamPaidQuota // 老任务无应收列：实收即应收
	}
	row[8] = logExportAmount(receivable)
	row[9] = logExportAmount(task.UpstreamPaidQuota)
	row[10] = logExportAmount(task.Quota - task.UpstreamPaidQuota)
	row[11] = logExportDiscountStatus(false, task.UpstreamCreditDeducted)
	return row
}

// logExportDiscountStatus 优惠状态列：窗口内原价 / 余额抵扣 / 余额回补。
func logExportDiscountStatus(fullPrice bool, deducted int) string {
	parts := make([]string, 0, 2)
	if fullPrice {
		parts = append(parts, "未优惠窗口内")
	}
	if deducted > 0 {
		parts = append(parts, "余额抵扣")
	} else if deducted < 0 {
		parts = append(parts, "余额回补")
	}
	if len(parts) == 0 {
		return "无"
	}
	return strings.Join(parts, "；")
}

// StartLogExport 创建导出任务（每次导出独立排队键，FIFO 执行）。
func StartLogExport(kind string, logFilter model.LogListFilter, taskFilter model.SyncTaskQueryParams, filename string, operatorName string) (*model.SystemTask, error) {
	if kind != LogExportKindUsage && kind != LogExportKindTask {
		return nil, errors.New("导出类型无效")
	}
	filename = strings.TrimSpace(filename)
	if filename == "" {
		filename = kind + "-logs-" + time.Now().Format("20060102-150405") + ".csv"
	}
	payload := LogExportPayload{
		Kind:            kind,
		LogFilter:       logFilter,
		TaskFilter:      taskFilter,
		Filename:        filename,
		RequestedByName: operatorName,
	}
	activeKey := "log_export:" + common.GetRandomString(24)
	task, err := model.CreateSystemTaskWithActiveKey(model.SystemTaskTypeLogExport, activeKey, payload, LogExportState{})
	if err != nil {
		return nil, err
	}
	notifySystemTaskRunner()
	return task, nil
}

// ListLogExportTasks 导出任务列表（任意状态，倒序），供「导出任务」抽屉。
func ListLogExportTasks(limit int) ([]*model.SystemTask, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	return model.ListSystemTasksByType(model.SystemTaskTypeLogExport, limit)
}

// CancelLogExport 取消排队/生成中的导出任务（每批重读 payload 生效）。
func CancelLogExport(taskID string) (*model.SystemTask, error) {
	task, err := model.GetSystemTaskByTaskID(taskID)
	if err != nil {
		return nil, err
	}
	if task == nil || task.Type != model.SystemTaskTypeLogExport {
		return nil, errors.New("导出任务不存在")
	}
	if task.Status != model.SystemTaskStatusPending && task.Status != model.SystemTaskStatusRunning {
		return nil, errors.New("任务已结束")
	}
	payload := LogExportPayload{}
	if err := task.DecodePayload(&payload); err != nil {
		return nil, err
	}
	payload.Control = LogExportControlCancel
	if err := model.UpdateSystemTaskPayload(taskID, payload); err != nil {
		return nil, err
	}
	return task, nil
}

// RetryLogExport 失败任务重试：按原参数创建新任务（从头生成，不复用半成品）。
func RetryLogExport(taskID string) (*model.SystemTask, error) {
	task, err := model.GetSystemTaskByTaskID(taskID)
	if err != nil {
		return nil, err
	}
	if task == nil || task.Type != model.SystemTaskTypeLogExport {
		return nil, errors.New("导出任务不存在")
	}
	if task.Status != model.SystemTaskStatusFailed {
		return nil, errors.New("仅失败任务可重试")
	}
	payload := LogExportPayload{}
	if err := task.DecodePayload(&payload); err != nil {
		return nil, err
	}
	return StartLogExport(payload.Kind, payload.LogFilter, payload.TaskFilter, payload.Filename, payload.RequestedByName)
}

// DeleteLogExport 删除终态导出任务行并回收文件（活动任务拒绝）。
func DeleteLogExport(taskID string) error {
	task, err := model.GetSystemTaskByTaskID(taskID)
	if err != nil {
		return err
	}
	if task == nil || task.Type != model.SystemTaskTypeLogExport {
		return errors.New("导出任务不存在")
	}
	if task.Status == model.SystemTaskStatusPending || task.Status == model.SystemTaskStatusRunning {
		return errors.New("任务进行中，请先取消")
	}
	if err := os.Remove(LogExportFilePath(taskID)); err != nil && !os.IsNotExist(err) {
		return err
	}
	_, err = model.DeleteSystemTaskByTaskID(taskID)
	return err
}

// runLogExportCleanupTask 定时清理：回收超过 24h 的导出文件，
// 并删除 7 天前的终态导出任务行（抽屉只保留近期记录）。
func runLogExportCleanupTask(ctx context.Context, task *model.SystemTask, runnerID string) {
	result := LogExportCleanupResult{}
	entries, err := os.ReadDir(LogExportDir)
	if err != nil && !os.IsNotExist(err) {
		failSystemTask(task, runnerID, err)
		return
	}
	cutoff := time.Now().Add(-logExportTTL)
	for _, entry := range entries {
		if ctx.Err() != nil {
			failSystemTask(task, runnerID, ctx.Err())
			return
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".csv") {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		if err := os.Remove(filepath.Join(LogExportDir, entry.Name())); err == nil {
			result.RemovedFiles++
		}
	}
	tasks, err := model.ListSystemTasksByType(model.SystemTaskTypeLogExport, 500)
	if err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	pruneBefore := common.GetTimestamp() - int64(logExportRowPrune.Seconds())
	for _, t := range tasks {
		if t.Status != model.SystemTaskStatusSucceeded && t.Status != model.SystemTaskStatusFailed {
			continue
		}
		if t.UpdatedAt >= pruneBefore {
			continue
		}
		_ = os.Remove(LogExportFilePath(t.TaskID))
		if deleted, err := model.DeleteSystemTaskByTaskID(t.TaskID); err == nil && deleted {
			result.RemovedTasks++
		}
	}
	if err := model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, result, ""); err != nil {
		logSystemTaskLockError(ctx, task, err)
	}
}
