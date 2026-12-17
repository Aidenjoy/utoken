package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/bytedance/gopkg/util/gopool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type taskPollingFetchAdaptor struct {
	mu           sync.Mutex
	initInfo     *relaycommon.RelayInfo
	taskIDs      []string
	fetched      chan string
	blockTaskID  string
	blockStarted chan struct{}
	releaseBlock chan struct{}
	blockOnce    sync.Once
}

type batchPollingAdaptor struct {
	taskPollingFetchAdaptor
	batchCalls int
	batchIDs   []string
	results    map[string]*BatchTaskResult
}

func (a *batchPollingAdaptor) FetchMode() string { return "batch" }
func (a *batchPollingAdaptor) FetchBatchTasks(_ string, _ string, tasks []*model.Task, _ string) (*http.Response, error) {
	a.batchCalls++
	a.batchIDs = a.batchIDs[:0]
	for _, task := range tasks {
		a.batchIDs = append(a.batchIDs, task.GetUpstreamTaskID())
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader([]byte(`{}`)))}, nil
}
func (a *batchPollingAdaptor) ParseBatchResult(_ []*model.Task, _ *http.Response, _ []byte) (map[string]*BatchTaskResult, error) {
	if a.results != nil {
		return a.results, nil
	}
	results := make(map[string]*BatchTaskResult, len(a.batchIDs))
	for _, taskID := range a.batchIDs {
		results[taskID] = &BatchTaskResult{TaskInfo: relaycommon.TaskInfo{TaskID: taskID, Status: model.TaskStatusInProgress, Url: "https://example.com/result"}}
	}
	return results, nil
}

func (a *taskPollingFetchAdaptor) Init(info *relaycommon.RelayInfo) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initInfo = info
}
func (a *taskPollingFetchAdaptor) initChannelMeta() *relaycommon.ChannelMeta {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.initInfo == nil {
		return nil
	}
	return a.initInfo.ChannelMeta
}

func (a *taskPollingFetchAdaptor) FetchTask(_ string, _ string, task *model.Task, _ string) (*http.Response, error) {
	taskID := ""
	if task != nil {
		taskID = task.GetUpstreamTaskID()
	}
	if taskID == a.blockTaskID && a.releaseBlock != nil {
		a.blockOnce.Do(func() {
			if a.blockStarted != nil {
				close(a.blockStarted)
			}
		})
		<-a.releaseBlock
	}

	a.mu.Lock()
	a.taskIDs = append(a.taskIDs, taskID)
	a.mu.Unlock()
	if a.fetched != nil {
		select {
		case a.fetched <- taskID:
		default:
		}
	}

	response := taskdto.TaskResponse[model.Task]{
		Code: taskdto.TaskSuccessCode,
		Data: model.Task{
			TaskID:   taskID,
			Status:   model.TaskStatusInProgress,
			Progress: "30%",
		},
	}
	responseBody, err := common.Marshal(response)
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(bytes.NewReader(responseBody)),
	}, nil
}

func (a *taskPollingFetchAdaptor) ParseTaskResult(*model.Task, *http.Response, []byte) (*relaycommon.TaskInfo, error) {
	return &relaycommon.TaskInfo{Status: model.TaskStatusInProgress}, nil
}

func (a *taskPollingFetchAdaptor) AdjustBillingOnComplete(_ *model.Task, _ *relaycommon.TaskInfo) int64 {
	return 0
}

func (a *taskPollingFetchAdaptor) fetchCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.taskIDs)
}

func (a *taskPollingFetchAdaptor) fetchedTaskIDs() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.taskIDs...)
}

func TestRedactVideoResponseBodyPreservesPollingPayloadShape(t *testing.T) {
	rawVideo := strings.Repeat("a", 300)
	body, err := common.Marshal(map[string]any{
		"done": true,
		"name": "operations/provider-task",
		"response": map[string]any{
			"bytesBase64Encoded": "secret-bytes",
			"video":              rawVideo,
			"videos": []any{
				map[string]any{
					"bytesBase64Encoded": "other-secret-bytes",
					"mimeType":           "video/mp4",
					"uri":                "https://media.example/video.mp4",
				},
			},
		},
	})
	require.NoError(t, err)

	var stored map[string]any
	require.NoError(t, common.Unmarshal(redactVideoResponseBody(body), &stored))
	assert.Equal(t, true, stored["done"])
	assert.Equal(t, "operations/provider-task", stored["name"])
	response, ok := stored["response"].(map[string]any)
	require.True(t, ok)
	assert.NotContains(t, response, "bytesBase64Encoded")
	assert.Equal(t, strings.Repeat("a", 256)+"...", response["video"])
	videos, ok := response["videos"].([]any)
	require.True(t, ok)
	require.Len(t, videos, 1)
	video, ok := videos[0].(map[string]any)
	require.True(t, ok)
	assert.NotContains(t, video, "bytesBase64Encoded")
	assert.Equal(t, "video/mp4", video["mimeType"])
	assert.Equal(t, "https://media.example/video.mp4", video["uri"])
}

func TestRedactVideoResponseBodyDropsInteractionInlineVideo(t *testing.T) {
	body := []byte(`{"id":"int_1","status":"completed","steps":[{"type":"model_output","content":[{"type":"video","mime_type":"video/mp4","data":"` + strings.Repeat("a", 1024) + `"},{"type":"text","text":"done"}]}]}`)

	var stored map[string]any
	require.NoError(t, common.Unmarshal(redactVideoResponseBody(body), &stored))
	content := stored["steps"].([]any)[0].(map[string]any)["content"].([]any)
	assert.Equal(t, map[string]any{"type": "video", "mime_type": "video/mp4"}, content[0])
	assert.Equal(t, "done", content[1].(map[string]any)["text"])
}

func TestRedactVideoResponseBodyKeepsUntouchedBytes(t *testing.T) {
	body := []byte(`{"name":"op","response":{"videos":[{"uri":"u","bytesBase64Encoded":"x"}],"durationSeconds":8.0,"bytesBase64Encoded":"y"},"done":true}`)

	assert.Equal(t, `{"name":"op","response":{"videos":[{"uri":"u"}],"durationSeconds":8.0},"done":true}`, string(redactVideoResponseBody(body)))
}

func seedTaskPollingChannel(t *testing.T, id int, disableSleep bool) {
	t.Helper()
	ch := &model.Channel{
		Id:     id,
		Type:   constant.ChannelTypeKling,
		Name:   "polling_channel",
		Key:    "sk-test",
		Status: common.ChannelStatusEnabled,
	}
	if disableSleep {
		ch.SetOtherSettings(dto.ChannelOtherSettings{DisableTaskPollingSleep: true})
	}
	require.NoError(t, model.DB.Create(ch).Error)
}

func seedPollingTask(t *testing.T, channelID int, publicID string, upstreamID string) *model.Task {
	t.Helper()
	task := &model.Task{
		TaskID:    publicID,
		Platform:  constant.TaskPlatform("kling"),
		UserId:    1,
		ChannelId: channelID,
		Action:    constant.TaskActionImageToVideo,
		Status:    model.TaskStatusInProgress,
		Progress:  "30%",
		CreatedAt: time.Now().Unix(),
		UpdatedAt: time.Now().Unix(),
		PrivateData: model.TaskPrivateData{
			UpstreamTaskID: upstreamID,
		},
	}
	require.NoError(t, model.DB.Create(task).Error)
	return task
}

func TestUpdateVideoTasksDefaultSleepWaitsBetweenTasks(t *testing.T) {
	truncate(t)

	const channelID = 101
	seedTaskPollingChannel(t, channelID, false)
	first := seedPollingTask(t, channelID, "task_public_1", "upstream_1")
	second := seedPollingTask(t, channelID, "task_public_2", "upstream_2")

	adaptor := &taskPollingFetchAdaptor{}
	previousFactory := GetTaskAdaptorFunc
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return adaptor }
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory })

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	err := UpdateVideoTasks(ctx, constant.TaskPlatform("kling"), map[int][]string{
		channelID: {
			first.GetUpstreamTaskID(),
			second.GetUpstreamTaskID(),
		},
	}, map[string]*model.Task{
		first.GetUpstreamTaskID():  first,
		second.GetUpstreamTaskID(): second,
	})

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Equal(t, 1, adaptor.fetchCount())
}

func TestPollingPassesExecutingChannelTypeToAdaptor(t *testing.T) {
	truncate(t)
	const channelID = 112
	baseURL := "https://gateway.example"
	gateway := &model.Channel{Id: channelID, Type: constant.ChannelTypeNewAPI, Name: "gateway", Key: "sk-gateway", Status: common.ChannelStatusEnabled, BaseURL: &baseURL}
	gateway.HeaderOverride = common.GetPointer(`{"X-API-Key":"{api_key}"}`)
	gateway.SetOtherSettings(dto.ChannelOtherSettings{DisableTaskPollingSleep: true})
	require.NoError(t, model.DB.Create(gateway).Error)
	task := seedPollingTask(t, channelID, "task_gateway", "upstream_gateway")
	taskChannels := map[int][]string{channelID: {task.GetUpstreamTaskID()}}
	tasks := map[string]*model.Task{task.GetUpstreamTaskID(): task}

	perTask := &taskPollingFetchAdaptor{}
	previousFactory := GetTaskAdaptorFunc
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return perTask }
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory })
	require.NoError(t, UpdateVideoTasks(context.Background(), constant.TaskPlatform("kling"), taskChannels, tasks))
	meta := perTask.initChannelMeta()
	require.NotNil(t, meta, "per-task polling initializes the adaptor with channel metadata")
	assert.Equal(t, constant.ChannelTypeNewAPI, meta.ChannelType, "the adaptor derives the upstream kind from the channel type")
	assert.Equal(t, channelID, meta.ChannelId)
	assert.Equal(t, baseURL, meta.ChannelBaseUrl)
	assert.Equal(t, map[string]any{"X-API-Key": "{api_key}"}, meta.HeadersOverride)

	batch := &batchPollingAdaptor{}
	require.NoError(t, UpdateBatchTasks(context.Background(), batch, taskChannels, tasks))
	meta = batch.initChannelMeta()
	require.NotNil(t, meta, "batch polling initializes the adaptor with channel metadata")
	assert.Equal(t, constant.ChannelTypeNewAPI, meta.ChannelType)
	assert.Equal(t, channelID, meta.ChannelId)
	assert.Equal(t, baseURL, meta.ChannelBaseUrl)
	assert.Equal(t, map[string]any{"X-API-Key": "{api_key}"}, meta.HeadersOverride)
}

