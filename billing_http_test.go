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
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"pic"},{"id":"clip"}]}`)
		case "/v1/images/generations", "/v1/video/generations":
			var req struct {
				Prompt, Model, Size string
				Image               []string
				N                   int
				Metadata            struct{ Duration int }
			}
			if common.DecodeJson(r.Body, &req) != nil || r.Header.Get("Idempotency-Key") == "" {
				w.WriteHeader(400)
				return
			}
			calls.Add(1)
			if req.Model == "clip" && req.Metadata.Duration == 5 {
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
