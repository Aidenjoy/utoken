package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestDesktopArkAssetListReusesTokenAndHidesForeignAssets(t *testing.T) {
	previous := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	model.DB = db
	t.Cleanup(func() { model.DB = previous; _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.DesktopAuthSession{}, &model.Asset{}, &model.AssetGroup{}))
	user := model.User{Username: "desktop-asset", Status: common.UserStatusEnabled, Role: common.RoleCommonUser}
	require.NoError(t, db.Create(&user).Error)
	secret, err := desktopRandom()
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.DesktopAuthSession{Digest: desktopDigest(secret), UserID: user.Id, ExpiresAt: time.Now().Add(time.Hour).Unix()}).Error)
	require.NoError(t, (&model.AssetGroup{UserID: user.Id, GroupID: "owned-group", GroupType: model.AssetGroupTypeDefault}).Insert())
	for _, a := range []*model.Asset{
		{UserID: user.Id, AssetID: "owner-asset", GroupID: "owned-group", AssetType: model.AssetTypeImage, Status: model.AssetStatusActive},
		{UserID: user.Id + 1, AssetID: "foreign-asset", GroupID: "foreign-group", AssetType: model.AssetTypeImage, Status: model.AssetStatusActive},
	} {
		require.NoError(t, a.Insert())
	}
	r := gin.New()
	r.Use(sessions.Sessions("session", cookie.NewStore([]byte("mock-desktop-test"))))
	r.POST("/api/desktop-auth/ark/action", DesktopArkAssetAuth, DesktopArkAssetRequest(), RelayArkAssetAction)
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/desktop-auth/ark/action?Action=ListAssets&Version=2024-01-01", strings.NewReader(`{"Filter":{"GroupType":"AIGC"},"PageNumber":1,"PageSize":10}`))
		req.Header.Set("Authorization", "Bearer "+secret)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "owner-asset")
		assert.NotContains(t, rec.Body.String(), "foreign-asset")
		assert.Contains(t, rec.Body.String(), `"TotalCount":1`)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/desktop-auth/ark/action?Action=GetAsset&Version=2024-01-01", strings.NewReader(`{"Id":"foreign-asset"}`))
	req.Header.Set("Authorization", "Bearer "+secret)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusNotFound, rec.Code)
}
