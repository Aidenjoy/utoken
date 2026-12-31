package sandai

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const magiBase = "https://api.sandai.cn/compatible/ark"

func submitContext(body string) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v3/contents/generations/tasks", strings.NewReader(body))
	return c
}

func TestSandAIArkBaseURL(t *testing.T) {
	for _, base := range []string{"", magiBase, magiBase + "/api/v3/", "https://api.sandai.cn:443/compatible/ark/"} {
		a := &TaskAdaptor{}
		a.Init(&relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: base}})
		got, err := a.BuildRequestURL(nil)
		require.NoError(t, err)
		assert.Equal(t, magiBase+"/api/v3/contents/generations/tasks", got)
	}
	for _, base := range []string{"https://api.sandai.cn.example.org/compatible/ark", "https://user@api.sandai.cn/compatible/ark", "http://api.sandai.cn/compatible/ark", magiBase + "?a=b", magiBase + "/v1"} {
		_, ok := SandAIArkBaseURL(base)
		assert.False(t, ok, base)
		resp, err := (&TaskAdaptor{}).FetchTask(base, "", map[string]any{"task_id": "task-1"}, "")
		require.Error(t, err)
		assert.Nil(t, resp)
	}
}

func magiFixture(t *testing.T) (*TaskAdaptor, *relaycommon.RelayInfo) {
	t.Helper()
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode":    `{"magi-2-5":"happywan"}`,
		"billing_setting.happywan_config": `{"magi-2-5":"{\"1080p\":{\"input\":0.5,\"output\":0.3},\"720p\":{\"input\":1,\"output\":1}}"}`,
		"group_ratio_setting.group_ratio": `{"default":1}`,
	}))
	info := &relaycommon.RelayInfo{
		ChannelMeta:     &relaycommon.ChannelMeta{ChannelBaseUrl: magiBase, ChannelType: constant.ChannelTypeSandAI},
		OriginModelName: constant.Magi25Model,
		UserGroup:       "default",
		UsingGroup:      "default",
		TaskRelayInfo:   &relaycommon.TaskRelayInfo{},
	}
	a := &TaskAdaptor{}
	a.Init(info)
	return a, info
}

func TestMagiSubmit(t *testing.T) {
	for _, tc := range []struct {
		name, body        string
		seconds, estimate int
		ratio             string
	}{
		{"native", `{"model":"magi-2-5","duration":8,"content":[{"type":"video_url","video_url":{"url":"asset://11"},"role":"reference_video"}]}`, 8, 8, "adaptive"},
		{"unified", `{"model":"magi-2-5","prompt":"test","metadata":{"ratio":"16:9","resolution":"1080P","video_urls":["asset://11"],"duration":-1,"draft":false,"camera_fixed":false}}`, -1, 5, "16:9"},
		{"seconds override", `{"model":"magi-2-5","prompt":"test","seconds":"10","metadata":{"duration":5,"video_urls":["asset://11"]}}`, 10, 10, "adaptive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, info := magiFixture(t)
			c := submitContext(tc.body)
			require.Nil(t, a.ValidateRequestAndSetAction(c, info))
			price, err := helper.ModelPriceHelperPerCall(c, info)
			require.NoError(t, err)
			assert.False(t, price.UsePrice, "按次计费将跳过输入/输出结算")
			assert.Equal(t, 0.3, price.ModelPrice, "必须按 1080p 定价，不能使用更贵的 720p 档")
			for key, ratio := range a.EstimateBilling(c, info) {
				price.AddOtherRatio(key, ratio)
			}
			assert.Equal(t, 150000*float64(tc.estimate), price.ApplyOtherRatiosToFloat(float64(price.Quota)))
			assert.True(t, info.HasVideoInput)
			r, err := a.BuildRequestBody(c, info)
			require.NoError(t, err)
			body, err := io.ReadAll(r)
			require.NoError(t, err)
			assert.Equal(t, tc.ratio, gjson.GetBytes(body, "ratio").String())
			assert.Equal(t, "1080p", gjson.GetBytes(body, "resolution").String())
			assert.Equal(t, int64(tc.seconds), gjson.GetBytes(body, "duration").Int())
			assert.Equal(t, "asset://11", gjson.GetBytes(body, "content.0.video_url.url").String())
			assert.False(t, gjson.GetBytes(body, "camera_fixed").Exists())
			assert.False(t, gjson.GetBytes(body, "draft").Exists())
		})
	}
}

