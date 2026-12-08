package service

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// 冷迁移测试夹具：源库 = model.DB（sqlite 内存），目标库 = sqlite 文件，
// 经 LOG_BODY_ARCHIVE_SQL_DSN=sqlite://... 走与生产一致的 DSN 解析/建表路径。
// ---------------------------------------------------------------------------

func coldMigrateTargetDSN(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cold-target.db")
	t.Setenv("LOG_BODY_ARCHIVE_SQL_DSN", "sqlite://"+path)
	return path
}

func openColdTarget(t *testing.T, path string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func seedColdArchiveRows(t *testing.T, n int) {
	t.Helper()
	rows := make([]model.LogBodyArchive, 0, n)
	for i := 1; i <= n; i++ {
		rows = append(rows, model.LogBodyArchive{
			Id:           int64(i),
			RequestId:    fmt.Sprintf("cold-req-%d", i),
			RequestData:  fmt.Sprintf("req-body-%d", i),
			ResponseData: fmt.Sprintf("resp-body-%d", i),
			CreatedAt:    1700000000 + int64(i),
		})
	}
	require.NoError(t, model.DB.Create(&rows).Error)
}

func fastColdMigratePayload() LogBodyColdMigratePayload {
	return LogBodyColdMigratePayload{BatchSize: 2, BatchIntervalMs: 0, MaxRowsPerSecond: 5000}
}

func claimColdMigrateTask(t *testing.T, task *model.SystemTask, runner string) *model.SystemTask {
	t.Helper()
	claimed, ok, err := model.ClaimSystemTaskWithLockGroup(task.ID, task.Type, model.SystemTaskTypeLogBodyArchive, runner, common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, ok)
	return claimed
}

func executeColdMigrate(t *testing.T, payload LogBodyColdMigratePayload, state LogBodyColdMigrateState) *model.SystemTask {
	t.Helper()
	task, err := model.CreateSystemTask(model.SystemTaskTypeLogBodyColdMigrate, payload, state)
	require.NoError(t, err)
	claimed := claimColdMigrateTask(t, task, "runner-cold")
	runLogBodyColdMigrateTask(context.Background(), claimed, "runner-cold")
	reloaded, err := model.GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloaded)
	return reloaded
}

func decodeColdState(t *testing.T, task *model.SystemTask) LogBodyColdMigrateState {
	t.Helper()
	var state LogBodyColdMigrateState
	require.NoError(t, task.DecodeState(&state))
	return state
}

func decodeColdResult(t *testing.T, task *model.SystemTask) LogBodyColdMigrateResult {
	t.Helper()
	var result LogBodyColdMigrateResult
	require.NoError(t, common.UnmarshalJsonStr(task.Result, &result))
	return result
}

func assertColdRowsMatchSource(t *testing.T, target *gorm.DB) {
	t.Helper()
	var source, saved []model.LogBodyArchive
	require.NoError(t, model.DB.Order("id ASC").Find(&source).Error)
	require.NoError(t, target.Order("id ASC").Find(&saved).Error)
	require.Equal(t, len(source), len(saved))
	for i := range source {
		assert.Equal(t, source[i], saved[i], "row %d must be copied verbatim with its source id", source[i].Id)
	}
}

// ---------------------------------------------------------------------------
// 参数契约
// ---------------------------------------------------------------------------

