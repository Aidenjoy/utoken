package main

import (
	"crypto/sha256"
	"fmt"
	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
)

// platformFixture 独立上游只接受平台凭证。固定回环地址便于重启后用历史快照继续查询。
func platformFixture(t *testing.T) {
	const key = "fixture-platform-only"
	const address = "127.0.0.1:38763"
	const base = "http://" + address
	t.Setenv("YH_PLATFORM_BINDINGS", fmt.Sprintf("fixture|%s|%x,fixture|%s|%x", base, sha256.Sum256([]byte(key)), base, sha256.Sum256([]byte(key+"-new"))))
	var calls atomic.Int32
	restart := os.Getenv("YH_RESTART") != ""
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/calls" {
			fmt.Fprint(w, calls.Load())
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(401)
			return
		}
		if r.Method == "POST" && r.Header.Get("Idempotency-Key") == "" {
			w.WriteHeader(400)
			return
		}
		switch r.URL.Path {
		case "/v1/chat/completions":
			var in struct {
				Model    string
				Messages []struct{ Content string }
				Limit    int `json:"max_tokens"`
			}
			if common.DecodeJson(r.Body, &in) != nil || in.Model != "chat" || len(in.Messages) != 1 || in.Limit < 1 {
				w.WriteHeader(422)
				return
			}
			calls.Add(1)
			usage := `{"prompt_tokens":10,"completion_tokens":5}`
			switch in.Messages[0].Content {
			case "missing":
				usage = "{}"
			case "overflow":
				usage = `{"prompt_tokens":10,"completion_tokens":9999}`
			case "conflict":
				usage = `{"prompt_tokens":10,"completion_tokens":5,"output_tokens":6}`
			}
			fmt.Fprintf(w, `{"choices":[{"message":{"content":"fixture answer"}}],"usage":%s}`, usage)
		case "/v1/audio/speech":
			var in struct{ Model, Voice, Input string }
			if common.DecodeJson(r.Body, &in) != nil || in.Model != "voice" || in.Voice != "alloy" || in.Input == "" {
				w.WriteHeader(422)
				return
			}
			calls.Add(1)
			w.Header().Set("Content-Type", "audio/mpeg")
			fmt.Fprint(w, "ID3-audio-fixture")
		case "/v1/audio/transcriptions", "/v1/images/edits":
			if r.ParseMultipartForm(1<<20) != nil {
				w.WriteHeader(400)
				return
			}
			defer r.MultipartForm.RemoveAll()
			calls.Add(1)
			if r.FormValue("model") == "speech" && len(r.MultipartForm.File["file"]) == 1 {
				fmt.Fprint(w, `{"text":"fixture transcript"}`)
				return
			}
			if r.FormValue("model") != "pic" || len(r.MultipartForm.File["image"]) != 1 || r.FormValue("n") != "1" || (r.FormValue("prompt") == "masked" && len(r.MultipartForm.File["mask"]) != 1) {
				w.WriteHeader(422)
				return
			}
			fmt.Fprint(w, `{"data":[{"url":"https://media.invalid/edit.png"}]}`)

		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"pic"},{"id":"clip"}]}`)
		case "/v1/images/generations", "/v1/video/generations":
			var req struct {
				Prompt, Model, Size string
				Image, Images       []string
				N                   int
				Metadata            struct {
					Duration int
					Mode     string
				}
			}
			if common.DecodeJson(r.Body, &req) != nil || r.Header.Get("Idempotency-Key") == "" {
				w.WriteHeader(400)
				return
			}
			calls.Add(1)
			if req.Model == "clip" && req.Metadata.Duration == 5 {
				if req.Metadata.Mode == "first_frame" && len(req.Images) != 1 {
					w.WriteHeader(422)
					return
				}
				fmt.Fprint(w, `{"id":"demo-video"}`)
				return
			}
			if req.Model != "pic" || req.N != 1 {
				w.WriteHeader(400)
				return
			}
			if req.Prompt == "workbench" && (req.Size != "2048x2048" || len(req.Image) != 1) {
				w.WriteHeader(422)
				return
			}
			switch req.Prompt {
			case "chain":
				w.WriteHeader(422)
			case "fail":
				w.WriteHeader(422)
				fmt.Fprint(w, key)
			case "timeout":
				w.WriteHeader(504)
				fmt.Fprint(w, key)
			default:
				fmt.Fprint(w, `{"data":[{"url":"https://media.invalid/demo.png"}]}`)
			}
		case "/v1/video/generations/demo-video":
			if restart {
				fmt.Fprint(w, `{"status":"succeeded","content":{"video_url":"https://media.invalid/demo.mp4"}}`)
			} else {
				fmt.Fprint(w, `{"status":"processing"}`)
			}
		default:
			w.WriteHeader(404)
		}
	}))
	require.NoError(t, srv.Listener.Close())
	listener, err := net.Listen("tcp", address)
	require.NoError(t, err)
	srv.Listener = listener
	srv.Start()
	t.Cleanup(srv.Close)
}
