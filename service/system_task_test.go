package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withSystemTaskRegistry swaps the package registry for the given handlers for
// the duration of a test and restores the original registry afterward.
func withSystemTaskRegistry(t *testing.T, handlers ...SystemTaskHandler) {
	t.Helper()
	systemTaskHandlersMu.Lock()
	saved := systemTaskHandlers
	systemTaskHandlers = map[string]SystemTaskHandler{}
	for _, h := range handlers {
		systemTaskHandlers[h.Type()] = h
	}
	systemTaskHandlersMu.Unlock()
	t.Cleanup(func() {
		systemTaskHandlersMu.Lock()
		systemTaskHandlers = saved
		systemTaskHandlersMu.Unlock()
	})
}

type stubScheduledHandler struct {
	taskType string
	enabled  bool
	interval time.Duration
	onRun    func(ctx context.Context, task *model.SystemTask, runnerID string)
}

type stubSystemTaskRunResult struct {
	taskID   string
	taskType string
	err      error
}

func (h *stubScheduledHandler) Type() string { return h.taskType }

func (h *stubScheduledHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	if h.onRun != nil {
		h.onRun(ctx, task, runnerID)
	}
}

func (h *stubScheduledHandler) Enabled() bool           { return h.enabled }
func (h *stubScheduledHandler) Interval() time.Duration { return h.interval }
func (h *stubScheduledHandler) NewPayload() any         { return nil }

func countSystemTasks(t *testing.T, taskType string) int64 {
	t.Helper()
	var count int64
	require.NoError(t, model.DB.Model(&model.SystemTask{}).Where("type = ?", taskType).Count(&count).Error)
	return count
}

func TestSystemTaskSchedulerCreatesWhenDueAndDedups(t *testing.T) {
	truncate(t)

	handler := &stubScheduledHandler{taskType: "test_scheduled", enabled: true, interval: time.Minute}
	withSystemTaskRegistry(t, handler)

	runSystemTaskScheduler()
	require.Equal(t, int64(1), countSystemTasks(t, handler.taskType))

	// An active (pending) row already exists, so a second pass must not create
	// another row.
	runSystemTaskScheduler()
	require.Equal(t, int64(1), countSystemTasks(t, handler.taskType))

	// Finish the run; with a fresh updated_at the next run is not due yet.
	latest, err := model.GetLatestSystemTask(handler.taskType)
	require.NoError(t, err)
	require.NotNil(t, latest)
	_, claimed, err := model.ClaimSystemTask(latest.ID, handler.taskType, "runner-a", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, model.FinishSystemTask(latest.TaskID, "runner-a", model.SystemTaskStatusSucceeded, nil, ""))

	runSystemTaskScheduler()
	require.Equal(t, int64(1), countSystemTasks(t, handler.taskType))

	// Backdate the finished row beyond the interval -> the job becomes due again.
	require.NoError(t, model.DB.Model(&model.SystemTask{}).
		Where("task_id = ?", latest.TaskID).
		Update("updated_at", common.GetTimestamp()-120).Error)

	runSystemTaskScheduler()
	require.Equal(t, int64(2), countSystemTasks(t, handler.taskType))
}

func TestSystemTaskSchedulerSkipsDisabled(t *testing.T) {
	truncate(t)

	handler := &stubScheduledHandler{taskType: "test_disabled", enabled: false, interval: time.Minute}
	withSystemTaskRegistry(t, handler)

	runSystemTaskScheduler()
	assert.Equal(t, int64(0), countSystemTasks(t, handler.taskType))
}

func TestSystemTaskClaimPassDispatchesByType(t *testing.T) {
	truncate(t)

	ran := make(chan stubSystemTaskRunResult, 1)
	handler := &stubScheduledHandler{
		taskType: "test_dispatch",
		enabled:  true,
		interval: time.Minute,
		onRun: func(_ context.Context, task *model.SystemTask, runnerID string) {
			ran <- stubSystemTaskRunResult{
				taskType: task.Type,
				err:      model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, nil, ""),
			}
		},
	}
	withSystemTaskRegistry(t, handler)

	_, err := model.CreateSystemTask(handler.taskType, nil, nil)
	require.NoError(t, err)

	runSystemTaskClaimPass("runner-dispatch")

	select {
	case got := <-ran:
		require.NoError(t, got.err)
		assert.Equal(t, handler.taskType, got.taskType)
	case <-time.After(2 * time.Second):
		t.Fatal("claimed task was not dispatched to its handler")
	}

	require.Eventually(t, func() bool {
		latest, err := model.GetLatestSystemTask(handler.taskType)
		return err == nil && latest != nil && latest.Status == model.SystemTaskStatusSucceeded
	}, 2*time.Second, 20*time.Millisecond)
}