func TestNormalizeColdMigratePayloadDefaults(t *testing.T) {
	payload := LogBodyColdMigratePayload{}
	normalizeColdMigratePayload(&payload)
	assert.Equal(t, ColdMigrateModeMigrate, payload.Mode)
	assert.Equal(t, 200, payload.BatchSize)
	assert.Equal(t, 0, payload.BatchIntervalMs, "0 is a legal value: rate cap only, no extra pause")
	assert.Equal(t, 400, payload.MaxRowsPerSecond)
	assert.Equal(t, int64(8<<20), payload.MaxBatchBytes)
	assert.Equal(t, 0, payload.WindowStartMinute)
	assert.Equal(t, 0, payload.WindowEndMinute, "0-0 means all day")
	assert.Equal(t, 3000, payload.SourceTimeoutMs)
	assert.Equal(t, 10000, payload.TargetTimeoutMs)
	assert.Equal(t, 2000, payload.SlowBatchMs)
	assert.Equal(t, 5, payload.MaxConsecutiveFailures)
	assert.Equal(t, 0, payload.MaxSourceThreadsRunning, "0 disables the MySQL threads probe")
	assert.Equal(t, coldMigrateControlRun, payload.Control)

	// 越界历史任务行被执行器侧钳制，而不是压库。
	payload = LogBodyColdMigratePayload{BatchSize: 99999, BatchIntervalMs: -1, MaxRowsPerSecond: 999999, MaxBatchBytes: 1, Control: "bogus"}
	normalizeColdMigratePayload(&payload)
	assert.Equal(t, 1000, payload.BatchSize)
	assert.Equal(t, 500, payload.BatchIntervalMs)
	assert.Equal(t, 5000, payload.MaxRowsPerSecond)
	assert.Equal(t, int64(64<<10), payload.MaxBatchBytes)
	assert.Equal(t, coldMigrateControlRun, payload.Control)
}

