package service

import (
	"context"
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// 归档节奏默认值。热表只保留 12 小时快照；归档按小批次事务移动（见
// model.ArchiveOldLogBodies），批次之间强制限速停顿，避免长事务/大锁与
// 持续 IO 抢占在线请求。全部可经环境变量调整（非法值回退默认）：
//
//	LOG_BODY_HOT_RETENTION_HOURS      热表保留窗口（小时），默认 12
//	LOG_BODY_ARCHIVE_INTERVAL_MINUTES 归档任务调度间隔（分钟），默认 10
//	LOG_BODY_ARCHIVE_BATCH_SIZE       单批行数，默认 100，上限 1000
//	LOG_BODY_ARCHIVE_BATCH_PAUSE_MS   批次间停顿（毫秒），默认 200，0 表示不停顿
const (
	defaultLogBodyHotRetentionHours   = 12
	defaultLogBodyArchiveIntervalMins = 10
	defaultLogBodyArchiveBatchSize    = 100
	maxLogBodyArchiveBatchSize        = 1000
	defaultLogBodyArchiveBatchPauseMs = 200
)

// logBodyArchiveHandler 只把过期快照从热表转移到冷表，不删除 logs，也不清理
// log_bodies_archive。系统任务的 per-type 锁保证多节点不会并发执行同一批归档。
type logBodyArchiveHandler struct{}

func (logBodyArchiveHandler) Type() string { return model.SystemTaskTypeLogBodyArchive }

// LockGroup 与冷数据迁移（log_body_cold_migrate）共用同一把锁：归档写本地冷表、
// 迁移读本地冷表并可能删除已迁移行，二者绝不并发执行。
func (logBodyArchiveHandler) LockGroup() string { return model.SystemTaskTypeLogBodyArchive }

func (logBodyArchiveHandler) Enabled() bool { return true }

func (logBodyArchiveHandler) Interval() time.Duration {
	mins := common.GetEnvOrDefault("LOG_BODY_ARCHIVE_INTERVAL_MINUTES", defaultLogBodyArchiveIntervalMins)
	if mins <= 0 {
		mins = defaultLogBodyArchiveIntervalMins
	}
	return time.Duration(mins) * time.Minute
}

func (logBodyArchiveHandler) NewPayload() any {
	hours := common.GetEnvOrDefault("LOG_BODY_HOT_RETENTION_HOURS", defaultLogBodyHotRetentionHours)
	if hours <= 0 {
		hours = defaultLogBodyHotRetentionHours
	}
	batchSize := common.GetEnvOrDefault("LOG_BODY_ARCHIVE_BATCH_SIZE", defaultLogBodyArchiveBatchSize)
	if batchSize <= 0 {
		batchSize = defaultLogBodyArchiveBatchSize
	}
	if batchSize > maxLogBodyArchiveBatchSize {
		batchSize = maxLogBodyArchiveBatchSize
	}
	pauseMs := common.GetEnvOrDefault("LOG_BODY_ARCHIVE_BATCH_PAUSE_MS", defaultLogBodyArchiveBatchPauseMs)
	if pauseMs < 0 {
		pauseMs = defaultLogBodyArchiveBatchPauseMs
	}
	return LogBodyArchivePayload{
		Cutoff:    common.GetTimestamp() - int64(hours)*int64(time.Hour/time.Second),
		BatchSize: batchSize,
		PauseMs:   pauseMs,
	}
}

func (logBodyArchiveHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	runLogBodyArchiveTask(ctx, task, runnerID)
}

func init() {
	RegisterSystemTaskHandler(logBodyArchiveHandler{})
}

type LogBodyArchivePayload struct {
	Cutoff    int64 `json:"cutoff"`
	BatchSize int   `json:"batch_size"`
	PauseMs   int   `json:"pause_ms"`
}

type LogBodyArchiveState struct {
	ArchivedCount int64 `json:"archived_count"`
}

type LogBodyArchiveResult struct {
	ArchivedCount int64 `json:"archived_count"`
}

func runLogBodyArchiveTask(ctx context.Context, task *model.SystemTask, runnerID string) {
	payload := LogBodyArchivePayload{}
	if err := task.DecodePayload(&payload); err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	if payload.Cutoff <= 0 {
		failSystemTask(task, runnerID, errors.New("archive cutoff is required"))
		return
	}
	if payload.BatchSize <= 0 {
		payload.BatchSize = defaultLogBodyArchiveBatchSize
	}
	if payload.BatchSize > maxLogBodyArchiveBatchSize {
		payload.BatchSize = maxLogBodyArchiveBatchSize
	}
	if payload.PauseMs < 0 {
		payload.PauseMs = defaultLogBodyArchiveBatchPauseMs
	}

	state := LogBodyArchiveState{}
	if err := task.DecodeState(&state); err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	for {
		archived, err := model.ArchiveOldLogBodies(ctx, payload.Cutoff, payload.BatchSize)
		if err != nil {
			failSystemTask(task, runnerID, err)
			return
		}
		if archived == 0 {
			break
		}
		state.ArchivedCount += archived
		if err := model.UpdateSystemTaskState(task.TaskID, runnerID, state); err != nil {
			logSystemTaskLockError(ctx, task, err)
			return
		}
		// 批次间限速停顿：把 IO 与行锁让给在线请求；ctx 取消（丢锁/停机）时立即退出。
		if payload.PauseMs > 0 {
			select {
			case <-ctx.Done():
				failSystemTask(task, runnerID, ctx.Err())
				return
			case <-time.After(time.Duration(payload.PauseMs) * time.Millisecond):
			}
		}
	}

	result := LogBodyArchiveResult{ArchivedCount: state.ArchivedCount}
	if err := model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, result, ""); err != nil {
		logSystemTaskLockError(ctx, task, err)
	}
}