func TestSystemTaskClaimPassDispatchesEarliestPendingByType(t *testing.T) {
	truncate(t)

	ran := make(chan stubSystemTaskRunResult, 2)
	handlerA := &stubScheduledHandler{
		taskType: "test_dispatch_a",
		enabled:  true,
		interval: time.Minute,
		onRun: func(_ context.Context, task *model.SystemTask, runnerID string) {
			ran <- stubSystemTaskRunResult{
				taskID: task.TaskID,
				err:    model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, nil, ""),
			}
		},
	}
	handlerB := &stubScheduledHandler{
		taskType: "test_dispatch_b",
		enabled:  true,
		interval: time.Minute,
		onRun: func(_ context.Context, task *model.SystemTask, runnerID string) {
			ran <- stubSystemTaskRunResult{
				taskID: task.TaskID,
				err:    model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, nil, ""),
			}
		},
	}
	withSystemTaskRegistry(t, handlerA, handlerB)

	firstA, err := model.CreateSystemTask(handlerA.taskType, nil, nil)
	require.NoError(t, err)
	secondTaskID, err := model.GenerateSystemTaskID()
	require.NoError(t, err)
	secondA := &model.SystemTask{
		TaskID: secondTaskID,
		Type:   handlerA.taskType,
		Status: model.SystemTaskStatusPending,
	}
	require.NoError(t, model.DB.Create(secondA).Error)
	firstB, err := model.CreateSystemTask(handlerB.taskType, nil, nil)
	require.NoError(t, err)

	runSystemTaskClaimPass("runner-dispatch")

	got := map[string]bool{}
	for range 2 {
		select {
		case result := <-ran:
			require.NoError(t, result.err)
			got[result.taskID] = true
		case <-time.After(2 * time.Second):
			t.Fatal("claimed tasks were not dispatched to their handlers")
		}
	}

	assert.True(t, got[firstA.TaskID])
	assert.True(t, got[firstB.TaskID])
	assert.False(t, got[secondA.TaskID])

	require.Eventually(t, func() bool {
		reloaded, err := model.GetSystemTaskByTaskID(secondA.TaskID)
		return err == nil && reloaded != nil && reloaded.Status == model.SystemTaskStatusPending
	}, 2*time.Second, 20*time.Millisecond)
}

func TestEnqueueSystemTaskReportsCreatedAndExistingActive(t *testing.T) {
	truncate(t)

	first, created, err := EnqueueSystemTask("test_enqueue", map[string]bool{"manual": true})
	require.NoError(t, err)
	require.True(t, created)
	require.NotNil(t, first)

	existing, created, err := EnqueueSystemTask("test_enqueue", nil)
	require.NoError(t, err)
	require.False(t, created)
	require.NotNil(t, existing)
	assert.Equal(t, first.TaskID, existing.TaskID)

	_, claimed, err := model.ClaimSystemTask(first.ID, first.Type, "runner-a", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, model.FinishSystemTask(first.TaskID, "runner-a", model.SystemTaskStatusSucceeded, nil, ""))

	second, created, err := EnqueueSystemTask("test_enqueue", nil)
	require.NoError(t, err)
	require.True(t, created)
	require.NotNil(t, second)
	assert.NotEqual(t, first.TaskID, second.TaskID)
}

