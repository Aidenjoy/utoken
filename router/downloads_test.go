package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestGetDownloadsRealtimeAndCache(t *testing.T) {
	gin.SetMode(gin.TestMode)
	resetDownloadCacheForTest()
	t.Cleanup(resetDownloadCacheForTest)

	var hits atomic.Int32
	var version atomic.Value
	version.Store("1.1.0")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		v := version.Load().(string)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("type") {
		case "desktop-windows":
			_, _ = w.Write([]byte(`{"items":[{"type":"desktop-windows","version":"` + v + `","downloadUrl":"https://cdn.example.com/PLAVO-` + v + `-x64-Setup.exe","publishedAt":"2026-12-24T10:51:48Z"}]}`))
		case "desktop-macos-arm64":
			_, _ = w.Write([]byte(`{"items":[{"type":"desktop-macos-arm64","version":"` + v + `","downloadUrl":"https://cdn.example.com/PLAVO-` + v + `-arm64.dmg","publishedAt":"2026-12-24T11:14:03Z"}]}`))
		case "desktop-macos-x64":
			_, _ = w.Write([]byte(`{"items":[{"type":"desktop-macos-x64","version":"` + v + `","downloadUrl":"https://cdn.example.com/PLAVO-` + v + `-x64.dmg","publishedAt":"2026-12-24T11:14:12Z"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()
	t.Setenv("DOWNLOAD_RELEASES_FEED_URL", upstream.URL)

	engine := gin.New()
	registerDownloadRoutes(engine)

	// 1. First request fetches all 3 channels (unauthenticated guest)
	rec1 := httptest.NewRecorder()
	engine.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/api/downloads", nil))
	if rec1.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec1.Code, rec1.Body.String())
	}
	if cc := rec1.Header().Get("Cache-Control"); cc != "no-cache, no-store, must-revalidate" {
		t.Fatalf("Cache-Control = %q, want no-cache, no-store, must-revalidate", cc)
	}
	var body1 downloadReleasesResponse
	if err := json.Unmarshal(rec1.Body.Bytes(), &body1); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(body1.Items) != 3 || body1.Items[0].Key != "windows-x64" || body1.Items[0].Version != "1.1.0" || body1.Items[0].UpdatedAt != "2026-12-24" {
		t.Fatalf("unexpected items: %+v", body1.Items)
	}
	if hits.Load() != 3 {
		t.Fatalf("upstream hits = %d, want 3", hits.Load())
	}

	// 2. Second request within 60s hits cache (no extra upstream calls)
	version.Store("1.2.0")
	rec2 := httptest.NewRecorder()
	engine.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/downloads.json", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("cached status = %d, want 200", rec2.Code)
	}
	if hits.Load() != 3 {
		t.Fatalf("expected cache hit with 3 upstream hits, got %d", hits.Load())
	}

	// 3. ?refresh=1 bypasses cache and fetches 1.2.0
	rec3 := httptest.NewRecorder()
	engine.ServeHTTP(rec3, httptest.NewRequest(http.MethodGet, "/api/downloads?refresh=1", nil))
	if rec3.Code != http.StatusOK {
		t.Fatalf("refresh status = %d, want 200", rec3.Code)
	}
	var body3 downloadReleasesResponse
	if err := json.Unmarshal(rec3.Body.Bytes(), &body3); err != nil {
		t.Fatalf("unmarshal refresh: %v", err)
	}
	if len(body3.Items) != 3 || body3.Items[0].Version != "1.2.0" {
		t.Fatalf("expected refreshed version 1.2.0, got %+v", body3.Items)
	}
	if hits.Load() != 6 {
		t.Fatalf("expected 6 upstream hits after refresh, got %d", hits.Load())
	}
}

func TestGetDownloadsPartialAndTotalFailureNoFallback(t *testing.T) {
	gin.SetMode(gin.TestMode)
	resetDownloadCacheForTest()
	t.Cleanup(resetDownloadCacheForTest)

	var failAll atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failAll.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("type") == "desktop-windows" {
			_, _ = w.Write([]byte(`{"items":[{"type":"desktop-windows","version":"1.1.0","downloadUrl":"https://cdn.example.com/PLAVO-1.1.0-x64-Setup.exe","publishedAt":"2026-12-24T10:51:48Z"}]}`))
			return
		}
		// Other channels empty / failed
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer upstream.Close()
	t.Setenv("DOWNLOAD_RELEASES_FEED_URL", upstream.URL)

	engine := gin.New()
	registerDownloadRoutes(engine)

	// 1. All channels fail -> 502 and must NOT pollute cache
	failAll.Store(true)
	recErr := httptest.NewRecorder()
	engine.ServeHTTP(recErr, httptest.NewRequest(http.MethodGet, "/api/downloads", nil))
	if recErr.Code != http.StatusBadGateway {
		t.Fatalf("all-fail status = %d, want 502, body=%s", recErr.Code, recErr.Body.String())
	}

	// 2. Partial success -> immediately succeeds (cache was not polluted) and returns ONLY the 1 valid channel
	failAll.Store(false)
	recPart := httptest.NewRecorder()
	engine.ServeHTTP(recPart, httptest.NewRequest(http.MethodGet, "/api/downloads", nil))
	if recPart.Code != http.StatusOK {
		t.Fatalf("partial status = %d, want 200", recPart.Code)
	}
	var bodyPart downloadReleasesResponse
	if err := json.Unmarshal(recPart.Body.Bytes(), &bodyPart); err != nil {
		t.Fatalf("unmarshal partial: %v", err)
	}
	if len(bodyPart.Items) != 1 || bodyPart.Items[0].Key != "windows-x64" {
		t.Fatalf("expected only 1 valid item with zero fallback, got %+v", bodyPart.Items)
	}
}