func TestValidateColdMigrateParams(t *testing.T) {
	cases := []struct {
		name    string
		payload LogBodyColdMigratePayload
		wantErr bool
	}{
		{"zero means defaults", LogBodyColdMigratePayload{}, false},
		{"batch too large", LogBodyColdMigratePayload{BatchSize: 1001}, true},
		{"batch negative", LogBodyColdMigratePayload{BatchSize: -1}, true},
		{"interval too large", LogBodyColdMigratePayload{BatchIntervalMs: 60001}, true},
		{"interval negative", LogBodyColdMigratePayload{BatchIntervalMs: -1}, true},
		{"rate too large", LogBodyColdMigratePayload{MaxRowsPerSecond: 5001}, true},
		{"bytes below floor", LogBodyColdMigratePayload{MaxBatchBytes: 1024}, true},
		{"window out of range", LogBodyColdMigratePayload{WindowStartMinute: 1441}, true},
		{"source timeout too small", LogBodyColdMigratePayload{SourceTimeoutMs: 50}, true},
		{"target timeout too large", LogBodyColdMigratePayload{TargetTimeoutMs: 120001}, true},
		{"failures too large", LogBodyColdMigratePayload{MaxConsecutiveFailures: 21}, true},
		{"threads negative", LogBodyColdMigratePayload{MaxSourceThreadsRunning: -1}, true},
		{"bounds accepted", LogBodyColdMigratePayload{BatchSize: 1000, MaxRowsPerSecond: 5000, BatchIntervalMs: 60000, WindowStartMinute: 1440, WindowEndMinute: 1440}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateLogBodyColdMigrateParams(tc.payload)
			if tc.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestInColdMigrateWindow(t *testing.T) {
	at := func(hour, minute int) time.Time {
		return time.Date(2026, 1, 1, hour, minute, 0, 0, time.Local)
	}
	cases := []struct {
		name  string
		now   time.Time
		start int
		end   int
		want  bool
	}{
		{"full day", at(12, 0), 0, 1440, true},
		{"equal means all day", at(3, 0), 600, 600, true},
		{"inside", at(2, 0), 60, 360, true},
		{"before", at(0, 59), 60, 360, false},
		{"end exclusive", at(6, 0), 60, 360, false},
		{"last minute inside", at(5, 59), 60, 360, true},
		{"overnight late", at(23, 0), 1320, 360, true},
		{"overnight early", at(3, 0), 1320, 360, true},
		{"overnight midday out", at(12, 0), 1320, 360, false},
		{"overnight end exclusive", at(6, 0), 1320, 360, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, inColdMigrateWindow(tc.now, tc.start, tc.end))
		})
	}
}

func TestColdMigrateApplyThrottle(t *testing.T) {
	state := LogBodyColdMigrateState{EffectiveRate: 400, EffectiveIntervalMs: 0, CleanBatches: 5}
	wantRates := []int{200, 100, 50, 25, 12, 10, 10}
	wantIntervals := []int{100, 200, 400, 800, 1600, 3200, 6400}
	for i := range wantRates {
		coldMigrateApplyThrottle(&state)
		assert.Equal(t, wantRates[i], state.EffectiveRate, "throttle step %d rate", i+1)
		assert.Equal(t, wantIntervals[i], state.EffectiveIntervalMs, "throttle step %d interval", i+1)
		assert.Equal(t, i+1, state.ThrottleEvents)
		assert.Equal(t, 0, state.CleanBatches)
	}
	for i := 0; i < 5; i++ {
		coldMigrateApplyThrottle(&state)
	}
	assert.Equal(t, 10, state.EffectiveRate, "rate must never drop below the floor")
	assert.Equal(t, 10000, state.EffectiveIntervalMs, "interval must never exceed the cap")
}

// ---------------------------------------------------------------------------
// 迁移引擎端到端
// ---------------------------------------------------------------------------

// TestColdMigrateCopiesAllRowsAndCompletes 全量迁移：保留源主键与全部字段、
// 源表不动、断点/进度/剩余数正确收尾。
func TestColdMigrateCopiesAllRowsAndCompletes(t *testing.T) {
	truncate(t)
	path := coldMigrateTargetDSN(t)
	seedColdArchiveRows(t, 5)

	task := executeColdMigrate(t, fastColdMigratePayload(), LogBodyColdMigrateState{})
	require.Equal(t, model.SystemTaskStatusSucceeded, task.Status)
	result := decodeColdResult(t, task)
	assert.Equal(t, ColdMigratePhaseCompleted, result.Phase)
	assert.Equal(t, int64(5), result.Cursor)
	assert.Equal(t, int64(5), result.MigratedRows)

	state := decodeColdState(t, task)
	assert.Equal(t, int64(5), state.SourceMaxId)
	assert.Equal(t, int64(0), state.RemainingRows)
	assert.Equal(t, 100, state.Progress)

	target := openColdTarget(t, path)
	assertColdRowsMatchSource(t, target)
	var sourceCount int64
	require.NoError(t, model.DB.Model(&model.LogBodyArchive{}).Count(&sourceCount).Error)
	assert.Equal(t, int64(5), sourceCount, "migration must never delete source rows")
}

// TestColdMigrateIdempotentRerun 幂等重跑：目标库已有同 id 行不覆盖、不重复，
// 完成后再跑一遍结果不变。
func TestColdMigrateIdempotentRerun(t *testing.T) {
	truncate(t)
	path := coldMigrateTargetDSN(t)
	seedColdArchiveRows(t, 5)

	// 目标库预先存在前 2 行（上次中断的残留），内容一致。
	target := openColdTarget(t, path)
	require.NoError(t, target.AutoMigrate(&model.LogBodyArchive{}))
	var pre []model.LogBodyArchive
	require.NoError(t, model.DB.Where("id <= ?", 2).Find(&pre).Error)
	require.NoError(t, target.Create(&pre).Error)

	task := executeColdMigrate(t, fastColdMigratePayload(), LogBodyColdMigrateState{})
	require.Equal(t, model.SystemTaskStatusSucceeded, task.Status)
	assert.Equal(t, ColdMigratePhaseCompleted, decodeColdResult(t, task).Phase)
	assertColdRowsMatchSource(t, target)

	// 完成后从 0 全量重跑：只补差、不覆盖、不重复。
	task = executeColdMigrate(t, fastColdMigratePayload(), LogBodyColdMigrateState{})
	require.Equal(t, model.SystemTaskStatusSucceeded, task.Status)
	assert.Equal(t, ColdMigratePhaseCompleted, decodeColdResult(t, task).Phase)
	var count int64
	require.NoError(t, target.Model(&model.LogBodyArchive{}).Count(&count).Error)
	assert.Equal(t, int64(5), count)
	assertColdRowsMatchSource(t, target)
}

// TestColdMigrateVerificationMismatchAutoPauses 目标库同 id 内容不一致时：
// 不覆盖目标行、连续失败达上限自动暂停（error_protection），源表完好。
func TestColdMigrateVerificationMismatchAutoPauses(t *testing.T) {
	truncate(t)
	path := coldMigrateTargetDSN(t)
	seedColdArchiveRows(t, 3)

	target := openColdTarget(t, path)
	require.NoError(t, target.AutoMigrate(&model.LogBodyArchive{}))
	require.NoError(t, target.Create(&model.LogBodyArchive{
		Id: 1, RequestId: "cold-req-1", RequestData: "req-body-1", ResponseData: "DIVERGENT", CreatedAt: 1700000001,
	}).Error)

	payload := fastColdMigratePayload()
	payload.BatchSize = 3
	payload.MaxConsecutiveFailures = 2
	task := executeColdMigrate(t, payload, LogBodyColdMigrateState{})
	require.Equal(t, model.SystemTaskStatusSucceeded, task.Status)
	result := decodeColdResult(t, task)
	assert.Equal(t, ColdMigratePhasePaused, result.Phase)
	assert.Equal(t, "error_protection", result.Reason)
	assert.Contains(t, result.LastError, "verification failed")

	state := decodeColdState(t, task)
	assert.Equal(t, int64(0), state.Cursor, "failed batch must not advance the checkpoint")
	assert.Equal(t, 2, state.ConsecutiveFailures)
	assert.GreaterOrEqual(t, state.ThrottleEvents, 2)

	var divergent model.LogBodyArchive
	require.NoError(t, target.Where("id = ?", 1).First(&divergent).Error)
	assert.Equal(t, "DIVERGENT", divergent.ResponseData, "existing target rows must never be overwritten")
	var sourceCount int64
	require.NoError(t, model.DB.Model(&model.LogBodyArchive{}).Count(&sourceCount).Error)
	assert.Equal(t, int64(3), sourceCount)
}

// TestColdMigrateTargetFailureAutoPausesThenResumes SQL 级失败（目标库注入
// 触发器）：指数退避重试同一游标，连续失败自动暂停；故障排除后从断点续跑完成。
func TestColdMigrateTargetFailureAutoPausesThenResumes(t *testing.T) {
	truncate(t)
	path := coldMigrateTargetDSN(t)
	seedColdArchiveRows(t, 2)

	target := openColdTarget(t, path)
	require.NoError(t, target.AutoMigrate(&model.LogBodyArchive{}))
	require.NoError(t, target.Exec(`CREATE TRIGGER cold_fail_insert BEFORE INSERT ON log_bodies_archive BEGIN SELECT RAISE(FAIL, 'injected target failure'); END`).Error)

	payload := fastColdMigratePayload()
	payload.MaxConsecutiveFailures = 2
	task := executeColdMigrate(t, payload, LogBodyColdMigrateState{})
	require.Equal(t, model.SystemTaskStatusSucceeded, task.Status)
	result := decodeColdResult(t, task)
	assert.Equal(t, ColdMigratePhasePaused, result.Phase)
	assert.Equal(t, "error_protection", result.Reason)
	assert.Contains(t, result.LastError, "injected target failure")
	assert.Equal(t, int64(0), decodeColdState(t, task).Cursor)

	// 故障排除后续跑（无进度断点 → 从头开始），迁移完成。
	require.NoError(t, target.Exec("DROP TRIGGER cold_fail_insert").Error)
	resumed, err := StartLogBodyColdMigrate(fastColdMigratePayload(), false)
	require.NoError(t, err)
	claimed := claimColdMigrateTask(t, resumed, "runner-cold-resume")
	runLogBodyColdMigrateTask(context.Background(), claimed, "runner-cold-resume")
	reloaded, err := model.GetSystemTaskByTaskID(resumed.TaskID)
	require.NoError(t, err)
	require.Equal(t, model.SystemTaskStatusSucceeded, reloaded.Status)
	assert.Equal(t, ColdMigratePhaseCompleted, decodeColdResult(t, reloaded).Phase)
	assertColdRowsMatchSource(t, target)
}

// TestColdMigratePauseResumeCheckpoint 暂停/断点续传：运行中下发 pause → 优雅
// 收尾保留断点；继续任务从断点播种，累计行数衔接，最终全量一致。
func TestColdMigratePauseResumeCheckpoint(t *testing.T) {
	truncate(t)
	path := coldMigrateTargetDSN(t)
	seedColdArchiveRows(t, 6)

	payload := LogBodyColdMigratePayload{BatchSize: 1, BatchIntervalMs: 120, MaxRowsPerSecond: 5000}
	task, err := model.CreateSystemTask(model.SystemTaskTypeLogBodyColdMigrate, payload, LogBodyColdMigrateState{})
	require.NoError(t, err)
	claimed := claimColdMigrateTask(t, task, "runner-cold")

	done := make(chan struct{})
	go func() {
		runLogBodyColdMigrateTask(context.Background(), claimed, "runner-cold")
		close(done)
	}()

	require.Eventually(t, func() bool {
		current, err := model.GetSystemTaskByTaskID(task.TaskID)
		if err != nil || current == nil || current.Status != model.SystemTaskStatusRunning {
			return false
		}
		var state LogBodyColdMigrateState
		if err := current.DecodeState(&state); err != nil {
			return false
		}
		return state.MigratedRows >= 2
	}, 5*time.Second, 10*time.Millisecond, "migration should make partial progress before pause")

	pausePayload := payload
	pausePayload.Control = coldMigrateControlPause
	require.NoError(t, model.UpdateSystemTaskPayload(task.TaskID, pausePayload))
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("migration did not stop after pause control")
	}

	paused, err := model.GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.Equal(t, model.SystemTaskStatusSucceeded, paused.Status)
	result := decodeColdResult(t, paused)
	require.Equal(t, ColdMigratePhasePaused, result.Phase)
	assert.Equal(t, "admin", result.Reason)
	pausedState := decodeColdState(t, paused)
	require.GreaterOrEqual(t, pausedState.Cursor, int64(2))
	require.Less(t, pausedState.Cursor, int64(6))

	target := openColdTarget(t, path)
	var migratedCount int64
	require.NoError(t, target.Model(&model.LogBodyArchive{}).Count(&migratedCount).Error)
	assert.Equal(t, pausedState.Cursor, migratedCount, "target rows must match the checkpoint exactly")

	// 继续：新任务从最近断点播种，速率参数取新值。
	resumed, err := StartLogBodyColdMigrate(fastColdMigratePayload(), false)
	require.NoError(t, err)
	resumedState := decodeColdState(t, resumed)
	assert.Equal(t, pausedState.Cursor, resumedState.Cursor)
	assert.Equal(t, pausedState.MigratedRows, resumedState.MigratedRows)

	claimed = claimColdMigrateTask(t, resumed, "runner-cold-resume")
	runLogBodyColdMigrateTask(context.Background(), claimed, "runner-cold-resume")
	reloaded, err := model.GetSystemTaskByTaskID(resumed.TaskID)
	require.NoError(t, err)
	require.Equal(t, model.SystemTaskStatusSucceeded, reloaded.Status)
	assert.Equal(t, ColdMigratePhaseCompleted, decodeColdResult(t, reloaded).Phase)
	assert.Equal(t, int64(6), decodeColdState(t, reloaded).MigratedRows, "cumulative rows must span both runs")
	assertColdRowsMatchSource(t, target)
}

