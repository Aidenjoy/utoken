package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"

	"github.com/bytedance/gopkg/util/gopool"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 冷数据迁移（log_bodies_archive → 外接冷库）与迁移后本地清理（purge）。
//
// 性能红线设计（全部默认值可经页面/API 配置）：
//   - 源库只按主键游标分页（WHERE id > cursor ORDER BY id LIMIT n），绝不 OFFSET；
//     先探测行大小再按字节预算取行，单批扫描行数与内存都有硬上限。
//   - 单 goroutine 串行批次，源库同一时刻最多占用 1 个连接；目标库独立小连接池
//     （最多 2 连接），不与在线请求/详情回查抢连接。
//   - 双限速：批间停顿 + 每秒行数上限；每条 SQL 独立超时（源 3s / 目标 10s），
//     MySQL DSN 另带网络级超时兜底。
//   - 负载保护：批耗时超阈值或 SQL 超时 → 速率减半、停顿翻倍（有下限/上限）；
//     连续失败达上限 → 自动暂停保留断点，绝不继续压库。MySQL 源库另可探测
//     Threads_running，超阈值降速、超两倍直接暂停。
//   - 运行时间窗（如仅夜间）：窗口外任务优雅收尾为 waiting_window，由恢复器
//     在窗口打开时自动续跑；等待期间不持锁，归档任务照常执行。
//   - 与归档任务共用 log_body_archive 锁组（同一 master 任务序列），互斥执行。
const (
	defaultColdMigrateBatchSize       = 200
	maxColdMigrateBatchSize           = 1000
	defaultColdMigrateBatchIntervalMs = 500
	maxColdMigrateBatchIntervalMs     = 60000
	defaultColdMigrateMaxRowsPerSec   = 400
	maxColdMigrateMaxRowsPerSec       = 5000
	minColdMigrateRate                = 10
	defaultColdMigrateMaxBatchBytes   = 8 << 20
	minColdMigrateMaxBatchBytes       = 64 << 10
	maxColdMigrateMaxBatchBytes       = 64 << 20
	defaultColdMigrateSourceTimeoutMs = 3000
	defaultColdMigrateTargetTimeoutMs = 10000
	maxColdMigrateTimeoutMs           = 120000
	defaultColdMigrateSlowBatchMs     = 2000
	defaultColdMigrateMaxFailures     = 5
	maxColdMigrateMaxFailures         = 20
	defaultColdMigrateThreadsRunning  = 50
	maxColdMigrateIntervalMs          = 10000
	coldMigrateRecoverCleanBatches    = 20
)

const (
	ColdMigrateModeMigrate = "migrate"
	ColdMigrateModePurge   = "purge"

	coldMigrateControlRun    = "run"
	coldMigrateControlPause  = "pause"
	coldMigrateControlCancel = "cancel"

	ColdMigratePhaseRunning       = "running"
	ColdMigratePhaseWaitingWindow = "waiting_window"
	ColdMigratePhasePaused        = "paused"
	ColdMigratePhaseCancelled     = "cancelled"
	ColdMigratePhaseCompleted     = "completed"
)

type logBodyColdMigrateHandler struct{}

func (logBodyColdMigrateHandler) Type() string { return model.SystemTaskTypeLogBodyColdMigrate }

// LockGroup 与归档任务同锁：迁移读/删本地冷表期间归档不得写入，反之亦然。
func (logBodyColdMigrateHandler) LockGroup() string { return model.SystemTaskTypeLogBodyArchive }

func (logBodyColdMigrateHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	runLogBodyColdMigrateTask(ctx, task, runnerID)
}

func init() {
	RegisterSystemTaskHandler(logBodyColdMigrateHandler{})
}

// LogBodyColdMigratePayload 是任务参数兼控制通道：管理端经
// model.UpdateSystemTaskPayload 改写 Control/限速参数，执行器每批重读并立即响应。
// 负值/越界字段回退默认或钳制（normalizeColdMigratePayload）；0 有明确语义：
// 批间停顿 0 = 仅受每秒行数上限约束，线程探针 0 = 禁用，窗口 0–0 = 全天。
type LogBodyColdMigratePayload struct {
	Mode                    string `json:"mode"`
	BatchSize               int    `json:"batch_size"`
	BatchIntervalMs         int    `json:"batch_interval_ms"`
	MaxRowsPerSecond        int    `json:"max_rows_per_second"`
	MaxBatchBytes           int64  `json:"max_batch_bytes"`
	WindowStartMinute       int    `json:"window_start_minute"`
	WindowEndMinute         int    `json:"window_end_minute"`
	SourceTimeoutMs         int    `json:"source_timeout_ms"`
	TargetTimeoutMs         int    `json:"target_timeout_ms"`
	SlowBatchMs             int    `json:"slow_batch_ms"`
	MaxConsecutiveFailures  int    `json:"max_consecutive_failures"`
	MaxSourceThreadsRunning int    `json:"max_source_threads_running"`
	PurgeMaxId              int64  `json:"purge_max_id"`
	PurgeConfirmed          bool   `json:"purge_confirmed"`
	Control                 string `json:"control"`
}

