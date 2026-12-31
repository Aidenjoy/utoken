package controller

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSandAIChannelEdit(t *testing.T) {
	official := "https://api.sandai.cn/compatible/ark"
	old := &model.Channel{Type: constant.ChannelTypeArkNative, BaseURL: &official, Key: "existing-key"}
	edit := model.Channel{Type: constant.ChannelTypeSandAI}
	require.NoError(t, prepareSandAIChannel(&edit, old))
	assert.Equal(t, official+"/api/v3", edit.GetBaseURL())
	assert.Equal(t, "magi-2-5", edit.Models)
	assert.Empty(t, edit.Key, "don't expose a stored key")
	old.BaseURL = common.GetPointer("https://other.example.org")
	assert.Error(t, prepareSandAIChannel(&edit, old))
	edit.Key = "replacement-key"
	require.NoError(t, prepareSandAIChannel(&edit, old))
	edit.Models = "magi-2-5,doubao-seedream-4-0-250828"
	assert.Error(t, prepareSandAIChannel(&edit, old))
	edit.Models = "magi-2-5"
	edit.BaseURL = common.GetPointer("https://api.sandai.cn.example.org/compatible/ark")
	assert.Error(t, prepareSandAIChannel(&edit, old))
}

func TestSandAIProbeAndVideoSubmission(t *testing.T) {
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(k, v string) error {
		saved[k] = v
		return nil
	}))
	t.Cleanup(func() { require.NoError(t, config.GlobalConfig.LoadFromDB(saved)) })
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode":    `{"magi-2-5":"happywan"}`,
		"billing_setting.happywan_config": `{"magi-2-5":"{\"1080p\":{\"input\":0.5,\"output\":0.3}}"}`,
		"group_ratio_setting.group_ratio": `{"default":1}`,
	}))
	channel := &model.Channel{Id: 58, Type: constant.ChannelTypeSandAI, Key: "fixture-key",
		ModelMapping: common.GetPointer(`{"magi-2-5":"magi-2-5"}`)}
	require.NoError(t, prepareSandAIChannel(channel, nil))
	client := service.GetHttpClient()
	if client == nil {
		service.InitHttpClient()
		client = service.GetHttpClient()
	}
	old := client.Transport
	t.Cleanup(func() { client.Transport = old })
	probeStatus, probes, posts := http.StatusOK, 0, 0
	client.Transport = arkAssetRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "Bearer fixture-key", req.Header.Get("Authorization"))
		code := http.StatusOK
		var body string
		switch req.Method + " " + req.URL.String() {
		case "GET https://api.sandai.cn/v1/balance":
			probes++
			code = probeStatus
			body = `{"availableBalance":"0.00","currency":"CNY"}`
		case "GET https://api.sandai.cn/compatible/ark/api/v3/contents/generations/tasks/987654321":
			body = `{"id":"987654321","model":"magi-2-5","status":"succeeded","content":{"video_url":"https://media.example.org/result.mp4"},"usage":{"details":{"input_video_duration":2.5,"output_video_duration":5}}}`
		case "POST https://api.sandai.cn/compatible/ark/api/v3/contents/generations/tasks":
			posts++
			b, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			assert.Equal(t, "magi-2-5", gjson.GetBytes(b, "model").String())
			assert.Equal(t, "1080p", gjson.GetBytes(b, "resolution").String())
			assert.Equal(t, "rain", gjson.GetBytes(b, "content.0.text").String())
			assert.False(t, gjson.GetBytes(b, "group").Exists())
			assert.False(t, gjson.GetBytes(b, "channel_id").Exists())
			body = `{"id":"987654321"}`
		default:
			t.Fatalf("unexpected request %s %s", req.Method, req.URL)
		}
		return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	probe := testChannel(context.Background(), channel, 1, "", "", false)
	require.NoError(t, probe.localErr)
	probeStatus = http.StatusUnauthorized
	probe = testChannel(context.Background(), channel, 1, "magi-2-5", "", false)
	require.ErrorContains(t, probe.localErr, "401")
	assert.Equal(t, 2, probes)
	assert.Zero(t, posts)

	for _, path := range []string{"/pg/video/generations", "/api/v3/contents/generations/tasks"} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"magi-2-5","content":[{"type":"text","text":"rain"}],"duration":5,"resolution":"1080p","ratio":"16:9","group":"default","channel_id":58}`))
		c.Request.Header.Set("Content-Type", "application/json")
		require.Nil(t, middleware.SetupContextForSelectedChannel(c, channel, "magi-2-5"))
		// Skip wallet mutation, while running the actual precharge calculation and upstream request.
		info := &relaycommon.RelayInfo{OriginModelName: "magi-2-5", UserGroup: "default", UsingGroup: "default",
			TaskRelayInfo: &relaycommon.TaskRelayInfo{}, Billing: &service.BillingSession{}}
		result, taskErr := relay.RelayTaskSubmit(c, info)
		require.Nil(t, taskErr)
		require.NotNil(t, result)
		assert.Equal(t, constant.TaskPlatform("64"), result.Platform)
		assert.Equal(t, 750000, result.Quota)
		assert.False(t, info.PriceData.UsePrice)
		assert.JSONEq(t, `{"id":"987654321"}`, w.Body.String())
		assert.False(t, shouldRetryTaskRelay(c, 58, &dto.TaskError{StatusCode: 500}, 1))
	}
	assert.Equal(t, 2, posts)
	// Both API formats can refresh the same task. A subsequent Playground fetch
	// must see the result without charging the reference seconds a second time.
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Task{}, &model.Log{}, &model.LogBody{}, &model.LogBodyArchive{}, &model.ChannelDiscountRecord{}))
	require.NoError(t, db.Create(channel).Error)
	require.NoError(t, db.Create(&model.User{Id: 78, Username: "sandai-fixture", Group: "default", Quota: 3000000}).Error)
	task := &model.Task{
		UserId: 78, ChannelId: 58, TaskID: "987654321", Platform: "64", Status: model.TaskStatusSubmitted,
		Group: "default", Quota: 750000, Properties: model.Properties{OriginModelName: "magi-2-5"},
		PrivateData: model.TaskPrivateData{BillingSource: service.BillingSourceWallet, BillingContext: &model.TaskBillingContext{
			OriginModelName: "magi-2-5", GroupRatio: 1, OtherRatios: map[string]float64{"seconds": 5},
		}},
	}
	require.NoError(t, db.Create(task).Error)
	for _, tc := range []struct{ path, urlField string }{
		{"/api/v3/contents/generations/tasks/", "content.video_url"},
		{"/v1/video/generations/", "content.video_url"},
		{"/pg/video/generations/", "data.result_url"},
		{"/v1/videos/", "metadata.url"},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("id", 78)
		c.Params = gin.Params{{Key: "task_id", Value: task.TaskID}}
		c.Request = httptest.NewRequest(http.MethodGet, tc.path+task.TaskID, nil)
		require.Nil(t, relay.RelayTaskFetch(c, relayconstant.RelayModeVideoFetchByID))
		assert.Equal(t, "https://media.example.org/result.mp4", gjson.Get(w.Body.String(), tc.urlField).String(), tc.path)
	}
	stored, exists, err := model.GetByTaskId(78, task.TaskID)
	require.NoError(t, err)
	require.True(t, exists)
	assert.Equal(t, 1375000, stored.Quota)
	assert.Equal(t, 2.5, stored.PrivateData.VideoInputSeconds)
	assert.Equal(t, 5.0, stored.PrivateData.VideoOutputSeconds)
	var user model.User
	require.NoError(t, db.First(&user, 78).Error)
	assert.Equal(t, 3000000-625000, user.Quota, "2.5 reference seconds charged once across all fetches")
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{"billing_setting.happywan_config": "{}"}))
	probe = testChannel(context.Background(), channel, 1, "", "", false)
	require.NotNil(t, probe.newAPIError)
	assert.Equal(t, types.ErrorCodeModelPriceError, probe.newAPIError.GetErrorCode())
	assert.Equal(t, 2, probes)
}