// TestColdMigrateCancelKeepsCheckpoint 取消：优雅收尾保留断点、不删源数据；
// 经 ControlLogBodyColdMigrate("resume") 从断点续跑完成。
func TestColdMigrateCancelKeepsCheckpoint(t *testing.T) {
	truncate(t)
	path := coldMigrateTargetDSN(t)
	seedColdArchiveRows(t, 4)

	payload := LogBodyColdMigratePayload{BatchSize: 1, BatchIntervalMs: 120, MaxRowsPerSecond: 5000}
	task, err := model.CreateSystemTask(model.SystemTaskTypeLogBodyColdMigrate, payload, LogBodyColdMigrateState{})
	require.NoError(t, err)
	claimed := claimColdMigrateTask(t, task, "runner-cold")

	done := make(chan struct{})
	go func() {
		runLogBodyColdMigrateTask(context.Background(), claimed, "runner-cold")
		close(done)
	}()

	require.Eventually(t, func() bool {
		current, err := model.GetSystemTaskByTaskID(task.TaskID)
		if err != nil || current == nil || current.Status != model.SystemTaskStatusRunning {
			return false
		}
		var state LogBodyColdMigrateState
		if err := current.DecodeState(&state); err != nil {
			return false
		}
		return state.MigratedRows >= 1
	}, 5*time.Second, 10*time.Millisecond)

	cancelPayload := payload
	cancelPayload.Control = coldMigrateControlCancel
	require.NoError(t, model.UpdateSystemTaskPayload(task.TaskID, cancelPayload))
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("migration did not stop after cancel control")
	}

	cancelled, err := model.GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.Equal(t, model.SystemTaskStatusSucceeded, cancelled.Status)
	assert.Equal(t, ColdMigratePhaseCancelled, decodeColdResult(t, cancelled).Phase)
	cancelledState := decodeColdState(t, cancelled)
	require.GreaterOrEqual(t, cancelledState.Cursor, int64(1))
	require.Less(t, cancelledState.Cursor, int64(4))
	var sourceCount int64
	require.NoError(t, model.DB.Model(&model.LogBodyArchive{}).Count(&sourceCount).Error)
	assert.Equal(t, int64(4), sourceCount, "cancel must never delete source rows")

	resumed, err := ControlLogBodyColdMigrate("resume", nil)
	require.NoError(t, err)
	assert.Equal(t, cancelledState.Cursor, decodeColdState(t, resumed).Cursor)
	claimed = claimColdMigrateTask(t, resumed, "runner-cold-resume")
	runLogBodyColdMigrateTask(context.Background(), claimed, "runner-cold-resume")
	reloaded, err := model.GetSystemTaskByTaskID(resumed.TaskID)
	require.NoError(t, err)
	require.Equal(t, model.SystemTaskStatusSucceeded, reloaded.Status)
	assert.Equal(t, ColdMigratePhaseCompleted, decodeColdResult(t, reloaded).Phase)
	target := openColdTarget(t, path)
	assertColdRowsMatchSource(t, target)
}