// LogBodyColdMigrateState 是每批落库的断点：Cursor 之前的行已迁移/已核对，
// 重启、暂停、取消后从 Cursor 继续，写入幂等（ON DUPLICATE/ON CONFLICT 不覆盖）。
type LogBodyColdMigrateState struct {
	Mode                string `json:"mode"`
	Cursor              int64  `json:"cursor"`
	SourceMaxId         int64  `json:"source_max_id"`
	MigratedRows        int64  `json:"migrated_rows"`
	PurgedRows          int64  `json:"purged_rows"`
	PurgeKeptRows       int64  `json:"purge_kept_rows"`
	RemainingRows       int64  `json:"remaining_rows"`
	Progress            int    `json:"progress"`
	ConfiguredRate      int    `json:"configured_rate"`
	EffectiveRate       int    `json:"effective_rate"`
	EffectiveIntervalMs int    `json:"effective_interval_ms"`
	ThrottleEvents      int    `json:"throttle_events"`
	ConsecutiveFailures int    `json:"consecutive_failures"`
	CleanBatches        int    `json:"clean_batches"`
	Phase               string `json:"phase"`
	LastError           string `json:"last_error"`
	StartedAt           int64  `json:"started_at"`
}

type LogBodyColdMigrateResult struct {
	Phase         string `json:"phase"`
	Reason        string `json:"reason"`
	Cursor        int64  `json:"cursor"`
	MigratedRows  int64  `json:"migrated_rows"`
	PurgedRows    int64  `json:"purged_rows"`
	PurgeKeptRows int64  `json:"purge_kept_rows"`
	LastError     string `json:"last_error"`
}

// ValidateLogBodyColdMigrateParams 供 API 层拒绝越界参数（400 语义）；零值表示
// 未提供、回退默认。执行器侧另有 normalize 兜底，防御历史任务行。
func ValidateLogBodyColdMigrateParams(p LogBodyColdMigratePayload) error {
	if p.BatchSize != 0 && (p.BatchSize < 1 || p.BatchSize > maxColdMigrateBatchSize) {
		return fmt.Errorf("batch_size must be between 1 and %d", maxColdMigrateBatchSize)
	}
	if p.BatchIntervalMs < 0 || p.BatchIntervalMs > maxColdMigrateBatchIntervalMs {
		return fmt.Errorf("batch_interval_ms must be between 0 and %d", maxColdMigrateBatchIntervalMs)
	}
	if p.MaxRowsPerSecond != 0 && (p.MaxRowsPerSecond < 1 || p.MaxRowsPerSecond > maxColdMigrateMaxRowsPerSec) {
		return fmt.Errorf("max_rows_per_second must be between 1 and %d", maxColdMigrateMaxRowsPerSec)
	}
	if p.MaxBatchBytes != 0 && (p.MaxBatchBytes < minColdMigrateMaxBatchBytes || p.MaxBatchBytes > maxColdMigrateMaxBatchBytes) {
		return fmt.Errorf("max_batch_bytes must be between %d and %d", minColdMigrateMaxBatchBytes, maxColdMigrateMaxBatchBytes)
	}
	if p.WindowStartMinute < 0 || p.WindowStartMinute > 1440 || p.WindowEndMinute < 0 || p.WindowEndMinute > 1440 {
		return errors.New("window minutes must be between 0 and 1440")
	}
	if p.SourceTimeoutMs != 0 && (p.SourceTimeoutMs < 100 || p.SourceTimeoutMs > maxColdMigrateTimeoutMs) {
		return fmt.Errorf("source_timeout_ms must be between 100 and %d", maxColdMigrateTimeoutMs)
	}
	if p.TargetTimeoutMs != 0 && (p.TargetTimeoutMs < 100 || p.TargetTimeoutMs > maxColdMigrateTimeoutMs) {
		return fmt.Errorf("target_timeout_ms must be between 100 and %d", maxColdMigrateTimeoutMs)
	}
	if p.SlowBatchMs != 0 && (p.SlowBatchMs < 100 || p.SlowBatchMs > maxColdMigrateTimeoutMs) {
		return fmt.Errorf("slow_batch_ms must be between 100 and %d", maxColdMigrateTimeoutMs)
	}
	if p.MaxConsecutiveFailures != 0 && (p.MaxConsecutiveFailures < 1 || p.MaxConsecutiveFailures > maxColdMigrateMaxFailures) {
		return fmt.Errorf("max_consecutive_failures must be between 1 and %d", maxColdMigrateMaxFailures)
	}
	if p.MaxSourceThreadsRunning < 0 || p.MaxSourceThreadsRunning > 100000 {
		return errors.New("max_source_threads_running must be between 0 and 100000")
	}
	return nil
}