func TestDispatchPlatformUpdateUsesFetchMode(t *testing.T) {
	truncate(t)
	const channelID = 109
	seedTaskPollingChannel(t, channelID, true)
	task := seedPollingTask(t, channelID, "task_batch", "upstream_batch")
	taskChannels := map[int][]string{channelID: {task.GetUpstreamTaskID()}}
	tasks := map[string]*model.Task{task.GetUpstreamTaskID(): task}

	batch := &batchPollingAdaptor{}
	previousFactory := GetTaskAdaptorFunc
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return batch }
	DispatchPlatformUpdate(context.Background(), "batch-plugin", taskChannels, tasks)
	assert.Equal(t, 1, batch.batchCalls)
	assert.Equal(t, 0, batch.fetchCount())
	var persisted model.Task
	require.NoError(t, model.DB.First(&persisted, task.ID).Error)
	assert.Equal(t, "https://example.com/result", persisted.GetResultURL())

	perTask := &taskPollingFetchAdaptor{}
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return perTask }
	DispatchPlatformUpdate(context.Background(), "per-task-plugin", taskChannels, tasks)
	assert.Equal(t, 1, perTask.fetchCount())

	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return nil }
	assert.NotPanics(t, func() { DispatchPlatformUpdate(context.Background(), "missing-plugin", taskChannels, tasks) })
	GetTaskAdaptorFunc = previousFactory
}

func TestUpdateBatchTasksSettlesTieredUsageForTerminalStates(t *testing.T) {
	testCases := []struct {
		name        string
		status      model.TaskStatus
		units       float64
		actualQuota int64
	}{
		{name: "success with usage", status: model.TaskStatusSuccess, units: 3, actualQuota: 3_000 * common.MicroPerQuota},
		{name: "failure with usage", status: model.TaskStatusFailure, units: 3, actualQuota: 0},
		{name: "success with zero usage", status: model.TaskStatusSuccess, units: 0, actualQuota: 0},
		{name: "failure with zero usage", status: model.TaskStatusFailure, units: 0, actualQuota: 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			truncate(t)

			const userID, tokenID, channelID = 41, 41, 141
			// micro quota 口径：余额 10_000＄、预扣 5_000＄、令牌剩余 8_000＄；
			// QuotaPerUnit=1_000 下 units=3 结算为 3_000＄。
			const initialQuota, preConsumedQuota int64 = 10_000 * common.MicroPerQuota, 5_000 * common.MicroPerQuota
			const tokenRemain int64 = 8_000 * common.MicroPerQuota
			seedUser(t, userID, initialQuota)
			seedToken(t, tokenID, userID, "sk-batch-tiered", tokenRemain)
			seedTaskPollingChannel(t, channelID, true)

			expression := `tier("actual", u("units"))`
			task := makeTask(userID, channelID, preConsumedQuota, tokenID, BillingSourceWallet, 0)
			task.TaskID = "task_batch_tiered_" + string(testCase.status)
			task.Platform = "batch-plugin"
			task.PrivateData.UpstreamTaskID = "upstream_batch_tiered_" + string(testCase.status)
			task.SetData(map[string]any{"provider_payload": "must-be-preserved"})
			task.PrivateData.BillingContext.TieredSnapshot = &billingexpr.BillingSnapshot{
				ExprString:       expression,
				ExprHash:         billingexpr.ExprHashString(expression),
				GroupRatio:       1,
				QuotaPerUnit:     1_000,
				ExprVersion:      1,
				TaskUsageBilling: true,
			}
			require.NoError(t, model.DB.Create(task).Error)

			upstreamID := task.GetUpstreamTaskID()
			reason := ""
			if testCase.status == model.TaskStatusFailure {
				reason = "upstream failed"
			}
			result := &BatchTaskResult{TaskInfo: relaycommon.TaskInfo{
				TaskID:     upstreamID,
				Status:     string(testCase.status),
				Reason:     reason,
				UsageFacts: map[string]any{"units": testCase.units},
			}}
			adaptor := &batchPollingAdaptor{results: map[string]*BatchTaskResult{upstreamID: result}}
			taskIDs := []string{upstreamID}
			taskMap := map[string]*model.Task{upstreamID: task}

			require.NoError(t, UpdateBatchTasks(context.Background(), adaptor, map[int][]string{channelID: taskIDs}, taskMap))

			var persisted model.Task
			require.NoError(t, model.DB.First(&persisted, task.ID).Error)
			assert.Equal(t, testCase.status, persisted.Status)
			assert.Equal(t, testCase.actualQuota, persisted.Quota)
			var persistedData map[string]any
			require.NoError(t, common.Unmarshal(persisted.Data, &persistedData))
			assert.Equal(t, "must-be-preserved", persistedData["provider_payload"])
			assert.Equal(t, initialQuota+(preConsumedQuota-testCase.actualQuota), getUserQuota(t, userID))
			assert.Equal(t, tokenRemain+(preConsumedQuota-testCase.actualQuota), getTokenRemainQuota(t, tokenID))
			assert.Equal(t, int64(1), countLogs(t))
			if testCase.status == model.TaskStatusFailure {
				log := getLastLog(t)
				require.NotNil(t, log)
				assert.Equal(t, model.LogTypeRefund, log.Type)
			}

			// A duplicate terminal response must not settle the same task twice.
			require.NoError(t, UpdateBatchTasks(context.Background(), adaptor, map[int][]string{channelID: taskIDs}, taskMap))
			assert.Equal(t, initialQuota+(preConsumedQuota-testCase.actualQuota), getUserQuota(t, userID))
			assert.Equal(t, int64(1), countLogs(t))
		})
	}
}

func TestUpdateBatchTasksRefundsFailedTieredTask(t *testing.T) {
	truncate(t)

	const userID, tokenID, channelID = 43, 43, 143
	const initialQuota, preConsumedQuota, tokenRemain int64 = 10_000, 5_000, 8_000
	seedUser(t, userID, initialQuota)
	seedToken(t, tokenID, userID, "sk-batch-tiered-refund", tokenRemain)
	seedTaskPollingChannel(t, channelID, true)

	expression := `tier("actual", u("units"))`
	task := makeTask(userID, channelID, preConsumedQuota, tokenID, BillingSourceWallet, 0)
	task.TaskID = "task_batch_tiered_refund"
	task.Platform = "batch-plugin"
	task.PrivateData.UpstreamTaskID = "upstream_batch_tiered_refund"
	task.PrivateData.BillingContext.TieredSnapshot = &billingexpr.BillingSnapshot{
		ExprString:       expression,
		ExprHash:         billingexpr.ExprHashString(expression),
		GroupRatio:       1,
		QuotaPerUnit:     1_000,
		ExprVersion:      1,
		TaskUsageBilling: true,
		UsageFacts:       map[string]any{"units": float64(5)},
		EstimatedTier:    "actual",
	}
	require.NoError(t, model.DB.Create(task).Error)

	upstreamID := task.GetUpstreamTaskID()
	adaptor := &batchPollingAdaptor{results: map[string]*BatchTaskResult{
		upstreamID: {TaskInfo: relaycommon.TaskInfo{
			TaskID:     upstreamID,
			Status:     model.TaskStatusFailure,
			Reason:     "upstream failed",
			UsageFacts: map[string]any{"units": float64(5)},
		}},
	}}
	require.NoError(t, UpdateBatchTasks(context.Background(), adaptor, map[int][]string{channelID: {upstreamID}}, map[string]*model.Task{upstreamID: task}))

	var persisted model.Task
	require.NoError(t, model.DB.First(&persisted, task.ID).Error)
	assert.EqualValues(t, model.TaskStatusFailure, persisted.Status)
	assert.Zero(t, persisted.Quota)
	assert.Equal(t, initialQuota+preConsumedQuota, getUserQuota(t, userID))
	assert.Equal(t, tokenRemain+preConsumedQuota, getTokenRemainQuota(t, tokenID))

	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
	assert.Equal(t, preConsumedQuota, log.Quota)
	var other map[string]any
	require.NoError(t, common.UnmarshalJsonStr(log.Other, &other))
	assert.Equal(t, "tiered_expr", other["billing_mode"])
	assert.Equal(t, "actual", other["matched_tier"])
	facts, ok := other["usage_facts"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, map[string]any{"units": float64(5)}, facts)
}

func TestUpdateBatchTasksRefundsFailedTaskWithoutUsageSettlement(t *testing.T) {
	truncate(t)

	const userID, tokenID, channelID = 42, 42, 142
	const initialQuota, preConsumedQuota, tokenRemain int64 = 10_000, 4_000, 7_000
	seedUser(t, userID, initialQuota)
	seedToken(t, tokenID, userID, "sk-batch-refund", tokenRemain)
	seedTaskPollingChannel(t, channelID, true)

	task := makeTask(userID, channelID, preConsumedQuota, tokenID, BillingSourceWallet, 0)
	task.TaskID = "task_batch_refund"
	task.Platform = "batch-plugin"
	task.Properties.OriginModelName = "missing-batch-token-price"
	task.PrivateData.UpstreamTaskID = "upstream_batch_refund"
	task.PrivateData.BillingContext.OriginModelName = "missing-batch-token-price"
	require.NoError(t, model.DB.Create(task).Error)

	upstreamID := task.GetUpstreamTaskID()
	adaptor := &batchPollingAdaptor{results: map[string]*BatchTaskResult{
		upstreamID: {TaskInfo: relaycommon.TaskInfo{TaskID: upstreamID, Status: model.TaskStatusFailure, Reason: "upstream failed", TotalTokens: 123}},
	}}
	require.NoError(t, UpdateBatchTasks(context.Background(), adaptor, map[int][]string{channelID: {upstreamID}}, map[string]*model.Task{upstreamID: task}))

	assert.Equal(t, initialQuota+preConsumedQuota, getUserQuota(t, userID))
	assert.Equal(t, tokenRemain+preConsumedQuota, getTokenRemainQuota(t, tokenID))
	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
}

