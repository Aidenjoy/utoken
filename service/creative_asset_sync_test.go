package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestCreativeVideoAssetResolutionUsesOwnedServiceCopy(t *testing.T) {
	t.Setenv("CREATIVE_MODEL_ALLOW_LOOPBACK", "true")
	previous := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	model.DB = db
	t.Cleanup(func() { model.DB = previous; _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.SourceAsset{}, &model.Asset{}))
	source := &model.SourceAsset{UserID: 12, Name: "clip.mp4", AssetType: model.AssetTypeVideo, SourceURL: "https://mock.invalid/clip.mp4"}
	require.NoError(t, source.Insert())

	var posts atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer mock-key", r.Header.Get("Authorization"))
		switch {
		case r.Method == "POST" && r.URL.Path == "/api/assets/upload":
			posts.Add(1)
			_, _ = fmt.Fprint(w, `{"code":0,"data":{"Id":"up-clip"}}`)
		case r.Method == "GET" && r.URL.Path == "/api/assets/up-clip":
			_, _ = fmt.Fprint(w, `{"code":0,"data":{"Status":"Active"}}`)
		default:
			t.Errorf("unexpected Mock request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	cfg := modelclient.Config{ServiceID: 2, CredentialVersion: 1, BaseURL: upstream.URL + "/v1", APIKey: "mock-key"}
	input := map[string]string{"url": "asset://" + source.RefID}
	_, err = ResolveCreativeVideoAssets(context.Background(), 18, cfg, input)
	require.Error(t, err)
	assert.Zero(t, posts.Load())

	_, err = ResolveCreativeVideoAssets(context.Background(), 12, cfg, input)
	require.ErrorIs(t, err, ErrCreativeAssetNotReady)

	input["url"] = fmt.Sprintf("asset://yun-%d", source.ID)
	body, err := ResolveCreativeVideoAssets(context.Background(), 12, cfg, input)
	require.NoError(t, err)
	assert.JSONEq(t, `{"url":"asset://up-clip"}`, string(body))
	assert.EqualValues(t, 1, posts.Load())
	cfg.CredentialVersion++
	_, err = ResolveCreativeVideoAssets(context.Background(), 12, cfg, input)
	require.Error(t, err)
}