func normalizeColdMigratePayload(p *LogBodyColdMigratePayload) {
	if p.Mode != ColdMigrateModePurge {
		p.Mode = ColdMigrateModeMigrate
	}
	if p.BatchSize <= 0 {
		p.BatchSize = defaultColdMigrateBatchSize
	}
	if p.BatchSize > maxColdMigrateBatchSize {
		p.BatchSize = maxColdMigrateBatchSize
	}
	if p.BatchIntervalMs < 0 {
		p.BatchIntervalMs = defaultColdMigrateBatchIntervalMs
	}
	if p.BatchIntervalMs > maxColdMigrateBatchIntervalMs {
		p.BatchIntervalMs = maxColdMigrateBatchIntervalMs
	}
	if p.MaxRowsPerSecond <= 0 {
		p.MaxRowsPerSecond = defaultColdMigrateMaxRowsPerSec
	}
	if p.MaxRowsPerSecond > maxColdMigrateMaxRowsPerSec {
		p.MaxRowsPerSecond = maxColdMigrateMaxRowsPerSec
	}
	if p.MaxBatchBytes <= 0 {
		p.MaxBatchBytes = defaultColdMigrateMaxBatchBytes
	}
	if p.MaxBatchBytes < minColdMigrateMaxBatchBytes {
		p.MaxBatchBytes = minColdMigrateMaxBatchBytes
	}
	if p.MaxBatchBytes > maxColdMigrateMaxBatchBytes {
		p.MaxBatchBytes = maxColdMigrateMaxBatchBytes
	}
	if p.WindowStartMinute < 0 || p.WindowStartMinute > 1440 {
		p.WindowStartMinute = 0
	}
	if p.WindowEndMinute < 0 || p.WindowEndMinute > 1440 {
		p.WindowEndMinute = 1440
	}
	if p.SourceTimeoutMs <= 0 {
		p.SourceTimeoutMs = defaultColdMigrateSourceTimeoutMs
	}
	if p.SourceTimeoutMs > maxColdMigrateTimeoutMs {
		p.SourceTimeoutMs = maxColdMigrateTimeoutMs
	}
	if p.TargetTimeoutMs <= 0 {
		p.TargetTimeoutMs = defaultColdMigrateTargetTimeoutMs
	}
	if p.TargetTimeoutMs > maxColdMigrateTimeoutMs {
		p.TargetTimeoutMs = maxColdMigrateTimeoutMs
	}
	if p.SlowBatchMs <= 0 {
		p.SlowBatchMs = defaultColdMigrateSlowBatchMs
	}
	if p.MaxConsecutiveFailures <= 0 {
		p.MaxConsecutiveFailures = defaultColdMigrateMaxFailures
	}
	if p.MaxConsecutiveFailures > maxColdMigrateMaxFailures {
		p.MaxConsecutiveFailures = maxColdMigrateMaxFailures
	}
	if p.MaxSourceThreadsRunning < 0 {
		p.MaxSourceThreadsRunning = defaultColdMigrateThreadsRunning
	}
	if p.Control != coldMigrateControlPause && p.Control != coldMigrateControlCancel {
		p.Control = coldMigrateControlRun
	}
}

// inColdMigrateWindow 判断当前时刻（服务器本地时区）是否在运行窗内。
// start==end 视为全天；start>end 表示跨午夜窗口（如 22:00–06:00）。
func inColdMigrateWindow(now time.Time, startMinute, endMinute int) bool {
	if startMinute == endMinute {
		return true
	}
	minute := now.Hour()*60 + now.Minute()
	if startMinute < endMinute {
		return minute >= startMinute && minute < endMinute
	}
	return minute >= startMinute || minute < endMinute
}

// coldMigrateApplyThrottle 降速：速率减半（有下限）、停顿翻倍（有上限）。
// 触发条件：批耗时超阈值、SQL 超时/失败、源库 Threads_running 超阈值。
func coldMigrateApplyThrottle(state *LogBodyColdMigrateState) {
	state.EffectiveRate /= 2
	if state.EffectiveRate < minColdMigrateRate {
		state.EffectiveRate = minColdMigrateRate
	}
	state.EffectiveIntervalMs *= 2
	if state.EffectiveIntervalMs < 100 {
		state.EffectiveIntervalMs = 100
	}
	if state.EffectiveIntervalMs > maxColdMigrateIntervalMs {
		state.EffectiveIntervalMs = maxColdMigrateIntervalMs
	}
	state.ThrottleEvents++
	state.CleanBatches = 0
}

func coldMigrateSleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// coldMigrateFetchBatch 主键游标 + 字节预算取一批源行：
//  1. 探测查询只取 id 与正文长度（LIMIT batchSize，主键范围扫描，行数硬上限）；
//  2. 按累计字节预算挑选 id（至少 1 行，单行超预算也单独成批），再按 id 精确取行。
//
// 由此单批内存 ≤ maxBatchBytes + 单行上限，杜绝 200 行 × 1MB 正文的极端情况。
// upperId > 0 时限定上界（purge 只处理已迁移核对过的 id 范围）。
func coldMigrateFetchBatch(ctx context.Context, source *gorm.DB, cursor, upperId int64, batchSize int, maxBatchBytes int64, timeout time.Duration) ([]model.LogBodyArchive, error) {
	probeCtx, cancelProbe := context.WithTimeout(ctx, timeout)
	defer cancelProbe()
	var probes []struct {
		Id        int64
		BodyBytes int64
	}
	query := source.WithContext(probeCtx).Model(&model.LogBodyArchive{}).
		Select("id, LENGTH(COALESCE(request_data, '')) + LENGTH(COALESCE(response_data, '')) AS body_bytes").
		Where("id > ?", cursor)
	if upperId > 0 {
		query = query.Where("id <= ?", upperId)
	}
	if err := query.Order("id ASC").Limit(batchSize).Find(&probes).Error; err != nil {
		return nil, err
	}
	if len(probes) == 0 {
		return nil, nil
	}
	ids := make([]int64, 0, len(probes))
	var totalBytes int64
	for _, probe := range probes {
		if len(ids) > 0 && totalBytes+probe.BodyBytes > maxBatchBytes {
			break
		}
		ids = append(ids, probe.Id)
		totalBytes += probe.BodyBytes
	}

	fetchCtx, cancelFetch := context.WithTimeout(ctx, timeout)
	defer cancelFetch()
	var rows []model.LogBodyArchive
	if err := source.WithContext(fetchCtx).Where("id IN ?", ids).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// coldMigrateWriteBatch 逐行幂等写入目标库（保留源主键 id；ON DUPLICATE/
// ON CONFLICT 不覆盖已有行），再整批读回逐字段核对——与归档相同的验证强度，
// 为后续「删除本地已迁移数据」提供依据。逐行写入限制单个 SQL 数据包大小。
func coldMigrateWriteBatch(ctx context.Context, target *gorm.DB, rows []model.LogBodyArchive, timeout time.Duration) error {
	ids := make([]int64, 0, len(rows))
	for i := range rows {
		writeCtx, cancel := context.WithTimeout(ctx, timeout)
		err := target.WithContext(writeCtx).Clauses(clause.OnConflict{DoNothing: true}).Create(&rows[i]).Error
		cancel()
		if err != nil {
			return err
		}
		ids = append(ids, rows[i].Id)
	}
	verifyCtx, cancelVerify := context.WithTimeout(ctx, timeout)
	defer cancelVerify()
	var saved []model.LogBodyArchive
	if err := target.WithContext(verifyCtx).Where("id IN ?", ids).Find(&saved).Error; err != nil {
		return err
	}
	savedById := make(map[int64]model.LogBodyArchive, len(saved))
	for _, archive := range saved {
		savedById[archive.Id] = archive
	}
	for _, row := range rows {
		archive, ok := savedById[row.Id]
		if !ok || archive.RequestId != row.RequestId || archive.RequestData != row.RequestData || archive.ResponseData != row.ResponseData || archive.CreatedAt != row.CreatedAt {
			return fmt.Errorf("cold migration verification failed: id=%d request_id=%s", row.Id, row.RequestId)
		}
	}
	return nil
}

// coldMigrateSourceThreadsRunning 探测 MySQL 源库当前活跃线程数（SHOW GLOBAL
// STATUS 走内存状态表，成本可忽略）。非 MySQL 源库返回 false，负载保护回落到
// 批耗时/超时守卫。探测失败同样忽略，不影响迁移。
func coldMigrateSourceThreadsRunning(ctx context.Context, source *gorm.DB) (int, bool) {
	if !common.UsingMainDatabase(common.DatabaseTypeMySQL) {
		return 0, false
	}
	var row struct {
		VariableName string `gorm:"column:Variable_name"`
		Value        string `gorm:"column:Value"`
	}
	if err := source.WithContext(ctx).Raw("SHOW GLOBAL STATUS LIKE 'Threads_running'").Scan(&row).Error; err != nil {
		return 0, false
	}
	threads, err := strconv.Atoi(row.Value)
	if err != nil {
		return 0, false
	}
	return threads, true
}

func runLogBodyColdMigrateTask(ctx context.Context, task *model.SystemTask, runnerID string) {
	payload := LogBodyColdMigratePayload{}
	if err := task.DecodePayload(&payload); err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	normalizeColdMigratePayload(&payload)
	if payload.Mode == ColdMigrateModePurge && (!payload.PurgeConfirmed || payload.PurgeMaxId <= 0) {
		failSystemTask(task, runnerID, errors.New("purge requires confirmation and a completed migration checkpoint"))
		return
	}

	state := LogBodyColdMigrateState{}
	if err := task.DecodeState(&state); err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	if state.Mode == "" {
		state.Mode = payload.Mode
	}
	if state.Cursor < 0 {
		failSystemTask(task, runnerID, errors.New("invalid migration checkpoint"))
		return
	}
	if state.StartedAt == 0 {
		state.StartedAt = common.GetTimestamp()
	}
	if state.Phase == "" || state.Phase == ColdMigratePhaseWaitingWindow {
		state.ConfiguredRate = payload.MaxRowsPerSecond
		state.EffectiveRate = payload.MaxRowsPerSecond
		state.EffectiveIntervalMs = payload.BatchIntervalMs
		state.ConsecutiveFailures = 0
		state.CleanBatches = 0
	}
	state.Phase = ColdMigratePhaseRunning
	state.LastError = ""

	target, err := model.OpenColdMigrationTargetDB()
	if err != nil {
		failSystemTask(task, runnerID, fmt.Errorf("open cold storage target failed: %w", err))
		return
	}
	defer func() {
		if sqlDB, dbErr := target.DB(); dbErr == nil {
			_ = sqlDB.Close()
		}
	}()
	// 幂等建表：结构与索引（request_id 唯一索引、created_at 普通索引）与本地冷表一致。
	if err := target.AutoMigrate(&model.LogBodyArchive{}); err != nil {
		failSystemTask(task, runnerID, fmt.Errorf("create target table failed: %w", err))
		return
	}

	if payload.Mode == ColdMigrateModePurge {
		state.SourceMaxId = payload.PurgeMaxId
	} else {
		// MAX(id) 走主键索引端点，O(1)，不做 COUNT(*) 全表扫描。每次续跑刷新，
		// 让剩余估算覆盖暂停期间新归档的行。
		if err := model.DB.WithContext(ctx).Model(&model.LogBodyArchive{}).
			Select("COALESCE(MAX(id), 0)").Scan(&state.SourceMaxId).Error; err != nil {
			failSystemTask(task, runnerID, err)
			return
		}
	}
	if err := model.UpdateSystemTaskState(task.TaskID, runnerID, state); err != nil {
		logSystemTaskLockError(ctx, task, err)
		return
	}

	finishWithPhase := func(phase, reason string) {
		state.Phase = phase
		if err := model.UpdateSystemTaskState(task.TaskID, runnerID, state); err != nil {
			logSystemTaskLockError(ctx, task, err)
			return
		}
		result := LogBodyColdMigrateResult{
			Phase:         phase,
			Reason:        reason,
			Cursor:        state.Cursor,
			MigratedRows:  state.MigratedRows,
			PurgedRows:    state.PurgedRows,
			PurgeKeptRows: state.PurgeKeptRows,
			LastError:     state.LastError,
		}
		if err := model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, result, ""); err != nil {
			logSystemTaskLockError(ctx, task, err)
		}
	}

	batchCount := 0
	for {
		if err := ctx.Err(); err != nil {
			failSystemTask(task, runnerID, err)
			return
		}

		// 每批重读任务行：响应暂停/取消控制与运行中调参（主键查询，成本可忽略）。
		latest, err := model.GetSystemTaskByTaskID(task.TaskID)
		if err != nil || latest == nil {
			failSystemTask(task, runnerID, fmt.Errorf("reload migration task failed: %v", err))
			return
		}
		if err := latest.DecodePayload(&payload); err != nil {
			failSystemTask(task, runnerID, err)
			return
		}
		normalizeColdMigratePayload(&payload)
		switch payload.Control {
		case coldMigrateControlPause:
			finishWithPhase(ColdMigratePhasePaused, "admin")
			return
		case coldMigrateControlCancel:
			finishWithPhase(ColdMigratePhaseCancelled, "admin")
			return
		}
		if payload.MaxRowsPerSecond != state.ConfiguredRate {
			state.ConfiguredRate = payload.MaxRowsPerSecond
			state.EffectiveRate = payload.MaxRowsPerSecond
			state.EffectiveIntervalMs = payload.BatchIntervalMs
		}

		if !inColdMigrateWindow(time.Now(), payload.WindowStartMinute, payload.WindowEndMinute) {
			finishWithPhase(ColdMigratePhaseWaitingWindow, "outside_time_window")
			return
		}

		// MySQL 源库负载探针：超阈值降速，超两倍直接暂停（保断点）。
		if payload.MaxSourceThreadsRunning > 0 && batchCount%10 == 0 {
			probeCtx, cancelProbe := context.WithTimeout(ctx, time.Duration(payload.SourceTimeoutMs)*time.Millisecond)
			threads, ok := coldMigrateSourceThreadsRunning(probeCtx, model.DB)
			cancelProbe()
			if ok && threads > payload.MaxSourceThreadsRunning {
				if threads > 2*payload.MaxSourceThreadsRunning {
					state.LastError = fmt.Sprintf("source Threads_running=%d exceeds 2x limit %d", threads, payload.MaxSourceThreadsRunning)
					finishWithPhase(ColdMigratePhasePaused, "source_load_protection")
					return
				}
				coldMigrateApplyThrottle(&state)
			}
		}
		batchCount++

		batchStart := time.Now()
		sourceTimeout := time.Duration(payload.SourceTimeoutMs) * time.Millisecond
		targetTimeout := time.Duration(payload.TargetTimeoutMs) * time.Millisecond
		upperId := int64(0)
		if payload.Mode == ColdMigrateModePurge {
			upperId = payload.PurgeMaxId
		}
		rows, err := coldMigrateFetchBatch(ctx, model.DB, state.Cursor, upperId, payload.BatchSize, payload.MaxBatchBytes, sourceTimeout)
		if err == nil && len(rows) > 0 {
			if payload.Mode == ColdMigrateModePurge {
				err = coldMigratePurgeBatch(ctx, target, rows, sourceTimeout, targetTimeout, &state)
			} else {
				err = coldMigrateWriteBatch(ctx, target, rows, targetTimeout)
				if err == nil {
					state.MigratedRows += int64(len(rows))
				}
			}
			if err == nil {
				state.Cursor = rows[len(rows)-1].Id
			}
		}

		if err != nil {
			// 失败/超时：降速 + 指数退避重试同一游标（写入幂等）；连续失败达上限自动暂停。
			state.ConsecutiveFailures++
			state.LastError = err.Error()
			coldMigrateApplyThrottle(&state)
			if updateErr := model.UpdateSystemTaskState(task.TaskID, runnerID, state); updateErr != nil {
				logSystemTaskLockError(ctx, task, updateErr)
				return
			}
			if state.ConsecutiveFailures >= payload.MaxConsecutiveFailures {
				finishWithPhase(ColdMigratePhasePaused, "error_protection")
				return
			}
			backoffMs := state.EffectiveIntervalMs
			if backoffMs < 100 {
				backoffMs = 100
			}
			shift := state.ConsecutiveFailures - 1
			if shift > 5 {
				shift = 5
			}
			backoffMs <<= shift
			if backoffMs > maxColdMigrateIntervalMs {
				backoffMs = maxColdMigrateIntervalMs
			}
			if sleepErr := coldMigrateSleep(ctx, time.Duration(backoffMs)*time.Millisecond); sleepErr != nil {
				failSystemTask(task, runnerID, sleepErr)
				return
			}
			continue
		}

		if len(rows) == 0 {
			state.RemainingRows = 0
			state.Progress = 100
			finishWithPhase(ColdMigratePhaseCompleted, "")
			return
		}

		state.ConsecutiveFailures = 0
		if time.Since(batchStart) > time.Duration(payload.SlowBatchMs)*time.Millisecond {
			coldMigrateApplyThrottle(&state)
		} else {
			state.CleanBatches++
			// 连续干净批次后温和恢复（25% 步进），上限不超过配置值。
			if state.CleanBatches >= coldMigrateRecoverCleanBatches {
				state.CleanBatches = 0
				if state.EffectiveRate < payload.MaxRowsPerSecond {
					state.EffectiveRate = state.EffectiveRate * 5 / 4
					if state.EffectiveRate > payload.MaxRowsPerSecond {
						state.EffectiveRate = payload.MaxRowsPerSecond
					}
				}
				if state.EffectiveIntervalMs > payload.BatchIntervalMs {
					state.EffectiveIntervalMs = state.EffectiveIntervalMs * 3 / 4
					if state.EffectiveIntervalMs < payload.BatchIntervalMs {
						state.EffectiveIntervalMs = payload.BatchIntervalMs
					}
				}
			}
		}
		if state.SourceMaxId > state.Cursor {
			state.RemainingRows = state.SourceMaxId - state.Cursor
		} else {
			state.RemainingRows = 0
		}
		if state.SourceMaxId > 0 {
			state.Progress = int(state.Cursor * 100 / state.SourceMaxId)
			if state.Progress > 100 {
				state.Progress = 100
			}
		}
		if err := model.UpdateSystemTaskState(task.TaskID, runnerID, state); err != nil {
			logSystemTaskLockError(ctx, task, err)
			return
		}

		// 双限速：批间停顿 与 每秒行数上限 取更严格者，扣除本批已耗时。
		requiredMs := state.EffectiveIntervalMs
		if rateMs := len(rows) * 1000 / state.EffectiveRate; rateMs > requiredMs {
			requiredMs = rateMs
		}
		elapsedMs := int(time.Since(batchStart) / time.Millisecond)
		if sleepErr := coldMigrateSleep(ctx, time.Duration(requiredMs-elapsedMs)*time.Millisecond); sleepErr != nil {
			failSystemTask(task, runnerID, sleepErr)
			return
		}
	}
}