func TestUpdateVideoTasksCanSkipPollingSleepPerChannel(t *testing.T) {
	truncate(t)

	const channelID = 102
	seedTaskPollingChannel(t, channelID, true)
	first := seedPollingTask(t, channelID, "task_public_3", "upstream_3")
	second := seedPollingTask(t, channelID, "task_public_4", "upstream_4")

	adaptor := &taskPollingFetchAdaptor{}
	previousFactory := GetTaskAdaptorFunc
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return adaptor }
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory })

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	err := UpdateVideoTasks(ctx, constant.TaskPlatform("kling"), map[int][]string{
		channelID: {
			first.GetUpstreamTaskID(),
			second.GetUpstreamTaskID(),
		},
	}, map[string]*model.Task{
		first.GetUpstreamTaskID():  first,
		second.GetUpstreamTaskID(): second,
	})

	require.NoError(t, err)
	assert.Equal(t, 2, adaptor.fetchCount())
}

func TestUpdateVideoTasksDefaultSleepDoesNotBlockOtherChannels(t *testing.T) {
	truncate(t)

	const firstChannelID = 201
	const secondChannelID = 202
	seedTaskPollingChannel(t, firstChannelID, false)
	seedTaskPollingChannel(t, secondChannelID, false)
	firstChannelFirst := seedPollingTask(t, firstChannelID, "task_public_5", "upstream_a_1")
	firstChannelSecond := seedPollingTask(t, firstChannelID, "task_public_6", "upstream_a_2")
	secondChannelFirst := seedPollingTask(t, secondChannelID, "task_public_7", "upstream_b_1")
	secondChannelSecond := seedPollingTask(t, secondChannelID, "task_public_8", "upstream_b_2")

	adaptor := &taskPollingFetchAdaptor{}
	previousFactory := GetTaskAdaptorFunc
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return adaptor }
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory })

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	err := UpdateVideoTasks(ctx, constant.TaskPlatform("kling"), map[int][]string{
		firstChannelID: {
			firstChannelFirst.GetUpstreamTaskID(),
			firstChannelSecond.GetUpstreamTaskID(),
		},
		secondChannelID: {
			secondChannelFirst.GetUpstreamTaskID(),
			secondChannelSecond.GetUpstreamTaskID(),
		},
	}, map[string]*model.Task{
		firstChannelFirst.GetUpstreamTaskID():   firstChannelFirst,
		firstChannelSecond.GetUpstreamTaskID():  firstChannelSecond,
		secondChannelFirst.GetUpstreamTaskID():  secondChannelFirst,
		secondChannelSecond.GetUpstreamTaskID(): secondChannelSecond,
	})

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.ElementsMatch(t, []string{"upstream_a_1", "upstream_b_1"}, adaptor.fetchedTaskIDs())
}

func TestUpdateVideoTasksSlowChannelDoesNotBlockOtherChannels(t *testing.T) {
	truncate(t)

	const slowChannelID = 251
	const fastChannelID = 252
	seedTaskPollingChannel(t, slowChannelID, false)
	seedTaskPollingChannel(t, fastChannelID, true)
	slowTask := seedPollingTask(t, slowChannelID, "task_public_slow", "upstream_slow_1")
	fastFirst := seedPollingTask(t, fastChannelID, "task_public_fast_1", "upstream_fast_parallel_1")
	fastSecond := seedPollingTask(t, fastChannelID, "task_public_fast_2", "upstream_fast_parallel_2")

	adaptor := &taskPollingFetchAdaptor{
		fetched:      make(chan string, 4),
		blockTaskID:  slowTask.GetUpstreamTaskID(),
		blockStarted: make(chan struct{}),
		releaseBlock: make(chan struct{}),
	}
	var releaseOnce sync.Once
	releaseBlockedTask := func() {
		releaseOnce.Do(func() {
			close(adaptor.releaseBlock)
		})
	}
	t.Cleanup(releaseBlockedTask)
	previousFactory := GetTaskAdaptorFunc
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return adaptor }
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory })

	errCh := make(chan error, 1)
	gopool.Go(func() {
		errCh <- UpdateVideoTasks(context.Background(), constant.TaskPlatform("kling"), map[int][]string{
			slowChannelID: {
				slowTask.GetUpstreamTaskID(),
			},
			fastChannelID: {
				fastFirst.GetUpstreamTaskID(),
				fastSecond.GetUpstreamTaskID(),
			},
		}, map[string]*model.Task{
			slowTask.GetUpstreamTaskID():   slowTask,
			fastFirst.GetUpstreamTaskID():  fastFirst,
			fastSecond.GetUpstreamTaskID(): fastSecond,
		})
	})

	select {
	case <-adaptor.blockStarted:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("slow channel did not start blocking")
	}

	require.Eventually(t, func() bool {
		fetchedTaskIDs := adaptor.fetchedTaskIDs()
		return len(fetchedTaskIDs) == 2 &&
			fetchedTaskIDs[0] == fastFirst.GetUpstreamTaskID() &&
			fetchedTaskIDs[1] == fastSecond.GetUpstreamTaskID()
	}, 500*time.Millisecond, 10*time.Millisecond)

	releaseBlockedTask()
	require.NoError(t, <-errCh)
	assert.ElementsMatch(t, []string{
		slowTask.GetUpstreamTaskID(),
		fastFirst.GetUpstreamTaskID(),
		fastSecond.GetUpstreamTaskID(),
	}, adaptor.fetchedTaskIDs())
}

func TestUpdateVideoTasksMixedChannelSleepSettings(t *testing.T) {
	truncate(t)

	const sleepyChannelID = 301
	const fastChannelID = 302
	seedTaskPollingChannel(t, sleepyChannelID, false)
	seedTaskPollingChannel(t, fastChannelID, true)
	sleepyFirst := seedPollingTask(t, sleepyChannelID, "task_public_9", "upstream_sleepy_1")
	sleepySecond := seedPollingTask(t, sleepyChannelID, "task_public_10", "upstream_sleepy_2")
	fastFirst := seedPollingTask(t, fastChannelID, "task_public_11", "upstream_fast_1")
	fastSecond := seedPollingTask(t, fastChannelID, "task_public_12", "upstream_fast_2")

	adaptor := &taskPollingFetchAdaptor{}
	previousFactory := GetTaskAdaptorFunc
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return adaptor }
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory })

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	err := UpdateVideoTasks(ctx, constant.TaskPlatform("kling"), map[int][]string{
		sleepyChannelID: {
			sleepyFirst.GetUpstreamTaskID(),
			sleepySecond.GetUpstreamTaskID(),
		},
		fastChannelID: {
			fastFirst.GetUpstreamTaskID(),
			fastSecond.GetUpstreamTaskID(),
		},
	}, map[string]*model.Task{
		sleepyFirst.GetUpstreamTaskID():  sleepyFirst,
		sleepySecond.GetUpstreamTaskID(): sleepySecond,
		fastFirst.GetUpstreamTaskID():    fastFirst,
		fastSecond.GetUpstreamTaskID():   fastSecond,
	})

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.ElementsMatch(t, []string{"upstream_sleepy_1", "upstream_fast_1", "upstream_fast_2"}, adaptor.fetchedTaskIDs())
}

// fixedSettleAdaptor 只用于验证 ApplyUpstreamTaskResult 的结算行为：
// AdjustBillingOnComplete 返回预设实际额度；Apply 不应触发任何上游请求，
// FetchTask/ParseTaskResult 被调用即 panic 暴露误用。
type fixedSettleAdaptor struct{ quota int64 }

func (a *fixedSettleAdaptor) Init(_ *relaycommon.RelayInfo) {}

func (a *fixedSettleAdaptor) FetchTask(string, string, *model.Task, string) (*http.Response, error) {
	panic("ApplyUpstreamTaskResult must not call FetchTask")
}

func (a *fixedSettleAdaptor) ParseTaskResult(*model.Task, *http.Response, []byte) (*relaycommon.TaskInfo, error) {
	panic("ApplyUpstreamTaskResult must not call ParseTaskResult")
}

func (a *fixedSettleAdaptor) AdjustBillingOnComplete(*model.Task, *relaycommon.TaskInfo) int64 {
	return a.quota
}

