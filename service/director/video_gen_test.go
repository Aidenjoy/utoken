package director

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 视频任务查询直连用户配置的外部模型服务，兼容通用任务、OpenAI video 与方舟官方协议。
func TestQueryVideoTaskSupportsExternalProtocols(t *testing.T) {
	responses := map[string]string{
		"ark-success":  `{"id":"ark-success","status":"succeeded","content":{"video_url":"https://videos.example.com/ark.mp4"}}`,
		"ark-failed":   `{"id":"ark-failed","status":"failed","error":{"message":"upstream rejected the request"}}`,
		"ark-running":  `{"id":"ark-running","status":"running"}`,
		"task-success": `{"data":{"status":"SUCCESS","result_url":"https://videos.example.com/task.mp4"}}`,
		"task-failure": `{"data":{"status":"FAILURE","fail_reason":"content rejected"}}`,
	}
	var lastAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastAuth = r.Header.Get("Authorization")
		taskID := strings.TrimPrefix(r.URL.Path, "/v1/video/generations/")
		body, ok := responses[taskID]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, body)
	}))
	defer server.Close()
	t.Setenv("CREATIVE_MODEL_ALLOW_LOOPBACK", "true")

	tests := []struct {
		name       string
		taskID     string
		wantStatus string
		wantURL    string
		wantError  string
	}{
		{name: "succeeded returns content video URL", taskID: "ark-success", wantStatus: "success", wantURL: "https://videos.example.com/ark.mp4"},
		{name: "failed returns upstream error", taskID: "ark-failed", wantStatus: "failed", wantError: "upstream rejected the request"},
		{name: "running remains processing", taskID: "ark-running", wantStatus: "processing"},
		{name: "generic task success", taskID: "task-success", wantStatus: "success", wantURL: "https://videos.example.com/task.mp4"},
		{name: "generic task failure", taskID: "task-failure", wantStatus: "failed", wantError: "content rejected"},
	}

	service := &VideoGenerationService{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := directorCallConfig{BaseURL: server.URL, APIKey: "test-key"}
			status, videoURL, err := service.QueryVideoTask(cfg, tt.taskID)
			assert.Equal(t, tt.wantStatus, status)
			assert.Equal(t, tt.wantURL, videoURL)
			assert.Equal(t, "Bearer test-key", lastAuth)
			if tt.wantError == "" {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, tt.wantError)
		})
	}
}

// 任务 ID 不得被用来拼接出其他路径，避免越权访问外部服务的其他资源。
func TestQueryVideoTaskRejectsPathTraversal(t *testing.T) {
	service := &VideoGenerationService{}
	status, _, err := service.QueryVideoTask(directorCallConfig{BaseURL: "https://api.example.com", APIKey: "k"}, "../../v1/models")
	assert.Equal(t, "failed", status)
	require.Error(t, err)
}
