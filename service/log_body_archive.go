package service

import (
	"context"
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

const (
	logBodyArchiveBatchSize = 10
	logBodyArchiveInterval  = time.Hour
	logBodyHotRetention     = 30 * 24 * time.Hour
)

// logBodyArchiveHandler 只把过期快照从热表转移到永久冷表，不删除 logs，也不清理
// log_bodies_archive。系统任务的 per-type 锁保证多节点不会并发执行同一批归档。
type logBodyArchiveHandler struct{}

func (logBodyArchiveHandler) Type() string { return model.SystemTaskTypeLogBodyArchive }

func (logBodyArchiveHandler) Enabled() bool { return true }

func (logBodyArchiveHandler) Interval() time.Duration { return logBodyArchiveInterval }

func (logBodyArchiveHandler) NewPayload() any {
	return LogBodyArchivePayload{
		Cutoff:    common.GetTimestamp() - int64(logBodyHotRetention/time.Second),
		BatchSize: logBodyArchiveBatchSize,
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
		payload.BatchSize = logBodyArchiveBatchSize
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
	}

	result := LogBodyArchiveResult{ArchivedCount: state.ArchivedCount}
	if err := model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, result, ""); err != nil {
		logSystemTaskLockError(ctx, task, err)
	}
}