// TestApplyUpstreamTaskResultSettlesMissedTerminalTask 锁定漏结算补偿路径：
// 历史版本中实时查询把任务标成 Success 但不结算，后台轮询又不再捕获终态任务，
// 导致结算永不执行。修复后对已终态任务再次应用上游终态结果时，必须补执行
// 差额结算（带 token 的退费日志）并补 FinishTime；重复应用不得二次扣费。
func TestApplyUpstreamTaskResultSettlesMissedTerminalTask(t *testing.T) {
	truncate(t)

	const (
		userID            = 9101
		tokenID           = 9102
		channelID         = 9103
		initQuota   int64 = 10000
		preConsumed int64 = 3000
		actualQuota int64 = 1000
		totalTokens       = 40594
	)
	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-ark-settle", initQuota)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	// 场景：任务已被旧版实时查询标成终态，但结算缺失（FinishTime 未落）
	task.Status = model.TaskStatusSuccess
	task.Progress = "100%"
	require.NoError(t, model.DB.Create(task).Error)

	adaptor := &fixedSettleAdaptor{quota: actualQuota}
	// 上游报告的真实终态时刻（补结算场景下与本地检测时刻差异巨大），应被采用
	upstreamFinish := time.Now().Add(-2 * time.Minute).Unix()
	taskResult := &relaycommon.TaskInfo{
		Status:           model.TaskStatusSuccess,
		Progress:         "100%",
		TotalTokens:      totalTokens,
		CompletionTokens: totalTokens,
		Url:              "https://upstream/video.mp4",
		FinishTime:       upstreamFinish,
	}
	body := []byte(`{"id":"upstream_1","status":"succeeded"}`)

	require.NoError(t, ApplyUpstreamTaskResult(context.Background(), adaptor, task, taskResult, body))

	// 差额退费：退款额 = 预扣 - 实际，且退费日志带真实 token 用量
	assert.Equal(t, initQuota+(preConsumed-actualQuota), getUserQuota(t, userID))
	var refund model.Log
	require.NoError(t, model.DB.Where("type = ?", model.LogTypeRefund).First(&refund).Error)
	assert.Equal(t, preConsumed-actualQuota, refund.Quota)
	assert.Equal(t, totalTokens, refund.CompletionTokens)

	// 任务落库：quota 更新为实际额度，FinishTime 采用上游真实终态时刻（任务日志耗时准确）
	var reloaded model.Task
	require.NoError(t, model.DB.First(&reloaded, task.ID).Error)
	assert.Equal(t, actualQuota, reloaded.Quota)
	assert.Equal(t, upstreamFinish, reloaded.FinishTime)

	// 重复应用同一终态结果（客户端再次查询）：delta=0，不得产生第二笔日志或资金变动
	logsBefore := countLogs(t)
	require.NoError(t, ApplyUpstreamTaskResult(context.Background(), adaptor, task, taskResult, body))
	assert.Equal(t, logsBefore, countLogs(t))
	assert.Equal(t, initQuota+(preConsumed-actualQuota), getUserQuota(t, userID))
}

// TestApplyUpstreamTaskResultRefundsFailedTaskOnce 锁定失败退款"恰好一次"：
// 客户端每次查询任务详情都会实时拉取上游并重新应用结果，而失败任务已不再被后台
// 轮询捞起。历史版本对已终态任务每次查询都全额退一遍预扣额度（企业池/钱包余额
// 越退越多），修复后退款额度先被原子认领（quota 置零），重复查询不得再次退款。
func TestApplyUpstreamTaskResultRefundsFailedTaskOnce(t *testing.T) {
	truncate(t)

	const (
		userID            = 9201
		tokenID           = 9202
		channelID         = 9203
		initQuota   int64 = 20000
		preConsumed int64 = 8750
		tokenRemain int64 = 9000
	)
	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-ark-refund", tokenRemain)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	require.NoError(t, model.DB.Create(task).Error)
	// 预扣费已扣走钱包与令牌额度
	require.NoError(t, model.DecreaseUserQuota(userID, preConsumed, false))
	require.NoError(t, model.DecreaseTokenQuota(tokenID, "sk-ark-refund", preConsumed))

	adaptor := &fixedSettleAdaptor{quota: 0}
	failedResult := &relaycommon.TaskInfo{Status: model.TaskStatusFailure, Reason: "upstream rejected"}
	body := []byte(`{"id":"upstream_1","status":"failed"}`)

	// 客户端连续查询 3 次，每次都像实时查询路径一样从库里重新加载任务
	for range 3 {
		var fresh model.Task
		require.NoError(t, model.DB.First(&fresh, task.ID).Error)
		require.NoError(t, ApplyUpstreamTaskResult(context.Background(), adaptor, &fresh, failedResult, body))
	}

	assert.Equal(t, initQuota, getUserQuota(t, userID), "只退一次款")
	assert.Equal(t, tokenRemain, getTokenRemainQuota(t, tokenID), "令牌额度只退一次")
	var refundLogs int64
	require.NoError(t, model.DB.Model(&model.Log{}).Where("type = ?", model.LogTypeRefund).Count(&refundLogs).Error)
	assert.Equal(t, int64(1), refundLogs)

	var reloaded model.Task
	require.NoError(t, model.DB.First(&reloaded, task.ID).Error)
	assert.EqualValues(t, model.TaskStatusFailure, reloaded.Status)
	assert.Equal(t, "upstream rejected", reloaded.FailReason)
	assert.Equal(t, int64(0), reloaded.Quota, "预扣额度已被退款认领置零")
}

func TestUpdateSunoTasksStalePollsRefundExactlyOnce(t *testing.T) {
	truncate(t)

	const userID, tokenID, channelID = 401, 401, 401
	const initialUserQuota, initialTokenQuota, taskQuota int64 = 10_000, 6_000, 2_500
	const publicTaskID, upstreamTaskID = "suno_public_refund_once", "suno_upstream_refund_once"

	seedUser(t, userID, initialUserQuota)
	seedToken(t, tokenID, userID, "sk-suno-refund-once", initialTokenQuota)
	baseURL := "https://suno.invalid"
	require.NoError(t, model.DB.Create(&model.Channel{
		Id:      channelID,
		Type:    constant.ChannelTypeSunoAPI,
		Name:    "suno_refund_once",
		Key:     "sk-suno-channel",
		Status:  common.ChannelStatusEnabled,
		BaseURL: &baseURL,
	}).Error)

	task := makeTask(userID, channelID, taskQuota, tokenID, BillingSourceWallet, 0)
	task.TaskID = publicTaskID
	task.Platform = constant.TaskPlatformSuno
	task.Status = model.TaskStatusInProgress
	task.Progress = "50%"
	task.SubmitTime = time.Now().Unix()
	task.PrivateData.UpstreamTaskID = upstreamTaskID
	require.NoError(t, model.DB.Create(task).Error)

	var firstPollTask model.Task
	var staleSecondPollTask model.Task
	require.NoError(t, model.DB.First(&firstPollTask, task.ID).Error)
	require.NoError(t, model.DB.First(&staleSecondPollTask, task.ID).Error)

	adaptor := &batchPollingAdaptor{results: map[string]*BatchTaskResult{
		upstreamTaskID: {TaskInfo: relaycommon.TaskInfo{
			TaskID: upstreamTaskID,
			Status: model.TaskStatusFailure,
			Reason: "upstream failed",
		}},
	}}
	previousFactory := GetTaskAdaptorFunc
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return adaptor }
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory })

	require.NoError(t, updateBatchTasks(context.Background(), adaptor, channelID, []string{upstreamTaskID}, map[string]*model.Task{
		upstreamTaskID: &firstPollTask,
	}))
	require.NoError(t, updateBatchTasks(context.Background(), adaptor, channelID, []string{upstreamTaskID}, map[string]*model.Task{
		upstreamTaskID: &staleSecondPollTask,
	}))

	var reloaded model.Task
	require.NoError(t, model.DB.First(&reloaded, task.ID).Error)
	assert.EqualValues(t, model.TaskStatusFailure, reloaded.Status)
	assert.Zero(t, reloaded.Quota)
	assert.Equal(t, initialUserQuota+taskQuota, getUserQuota(t, userID))
	assert.Equal(t, initialTokenQuota+taskQuota, getTokenRemainQuota(t, tokenID))
	assert.Equal(t, int64(1), countLogs(t))
}

// TestApplyUpstreamTaskResultIgnoresFailureAfterSettledSuccess 锁定补录幂等：
// 已成功结算的任务再次补录时，若上游记录已过期/查询报错被解析为 FAILURE，
// 不得改判状态或全额退款（错误退款数据）；状态、额度与日志均保持结算后不变。
func TestApplyUpstreamTaskResultIgnoresFailureAfterSettledSuccess(t *testing.T) {
	truncate(t)

	const (
		userID          = 9301
		tokenID         = 9302
		channelID       = 9303
		initQuota int64 = 20000
		quota     int64 = 5000 // 预扣==实际，结算 delta=0，不产生结算日志
	)
	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-ark-idem", initQuota)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, quota, tokenID, BillingSourceWallet, 0)
	task.Status = model.TaskStatusSuccess
	task.Progress = "100%"
	require.NoError(t, model.DB.Create(task).Error)

	adaptor := &fixedSettleAdaptor{quota: quota}
	successResult := &relaycommon.TaskInfo{
		Status:           model.TaskStatusSuccess,
		Progress:         "100%",
		TotalTokens:      100,
		CompletionTokens: 100,
		Url:              "https://upstream/video.mp4",
	}
	body := []byte(`{"id":"upstream_1","status":"succeeded"}`)
	require.NoError(t, ApplyUpstreamTaskResult(context.Background(), adaptor, task, successResult, body))
	quotaAfterSettle := getUserQuota(t, userID)

	// 再次补录：上游记录过期，查询报错被解析为 FAILURE
	var fresh model.Task
	require.NoError(t, model.DB.First(&fresh, task.ID).Error)
	failedResult := &relaycommon.TaskInfo{Status: model.TaskStatusFailure, Reason: "task not found"}
	require.NoError(t, ApplyUpstreamTaskResult(context.Background(), adaptor, &fresh, failedResult, []byte(`{"error":"not found"}`)))

	var reloaded model.Task
	require.NoError(t, model.DB.First(&reloaded, task.ID).Error)
	assert.EqualValues(t, model.TaskStatusSuccess, reloaded.Status, "已结算成功不得被改判失败")
	assert.Equal(t, quota, reloaded.Quota, "额度保持结算后不变")
	assert.Equal(t, quotaAfterSettle, getUserQuota(t, userID), "不得错误退款")
	var refundLogs int64
	require.NoError(t, model.DB.Model(&model.Log{}).Where("type = ?", model.LogTypeRefund).Count(&refundLogs).Error)
	assert.Equal(t, int64(0), refundLogs, "不得产生退款日志")
}