// TestLogBodyArchiveTaskPreservesSnapshots 覆盖系统任务完整执行路径：批次循环结束后
// 过期快照仍可通过统一读取接口取得，热表仅保留 cutoff 及之后的数据。
func TestLogBodyArchiveTaskPreservesSnapshots(t *testing.T) {
	truncate(t)

	cutoff := common.GetTimestamp() - 100
	require.NoError(t, model.DB.Create(&[]model.LogBody{
		{RequestId: "archive-old-1", RequestData: "request-1", ResponseData: "response-1", CreatedAt: cutoff - 2},
		{RequestId: "archive-old-2", RequestData: "request-2", ResponseData: "response-2", CreatedAt: cutoff - 1},
		{RequestId: "archive-new", RequestData: "request-new", ResponseData: "response-new", CreatedAt: cutoff},
	}).Error)
	task, err := model.CreateSystemTask(model.SystemTaskTypeLogBodyArchive, LogBodyArchivePayload{
		Cutoff: cutoff, BatchSize: 1,
	}, LogBodyArchiveState{})
	require.NoError(t, err)
	claimedTask, claimed, err := model.ClaimSystemTask(task.ID, task.Type, "runner-archive", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	runLogBodyArchiveTask(context.Background(), claimedTask, "runner-archive")

	reloaded, err := model.GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.Equal(t, model.SystemTaskStatusSucceeded, reloaded.Status)
	var hotCount, archiveCount int64
	require.NoError(t, model.DB.Model(&model.LogBody{}).Count(&hotCount).Error)
	require.NoError(t, model.DB.Model(&model.LogBodyArchive{}).Count(&archiveCount).Error)
	assert.Equal(t, int64(1), hotCount)
	assert.Equal(t, int64(2), archiveCount)
	for _, requestID := range []string{"archive-old-1", "archive-old-2", "archive-new"} {
		_, found, err := model.GetLogBodyByRequestId(requestID)
		require.NoError(t, err)
		assert.True(t, found)
	}
}

type stubParallelHandler struct {
	taskType   string
	maxRunning int
	onRun      func(ctx context.Context, task *model.SystemTask, runnerID string)
}

func (h *stubParallelHandler) Type() string    { return h.taskType }
func (h *stubParallelHandler) MaxRunning() int { return h.maxRunning }
func (h *stubParallelHandler) LockGroupForTask(task *model.SystemTask) string {
	return h.taskType + ":" + task.TaskID
}
func (h *stubParallelHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	if h.onRun != nil {
		h.onRun(ctx, task, runnerID)
	}
}

// TestSystemTaskClaimPassParallelRespectsMaxRunning 并行类型按全局上限认领：
// 两个空位只派发两个任务，第三个保持 pending；空位释放后下一轮认领第三个。
func TestSystemTaskClaimPassParallelRespectsMaxRunning(t *testing.T) {
	truncate(t)

	release := make(chan struct{})
	ran := make(chan string, 3)
	handler := &stubParallelHandler{
		taskType:   "test_parallel",
		maxRunning: 2,
		onRun: func(_ context.Context, task *model.SystemTask, runnerID string) {
			ran <- task.TaskID
			<-release
			_ = model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, nil, "")
		},
	}
	withSystemTaskRegistry(t, handler)

	tasks := make([]*model.SystemTask, 0, 3)
	for i := range 3 {
		task, err := model.CreateSystemTaskWithActiveKey(handler.taskType, fmt.Sprintf("test_parallel:%d", i), nil, nil)
		require.NoError(t, err)
		tasks = append(tasks, task)
	}

	runSystemTaskClaimPass("runner-parallel")

	got := map[string]bool{}
	for range 2 {
		select {
		case id := <-ran:
			got[id] = true
		case <-time.After(2 * time.Second):
			t.Fatal("expected two concurrent dispatches within the cap")
		}
	}
	assert.True(t, got[tasks[0].TaskID])
	assert.True(t, got[tasks[1].TaskID])

	select {
	case id := <-ran:
		t.Fatalf("third task dispatched over the concurrency cap: %s", id)
	default:
	}
	third, err := model.GetSystemTaskByTaskID(tasks[2].TaskID)
	require.NoError(t, err)
	require.NotNil(t, third)
	assert.Equal(t, model.SystemTaskStatusPending, third.Status)

	close(release)
	require.Eventually(t, func() bool {
		for _, task := range tasks[:2] {
			reloaded, err := model.GetSystemTaskByTaskID(task.TaskID)
			if err != nil || reloaded == nil || reloaded.Status != model.SystemTaskStatusSucceeded {
				return false
			}
		}
		return true
	}, 2*time.Second, 20*time.Millisecond)

	runSystemTaskClaimPass("runner-parallel")
	select {
	case id := <-ran:
		assert.Equal(t, tasks[2].TaskID, id, "空位释放后认领排队任务")
	case <-time.After(2 * time.Second):
		t.Fatal("third task was not claimed after a slot freed")
	}
}