// TestColdMigrateWindowWaitAndAutoResume 时间窗：窗口外优雅收尾 waiting_window
// （释放锁，归档可跑）；恢复器只在入窗后从断点重建任务，且不重复重建。
func TestColdMigrateWindowWaitAndAutoResume(t *testing.T) {
	truncate(t)
	coldMigrateTargetDSN(t)
	seedColdArchiveRows(t, 3)

	now := time.Now()
	minute := now.Hour()*60 + now.Minute()
	start := (minute + 720) % 1440
	end := (start + 1) % 1440
	payload := fastColdMigratePayload()
	payload.WindowStartMinute = start
	payload.WindowEndMinute = end

	task := executeColdMigrate(t, payload, LogBodyColdMigrateState{})
	require.Equal(t, model.SystemTaskStatusSucceeded, task.Status)
	result := decodeColdResult(t, task)
	assert.Equal(t, ColdMigratePhaseWaitingWindow, result.Phase)
	assert.Equal(t, "outside_time_window", result.Reason)
	assert.Equal(t, int64(0), result.MigratedRows)

	// 仍在窗口外：不重建。
	resumeColdMigrateWaitingWindow(now)
	active, err := model.GetActiveSystemTask(model.SystemTaskTypeLogBodyColdMigrate)
	require.NoError(t, err)
	assert.Nil(t, active)

	// 入窗：从断点重建 pending 任务，控制位复位为 run。
	inside := time.Date(now.Year(), now.Month(), now.Day(), start/60, start%60, 0, 0, time.Local)
	resumeColdMigrateWaitingWindow(inside)
	active, err = model.GetActiveSystemTask(model.SystemTaskTypeLogBodyColdMigrate)
	require.NoError(t, err)
	require.NotNil(t, active)
	assert.Equal(t, model.SystemTaskStatusPending, active.Status)
	var resumedPayload LogBodyColdMigratePayload
	require.NoError(t, active.DecodePayload(&resumedPayload))
	assert.Equal(t, coldMigrateControlRun, resumedPayload.Control)

	// 幂等：已有活动任务时不重复重建。
	resumeColdMigrateWaitingWindow(inside)
	tasks, err := model.ListSystemTasksByType(model.SystemTaskTypeLogBodyColdMigrate, 50)
	require.NoError(t, err)
	assert.Len(t, tasks, 2)
}