// coldMigratePurgeBatch 删除本地已迁移行：先整批读回目标库逐字段核对，
// 只删除完全一致的行；不一致/缺失的行保留并计数，游标照常前进避免死循环。
func coldMigratePurgeBatch(ctx context.Context, target *gorm.DB, rows []model.LogBodyArchive, sourceTimeout, targetTimeout time.Duration, state *LogBodyColdMigrateState) error {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.Id)
	}
	verifyCtx, cancelVerify := context.WithTimeout(ctx, targetTimeout)
	defer cancelVerify()
	var saved []model.LogBodyArchive
	if err := target.WithContext(verifyCtx).Where("id IN ?", ids).Find(&saved).Error; err != nil {
		return err
	}
	savedById := make(map[int64]model.LogBodyArchive, len(saved))
	for _, archive := range saved {
		savedById[archive.Id] = archive
	}
	verified := make([]int64, 0, len(rows))
	for _, row := range rows {
		archive, ok := savedById[row.Id]
		if ok && archive.RequestId == row.RequestId && archive.RequestData == row.RequestData && archive.ResponseData == row.ResponseData && archive.CreatedAt == row.CreatedAt {
			verified = append(verified, row.Id)
		}
	}
	if len(verified) > 0 {
		deleteCtx, cancelDelete := context.WithTimeout(ctx, sourceTimeout)
		defer cancelDelete()
		result := model.DB.WithContext(deleteCtx).Where("id IN ?", verified).Delete(&model.LogBodyArchive{})
		if result.Error != nil {
			return result.Error
		}
		state.PurgedRows += result.RowsAffected
	}
	state.PurgeKeptRows += int64(len(rows) - len(verified))
	return nil
}

