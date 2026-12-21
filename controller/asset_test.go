package controller

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/QuantumNous/new-api/model"
)

func TestIsOwnTOSURL(t *testing.T) {
	t.Setenv("TOS_ACCESS_KEY", "ak")
	t.Setenv("TOS_SECRET_KEY", "sk")
	t.Setenv("TOS_BUCKET", "my-bucket")
	t.Setenv("TOS_ENDPOINT", "https://tos-cn-beijing.volces.com")

	tests := []struct {
		name string
		url  string
		want bool
	}{
		{
			name: "own bucket object",
			url:  "https://my-bucket.tos-cn-beijing.volces.com/2026-09-03/1_assets/asset1.png",
			want: true,
		},
		{
			name: "upstream signed bucket",
			url:  "https://upstream-bucket.tos-1az-front.example.com/x.png?Signature=abc",
			want: false,
		},
		{
			name: "bucket name as path prefix only",
			url:  "https://other-host.example.com/my-bucket.tos-cn-beijing.volces.com/x.png",
			want: false,
		},
		{
			name: "empty url",
			url:  "",
			want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isOwnTOSURL(tt.url))
		})
	}
}

func TestIsOwnTOSURLUnconfigured(t *testing.T) {
	t.Setenv("TOS_ACCESS_KEY", "")
	t.Setenv("TOS_SECRET_KEY", "")
	t.Setenv("TOS_BUCKET", "")
	// 未配置 TOS 时任何地址都不算自有地址（mirror 会直接跳过）
	assert.False(t, isOwnTOSURL("https://my-bucket.tos-cn-beijing.volces.com/x.png"))
}

func TestAssetPreviewExt(t *testing.T) {
	tests := []struct {
		name      string
		assetType string
		remoteURL string
		want      string
	}{
		{
			name:      "path extension wins",
			assetType: model.AssetTypeImage,
			remoteURL: "https://cdn.example.com/dir/face.webp?X-Expires=1",
			want:      ".webp",
		},
		{
			name:      "video fallback",
			assetType: model.AssetTypeVideo,
			remoteURL: "https://cdn.example.com/dir/signed",
			want:      ".mp4",
		},
		{
			name:      "audio fallback",
			assetType: model.AssetTypeAudio,
			remoteURL: "https://cdn.example.com/dir/signed",
			want:      ".mp3",
		},
		{
			name:      "image fallback",
			assetType: model.AssetTypeImage,
			remoteURL: "https://cdn.example.com/dir/signed",
			want:      ".png",
		},
		{
			name:      "oversized extension ignored",
			assetType: model.AssetTypeImage,
			remoteURL: "https://cdn.example.com/dir/file.abcdefghi",
			want:      ".png",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := &model.Asset{AssetType: tt.assetType}
			got := assetPreviewExt(a, tt.remoteURL)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestShouldRefreshAssetStatus(t *testing.T) {
	now := time.Now().Unix()
	tests := []struct {
		name  string
		asset *model.Asset
		want  bool
	}{
		{
			name:  "pending is refreshed",
			asset: &model.Asset{ID: 900001, Status: model.AssetStatusPending},
			want:  true,
		},
		{
			name:  "active is never refreshed",
			asset: &model.Asset{ID: 900002, Status: model.AssetStatusActive},
			want:  false,
		},
		{
			name:  "recent failed waits for the recheck window",
			asset: &model.Asset{ID: 900003, Status: model.AssetStatusFailed, UpdatedAt: now},
			want:  false,
		},
		{
			name:  "stale failed is rechecked",
			asset: &model.Asset{ID: 900004, Status: model.AssetStatusFailed, UpdatedAt: now - model.AssetFailedRecheckSeconds - 1},
			want:  true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, shouldRefreshAssetStatus(tt.asset))
		})
	}
}

// TestRefreshAssetStatusesSelfHealsFailedAsset 被上游瞬时故障误判 failed 的素材，
// 低频复查时应自愈；窗口内的 failed 不查上游；复查后仍是终态失败时不改写，
// 否则 updated_at 被刷新会让下一次复查窗口永远等不到。
func TestRefreshAssetStatusesSelfHealsFailedAsset(t *testing.T) {
	db := setupArkAssetControllerDB(t)
	const channelID = 79
	stale := time.Now().Unix() - model.AssetFailedRecheckSeconds - 1

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "asset-healed") {
			_, _ = w.Write([]byte(`{"ResponseMetadata":{},"Result":{"Status":"Active","URL":"https://cdn.example.com/healed.png"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"ResponseMetadata":{},"Result":{"Status":"Failed","Error":{"Code":"InvalidParameter","Message":"still rejected"}}}`))
	}))
	defer srv.Close()
	newArkOfficialChannel(t, db, channelID, srv.URL)

	// 主键显式指定：进程内防抖表按素材 ID 记最近刷新时间，不能与其它用例的自增 ID 撞车。
	seed := func(id int64, assetID string, updatedAt int64) *model.Asset {
		a := &model.Asset{
			ID: id, UserID: 1, ChannelID: channelID, AssetID: assetID, Name: assetID,
			AssetType: model.AssetTypeImage, Status: model.AssetStatusFailed,
			ErrorCode: "UpstreamError", ErrorMsg: "Service temporarily unavailable.",
		}
		require.NoError(t, a.Insert())
		require.NoError(t, db.Model(&model.Asset{}).Where("id = ?", a.ID).Update("updated_at", updatedAt).Error)
		a.UpdatedAt = updatedAt
		return a
	}
	healed := seed(910001, "asset-healed", stale)
	fresh := seed(910002, "asset-fresh", time.Now().Unix())
	terminal := seed(910003, "asset-terminal", stale)

	refreshAssetStatuses([]*model.Asset{healed, fresh, terminal})

	assert.Equal(t, int32(2), hits.Load(), "窗口内的 failed 素材不应向上游复查")

	var gotHealed, gotFresh, gotTerminal model.Asset
	require.NoError(t, db.First(&gotHealed, healed.ID).Error)
	assert.Equal(t, model.AssetStatusActive, gotHealed.Status)
	assert.Empty(t, gotHealed.ErrorCode)
	assert.Empty(t, gotHealed.ErrorMsg)
	assert.Equal(t, "https://cdn.example.com/healed.png", gotHealed.PreviewURL)
	assert.Equal(t, model.AssetStatusActive, healed.Status)

	require.NoError(t, db.First(&gotFresh, fresh.ID).Error)
	assert.Equal(t, model.AssetStatusFailed, gotFresh.Status)

	require.NoError(t, db.First(&gotTerminal, terminal.ID).Error)
	assert.Equal(t, model.AssetStatusFailed, gotTerminal.Status)
	assert.Equal(t, stale, gotTerminal.UpdatedAt, "终态失败复查后不得改写 updated_at")
}