// TestColdMigrateByteBudgetFetch 字节预算：单批内存受 max_batch_bytes 硬约束，
// 大正文行单独成批；超预算单行也至少取 1 行，不会死循环。
func TestColdMigrateByteBudgetFetch(t *testing.T) {
	truncate(t)
	path := coldMigrateTargetDSN(t)
	big := strings.Repeat("x", 100<<10)
	rows := make([]model.LogBodyArchive, 0, 3)
	for i := 1; i <= 3; i++ {
		rows = append(rows, model.LogBodyArchive{
			Id: int64(i), RequestId: fmt.Sprintf("big-req-%d", i), RequestData: big,
			ResponseData: "resp", CreatedAt: 1700000000 + int64(i),
		})
	}
	require.NoError(t, model.DB.Create(&rows).Error)

	batch, err := coldMigrateFetchBatch(context.Background(), model.DB, 0, 0, 200, 64<<10, 3*time.Second)
	require.NoError(t, err)
	require.Len(t, batch, 1, "100KB rows must not share a 64KB budget batch")
	assert.Equal(t, int64(1), batch[0].Id)

	batch, err = coldMigrateFetchBatch(context.Background(), model.DB, 1, 0, 200, 64<<10, 3*time.Second)
	require.NoError(t, err)
	require.Len(t, batch, 1)
	assert.Equal(t, int64(2), batch[0].Id)

	// 端到端：64KB 预算下 3 行大正文仍全量迁移完成。
	payload := fastColdMigratePayload()
	payload.MaxBatchBytes = 64 << 10
	task := executeColdMigrate(t, payload, LogBodyColdMigrateState{})
	require.Equal(t, model.SystemTaskStatusSucceeded, task.Status)
	assert.Equal(t, ColdMigratePhaseCompleted, decodeColdResult(t, task).Phase)
	target := openColdTarget(t, path)
	assertColdRowsMatchSource(t, target)
}