// StartLogBodyColdMigrate 创建/续跑迁移任务。已有活动任务时原样返回（幂等）。
// restart=false 时从最近一次 migrate 任务的断点续传；restart=true 从 0 全量重跑
// （目标库写入幂等，重跑只补差、不覆盖）。
func StartLogBodyColdMigrate(payload LogBodyColdMigratePayload, restart bool) (*model.SystemTask, error) {
	if dsn, _ := model.ResolveLogBodyArchiveExternalDSN(); dsn == "" {
		return nil, errors.New("cold storage is not configured")
	}
	if err := ValidateLogBodyColdMigrateParams(payload); err != nil {
		return nil, err
	}
	payload.Mode = ColdMigrateModeMigrate
	payload.Control = coldMigrateControlRun
	normalizeColdMigratePayload(&payload)

	activeTask, err := model.GetActiveSystemTask(model.SystemTaskTypeLogBodyColdMigrate)
	if err != nil {
		return nil, err
	}
	if activeTask != nil {
		return activeTask, nil
	}

	state := LogBodyColdMigrateState{Mode: ColdMigrateModeMigrate}
	if !restart {
		if seed := latestColdMigrateCheckpoint(ColdMigrateModeMigrate, 0); seed != nil {
			state = *seed
			state.Phase = ColdMigratePhaseRunning
			state.ConsecutiveFailures = 0
			state.CleanBatches = 0
			state.LastError = ""
		}
	}
	task, err := model.CreateSystemTask(model.SystemTaskTypeLogBodyColdMigrate, payload, state)
	if err != nil {
		activeTask, activeErr := model.GetActiveSystemTask(model.SystemTaskTypeLogBodyColdMigrate)
		if activeErr == nil && activeTask != nil {
			return activeTask, nil
		}
		return nil, err
	}
	notifySystemTaskRunner()
	return task, nil
}

