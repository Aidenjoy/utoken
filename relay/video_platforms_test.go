package relay

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRestoredVideoPlatformsSubmitAndPoll(t *testing.T) {
	service.InitHttpClient()
	cases := []struct {
		platform   int
		model      string
		baseSuffix string
		submitPath string
		pollPath   string
		submitBody string
		pollBody   string
	}{
		{59, "doubao-seedance-2-0-260128", "/api/v3", "/api/v3/contents/generations/tasks", "/api/v3/contents/generations/tasks/mock-task", `{"id":"mock-task"}`, `{"status":"succeeded","content":{"video_url":"https://mock.invalid/video.mp4"}}`},
		{61, "doubao-seedance-2-0-260128", "", "/db-ms/seedance/api/v3/contents/generations/tasks", "/db-ms/seedance/api/v3/contents/generations/tasks/mock-task", `{"data":{"task_id":"mock-task"}}`, `{"status":"succeeded","content":{"video_url":"https://mock.invalid/video.mp4"}}`},
		{62, "wan3.0", "/api/v1", "/api/v1/services/aigc/video-generation/video-synthesis", "/api/v1/tasks/mock-task", `{"output":{"task_id":"mock-task","task_status":"PENDING"}}`, `{"output":{"task_status":"SUCCEEDED","video_url":"https://mock.invalid/video.mp4"}}`},
	}
	for _, item := range cases {
		t.Run(strconv.Itoa(item.platform), func(t *testing.T) {
			key := "mock-token"
			if item.platform == 61 {
				key = "mock-ak|mock-sk"
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if item.platform == 61 {
					assert.True(t, strings.HasPrefix(r.Header.Get("Authorization"), "bce-auth-v1/mock-ak/"))
				} else {
					assert.Equal(t, "Bearer mock-token", r.Header.Get("Authorization"))
				}
				switch r.Method {
				case http.MethodPost:
					assert.Equal(t, item.submitPath, r.URL.Path)
					raw, err := io.ReadAll(r.Body)
					assert.NoError(t, err)
					assert.Contains(t, string(raw), "make a short video")
					if item.platform == 62 {
						assert.Equal(t, "enable", r.Header.Get("X-DashScope-Async"))
						assert.Contains(t, string(raw), `"media"`)
					} else {
						assert.Contains(t, string(raw), `"content"`)
					}
					assert.Contains(t, string(raw), "https://mock.invalid/image.png")
					_, _ = io.WriteString(w, item.submitBody)
				case http.MethodGet:
					assert.Equal(t, item.pollPath, r.URL.Path)
					_, _ = io.WriteString(w, item.pollBody)
				default:
					t.Errorf("unexpected Mock method %s", r.Method)
					w.WriteHeader(http.StatusMethodNotAllowed)
				}
			}))
			defer server.Close()
			baseURL := server.URL + item.baseSuffix
			adaptor := GetTaskAdaptor(constant.TaskPlatform(strconv.Itoa(item.platform)))
			require.NotNil(t, adaptor)
			assert.Contains(t, common.GetEndpointTypesByChannelType(item.platform, item.model), constant.EndpointTypeOpenAIVideo)
			info := &relaycommon.RelayInfo{OriginModelName: item.model, TaskRelayInfo: &relaycommon.TaskRelayInfo{PublicTaskID: "local-task"}, ChannelMeta: &relaycommon.ChannelMeta{
				ChannelType: item.platform, ChannelBaseUrl: baseURL, ApiKey: key,
			}}
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			raw, err := common.Marshal(map[string]any{
				"model": item.model, "prompt": "make a short video", "duration": 5,
				"images":   []string{"https://mock.invalid/image.png"},
				"metadata": map[string]any{"mode": "reference", "duration": 5, "resolution": "720p"},
			})
			require.NoError(t, err)
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/video/generations", strings.NewReader(string(raw)))
			ctx.Request.Header.Set("Content-Type", "application/json")
			t.Cleanup(func() { common.CleanupBodyStorage(ctx) })
			adaptor.Init(info)
			require.Nil(t, adaptor.ValidateRequestAndSetAction(ctx, info))
			body, err := adaptor.BuildRequestBody(ctx, info)
			require.NoError(t, err)
			response, err := adaptor.DoRequest(ctx, info, body)
			require.NoError(t, err)
			taskID, _, taskErr := adaptor.DoResponse(ctx, response, info)
			require.Nil(t, taskErr)
			require.Equal(t, "mock-task", taskID)
			query, err := adaptor.FetchTask(baseURL, key, map[string]any{"task_id": taskID}, "")
			require.NoError(t, err)
			defer query.Body.Close()
			result, err := io.ReadAll(query.Body)
			require.NoError(t, err)
			parsed, err := adaptor.ParseTaskResult(result)
			require.NoError(t, err)
			assert.Equal(t, model.TaskStatusSuccess, parsed.Status)
			assert.Equal(t, "https://mock.invalid/video.mp4", parsed.Url)
		})
	}
}