// TestSettleBackfillsPreConsumeLogUsageOnZeroDelta 锁定差额为 0（预扣准确）时
// 结算不写差额行，但必须把上游真实 tokens/耗时回填到提交预扣消费日志行；
// 否则 tokens 完全丢失、日志页原行永远 0+0，对账时看不到真实消耗。
func TestSettleBackfillsPreConsumeLogUsageOnZeroDelta(t *testing.T) {
	truncate(t)

	const (
		userID          = 9401
		tokenID         = 9402
		channelID       = 9403
		initQuota int64 = 20000
		quota     int64 = 5000 // 预扣==实际 → delta=0，不写差额日志
	)
	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-ark-backfill", initQuota)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, quota, tokenID, BillingSourceWallet, 0)
	task.Status = model.TaskStatusInProgress
	require.NoError(t, model.DB.Create(task).Error)

	// 提交预扣消费日志（tokens=0），other 带 task_id 供结算回填定位
	preLog := &model.Log{
		UserId:    userID,
		CreatedAt: task.SubmitTime,
		Type:      model.LogTypeConsume,
		ModelName: "video-model",
		Quota:     quota,
		TokenId:   tokenID,
		Other:     `{"is_task":true,"task_id":"` + task.TaskID + `"}`,
	}
	require.NoError(t, model.DB.Create(preLog).Error)

	adaptor := &fixedSettleAdaptor{quota: quota}
	result := &relaycommon.TaskInfo{
		Status:           model.TaskStatusSuccess,
		Progress:         "100%",
		TotalTokens:      100,
		CompletionTokens: 100,
		FinishTime:       task.SubmitTime + 60,
		Url:              "https://upstream/video.mp4",
	}
	require.NoError(t, ApplyUpstreamTaskResult(context.Background(), adaptor, task, result, []byte(`{"status":"succeeded"}`)))

	// delta=0：不新增差额/退款行，仅保留原预扣行
	var logCount int64
	require.NoError(t, model.DB.Model(&model.Log{}).Where("type IN ?", []int{model.LogTypeConsume, model.LogTypeRefund}).Count(&logCount).Error)
	assert.Equal(t, int64(1), logCount, "delta=0 不应新增差额行")

	// 原预扣行 tokens/耗时被回填
	var backfilled model.Log
	require.NoError(t, model.DB.First(&backfilled, preLog.Id).Error)
	assert.Equal(t, 0, backfilled.PromptTokens)
	assert.Equal(t, 100, backfilled.CompletionTokens, "差额为 0 时 tokens 仍须回填到预扣行")
	assert.Equal(t, 60, backfilled.UseTime, "耗时按上游终态-提交时刻回填")
	assert.Equal(t, quota, backfilled.Quota, "回填不得改动资金字段")
}

// TestSplitTaskUsageTokens 锁定结算日志 token 拆分语义：方舟视频 completion=total
// 全记 completion；有独立 completion 时 prompt=total-completion；异常输入归零。
func TestSplitTaskUsageTokens(t *testing.T) {
	cases := []struct {
		name           string
		result         *relaycommon.TaskInfo
		wantPrompt     int
		wantCompletion int
	}{
		{name: "nil", result: nil, wantPrompt: 0, wantCompletion: 0},
		{name: "零用量", result: &relaycommon.TaskInfo{}, wantPrompt: 0, wantCompletion: 0},
		{
			name:           "方舟视频 completion 等于 total",
			result:         &relaycommon.TaskInfo{TotalTokens: 196425, CompletionTokens: 196425},
			wantPrompt:     0,
			wantCompletion: 196425,
		},
		{
			name:           "仅 total 时全部记 completion",
			result:         &relaycommon.TaskInfo{TotalTokens: 1000},
			wantPrompt:     0,
			wantCompletion: 1000,
		},
		{
			name:           "prompt 与 completion 拆分",
			result:         &relaycommon.TaskInfo{TotalTokens: 1000, CompletionTokens: 400},
			wantPrompt:     600,
			wantCompletion: 400,
		},
		{
			name:           "completion 超过 total 按仅 total 处理",
			result:         &relaycommon.TaskInfo{TotalTokens: 100, CompletionTokens: 200},
			wantPrompt:     0,
			wantCompletion: 100,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prompt, completion := splitTaskUsageTokens(tc.result)
			assert.Equal(t, tc.wantPrompt, prompt)
			assert.Equal(t, tc.wantCompletion, completion)
		})
	}
}

func TestRunTaskPollingOnceDoesNotRefundHistoricalFailedTask(t *testing.T) {
	truncate(t)

	const userID = 402
	const initialQuota, taskQuota int64 = 10_000, 1_200
	seedUser(t, userID, initialQuota)

	task := makeTask(userID, 0, taskQuota, 0, BillingSourceWallet, 0)
	task.TaskID = "historical_failed_already_refunded"
	task.Status = model.TaskStatusFailure
	task.Progress = "100%"
	task.SubmitTime = time.Now().Add(-90 * 24 * time.Hour).Unix()
	task.UpdatedAt = time.Now().Add(-time.Minute).Unix()
	require.NoError(t, model.DB.Create(task).Error)

	previousFactory := GetTaskAdaptorFunc
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor {
		return &taskPollingFetchAdaptor{}
	}
	t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory })

	summary := RunTaskPollingOnce(context.Background(), nil)

	assert.Zero(t, summary.UnfinishedTasks)
	assert.Equal(t, initialQuota, getUserQuota(t, userID))
	assert.Equal(t, taskQuota, getTaskQuota(t, task.ID))
	assert.Equal(t, int64(0), countLogs(t))
}

func TestRunTaskPollingOnceContinuesAtFullProgress(t *testing.T) {
	previousLimit := constant.TaskQueryLimit
	constant.TaskQueryLimit = 100
	t.Cleanup(func() { constant.TaskQueryLimit = previousLimit })
	for _, action := range []string{constant.TaskActionTextToVideo, constant.TaskActionImageToVideo} {
		for _, progress := range []string{"99%", "100%"} {
			for _, terminal := range []string{model.TaskStatusSuccess, model.TaskStatusFailure} {
				t.Run(action+"/"+progress+"/"+terminal, func(t *testing.T) {
					truncate(t)
					const channelID, userID = 405, 405
					const initialQuota, taskQuota int64 = 10_000, 1_200
					seedUser(t, userID, initialQuota)
					seedTaskPollingChannel(t, channelID, true)
					task := seedPollingTask(t, channelID, "task_progress", "upstream_progress")
					task.Action = action
					task.UserId = userID
					task.Quota = taskQuota
					task.SubmitTime = time.Now().Unix()
					require.NoError(t, model.DB.Save(task).Error)
					adaptor := &scriptedPollingAdaptor{parse: &relaycommon.TaskInfo{
						TaskID: task.GetUpstreamTaskID(), Status: model.TaskStatusInProgress, Progress: progress,
					}}
					previousFactory := GetTaskAdaptorFunc
					GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return adaptor }
					t.Cleanup(func() { GetTaskAdaptorFunc = previousFactory })

					assert.Equal(t, 1, RunTaskPollingOnce(context.Background(), nil).UnfinishedTasks)
					var persisted model.Task
					require.NoError(t, model.DB.First(&persisted, task.ID).Error)
					assert.EqualValues(t, model.TaskStatusInProgress, persisted.Status)
					assert.Equal(t, progress, persisted.Progress)
					assert.Zero(t, persisted.FinishTime)
					assert.Equal(t, initialQuota, getUserQuota(t, userID))
					assert.Zero(t, countLogs(t))
					require.True(t, model.HasUnfinishedSyncTasks(), "the scheduler must run again even at 100%")

					adaptor.parse = &relaycommon.TaskInfo{TaskID: task.GetUpstreamTaskID(), Status: terminal, Progress: "100%"}
					if terminal == model.TaskStatusFailure {
						adaptor.parse.Reason = "upstream finalization failed"
					}
					assert.Equal(t, 1, RunTaskPollingOnce(context.Background(), nil).UnfinishedTasks)
					require.NoError(t, model.DB.First(&persisted, task.ID).Error)
					assert.EqualValues(t, terminal, persisted.Status)
					assert.NotZero(t, persisted.FinishTime)
					if terminal == model.TaskStatusFailure {
						assert.Zero(t, persisted.Quota)
						assert.Equal(t, initialQuota+taskQuota, getUserQuota(t, userID))
						assert.EqualValues(t, 1, countLogs(t))
					} else {
						assert.Equal(t, taskQuota, persisted.Quota)
						assert.Equal(t, initialQuota, getUserQuota(t, userID))
						assert.Zero(t, countLogs(t))
					}
					quota, logs := getUserQuota(t, userID), countLogs(t)
					assert.False(t, model.HasUnfinishedSyncTasks())
					assert.Zero(t, RunTaskPollingOnce(context.Background(), nil).UnfinishedTasks)
					assert.Equal(t, quota, getUserQuota(t, userID))
					assert.Equal(t, logs, countLogs(t), "terminal tasks must not be settled or refunded again")
				})
			}
		}
	}
}