// TestColdMigratePurgeDeletesOnlyVerifiedRows 清理契约：只删 id ≤ 已完成迁移
// 断点且目标库逐字段核对一致的行；不一致行保留计数，断点后新归档的行不动。
func TestColdMigratePurgeDeletesOnlyVerifiedRows(t *testing.T) {
	truncate(t)
	path := coldMigrateTargetDSN(t)
	seedColdArchiveRows(t, 4)

	migrated := executeColdMigrate(t, fastColdMigratePayload(), LogBodyColdMigrateState{})
	require.Equal(t, ColdMigratePhaseCompleted, decodeColdResult(t, migrated).Phase)

	target := openColdTarget(t, path)
	require.NoError(t, target.Model(&model.LogBodyArchive{}).Where("id = ?", 2).Update("response_data", "tampered").Error)
	// 迁移完成之后新归档的行（id 5）不在清理上界内。
	require.NoError(t, model.DB.Create(&model.LogBodyArchive{
		Id: 5, RequestId: "cold-req-5", RequestData: "req-body-5", ResponseData: "resp-body-5", CreatedAt: 1700000005,
	}).Error)

	purgeTask, err := StartLogBodyColdPurge(fastColdMigratePayload(), true)
	require.NoError(t, err)
	var purgePayload LogBodyColdMigratePayload
	require.NoError(t, purgeTask.DecodePayload(&purgePayload))
	assert.Equal(t, ColdMigrateModePurge, purgePayload.Mode)
	assert.Equal(t, int64(4), purgePayload.PurgeMaxId)
	assert.True(t, purgePayload.PurgeConfirmed)

	claimed := claimColdMigrateTask(t, purgeTask, "runner-cold-purge")
	runLogBodyColdMigrateTask(context.Background(), claimed, "runner-cold-purge")
	reloaded, err := model.GetSystemTaskByTaskID(purgeTask.TaskID)
	require.NoError(t, err)
	require.Equal(t, model.SystemTaskStatusSucceeded, reloaded.Status)
	result := decodeColdResult(t, reloaded)
	assert.Equal(t, ColdMigratePhaseCompleted, result.Phase)
	assert.Equal(t, int64(3), result.PurgedRows)
	assert.Equal(t, int64(1), result.PurgeKeptRows)

	var remaining []model.LogBodyArchive
	require.NoError(t, model.DB.Order("id ASC").Find(&remaining).Error)
	require.Len(t, remaining, 2)
	assert.Equal(t, int64(2), remaining[0].Id, "divergent row must be kept locally")
	assert.Equal(t, int64(5), remaining[1].Id, "rows archived after the checkpoint must be kept")

	var targetCount int64
	require.NoError(t, target.Model(&model.LogBodyArchive{}).Count(&targetCount).Error)
	assert.Equal(t, int64(4), targetCount, "purge must never touch the target database")
}

