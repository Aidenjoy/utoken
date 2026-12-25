package main

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
)

// MockConfig 仅配置协议数据、时间和故障，不接受地址、文件名或外部凭据。
type MockConfig struct {
	Mode         string  `yaml:"mode"`
	DelayMS      int     `yaml:"delay_ms"`
	FirstTokenMS int     `yaml:"first_token_ms"`
	TokensPerSec int     `yaml:"tokens_per_sec"`
	InputTokens  int     `yaml:"input_tokens"`
	OutputTokens int     `yaml:"output_tokens"`
	FileBytes    int     `yaml:"file_bytes"`
	VideoSeconds int     `yaml:"video_seconds"`
	TaskMS       int     `yaml:"task_ms"`
	TimeoutMS    int     `yaml:"timeout_ms"`
	ErrorPct     float64 `yaml:"error_pct"`
	Fault        string  `yaml:"fault"`
	RecoveryMS   int     `yaml:"recovery_ms"`
}

// defaultMock 返回低资源消耗的默认模拟参数。
func defaultMock() MockConfig {
	return MockConfig{
		Mode: "fast", DelayMS: 12, FirstTokenMS: 20, TokensPerSec: 200,
		InputTokens: 32, OutputTokens: 12, FileBytes: 16384, VideoSeconds: 4, TaskMS: 80,
		TimeoutMS: 5000, Fault: "random", RecoveryMS: 3000,
	}
}

// validate 在开辟文件缓冲区及定时器前限制大小、比例和请求时长。
func (m MockConfig) validate() error {
	if !slices.Contains([]string{"fast", "normal", "slow", "mixed"}, m.Mode) ||
		!slices.Contains([]string{"random", "429", "500", "502", "503", "504", "timeout", "disconnect", "interrupt", "channel", "task"}, m.Fault) ||
		!(m.ErrorPct >= 0 && m.ErrorPct <= 100) || m.RecoveryMS < 1 || m.RecoveryMS > 600000 ||
		m.DelayMS < 0 || m.DelayMS > 30000 || m.FirstTokenMS < 0 || m.FirstTokenMS > 30000 ||
		m.TokensPerSec < 1 || m.TokensPerSec > 10000 || m.InputTokens < 1 || m.InputTokens > 65536 ||
		m.OutputTokens < 1 || m.OutputTokens > 4096 || m.FileBytes < 32 || m.FileBytes > 4<<20 ||
		m.VideoSeconds < 1 || m.VideoSeconds > relaycommon.MaxTaskDurationSeconds || m.TaskMS < 0 || m.TaskMS > 60000 || m.TimeoutMS < 1 || m.TimeoutMS > 60000 {
		return errors.New("mock 模式、故障类型或数值超出范围")
	}
	return nil
}

// MockStats 只汇总本次上游调用，不记录请求体、身份和密钥。
type MockStats struct {
	Requests, Errors, Retries, Rejected, Uploads, Downloads, DurationNS int64
	ChannelSwitches, TimedOut, Disconnects, Interrupted, FailedTasks    int64
}

// mockProvider 仅处理入站请求。任务完成时间编码进本次运行的任务号，长稳模式不存储任务表。
type mockProvider struct {
	cfg                   MockConfig
	secret, prefix, image string
	video, audio          []byte
	mu                    sync.Mutex
	stats                 MockStats
	outage                string
	restore, prune        time.Time
	failures              map[string]failedAttempt
}

// failedAttempt 只保留近期故障的请求 ID，避免把不同的任务轮询记作重试。
type failedAttempt struct {
	channel string
	at      time.Time
}

// mockVideo 对应 Sora 提交和查询协议。
type mockVideo struct {
	ID       string `json:"id"`
	Object   string `json:"object"`
	Model    string `json:"model"`
	Status   string `json:"status"`
	Progress int    `json:"progress"`
	Created  int64  `json:"created_at"`
}

// mockText 在文本响应末尾附加 Mock 耗时，避免依赖会被 Relay 过滤的响应头。
type mockText struct {
	dto.OpenAITextResponse
	Elapsed time.Duration `json:"loadtest_ns"`
}