// 超时回源的遗留任务边界：TaskRefundLegacyCutoff 之前的旧系统任务不回源、不退款，
// 直接挂起待人工核对；之后的任务先回源解析，上游确认失败才退款（恰好一次）。
func TestSweepTimedOutTasksHonorsRefundRolloutBoundary(t *testing.T) {
	truncate(t)
	setSweepTestConfig(t, 1, 30, 168)

	const (
		userID                = 403
		channelID             = 4031
		initialQuota    int64 = 10_000
		legacyTaskQuota int64 = 1_800
		modernTaskQuota int64 = 1_200
	)
	seedUser(t, userID, initialQuota)
	seedChannel(t, channelID)

	legacyTask := makeTask(userID, 0, legacyTaskQuota, 0, BillingSourceWallet, 0)
	legacyTask.TaskID = "legacy_timeout_without_refund"
	legacyTask.Progress = "50%"
	legacyTask.SubmitTime = model.TaskRefundLegacyCutoff - 1
	require.NoError(t, model.DB.Create(legacyTask).Error)

	modernTask := makeTask(userID, channelID, modernTaskQuota, 0, BillingSourceWallet, 0)
	modernTask.TaskID = "modern_timeout_with_refund"
	modernTask.Progress = "50%"
	modernTask.SubmitTime = model.TaskRefundLegacyCutoff
	modernTask.PrivateData.UpstreamTaskID = "upstream_modern_timeout"
	require.NoError(t, model.DB.Create(modernTask).Error)

	injectResolveAdaptor(t, &scriptedResolveAdaptor{status: model.TaskStatusFailure})

	sweepTimedOutTasks(context.Background())

	var reloadedLegacy model.Task
	var reloadedModern model.Task
	require.NoError(t, model.DB.First(&reloadedLegacy, legacyTask.ID).Error)
	require.NoError(t, model.DB.First(&reloadedModern, modernTask.ID).Error)
	// 旧系统遗留任务：挂起待核对，保留预扣、不退款
	assert.EqualValues(t, model.TaskStatusTimeoutUnresolved, reloadedLegacy.Status)
	assert.Equal(t, legacyTaskQuota, reloadedLegacy.Quota)
	assert.Contains(t, reloadedLegacy.FailReason, "旧系统")
	// 现代任务：回源解析出上游失败 → 退款恰好一次
	assert.EqualValues(t, model.TaskStatusFailure, reloadedModern.Status)
	assert.Zero(t, reloadedModern.Quota)
	assert.Equal(t, initialQuota+modernTaskQuota, getUserQuota(t, userID))
	assert.Equal(t, int64(1), countLogs(t))
}

// TASK_TIMEOUT_MINUTES defaults to 72 hours, the longest a vendor keeps a
// task running (Ark can be configured to 72h, Vidu off-peak runs 48h).
// 超过期限且 progress=100% 的任务仍会被清扫；清扫先回源而非盲判失败，
// 上游仍在途时保留预扣、退避重试，不退款也不重复结算。
func TestSweepTimedOutTasksAtTheDefaultDeadline(t *testing.T) {
	truncate(t)
	setSweepTestConfig(t, 4320, 30, 168)

	const userID, channelID = 404, 4041
	const initialQuota, taskQuota int64 = 10_000, 1_500
	seedUser(t, userID, initialQuota)
	seedChannel(t, channelID)
	running := makeTask(userID, channelID, taskQuota, 0, BillingSourceWallet, 0)
	running.TaskID = "running_for_60_hours"
	running.Progress = "50%"
	running.SubmitTime = time.Now().Add(-60 * time.Hour).Unix()
	running.PrivateData.UpstreamTaskID = "upstream_running_60h"
	require.NoError(t, model.DB.Create(running).Error)
	stuck := makeTask(userID, channelID, taskQuota, 0, BillingSourceWallet, 0)
	stuck.TaskID = "running_for_73_hours"
	stuck.Progress = "100%"
	stuck.SubmitTime = time.Now().Add(-73 * time.Hour).Unix()
	stuck.PrivateData.UpstreamTaskID = "upstream_stuck_73h"
	require.NoError(t, model.DB.Create(stuck).Error)

	injectResolveAdaptor(t, &scriptedResolveAdaptor{status: model.TaskStatusInProgress})

	sweepTimedOutTasks(context.Background())

	var reloadedRunning, reloadedStuck model.Task
	require.NoError(t, model.DB.First(&reloadedRunning, running.ID).Error)
	require.NoError(t, model.DB.First(&reloadedStuck, stuck.ID).Error)
	assert.EqualValues(t, model.TaskStatusInProgress, reloadedRunning.Status)
	assert.Equal(t, taskQuota, reloadedRunning.Quota)
	assert.Zero(t, reloadedRunning.ResolveAttempts, "60h is inside the 72h deadline")
	assert.EqualValues(t, model.TaskStatusInProgress, reloadedStuck.Status, "回源未解析不得盲判失败")
	assert.Equal(t, taskQuota, reloadedStuck.Quota, "保留预扣估值")
	assert.Equal(t, 1, reloadedStuck.ResolveAttempts)
	assert.Greater(t, reloadedStuck.NextResolveAt, time.Now().Unix())
	assert.Equal(t, initialQuota, getUserQuota(t, userID))
	assert.Zero(t, countLogs(t))
	sweepTimedOutTasks(context.Background())
	assert.Equal(t, initialQuota, getUserQuota(t, userID))
	assert.Zero(t, countLogs(t), "timeout resolve must not refund or settle twice")
}

type scriptedPollingAdaptor struct {
	statusCode int
	body       []byte
	fetchErr   error
	parse      *relaycommon.TaskInfo
	parseErr   error
}

func (a *scriptedPollingAdaptor) Init(*relaycommon.RelayInfo) {}
func (a *scriptedPollingAdaptor) FetchTask(string, string, *model.Task, string) (*http.Response, error) {
	if a.fetchErr != nil {
		return nil, a.fetchErr
	}
	code := a.statusCode
	if code == 0 {
		code = http.StatusOK
	}
	body := a.body
	if body == nil {
		body = []byte(`{}`)
	}
	return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(body))}, nil
}
func (a *scriptedPollingAdaptor) ParseTaskResult(*model.Task, *http.Response, []byte) (*relaycommon.TaskInfo, error) {
	if a.parseErr != nil {
		return nil, a.parseErr
	}
	if a.parse != nil {
		return a.parse, nil
	}
	return &relaycommon.TaskInfo{Status: model.TaskStatusInProgress}, nil
}
func (a *scriptedPollingAdaptor) AdjustBillingOnComplete(*model.Task, *relaycommon.TaskInfo) int64 {
	return 0
}

type scriptedBatchPollingAdaptor struct {
	scriptedPollingAdaptor
	results map[string]*BatchTaskResult
}

func (a *scriptedBatchPollingAdaptor) FetchMode() string { return "batch" }
func (a *scriptedBatchPollingAdaptor) FetchBatchTasks(string, string, []*model.Task, string) (*http.Response, error) {
	return a.FetchTask("", "", nil, "")
}
func (a *scriptedBatchPollingAdaptor) ParseBatchResult([]*model.Task, *http.Response, []byte) (map[string]*BatchTaskResult, error) {
	if a.parseErr != nil {
		return nil, a.parseErr
	}
	return a.results, nil
}

func TestUpdateVideoSingleTaskPollClassification(t *testing.T) {
	testCases := []struct {
		name          string
		statusCode    int
		fetchErr      error
		parse         *relaycommon.TaskInfo
		parseErr      error
		priorFailures int
		priorState    string
		maxFailures   int
		wantStatus    model.TaskStatus
		wantFailures  int
		wantRefund    bool
		wantReason    string
		wantState     string
		wantUnchanged bool
		// wantErr 非空表示 yunb 定制下轮询直接返回错误且不改动任务（不进入状态应用与退款）。
		wantErr string
	}{
		{
			// yunb 定制：上游 404/410 无法判定任务真实成败，不判 FAILED 也不退款，
			// 而是视为未识别结果，交由超时回源退避重试，最终挂起 TIMEOUT_UNRESOLVED。
			// main 旧行为（直接 FAILURE+退款）在 yunb 会造成误退；批量轮询仍沿用 main 分类。
			name:          "404 keeps the task pending for timeout re-sourcing",
			statusCode:    http.StatusNotFound,
			wantStatus:    model.TaskStatusInProgress,
			wantErr:       "upstream task record not found (HTTP 404)",
			wantUnchanged: true,
		},
		{
			name:          "401 increments without changing status",
			statusCode:    http.StatusUnauthorized,
			wantStatus:    model.TaskStatusInProgress,
			wantFailures:  1,
			wantUnchanged: true,
		},
		{
			name:          "429 reaches threshold and refunds",
			statusCode:    http.StatusTooManyRequests,
			priorFailures: 2,
			maxFailures:   3,
			wantStatus:    model.TaskStatusFailure,
			wantFailures:  3,
			wantRefund:    true,
			wantReason:    "Failed to query the upstream task status",
		},
		{
			name:          "UNKNOWN increments",
			statusCode:    http.StatusOK,
			parse:         &relaycommon.TaskInfo{Status: model.TaskStatusUnknown, Reason: "weird"},
			wantStatus:    model.TaskStatusInProgress,
			wantFailures:  1,
			wantUnchanged: true,
		},
		{
			name:          "valid 2xx resets the failure counter",
			statusCode:    http.StatusOK,
			parse:         &relaycommon.TaskInfo{Status: model.TaskStatusInProgress},
			priorFailures: 5,
			wantStatus:    model.TaskStatusInProgress,
			wantFailures:  0,
		},
		{
			name:       "omit state preserves previous plugin state",
			statusCode: http.StatusOK,
			parse:      &relaycommon.TaskInfo{Status: model.TaskStatusInProgress},
			priorState: `{"req_key":"keep"}`,
			wantStatus: model.TaskStatusInProgress,
			wantState:  `{"req_key":"keep"}`,
		},
		{
			name:       "returned state replaces plugin state",
			statusCode: http.StatusOK,
			parse: &relaycommon.TaskInfo{
				Status:      model.TaskStatusInProgress,
				PluginState: []byte(`{"req_key":"new"}`),
			},
			priorState: `{"req_key":"old"}`,
			wantStatus: model.TaskStatusInProgress,
			wantState:  `{"req_key":"new"}`,
		},
		{
			name:          "other 4xx non-terminal is unrecognized",
			statusCode:    http.StatusBadRequest,
			parse:         &relaycommon.TaskInfo{Status: model.TaskStatusInProgress},
			wantStatus:    model.TaskStatusInProgress,
			wantFailures:  1,
			wantUnchanged: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			truncate(t)
			const userID, tokenID, channelID = 510, 510, 510
			// micro quota 口径：余额 10_000＄、预扣 4_000＄、令牌剩余 7_000＄。
			const initialQuota, preConsumed, tokenRemain int64 = 10_000 * common.MicroPerQuota, 4_000 * common.MicroPerQuota, 7_000 * common.MicroPerQuota
			seedUser(t, userID, initialQuota)
			seedToken(t, tokenID, userID, "sk-poll-class", tokenRemain)
			ch := &model.Channel{Id: channelID, Type: constant.ChannelTypeKling, Name: "poll", Key: "sk-test", Status: common.ChannelStatusEnabled}

			if testCase.maxFailures > 0 {
				previous := constant.TaskPollMaxFailures
				constant.TaskPollMaxFailures = testCase.maxFailures
				t.Cleanup(func() { constant.TaskPollMaxFailures = previous })
			}

			task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
			task.TaskID = "task_poll_class"
			task.PrivateData.UpstreamTaskID = "upstream_poll_class"
			task.PrivateData.PollFailures = testCase.priorFailures
			if testCase.priorState != "" {
				task.PrivateData.PluginState = []byte(testCase.priorState)
			}
			require.NoError(t, model.DB.Create(task).Error)

			adaptor := &scriptedPollingAdaptor{statusCode: testCase.statusCode, fetchErr: testCase.fetchErr, parse: testCase.parse, parseErr: testCase.parseErr}
			pollErr := updateVideoSingleTask(context.Background(), adaptor, ch, task.GetUpstreamTaskID(), map[string]*model.Task{
				task.GetUpstreamTaskID(): task,
			})
			if testCase.wantErr != "" {
				require.Error(t, pollErr)
				assert.Contains(t, pollErr.Error(), testCase.wantErr)
			} else {
				require.NoError(t, pollErr)
			}

			var persisted model.Task
			require.NoError(t, model.DB.First(&persisted, task.ID).Error)
			assert.EqualValues(t, testCase.wantStatus, persisted.Status)
			assert.Equal(t, testCase.wantFailures, persisted.PrivateData.PollFailures)
			if testCase.wantUnchanged {
				assert.Empty(t, persisted.FailReason)
			}
			if testCase.wantReason != "" {
				assert.Equal(t, testCase.wantReason, persisted.FailReason)
			}
			if testCase.wantState != "" {
				assert.JSONEq(t, testCase.wantState, string(persisted.PrivateData.PluginState))
			}
			if testCase.wantRefund {
				assert.Equal(t, initialQuota+preConsumed, getUserQuota(t, userID))
				assert.Equal(t, tokenRemain+preConsumed, getTokenRemainQuota(t, tokenID))
				assert.Zero(t, persisted.Quota)
				log := getLastLog(t)
				require.NotNil(t, log)
				assert.Equal(t, model.LogTypeRefund, log.Type)
			} else {
				assert.Equal(t, initialQuota, getUserQuota(t, userID))
				assert.Equal(t, tokenRemain, getTokenRemainQuota(t, tokenID))
			}
		})
	}
}