// latestColdMigrateCheckpoint 找最近一个指定模式的任务断点。purgeBound > 0 时
// 仅接受清理上界一致且未完成的 purge 任务（上界变化意味着新一轮迁移，重新清理）。
func latestColdMigrateCheckpoint(mode string, purgeBound int64) *LogBodyColdMigrateState {
	tasks, err := model.ListSystemTasksByType(model.SystemTaskTypeLogBodyColdMigrate, 50)
	if err != nil {
		return nil
	}
	for _, task := range tasks {
		payload := LogBodyColdMigratePayload{}
		if err := task.DecodePayload(&payload); err != nil {
			continue
		}
		if payload.Mode == "" {
			payload.Mode = ColdMigrateModeMigrate
		}
		if payload.Mode != mode {
			continue
		}
		state := LogBodyColdMigrateState{}
		if err := task.DecodeState(&state); err != nil || state.Cursor <= 0 {
			continue
		}
		if mode == ColdMigrateModePurge {
			if payload.PurgeMaxId != purgeBound || state.Phase == ColdMigratePhaseCompleted {
				continue
			}
		}
		return &state
	}
	return nil
}

// ControlLogBodyColdMigrate 暂停/取消活动任务，或从断点继续。tune 非空时同时
// 热更新限速参数（执行器下一批即生效）。
func ControlLogBodyColdMigrate(action string, tune *LogBodyColdMigratePayload) (*model.SystemTask, error) {
	switch action {
	case coldMigrateControlPause, coldMigrateControlCancel:
		activeTask, err := model.GetActiveSystemTask(model.SystemTaskTypeLogBodyColdMigrate)
		if err != nil {
			return nil, err
		}
		if activeTask == nil {
			return nil, errors.New("no active migration task")
		}
		payload := LogBodyColdMigratePayload{}
		if err := activeTask.DecodePayload(&payload); err != nil {
			return nil, err
		}
		payload.Control = action
		if tune != nil {
			if err := ValidateLogBodyColdMigrateParams(*tune); err != nil {
				return nil, err
			}
			if tune.BatchSize > 0 {
				payload.BatchSize = tune.BatchSize
			}
			if tune.MaxRowsPerSecond > 0 {
				payload.MaxRowsPerSecond = tune.MaxRowsPerSecond
			}
			if tune.BatchIntervalMs > 0 {
				payload.BatchIntervalMs = tune.BatchIntervalMs
			}
			if tune.MaxBatchBytes > 0 {
				payload.MaxBatchBytes = tune.MaxBatchBytes
			}
			if tune.SlowBatchMs > 0 {
				payload.SlowBatchMs = tune.SlowBatchMs
			}
			if tune.MaxConsecutiveFailures > 0 {
				payload.MaxConsecutiveFailures = tune.MaxConsecutiveFailures
			}
		}
		if err := model.UpdateSystemTaskPayload(activeTask.TaskID, payload); err != nil {
			return nil, err
		}
		return activeTask, nil
	case "resume":
		payload := LogBodyColdMigratePayload{}
		if latest, err := model.GetLatestSystemTask(model.SystemTaskTypeLogBodyColdMigrate); err == nil && latest != nil {
			_ = latest.DecodePayload(&payload)
		}
		if payload.Mode == ColdMigrateModePurge {
			payload = LogBodyColdMigratePayload{}
		}
		if tune != nil {
			if err := ValidateLogBodyColdMigrateParams(*tune); err != nil {
				return nil, err
			}
			if tune.BatchSize > 0 {
				payload.BatchSize = tune.BatchSize
			}
			if tune.MaxRowsPerSecond > 0 {
				payload.MaxRowsPerSecond = tune.MaxRowsPerSecond
			}
			if tune.BatchIntervalMs > 0 {
				payload.BatchIntervalMs = tune.BatchIntervalMs
			}
		}
		return StartLogBodyColdMigrate(payload, false)
	default:
		return nil, fmt.Errorf("unknown migration control action: %s", action)
	}
}

