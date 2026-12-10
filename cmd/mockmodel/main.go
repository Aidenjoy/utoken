// Command mockmodel 是一个仅用于本地回归的假模型服务。
// 它实现了创作平台统一模型客户端会调用的全部端点，不产生任何真实消费。
// 只监听回环地址；配合 CREATIVE_MODEL_ALLOW_LOOPBACK=true 使用。
package main

import (
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

type videoTask struct {
	ID        string
	Status    string
	CreatedAt time.Time
	Polls     int
}

type server struct {
	name       string
	publicHost string
	videoDelay time.Duration
	mu         sync.Mutex
	tasks      map[string]*videoTask
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", s.handleModels)
	mux.HandleFunc("/v1/chat/completions", s.handleChat)
	mux.HandleFunc("/v1/images/generations", s.handleImages)
	mux.HandleFunc("/v1/audio/speech", s.handleAudio)
	mux.HandleFunc("/v1/video/generations", s.handleVideoSubmit)
	mux.HandleFunc("/v1/video/generations/", s.handleVideoTask)
	mux.HandleFunc("/mock/", s.handleStatic)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"service": s.name, "status": "ok"})
	})
	return logRequests(s.name, mux)
}

// logRequests 记录每个请求，作为「全部模型调用都落在本地 Mock、真实模型零调用」的可核查证据。
func logRequests(name string, next http.Handler) http.Handler {
	var seq int64
	var mu sync.Mutex
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seq++
		n := seq
		mu.Unlock()
		log.Printf("mock-request #%d service=%s %s %s", n, name, r.Method, r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

// handleStatic serves a tiny reachable media file so downstream download and
// transcoding paths can run against the mock without external network access.
func (s *server) handleStatic(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Path
	switch {
	case strings.HasSuffix(name, ".png"):
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(pngBytes())
	case strings.HasSuffix(name, ".mp4"):
		w.Header().Set("Content-Type", "video/mp4")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(silentWav())
	default:
		http.NotFound(w, r)
	}
}

func pngBytes() []byte {
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	data, err := base64.StdEncoding.DecodeString(png)
	if err != nil {
		return nil
	}
	return data
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (s *server) authorize(w http.ResponseWriter, r *http.Request) bool {
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") || strings.TrimSpace(strings.TrimPrefix(auth, "Bearer ")) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"error": map[string]string{"message": "missing api key", "type": "invalid_request_error"},
		})
		return false
	}
	return true
}

func (s *server) handleModels(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	now := time.Now().Unix()
	models := []map[string]any{
		{"id": "mock-text", "object": "model", "created": now, "owned_by": s.name},
		{"id": "mock-image", "object": "model", "created": now, "owned_by": s.name},
		{"id": "mock-video", "object": "model", "created": now, "owned_by": s.name},
		{"id": "mock-audio", "object": "model", "created": now, "owned_by": s.name},
	}
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": models})
}

func (s *server) handleChat(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)

	content := "mock reply from " + s.name
	if format, ok := body["response_format"].(map[string]any); ok && format["type"] == "json_object" {
		content = `{"result":"mock structured reply","service":"` + s.name + `"}`
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":      "chatcmpl-mock",
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   body["model"],
		"choices": []map[string]any{{
			"index":         0,
			"message":       map[string]string{"role": "assistant", "content": content},
			"finish_reason": "stop",
		}},
	})
}

// handleImages returns a 1x1 transparent PNG so downstream storage paths run for real.
func (s *server) handleImages(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)

	count := 1
	if raw, ok := body["n"].(float64); ok && raw >= 1 {
		count = int(raw)
	}
	// 1x1 透明 PNG
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	data := make([]map[string]string, 0, count)
	for i := 0; i < count; i++ {
		data = append(data, map[string]string{"b64_json": png})
	}
	writeJSON(w, http.StatusOK, map[string]any{"created": time.Now().Unix(), "data": data})
}

func (s *server) handleAudio(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	// 最小 WAV 头 + 静音样本，足以验证字节流上传与存储链路。
	w.Header().Set("Content-Type", "audio/mpeg")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(silentWav())
}

func (s *server) handleVideoSubmit(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)

	s.mu.Lock()
	defer s.mu.Unlock()
	id := fmt.Sprintf("mock-task-%d", time.Now().UnixNano())
	s.tasks[id] = &videoTask{ID: id, Status: "queued", CreatedAt: time.Now()}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "status": "queued", "model": body["model"]})
}

func (s *server) handleVideoTask(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/v1/video/generations/")
	s.mu.Lock()
	task, ok := s.tasks[id]
	if ok {
		task.Polls++
		// 延迟窗口内保持排队，用于验证未完成任务的取消与凭证吊销行为。
		if task.Status != "cancelled" && task.Polls >= 2 && time.Since(task.CreatedAt) >= s.videoDelay {
			task.Status = "succeeded"
		}
	}
	s.mu.Unlock()

	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{
			"error": map[string]string{"message": "task not found", "type": "invalid_request_error"},
		})
		return
	}

	if r.Method == http.MethodDelete {
		s.mu.Lock()
		task.Status = "cancelled"
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "status": "cancelled"})
		return
	}

	if task.Status == "succeeded" {
		writeJSON(w, http.StatusOK, map[string]any{
			"id":     id,
			"status": "succeeded",
			"content": map[string]string{
				"video_url": "http://" + s.publicHost + "/mock/" + s.name + "/" + id + ".mp4",
			},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "status": task.Status})
}

func silentWav() []byte {
	const sampleRate = 8000
	const samples = 800
	dataSize := samples * 2
	buf := make([]byte, 44+dataSize)
	copy(buf[0:], "RIFF")
	putU32(buf[4:], uint32(36+dataSize))
	copy(buf[8:], "WAVEfmt ")
	putU32(buf[16:], 16)
	putU16(buf[20:], 1)
	putU16(buf[22:], 1)
	putU32(buf[24:], sampleRate)
	putU32(buf[28:], sampleRate*2)
	putU16(buf[32:], 2)
	putU16(buf[34:], 16)
	copy(buf[36:], "data")
	putU32(buf[40:], uint32(dataSize))
	return buf
}

func putU16(b []byte, v uint16) { b[0] = byte(v); b[1] = byte(v >> 8) }
func putU32(b []byte, v uint32) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
	b[2] = byte(v >> 16)
	b[3] = byte(v >> 24)
}

func main() {
	addr := flag.String("addr", "127.0.0.1:18081", "loopback listen address")
	name := flag.String("name", "mock-a", "service name reported in responses")
	videoDelay := flag.Duration("video-delay", 0, "keep video tasks queued for this long before succeeding")
	flag.Parse()

	if !strings.HasPrefix(*addr, "127.0.0.1:") && !strings.HasPrefix(*addr, "localhost:") {
		log.Fatal("mock model service only listens on loopback")
	}

	s := &server{name: *name, publicHost: *addr, videoDelay: *videoDelay, tasks: map[string]*videoTask{}}
	log.Printf("mock model service %q listening on http://%s", *name, *addr)
	srv := &http.Server{Addr: *addr, Handler: s.routes(), ReadHeaderTimeout: 10 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		log.Printf("mock model service stopped: %v", err)
		os.Exit(1)
	}
}