// mockStream 只在最后的 usage 帧携带计时，避免将网关补出的 DONE 误判为完整响应。
type mockStream struct {
	dto.ChatCompletionsStreamResponse
	Elapsed time.Duration `json:"loadtest_ns,omitempty"`
}

// mockImage 保留 OpenAI 图片响应结构，并提供模拟上游的耗时。
type mockImage struct {
	dto.ImageResponse
	Elapsed time.Duration `json:"loadtest_ns"`
}

// mockHandler 初始化本次运行独占的零填充文件、授权信息及并发安全的快照读取器。
func mockHandler(c ChildConfig) (http.Handler, func() MockStats) {
	m := &mockProvider{
		cfg: c.Mock, secret: c.Secret, prefix: "video_" + c.RunID + "_",
		video: make([]byte, c.Mock.FileBytes), audio: make([]byte, c.Mock.FileBytes),
		failures: make(map[string]failedAttempt),
	}
	copy(m.video, "\x00\x00\x00\x18ftypmp42")
	m.image = base64.StdEncoding.EncodeToString(mockReference(c.Mock.FileBytes))
	return m, func() MockStats {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.stats
	}
}

// mockReference 生成用于验证图片传输大小和文件标识的占位数据，无真实媒体内容。
func mockReference(n int) []byte {
	buf := make([]byte, n)
	copy(buf, "\x89PNG\r\n\x1a\n")
	return buf
}

// mockWait 取消请求或中断压测时立即释放等待中的上游模拟请求。
func mockWait(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// fault 按请求 ID 去重，冒烟故障始终确定，普通故障仅在配置比例命中后生效。
func (m *mockProvider) fault(id, channel, directive string, streaming, video bool) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	if now.After(m.prune) {
		for key, prev := range m.failures {
			if now.Sub(prev.at) > time.Minute {
				delete(m.failures, key)
			}
		}
		m.prune = now.Add(time.Minute)
	}
	prev, retried := m.failures[id]
	if retried {
		delete(m.failures, id)
		m.stats.Retries++
		if channel != "" && channel != prev.channel {
			m.stats.ChannelSwitches++
		}
	}

	var fault string
	switch directive {
	case "retry":
		if !retried {
			fault = "503"
		}
	case "refund":
		fault = "400"
	case "videofail":
		fault = "task"
	case "", "normal":
		if rand.Float64()*100 < m.cfg.ErrorPct {
			fault = m.cfg.Fault
			switch fault {
			case "random":
				choices := []string{"429", "500", "502", "503", "504", "timeout", "disconnect"}
				if streaming {
					choices = append(choices, "interrupt")
				}
				if video {
					choices = append(choices, "task")
				}
				fault = choices[rand.IntN(len(choices))]
			case "channel":
				if channel == "" {
					return ""
				}
				if m.outage == "" {
					m.outage = channel
					m.restore = now.Add(time.Duration(m.cfg.RecoveryMS) * time.Millisecond)
				}
				if channel != m.outage || now.After(m.restore) {
					return ""
				}
				fault = "503"
			case "interrupt":
				if !streaming {
					return ""
				}
			case "task":
				if !video {
					return ""
				}
			}
		}
	}
	if fault != "" {
		m.stats.Errors++
		switch fault {
		case "task":
			m.stats.FailedTasks++
		case "timeout":
			m.stats.TimedOut++
		case "disconnect":
			m.stats.Disconnects++
		case "interrupt":
			m.stats.Interrupted++
		}
		if id != "" && !retried && fault != "task" && fault != "interrupt" && fault != "400" && fault != "504" {
			m.failures[id] = failedAttempt{channel, now}
		}
	}
	return fault
}