func TestMagiSubmitResponsePreservesTaskID(t *testing.T) {
	a, info := magiFixture(t)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v3/contents/generations/tasks", nil)
	const submitted = `{"id":"987654321"}`
	upstream := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(submitted))}
	id, data, err := a.DoResponse(c, upstream, info)
	require.Nil(t, err)
	assert.Equal(t, "987654321", id)
	assert.Equal(t, id, info.PublicTaskID)
	assert.JSONEq(t, submitted, string(data))
	assert.JSONEq(t, submitted, rec.Body.String())
}

func TestMagiRejectsUnsupportedPricingInputs(t *testing.T) {
	a, info := magiFixture(t)
	for _, body := range []string{
		`{"model":"magi-2-5","duration":5,"resolution":"720p","content":[{"type":"text","text":"test"}]}`,
		`{"model":"magi-2-5","duration":3,"content":[{"type":"text","text":"test"}]}`,
		`{"model":"other","duration":5,"prompt":"test"}`,
		`{"model":"magi-2-5","prompt":"text","seconds":"9999","metadata":{"duration":5}}`,
		`{"model":"magi-2-5","prompt":"text","metadata":{"duration":31}}`,
	} {
		c := submitContext(body)
		err := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, err, body)
		assert.Equal(t, http.StatusBadRequest, err.StatusCode)
	}
}

func TestMagiHappyWanSettlement(t *testing.T) {
	a, _ := magiFixture(t)
	task := &model.Task{Group: "default", PrivateData: model.TaskPrivateData{BillingContext: &model.TaskBillingContext{
		OriginModelName: constant.Magi25Model,
		OtherRatios:     map[string]float64{"seconds": 5, "user_discount": 0.5},
	}}}
	for _, tc := range []struct {
		name, body string
		want       int
	}{
		// (5.5 × 0.5 + 5 × 0.3) × 0.5 × 500000. The precharge seconds multiplier must not apply twice.
		{"fractional input", `{"status":"succeeded","model":"magi-2-5","duration":4,"usage":{"details":{"input_video_duration":5.5,"output_video_duration":5}}}`, 1_062_500},
		{"no input billed", `{"model":"magi-2-5","status":"succeeded","usage":{"details":{"input_video_count":1,"output_video_duration":5}}}`, 375_000},
		{"duration fallback", `{"model":"magi-2-5","status":"succeeded","duration":5}`, 375_000},
		{"no usage or duration", `{"model":"magi-2-5","status":"succeeded","usage":{"total_tokens":100}}`, 0},
		{"invalid output", `{"model":"magi-2-5","status":"succeeded","usage":{"details":{"input_video_duration":3,"output_video_duration":9999999}}}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := a.ParseTaskResult([]byte(tc.body))
			require.NoError(t, err)
			assert.Equal(t, tc.want, a.AdjustBillingOnComplete(task, result))
			assert.Zero(t, result.TotalTokens)
		})
	}
	for _, body := range []string{`{"model":"magi-2-5","status":"expired"}`, `{"model":"magi-2-5","status":"cancelled"}`} {
		result, err := a.ParseTaskResult([]byte(body))
		require.NoError(t, err)
		assert.Equal(t, model.TaskStatusFailure, result.Status)
	}
}

func TestMagiRequiresHappyWan1080pPrice(t *testing.T) {
	a, info := magiFixture(t)
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.happywan_config": `{"magi-2-5":"{}"}`,
	}))
	err := a.ValidateRequestAndSetAction(submitContext(`{"model":"magi-2-5","prompt":"text","duration":5}`), info)
	require.NotNil(t, err)
	assert.Equal(t, http.StatusBadRequest, err.StatusCode)
	assert.Equal(t, "model_price_error", err.Code)
}
