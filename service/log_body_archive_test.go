package service

import (
	"context"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLogBodyArchiveHandlerDefaults 锁定默认归档参数：热表 12 小时窗口、调度间隔
// 10 分钟、单批 100 行、批次间限速停顿 200ms。
func TestLogBodyArchiveHandlerDefaults(t *testing.T) {
	handler := logBodyArchiveHandler{}
	assert.Equal(t, 10*time.Minute, handler.Interval())

	payload, ok := handler.NewPayload().(LogBodyArchivePayload)
	require.True(t, ok)
	assert.Equal(t, 100, payload.BatchSize)
	assert.Equal(t, 200, payload.PauseMs)
	assert.InDelta(t, common.GetTimestamp()-12*3600, payload.Cutoff, 5)
}

// TestLogBodyArchiveHandlerEnvOverrides 锁定环境变量覆盖与非法值回退：窗口/频率/
// 批大小/停顿均可配置，批大小封顶 1000 防止长事务。
func TestLogBodyArchiveHandlerEnvOverrides(t *testing.T) {
	t.Setenv("LOG_BODY_HOT_RETENTION_HOURS", "6")
	t.Setenv("LOG_BODY_ARCHIVE_INTERVAL_MINUTES", "30")
	t.Setenv("LOG_BODY_ARCHIVE_BATCH_SIZE", "50")
	t.Setenv("LOG_BODY_ARCHIVE_BATCH_PAUSE_MS", "0")

	handler := logBodyArchiveHandler{}
	assert.Equal(t, 30*time.Minute, handler.Interval())
	payload, ok := handler.NewPayload().(LogBodyArchivePayload)
	require.True(t, ok)
	assert.Equal(t, 50, payload.BatchSize)
	assert.Equal(t, 0, payload.PauseMs)
	assert.InDelta(t, common.GetTimestamp()-6*3600, payload.Cutoff, 5)

	t.Setenv("LOG_BODY_HOT_RETENTION_HOURS", "0")
	t.Setenv("LOG_BODY_ARCHIVE_INTERVAL_MINUTES", "-1")
	t.Setenv("LOG_BODY_ARCHIVE_BATCH_SIZE", "5000")
	t.Setenv("LOG_BODY_ARCHIVE_BATCH_PAUSE_MS", "-5")
	assert.Equal(t, 10*time.Minute, handler.Interval())
	payload, ok = handler.NewPayload().(LogBodyArchivePayload)
	require.True(t, ok)
	assert.Equal(t, 1000, payload.BatchSize)
	assert.Equal(t, 200, payload.PauseMs)
	assert.InDelta(t, common.GetTimestamp()-12*3600, payload.Cutoff, 5)
}

// TestLogBodyArchiveTaskTwelveHourWindow 端到端覆盖默认 12 小时窗口：超出窗口的快照
// 移入冷表、窗口内的留在热表，归档后两者仍可通过统一读取接口取得。
func TestLogBodyArchiveTaskTwelveHourWindow(t *testing.T) {
	truncate(t)

	windowStart := common.GetTimestamp() - 12*3600
	require.NoError(t, model.DB.Create(&[]model.LogBody{
		{RequestId: "win-expired", RequestData: "old-req", ResponseData: "old-resp", CreatedAt: windowStart - 60},
		{RequestId: "win-fresh", RequestData: "new-req", ResponseData: "new-resp", CreatedAt: windowStart + 60},
	}).Error)

	payload, ok := logBodyArchiveHandler{}.NewPayload().(LogBodyArchivePayload)
	require.True(t, ok)
	task, err := model.CreateSystemTask(model.SystemTaskTypeLogBodyArchive, payload, LogBodyArchiveState{})
	require.NoError(t, err)
	claimedTask, claimed, err := model.ClaimSystemTask(task.ID, task.Type, "runner-window", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	runLogBodyArchiveTask(context.Background(), claimedTask, "runner-window")

	reloaded, err := model.GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.Equal(t, model.SystemTaskStatusSucceeded, reloaded.Status)

	var hotCount, archiveCount int64
	require.NoError(t, model.DB.Model(&model.LogBody{}).Count(&hotCount).Error)
	require.NoError(t, model.DB.Model(&model.LogBodyArchive{}).Count(&archiveCount).Error)
	assert.Equal(t, int64(1), hotCount)
	assert.Equal(t, int64(1), archiveCount)

	body, found, err := model.GetLogBodyByRequestId("win-expired")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "old-req", body.RequestData)
	body, found, err = model.GetLogBodyByRequestId("win-fresh")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "new-req", body.RequestData)
}