// ServeHTTP 按项目 OpenAI / Sora 适配器的实际请求分派，不读取 URL 参数或调用外部服务。
func (m *mockProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	// 步骤1：只接受持有当次专用渠道凭据的节点。
	if m.secret == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+m.secret)) != 1 {
		m.mu.Lock()
		m.stats.Rejected++
		m.mu.Unlock()
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	m.mu.Lock()
	m.stats.Requests++
	number := m.stats.Requests
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.stats.DurationNS += time.Since(start).Nanoseconds()
		m.mu.Unlock()
	}()
	cfg := m.cfg
	factor := 1
	switch cfg.Mode {
	case "normal":
		factor = 4
	case "slow":
		factor = 12
	case "mixed":
		factor = []int{1, 4, 12}[rand.IntN(3)]
	}
	ms := time.Duration(factor) * time.Millisecond
	path := r.URL.Path
	if r.Method == http.MethodGet && strings.HasPrefix(path, "/v1/videos/") {
		if mockWait(r.Context(), time.Duration(cfg.DelayMS)*ms) {
			m.fetchVideo(w, strings.TrimPrefix(path, "/v1/videos/"))
		}
		return
	}
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}

	// 步骤2：只按项目使用的协议解析，验证视频源文件确实经 multipart 送达。
	r.Body = http.MaxBytesReader(w, r.Body, int64(cfg.FileBytes)+(512<<10))
	directive, id := r.Header.Get("X-Loadtest-Fault"), r.Header.Get("X-Loadtest-Request")
	video := path == "/v1/videos"
	var req struct {
		Stream bool   `json:"stream"`
		Model  string `json:"model"`
	}
	if video {
		if r.ParseMultipartForm(int64(cfg.FileBytes)+65536) != nil || r.FormValue("model") != "sora-2" ||
			r.FormValue("seconds") != strconv.Itoa(cfg.VideoSeconds) || r.FormValue("size") != "720x1280" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		files := r.MultipartForm.File["input_reference"]
		if len(files) != 1 || files[0].Size != int64(cfg.FileBytes) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.stats.Uploads++
		m.mu.Unlock()
		// Sora 适配器只透传表单，冒烟标记和业务请求 ID 放在模拟提示词中。
		directive, id, _ = strings.Cut(r.FormValue("prompt"), "|")
	} else if common.DecodeJson(r.Body, &req) != nil ||
		!(path == "/v1/chat/completions" && req.Model == "gpt-4o-mini" ||
			path == "/v1/images/generations" && req.Model == "dall-e-3" ||
			path == "/v1/audio/speech" && req.Model == "tts-1") {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	// 步骤3：注入可识别的错误，超时和中断均保留真实传输行为。
	fault := m.fault(id, r.Header.Get("X-Loadtest-Channel"), directive, req.Stream, video)
	delay := time.Duration(cfg.DelayMS) * ms
	if req.Stream {
		delay = time.Duration(cfg.FirstTokenMS) * ms
	}
	if fault == "timeout" {
		delay = time.Duration(cfg.TimeoutMS) * time.Millisecond
		fault = "504"
	}
	if !mockWait(r.Context(), delay) {
		return
	}
	if fault == "disconnect" {
		panic(http.ErrAbortHandler)
	}
	if status, err := strconv.Atoi(fault); err == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		writeMockJSON(w, dto.OpenAITextResponse{Error: struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		}{"mock_upstream_error", "isolated fault"}})
		return
	}

	// 步骤4：按响应类型生成预设字节数、用量或异步任务号。
	switch path {
	case "/v1/images/generations":
		writeMockJSON(w, mockImage{dto.ImageResponse{Created: start.Unix(), Data: []dto.ImageData{{B64Json: m.image}}}, time.Since(start)})
	case "/v1/audio/speech":
		w.Header().Set("Content-Type", "audio/pcm")
		w.Write(m.audio)
	case "/v1/videos":
		ready := time.Now().Add(time.Duration(cfg.TaskMS) * ms).UnixMilli()
		taskID := fmt.Sprintf("%s%d_%d_%t", m.prefix, ready, number, fault == "task")
		taskID += "_" + sign(m.secret, "task", taskID)
		writeMockJSON(w, mockVideo{taskID, "video", "sora-2", "queued", 0, start.Unix()})
	case "/v1/chat/completions":
		usage := dto.Usage{PromptTokens: cfg.InputTokens, CompletionTokens: cfg.OutputTokens, TotalTokens: cfg.InputTokens + cfg.OutputTokens}
		id := fmt.Sprintf("chatcmpl-%d", number)
		if req.Stream {
			m.stream(w, r, start, id, usage, time.Second*time.Duration(factor)/time.Duration(cfg.TokensPerSec), fault == "interrupt")
			return
		}
		msg := dto.Message{Role: "assistant", Content: strings.Repeat(" x", cfg.OutputTokens)}
		writeMockJSON(w, mockText{dto.OpenAITextResponse{Id: id, Model: req.Model, Object: "chat.completion",
			Created: start.Unix(), Choices: []dto.OpenAITextResponseChoice{{Message: msg, FinishReason: "stop"}}, Usage: usage}, time.Since(start)})
	}
}