// scriptedResolveAdaptor 为超时回源测试提供可编排的上游响应：
// FetchTask 返回指定 HTTP 状态码与 New API 格式的任务状态；AdjustBillingOnComplete 返回预设实际额度。
type scriptedResolveAdaptor struct {
	status   model.TaskStatus
	quota    int64
	httpCode int
}

func (a *scriptedResolveAdaptor) Init(_ *relaycommon.RelayInfo) {}

func (a *scriptedResolveAdaptor) FetchTask(string, string, *model.Task, string) (*http.Response, error) {
	code := a.httpCode
	if code == 0 {
		code = http.StatusOK
	}
	resp := taskdto.TaskResponse[model.Task]{
		Code: taskdto.TaskSuccessCode,
		Data: model.Task{TaskID: "up", Status: a.status},
	}
	body, _ := common.Marshal(resp)
	return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(body))}, nil
}

func (a *scriptedResolveAdaptor) ParseTaskResult(*model.Task, *http.Response, []byte) (*relaycommon.TaskInfo, error) {
	return &relaycommon.TaskInfo{Status: string(a.status)}, nil
}

func (a *scriptedResolveAdaptor) AdjustBillingOnComplete(*model.Task, *relaycommon.TaskInfo) int64 {
	return a.quota
}

func setSweepTestConfig(t *testing.T, timeoutMin, intervalMin, capHours int) {
	t.Helper()
	oldT, oldI, oldC := constant.TaskTimeoutMinutes, constant.TaskTimeoutResolveIntervalMinutes, constant.TaskTimeoutUnresolvedAfterHours
	constant.TaskTimeoutMinutes = timeoutMin
	constant.TaskTimeoutResolveIntervalMinutes = intervalMin
	constant.TaskTimeoutUnresolvedAfterHours = capHours
	t.Cleanup(func() {
		constant.TaskTimeoutMinutes, constant.TaskTimeoutResolveIntervalMinutes, constant.TaskTimeoutUnresolvedAfterHours = oldT, oldI, oldC
	})
}

func injectResolveAdaptor(t *testing.T, a TaskPollingAdaptor) {
	t.Helper()
	prev := GetTaskAdaptorFunc
	GetTaskAdaptorFunc = func(constant.TaskPlatform) TaskPollingAdaptor { return a }
	t.Cleanup(func() { GetTaskAdaptorFunc = prev })
}

func countRefundLogs(t *testing.T) int64 {
	t.Helper()
	var n int64
	require.NoError(t, model.DB.Model(&model.Log{}).Where("type = ?", model.LogTypeRefund).Count(&n).Error)
	return n
}

// TestSweepTimedOutTasksResolvesUpstreamSuccessInsteadOfRefund 锁定超时"先回源"：
// 上游实际已成功时，超时清扫必须结算为 SUCCESS（按实际额度差额结算），
// 而不是旧逻辑那样盲判 FAILURE+全额退款（少收费）。
func TestSweepTimedOutTasksResolvesUpstreamSuccessInsteadOfRefund(t *testing.T) {
	truncate(t)
	setSweepTestConfig(t, 1, 30, 168)

	const (
		userID            = 9401
		tokenID           = 9402
		channelID         = 9403
		initQuota   int64 = 20000
		preConsumed int64 = 3000
		actualQuota int64 = 1000
	)
	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-sweep-ok", initQuota)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	task.Status = model.TaskStatusInProgress
	task.Progress = "30%"
	task.SubmitTime = time.Now().Unix() - 120
	require.NoError(t, model.DB.Create(task).Error)
	require.NoError(t, model.DecreaseUserQuota(userID, preConsumed, false))

	injectResolveAdaptor(t, &scriptedResolveAdaptor{status: model.TaskStatusSuccess, quota: actualQuota})

	sweepTimedOutTasks(context.Background())

	var reloaded model.Task
	require.NoError(t, model.DB.First(&reloaded, task.ID).Error)
	assert.EqualValues(t, model.TaskStatusSuccess, reloaded.Status, "上游成功应结算为 SUCCESS而非超时失败")
	assert.Equal(t, actualQuota, reloaded.Quota)
	// 差额退款=preConsumed-actual，用户净扣 actual（而非旧逻辑的全退）
	assert.Equal(t, initQuota-actualQuota, getUserQuota(t, userID))
}

// TestSweepTimedOutTasks404KeepsUnresolvedNoRefund 锁定决策 B：上游 404/过期
// 无法判定成败时，不得误判 FAILURE+退款，而是保持未完成并退避重试。
func TestSweepTimedOutTasks404KeepsUnresolvedNoRefund(t *testing.T) {
	truncate(t)
	setSweepTestConfig(t, 1, 30, 168)

	const (
		userID            = 9411
		tokenID           = 9412
		channelID         = 9413
		initQuota   int64 = 20000
		preConsumed int64 = 3000
	)
	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-sweep-404", initQuota)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	task.Status = model.TaskStatusInProgress
	task.Progress = "30%"
	task.SubmitTime = time.Now().Unix() - 120
	require.NoError(t, model.DB.Create(task).Error)
	require.NoError(t, model.DecreaseUserQuota(userID, preConsumed, false))

	injectResolveAdaptor(t, &scriptedResolveAdaptor{status: model.TaskStatusInProgress, httpCode: http.StatusNotFound})

	sweepTimedOutTasks(context.Background())

	var reloaded model.Task
	require.NoError(t, model.DB.First(&reloaded, task.ID).Error)
	assert.EqualValues(t, model.TaskStatusInProgress, reloaded.Status, "404 不得误判失败")
	assert.NotEqualValues(t, model.TaskStatusTimeoutUnresolved, reloaded.Status, "未超硬上限不应挂起")
	assert.Equal(t, 1, reloaded.ResolveAttempts)
	assert.Greater(t, reloaded.NextResolveAt, time.Now().Unix())
	assert.Equal(t, initQuota-preConsumed, getUserQuota(t, userID), "不得退款")
	assert.Equal(t, int64(0), countRefundLogs(t))
}

// TestSweepTimedOutTasksCapsToUnresolvedNoRefund 锁定阶段3：账龄超硬上限且始终
// 解析不了→挂起标记 TIMEOUT_UNRESOLVED（保留预扣、不退款、停止自动轮询）。
func TestSweepTimedOutTasksCapsToUnresolvedNoRefund(t *testing.T) {
	truncate(t)
	setSweepTestConfig(t, 1, 30, 1) // 硬上限 1 小时

	const (
		userID            = 9421
		tokenID           = 9422
		channelID         = 9423
		initQuota   int64 = 20000
		preConsumed int64 = 3000
	)
	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-sweep-cap", initQuota)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	task.Status = model.TaskStatusInProgress
	task.Progress = "30%"
	task.SubmitTime = time.Now().Unix() - 7200 // 2h > 1h 上限
	require.NoError(t, model.DB.Create(task).Error)
	require.NoError(t, model.DecreaseUserQuota(userID, preConsumed, false))

	injectResolveAdaptor(t, &scriptedResolveAdaptor{status: model.TaskStatusInProgress})

	sweepTimedOutTasks(context.Background())

	var reloaded model.Task
	require.NoError(t, model.DB.First(&reloaded, task.ID).Error)
	assert.EqualValues(t, model.TaskStatusTimeoutUnresolved, reloaded.Status)
	assert.Equal(t, preConsumed, reloaded.Quota, "保留预扣估值")
	assert.Contains(t, reloaded.FailReason, "未解析")
	assert.Equal(t, initQuota-preConsumed, getUserQuota(t, userID), "不得退款")
	assert.Equal(t, int64(0), countRefundLogs(t))
	// 挂起后不再被自动轮询捞起
	assert.False(t, model.HasUnfinishedSyncTasks())
	assert.Empty(t, model.GetAllUnFinishSyncTasks(10))
}

