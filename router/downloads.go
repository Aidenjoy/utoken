package router

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	defaultDownloadReleasesFeedURL = "https://token.yundashi.com/api/v2/releases/latest"
	downloadReleasesCacheTTL       = 60 * time.Second
	downloadReleasesFetchTimeout   = 4 * time.Second
)

type downloadChannelSpec struct {
	Key         string
	ReleaseType string
}

var downloadChannels = []downloadChannelSpec{
	{Key: "windows-x64", ReleaseType: "desktop-windows"},
	{Key: "macos-arm64", ReleaseType: "desktop-macos-arm64"},
	{Key: "macos-x64", ReleaseType: "desktop-macos-x64"},
}

// DownloadItem matches the JSON structure consumed by the official website download section.
type DownloadItem struct {
	Key       string `json:"key"`
	Version   string `json:"version"`
	Size      string `json:"size"`
	UpdatedAt string `json:"updatedAt"`
	URL       string `json:"url"`
}

type downloadReleasesResponse struct {
	Items []DownloadItem `json:"items"`
}

type upstreamReleaseEntry struct {
	Type        string `json:"type"`
	Platform    string `json:"platform"`
	Version     string `json:"version"`
	DownloadURL string `json:"downloadUrl"`
	FileName    string `json:"fileName"`
	Size        int64  `json:"size"`
	FileSize    int64  `json:"fileSize"`
	PublishedAt string `json:"publishedAt"`
	UpdatedAt   string `json:"updatedAt"`
}

type upstreamReleaseEnvelope struct {
	Items []upstreamReleaseEntry `json:"items"`
}

type downloadCache struct {
	mu        sync.Mutex
	items     []DownloadItem
	expiresAt time.Time
}

var globalDownloadCache = &downloadCache{}

func resetDownloadCacheForTest() {
	globalDownloadCache.mu.Lock()
	globalDownloadCache.items = nil
	globalDownloadCache.expiresAt = time.Time{}
	globalDownloadCache.mu.Unlock()
}

func registerDownloadRoutes(r *gin.Engine) {
	r.GET("/api/downloads", handleGetDownloads)
	r.GET("/downloads.json", handleGetDownloads)
}

func downloadReleasesFeedURL() string {
	if raw := strings.TrimSpace(os.Getenv("DOWNLOAD_RELEASES_FEED_URL")); raw != "" {
		return raw
	}
	return defaultDownloadReleasesFeedURL
}

func setNoCacheHeaders(c *gin.Context) {
	c.Header("Content-Type", "application/json; charset=utf-8")
	c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
	c.Header("Pragma", "no-cache")
}

func handleGetDownloads(c *gin.Context) {
	setNoCacheHeaders(c)

	forceRefresh := c.Query("refresh") == "1" || strings.EqualFold(c.Query("refresh"), "true")
	now := time.Now()

	globalDownloadCache.mu.Lock()
	if !forceRefresh && len(globalDownloadCache.items) > 0 && now.Before(globalDownloadCache.expiresAt) {
		cached := make([]DownloadItem, len(globalDownloadCache.items))
		copy(cached, globalDownloadCache.items)
		globalDownloadCache.mu.Unlock()
		c.JSON(http.StatusOK, downloadReleasesResponse{Items: cached})
		return
	}

	items, okCount := fetchAllDownloadChannels(c.Request.Context(), downloadReleasesFeedURL())
	if okCount == 0 {
		globalDownloadCache.mu.Unlock()
		c.JSON(http.StatusBadGateway, gin.H{
			"success": false,
			"message": "获取最新版本失败，请稍后重试",
		})
		return
	}

	cached := make([]DownloadItem, len(items))
	copy(cached, items)
	globalDownloadCache.items = cached
	globalDownloadCache.expiresAt = time.Now().Add(downloadReleasesCacheTTL)
	globalDownloadCache.mu.Unlock()

	c.JSON(http.StatusOK, downloadReleasesResponse{Items: items})
}

func fetchAllDownloadChannels(parentCtx context.Context, feedBaseURL string) ([]DownloadItem, int) {
	type result struct {
		idx  int
		item *DownloadItem
	}

	results := make([]*DownloadItem, len(downloadChannels))
	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0

	client := &http.Client{Timeout: downloadReleasesFetchTimeout}

	for i, ch := range downloadChannels {
		wg.Add(1)
		go func(idx int, spec downloadChannelSpec) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(parentCtx, downloadReleasesFetchTimeout)
			defer cancel()

			item, ok := fetchSingleDownloadChannel(ctx, client, feedBaseURL, spec)
			if !ok {
				return
			}
			mu.Lock()
			results[idx] = item
			okCount++
			mu.Unlock()
		}(i, ch)
	}
	wg.Wait()

	items := make([]DownloadItem, 0, okCount)
	for _, it := range results {
		if it != nil {
			items = append(items, *it)
		}
	}
	return items, okCount
}

func fetchSingleDownloadChannel(
	ctx context.Context,
	client *http.Client,
	feedBaseURL string,
	spec downloadChannelSpec,
) (*DownloadItem, bool) {
	parsed, err := url.Parse(feedBaseURL)
	if err != nil {
		return nil, false
	}
	q := parsed.Query()
	q.Set("type", spec.ReleaseType)
	parsed.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, false
	}

	var env upstreamReleaseEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, false
	}
	if len(env.Items) == 0 {
		return nil, false
	}
	entry := env.Items[0]
	dlURL := strings.TrimSpace(entry.DownloadURL)
	if !isValidDownloadHTTPURL(dlURL) {
		return nil, false
	}

	sizeBytes := entry.Size
	if sizeBytes <= 0 {
		sizeBytes = entry.FileSize
	}

	dateSource := strings.TrimSpace(entry.PublishedAt)
	if dateSource == "" {
		dateSource = strings.TrimSpace(entry.UpdatedAt)
	}

	return &DownloadItem{
		Key:       spec.Key,
		Version:   strings.TrimSpace(entry.Version),
		Size:      formatDownloadSize(sizeBytes),
		UpdatedAt: formatDownloadDate(dateSource),
		URL:       dlURL,
	}, true
}

func isValidDownloadHTTPURL(raw string) bool {
	if raw == "" || strings.ContainsAny(raw, " \t\r\n\\") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return u.User == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

func formatDownloadDate(raw string) string {
	if raw == "" {
		return ""
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.Format("2006-01-02")
		}
	}
	if len(raw) >= 10 && raw[4] == '-' && raw[7] == '-' {
		return raw[:10]
	}
	return ""
}

func formatDownloadSize(bytes int64) string {
	if bytes <= 0 {
		return ""
	}
	const mb = 1024 * 1024
	if bytes >= mb {
		return fmt.Sprintf("%.1f MB", float64(bytes)/float64(mb))
	}
	const kb = 1024
	if bytes >= kb {
		return fmt.Sprintf("%.0f KB", float64(bytes)/float64(kb))
	}
	return fmt.Sprintf("%d B", bytes)
}
