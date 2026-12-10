package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestSourceAssetsAreOwnedAndBothReferenceFormatsResolve(t *testing.T) {
	previous := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	model.DB = db
	t.Cleanup(func() { model.DB = previous; _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.SourceAsset{}, &model.Asset{}))
	item := &model.SourceAsset{UserID: 11, Name: "owned.png", AssetType: model.AssetTypeImage, SourceURL: "https://mock.invalid/owned.png"}
	require.NoError(t, item.Insert())
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("id", 22) })
	r.GET("/pg/source-assets", ListSourceAssets)
	r.GET("/pg/source-assets/:id", GetSourceAsset)
	r.DELETE("/pg/source-assets/:id", DeleteSourceAsset)
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(method, fmt.Sprintf("/pg/source-assets/%d", item.ID), nil))
		assert.Equal(t, http.StatusNotFound, rec.Code)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/pg/source-assets", nil))
	assert.JSONEq(t, `{"assets":[]}`, rec.Body.String())
	for _, ref := range []string{item.RefID, fmt.Sprintf("yun-%d", item.ID)} {
		input := map[string]string{"image": "asset://" + ref}
		data, err := service.ResolveSourceAssetURLs(input, 11)
		require.NoError(t, err)
		assert.JSONEq(t, `{"image":"https://mock.invalid/owned.png"}`, string(data))
		_, err = service.ResolveSourceAssetURLs(input, 22)
		require.Error(t, err)
	}
}