// TestSweepTimedOutTasksFlagsWhenChannelDeleted 锁定 D2：渠道被删除时无法回源，
// 直接挂起标记（保留预扣、不退款），而不是旧逻辑的"标 FAILURE 且不退款"。
func TestSweepTimedOutTasksFlagsWhenChannelDeleted(t *testing.T) {
	truncate(t)
	setSweepTestConfig(t, 1, 30, 168)

	const (
		userID            = 9431
		tokenID           = 9432
		channelID         = 9433
		initQuota   int64 = 20000
		preConsumed int64 = 3000
	)
	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-sweep-nochannel", initQuota)
	// 故意不 seedChannel：模拟渠道已被删除

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	task.Status = model.TaskStatusInProgress
	task.Progress = "30%"
	task.SubmitTime = time.Now().Unix() - 120
	require.NoError(t, model.DB.Create(task).Error)
	require.NoError(t, model.DecreaseUserQuota(userID, preConsumed, false))

	injectResolveAdaptor(t, &scriptedResolveAdaptor{status: model.TaskStatusSuccess, quota: preConsumed})

	sweepTimedOutTasks(context.Background())

	var reloaded model.Task
	require.NoError(t, model.DB.First(&reloaded, task.ID).Error)
	assert.EqualValues(t, model.TaskStatusTimeoutUnresolved, reloaded.Status)
	assert.Contains(t, reloaded.FailReason, "渠道")
	assert.Equal(t, preConsumed, reloaded.Quota)
	assert.Equal(t, initQuota-preConsumed, getUserQuota(t, userID), "不得退款")
}

// TestDeleteChannelBlockedWhileTaskInFlight 锁定 D3 护栏：渠道仍有在途任务时
// 拒绝硬删除（删除会丢失回源凭证）；任务进入终态后允许删除。
func TestDeleteChannelBlockedWhileTaskInFlight(t *testing.T) {
	truncate(t)

	const channelID = 9501
	seedChannel(t, channelID)
	task := makeTask(1, channelID, 100, 0, BillingSourceWallet, 0)
	task.Status = model.TaskStatusInProgress
	task.Progress = "30%"
	require.NoError(t, model.DB.Create(task).Error)

	ch := model.Channel{Id: channelID}
	err := ch.Delete()
	require.Error(t, err, "有在途任务时禁止删除渠道")
	assert.Contains(t, err.Error(), "在途")

	// 任务进入终态后，护栏不再拦截（在途计数归零）
	require.NoError(t, model.DB.Model(&model.Task{}).Where("id = ?", task.ID).Updates(map[string]any{
		"status": model.TaskStatusSuccess, "progress": "100%",
	}).Error)
	cnt, cerr := model.CountInFlightTasksByChannelIDs([]int{channelID})
	require.NoError(t, cerr)
	assert.Equal(t, int64(0), cnt, "任务终态后应允许删除")
}

func TestUpdateBatchTasksPollClassification(t *testing.T) {
	testCases := []struct {
		name         string
		statusCode   int
		resultStatus model.TaskStatus
		wantStatus   model.TaskStatus
		wantFailures int
		wantRefund   bool
		wantReason   string
	}{
		{
			name:       "404 fails the batch and refunds",
			statusCode: http.StatusNotFound,
			wantStatus: model.TaskStatusFailure,
			wantRefund: true,
			wantReason: "Upstream task not found",
		},
		{
			name:         "401 increments every task",
			statusCode:   http.StatusUnauthorized,
			wantStatus:   model.TaskStatusInProgress,
			wantFailures: 1,
		},
		{
			name:         "UNKNOWN increments",
			statusCode:   http.StatusOK,
			resultStatus: model.TaskStatusUnknown,
			wantStatus:   model.TaskStatusInProgress,
			wantFailures: 1,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			truncate(t)
			const userID, tokenID, channelID = 610, 610, 610
			// micro quota 口径：余额 10_000＄、预扣 4_000＄、令牌剩余 7_000＄。
			const initialQuota, preConsumed, tokenRemain int64 = 10_000 * common.MicroPerQuota, 4_000 * common.MicroPerQuota, 7_000 * common.MicroPerQuota
			seedUser(t, userID, initialQuota)
			seedToken(t, tokenID, userID, "sk-batch-class", tokenRemain)
			seedTaskPollingChannel(t, channelID, true)

			task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
			task.TaskID = "task_batch_class"
			task.PrivateData.UpstreamTaskID = "upstream_batch_class"
			require.NoError(t, model.DB.Create(task).Error)
			upstreamID := task.GetUpstreamTaskID()

			adaptor := &scriptedBatchPollingAdaptor{
				scriptedPollingAdaptor: scriptedPollingAdaptor{statusCode: testCase.statusCode},
			}
			if testCase.resultStatus != "" {
				adaptor.results = map[string]*BatchTaskResult{
					upstreamID: {TaskInfo: relaycommon.TaskInfo{TaskID: upstreamID, Status: string(testCase.resultStatus), Reason: "weird"}},
				}
			}

			require.NoError(t, UpdateBatchTasks(context.Background(), adaptor, map[int][]string{channelID: {upstreamID}}, map[string]*model.Task{upstreamID: task}))

			var persisted model.Task
			require.NoError(t, model.DB.First(&persisted, task.ID).Error)
			assert.EqualValues(t, testCase.wantStatus, persisted.Status)
			assert.Equal(t, testCase.wantFailures, persisted.PrivateData.PollFailures)
			if testCase.wantReason != "" {
				assert.Equal(t, testCase.wantReason, persisted.FailReason)
			}
			if testCase.wantRefund {
				assert.Equal(t, initialQuota+preConsumed, getUserQuota(t, userID))
				assert.Zero(t, persisted.Quota)
			} else {
				assert.Equal(t, initialQuota, getUserQuota(t, userID))
			}
		})
	}
}

// A task reports once, when it reaches its final state: not per poll, not
// when another poller lost the race, never when no instance may report it.
func TestTaskReportsOnceAtTheFinalState(t *testing.T) {
	truncate(t)
	const userID, tokenID, channelID = 520, 520, 520
	seedUser(t, userID, 10_000)
	seedToken(t, tokenID, userID, "sk-poll-report", 7_000)
	ch := &model.Channel{Id: channelID, Type: constant.ChannelTypeKling, Name: "poll", Key: "sk-test", Status: common.ChannelStatusEnabled}

	var reported []string
	previous := ReportTaskFunc
	ReportTaskFunc = func(task *model.Task) { reported = append(reported, task.TaskID+":"+string(task.Status)) }
	t.Cleanup(func() { ReportTaskFunc = previous })

	newTask := func(id string, plugins bool) *model.Task {
		task := makeTask(userID, channelID, 1_000, tokenID, BillingSourceWallet, 0)
		task.TaskID = id
		task.PrivateData.UpstreamTaskID = "upstream_" + id
		if plugins {
			task.PrivateData.RequestPlugins = &model.TaskRequestPlugins{Instances: []string{"audit"}}
		}
		require.NoError(t, model.DB.Create(task).Error)
		return task
	}
	reload := func(task *model.Task) *model.Task {
		var stored model.Task
		require.NoError(t, model.DB.First(&stored, task.ID).Error)
		return &stored
	}
	poll := func(task *model.Task, status model.TaskStatus) {
		adaptor := &scriptedPollingAdaptor{parse: &relaycommon.TaskInfo{Status: string(status), Url: "https://cdn.example.com/v.mp4"}}
		require.NoError(t, updateVideoSingleTask(context.Background(), adaptor, ch, task.GetUpstreamTaskID(), map[string]*model.Task{
			task.GetUpstreamTaskID(): task,
		}))
	}

	task := newTask("report_once", true)
	stale := reload(task)
	poll(task, model.TaskStatusInProgress)
	poll(reload(task), model.TaskStatusInProgress)
	assert.Empty(t, reported)

	poll(reload(task), model.TaskStatusSuccess)
	assert.Equal(t, []string{"report_once:SUCCESS"}, reported)
	// Another poller that read the row before it finished loses the update.
	poll(stale, model.TaskStatusSuccess)
	assert.Len(t, reported, 1)

	plain := newTask("no_plugins", false)
	poll(plain, model.TaskStatusSuccess)
	assert.Len(t, reported, 1)

	failed := newTask("fails", true)
	poll(failed, model.TaskStatusFailure)
	assert.Equal(t, "fails:FAILURE", reported[1])

	previousTimeout := constant.TaskTimeoutMinutes
	constant.TaskTimeoutMinutes = 1
	t.Cleanup(func() { constant.TaskTimeoutMinutes = previousTimeout })
	timedOut := newTask("times_out", true)
	require.NoError(t, model.DB.Model(&model.Task{}).Where("id = ?", timedOut.ID).Update("submit_time", time.Now().Add(-time.Hour).Unix()).Error)
	sweepTimedOutTasks(context.Background())
	sweepTimedOutTasks(context.Background())
	// yunb 定制：超时不再“盲判 FAILURE + 退款”。渠道无法回源（本例未落库）时按 D2
	// 直接挂起 TIMEOUT_UNRESOLVED：保留预扣、停止自动轮询、等人工“重新查询”。
	// 挂起不是业务终态，因此不上报插件（main 旧行为在这里会报 FAILURE）。
	assert.Equal(t, []string{"report_once:SUCCESS", "fails:FAILURE"}, reported)
	var pending model.Task
	require.NoError(t, model.DB.First(&pending, timedOut.ID).Error)
	assert.EqualValues(t, model.TaskStatusTimeoutUnresolved, pending.Status)
	assert.Equal(t, int64(1_000), pending.Quota)
}