// writeMockJSON 通过项目公共序列化器输出模拟响应。
func writeMockJSON(w http.ResponseWriter, value any) {
	body, err := common.Marshal(value)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(body)
}

// stream 每个数据帧只携带一个模拟输出 Token，最后发送 finish_reason、usage 和 DONE。
func (m *mockProvider) stream(w http.ResponseWriter, r *http.Request, start time.Time, id string, usage dto.Usage, interval time.Duration, interrupt bool) {
	w.Header().Set("Content-Type", "text/event-stream")
	flusher := http.NewResponseController(w)
	token, stop := " x", "stop"
	frame := mockStream{ChatCompletionsStreamResponse: dto.ChatCompletionsStreamResponse{
		Id: id, Object: "chat.completion.chunk", Created: start.Unix(), Model: "gpt-4o-mini",
		Choices: []dto.ChatCompletionsStreamResponseChoice{{Delta: dto.ChatCompletionsStreamResponseChoiceDelta{Content: &token}}},
	}}
	for i := 0; i < usage.CompletionTokens+2; i++ {
		switch i {
		case usage.CompletionTokens:
			frame.Choices[0] = dto.ChatCompletionsStreamResponseChoice{FinishReason: &stop}
		case usage.CompletionTokens + 1:
			frame.Choices = []dto.ChatCompletionsStreamResponseChoice{}
			frame.Usage = &usage
			frame.Elapsed = time.Since(start)
		default:
			if i > 0 && !mockWait(r.Context(), interval) {
				return
			}
		}
		body, err := common.Marshal(frame)
		if err != nil {
			return
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", body); err != nil || flusher.Flush() != nil {
			return
		}
		if interrupt && i+1 >= max(1, usage.CompletionTokens/2) {
			panic(http.ErrAbortHandler)
		}
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}

// fetchVideo 仅允许查询本次分配的任务标识，在任务到期后提供成功下载或失败状态。
func (m *mockProvider) fetchVideo(w http.ResponseWriter, suffix string) {
	id, download := strings.CutSuffix(suffix, "/content")
	parts := strings.Split(strings.TrimPrefix(id, m.prefix), "_")
	if !strings.HasPrefix(id, m.prefix) || len(parts) != 4 || subtle.ConstantTimeCompare(
		[]byte(parts[3]), []byte(sign(m.secret, "task", strings.TrimSuffix(id, "_"+parts[3])))) != 1 {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	ready, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	task := mockVideo{ID: id, Object: "video", Model: "sora-2", Status: "in_progress", Progress: 50}
	if time.Now().UnixMilli() >= ready {
		task.Status, task.Progress = "completed", 100
		if parts[2] == "true" {
			task.Status = "failed"
		}
	}
	if !download {
		writeMockJSON(w, task)
		return
	}
	if task.Status != "completed" {
		w.WriteHeader(http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	if n, err := w.Write(m.video); err == nil && n == len(m.video) {
		m.mu.Lock()
		m.stats.Downloads++
		m.mu.Unlock()
	}
}