// StartLogBodyColdPurge 创建「删除本地已迁移数据」任务：必须显式确认，且存在
// 已完成的迁移断点；只删除 id ≤ 断点且目标库逐字段核对一致的行。
func StartLogBodyColdPurge(payload LogBodyColdMigratePayload, confirm bool) (*model.SystemTask, error) {
	if !confirm {
		return nil, errors.New("purge requires explicit confirmation")
	}
	if err := ValidateLogBodyColdMigrateParams(payload); err != nil {
		return nil, err
	}
	bound := latestCompletedMigrationCursor()
	if bound <= 0 {
		return nil, errors.New("no completed migration checkpoint to purge")
	}
	payload.Mode = ColdMigrateModePurge
	payload.PurgeMaxId = bound
	payload.PurgeConfirmed = true
	payload.Control = coldMigrateControlRun
	normalizeColdMigratePayload(&payload)

	activeTask, err := model.GetActiveSystemTask(model.SystemTaskTypeLogBodyColdMigrate)
	if err != nil {
		return nil, err
	}
	if activeTask != nil {
		return activeTask, nil
	}
	state := LogBodyColdMigrateState{Mode: ColdMigrateModePurge}
	if seed := latestColdMigrateCheckpoint(ColdMigrateModePurge, bound); seed != nil {
		state = *seed
		state.Phase = ColdMigratePhaseRunning
		state.ConsecutiveFailures = 0
		state.CleanBatches = 0
		state.LastError = ""
	}
	task, err := model.CreateSystemTask(model.SystemTaskTypeLogBodyColdMigrate, payload, state)
	if err != nil {
		activeTask, activeErr := model.GetActiveSystemTask(model.SystemTaskTypeLogBodyColdMigrate)
		if activeErr == nil && activeTask != nil {
			return activeTask, nil
		}
		return nil, err
	}
	notifySystemTaskRunner()
	return task, nil
}

func latestCompletedMigrationCursor() int64 {
	tasks, err := model.ListSystemTasksByType(model.SystemTaskTypeLogBodyColdMigrate, 50)
	if err != nil {
		return 0
	}
	for _, task := range tasks {
		if task.Status != model.SystemTaskStatusSucceeded {
			continue
		}
		payload := LogBodyColdMigratePayload{}
		if err := task.DecodePayload(&payload); err != nil {
			continue
		}
		if payload.Mode == "" {
			payload.Mode = ColdMigrateModeMigrate
		}
		if payload.Mode != ColdMigrateModeMigrate {
			continue
		}
		result := LogBodyColdMigrateResult{}
		if err := common.UnmarshalJsonStr(task.Result, &result); err != nil || result.Phase != ColdMigratePhaseCompleted {
			continue
		}
		state := LogBodyColdMigrateState{}
		if err := task.DecodeState(&state); err != nil {
			continue
		}
		return state.Cursor
	}
	return 0
}

// StartLogBodyColdMigrateResumer 在 master 节点每分钟检查：上一个迁移任务因
// 时间窗收尾（waiting_window）且当前已入窗时，从断点自动续跑。负载保护导致的
// 暂停不自动恢复，须管理员确认后手动继续。
func StartLogBodyColdMigrateResumer() {
	if !common.IsMasterNode {
		return
	}
	gopool.Go(func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			resumeColdMigrateWaitingWindow(time.Now())
		}
	})
}

func resumeColdMigrateWaitingWindow(now time.Time) {
	activeTask, err := model.GetActiveSystemTask(model.SystemTaskTypeLogBodyColdMigrate)
	if err != nil || activeTask != nil {
		return
	}
	latest, err := model.GetLatestSystemTask(model.SystemTaskTypeLogBodyColdMigrate)
	if err != nil || latest == nil || latest.Status != model.SystemTaskStatusSucceeded {
		return
	}
	result := LogBodyColdMigrateResult{}
	if err := common.UnmarshalJsonStr(latest.Result, &result); err != nil || result.Phase != ColdMigratePhaseWaitingWindow {
		return
	}
	payload := LogBodyColdMigratePayload{}
	if err := latest.DecodePayload(&payload); err != nil {
		return
	}
	normalizeColdMigratePayload(&payload)
	if !inColdMigrateWindow(now, payload.WindowStartMinute, payload.WindowEndMinute) {
		return
	}
	state := LogBodyColdMigrateState{}
	if err := latest.DecodeState(&state); err != nil {
		return
	}
	payload.Control = coldMigrateControlRun
	if _, err := model.CreateSystemTask(model.SystemTaskTypeLogBodyColdMigrate, payload, state); err != nil {
		logger.LogWarn(context.Background(), fmt.Sprintf("cold migrate window resume create failed: %v", err))
		return
	}
	notifySystemTaskRunner()
}