// TestColdMigratePurgeGuards 清理防线：未确认拒绝、无已完成迁移断点拒绝、
// 历史任务行缺确认/上界时执行器直接判失败。
func TestColdMigratePurgeGuards(t *testing.T) {
	truncate(t)
	coldMigrateTargetDSN(t)

	_, err := StartLogBodyColdPurge(fastColdMigratePayload(), false)
	assert.Error(t, err, "purge without confirmation must be rejected")
	_, err = StartLogBodyColdPurge(fastColdMigratePayload(), true)
	assert.Error(t, err, "purge without a completed migration must be rejected")

	task := executeColdMigrate(t, LogBodyColdMigratePayload{Mode: ColdMigrateModePurge, PurgeMaxId: 5}, LogBodyColdMigrateState{})
	assert.Equal(t, model.SystemTaskStatusFailed, task.Status)

	task = executeColdMigrate(t, LogBodyColdMigratePayload{Mode: ColdMigrateModePurge, PurgeConfirmed: true}, LogBodyColdMigrateState{})
	assert.Equal(t, model.SystemTaskStatusFailed, task.Status)
}

// TestStartColdMigrateRequiresConfig 未配置外库时拒绝创建迁移任务。
func TestStartColdMigrateRequiresConfig(t *testing.T) {
	truncate(t)
	t.Setenv("LOG_BODY_ARCHIVE_SQL_DSN", "")
	_, err := StartLogBodyColdMigrate(fastColdMigratePayload(), false)
	assert.Error(t, err)
}
