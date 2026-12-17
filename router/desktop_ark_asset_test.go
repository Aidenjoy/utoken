package router

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestDesktopArkAssetRoute(t *testing.T) {
	previousRedisEnabled := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() { common.RedisEnabled = previousRedisEnabled })
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMainType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "ark.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMainType, previousLogType)
		_ = sqlDB.Close()
	})
	// DesktopCreateDashboardSession runs main's login-verification flow
	// (service.StartLoginVerification), which reads the 2FA/passkey credential
	// tables and then persists the issued session, so the fixture has to carry
	// those tables even though the test itself never configures a second factor.
	require.NoError(t, db.AutoMigrate(
		&model.User{}, &model.DesktopAuthSession{}, &model.AssetGroup{}, &model.Asset{},
		&model.Channel{}, &model.Log{}, &model.OrgMember{},
		&model.TwoFA{}, &model.PasskeyCredential{}, &model.UserSession{}, &model.AuthFlow{},
	))
	owner := model.User{Username: "ark-owner", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default"}
	other := model.User{Username: "ark-other", AffCode: "other", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default"}
	require.NoError(t, db.Create(&owner).Error)
	require.NoError(t, db.Create(&other).Error)
	bearer := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	digest := sha256.Sum256([]byte(bearer))
	require.NoError(t, db.Create(&model.DesktopAuthSession{Digest: hex.EncodeToString(digest[:]), UserID: owner.Id, ExpiresAt: time.Now().Add(time.Hour).Unix()}).Error)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Contains(t, r.Header.Get("Authorization"), "Credential=test-ark-ak/")
		assert.Equal(t, "2024-01-01", r.URL.Query().Get("Version"))
		var req struct{ Id, Name, GroupId string }
		if !assert.NoError(t, common.DecodeJson(r.Body, &req)) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch r.URL.Query().Get("Action") {
		case "CreateAssetGroup":
			assert.Equal(t, "Canvas", req.Name)
			_, _ = w.Write([]byte(`{"Result":{"Id":"canvas-group"}}`))
		case "CreateAsset":
			assert.Equal(t, "canvas-group", req.GroupId)
			_, _ = w.Write([]byte(`{"Result":{"Id":"canvas-asset"}}`))
		case "GetAsset":
			assert.Equal(t, "canvas-asset", req.Id)
			_, _ = w.Write([]byte(`{"Result":{"Status":"Active"}}`))
		default:
			t.Errorf("unexpected upstream Action %q", r.URL.Query().Get("Action"))
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer upstream.Close()
	channel := model.Channel{Id: 42, Name: "desktop-ark", Status: common.ChannelStatusEnabled}
	channel.SetOtherSettings(dto.ChannelOtherSettings{AssetUploadProtocol: dto.AssetUploadProtocolArkOfficial, AssetEndpoint: upstream.URL, AssetAK: "test-ark-ak", AssetSK: "test-ark-sk"})
	require.NoError(t, db.Create(&channel).Error)

	engine := gin.New()
	engine.Use(sessions.Sessions("session", cookie.NewStore([]byte("ark-route-test-secret"))))
	t.Setenv("DESKTOP_ARK_ASSET_CHANNEL_ID", "42")
	SetApiRouter(engine)
	SetArkAssetRouter(engine)
	post := func(path, body, token string, session *http.Cookie, userID string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if session != nil {
			req.AddCookie(session)
		}
		if userID != "" {
			req.Header.Set("New-Api-User", userID)
		}
		out := httptest.NewRecorder()
		engine.ServeHTTP(out, req)
		return out
	}
	const desktop = "/api/desktop-auth/ark/action?Version=2024-01-01&Action="
	const createGroup = `{"Name":"Canvas"}`
	const getGroup = `{"Id":"canvas-group"}`
	assert.Equal(t, http.StatusUnauthorized, post(desktop+"CreateAssetGroup", createGroup, "", nil, "").Code)
	assert.Equal(t, http.StatusUnauthorized, post(desktop+"CreateAssetGroup", createGroup, "sk-not-a-desktop-token", nil, "").Code)
	assert.Equal(t, http.StatusForbidden, post("/?Action=CreateAssetGroup&Version=2024-01-01", createGroup, bearer, nil, "").Code)
	assert.Equal(t, http.StatusBadRequest, post("/api/desktop-auth/ark/action?Action=CreateAssetGroup", createGroup, bearer, nil, "").Code)
	assert.Equal(t, http.StatusRequestEntityTooLarge, post(desktop+"CreateAssetGroup", strings.Repeat("x", (1<<20)+1), bearer, nil, "").Code)

	out := post(desktop+"CreateAssetGroup", createGroup, bearer, nil, "")
	require.Equal(t, http.StatusOK, out.Code, out.Body.String())
	assert.Contains(t, out.Body.String(), `"Id":"canvas-group"`)
	out = post("/api/desktop-auth/session", "", bearer, nil, "")
	require.Equal(t, http.StatusOK, out.Code, out.Body.String())
	cookies := out.Result().Cookies()
	// main replaced the fork's browser session with a dashboard session: one
	// /desktop-auth/session call now lands the HttpOnly refresh cookie plus the
	// script-readable session hint, and keeps the signed "session" cookie the
	// desktop client is contractually required to store (electron/desktop-auth.js
	// picks the Set-Cookie by name). The Ark routes keep authenticating through the
	// desktop bearer credential, so no dashboard cookie is a relay credential.
	names := make([]string, 0, len(cookies))
	var refresh *http.Cookie
	for _, cookie := range cookies {
		names = append(names, cookie.Name)
		if cookie.Name == service.RefreshCookieName {
			refresh = cookie
		}
	}
	assert.ElementsMatch(t, []string{"session", service.RefreshCookieName, service.SessionHintCookieName}, names)
	require.NotNil(t, refresh)
	assert.True(t, refresh.HttpOnly, "the refresh credential must stay unreadable to scripts")
	assert.Equal(t, http.StatusUnauthorized, post(desktop+"ListAssets", `{"PageNumber":1,"PageSize":20}`, "", refresh, strconv.Itoa(owner.Id)).Code)

	out = post(desktop+"CreateAsset", `{"Name":"Frame","GroupId":"canvas-group","URL":"https://example.com/frame.png","AssetType":"Image"}`, bearer, nil, strconv.Itoa(owner.Id))
	require.Equal(t, http.StatusOK, out.Code, out.Body.String())
	assert.Contains(t, out.Body.String(), `"Id":"canvas-asset"`)
	// Ownership follows the presented desktop credential: a forged New-Api-User
	// header cannot widen it, and another user's desktop credential sees nothing.
	out = post(desktop+"ListAssets", `{"Filter":{"GroupType":"AIGC"},"PageNumber":1,"PageSize":20}`, bearer, nil, strconv.Itoa(other.Id))
	require.Equal(t, http.StatusOK, out.Code, out.Body.String())
	assert.Contains(t, out.Body.String(), `"Id":"canvas-asset"`)
	assert.Contains(t, out.Body.String(), `"Status":"Active"`)

	otherCredential := make([]byte, 32)
	for i := range otherCredential {
		otherCredential[i] = byte(i + 1)
	}
	otherBearer := base64.RawURLEncoding.EncodeToString(otherCredential)
	otherDigest := sha256.Sum256([]byte(otherBearer))
	require.NoError(t, db.Create(&model.DesktopAuthSession{
		Digest: hex.EncodeToString(otherDigest[:]), UserID: other.Id, ExpiresAt: time.Now().Add(time.Hour).Unix(),
	}).Error)
	out = post(desktop+"ListAssets", `{"Filter":{"GroupType":"AIGC"},"PageNumber":1,"PageSize":20}`, otherBearer, nil, strconv.Itoa(owner.Id))
	require.Equal(t, http.StatusOK, out.Code, out.Body.String())
	assert.NotContains(t, out.Body.String(), `"Id":"canvas-asset"`, "identity comes from the desktop credential, never from New-Api-User")

	require.NoError(t, db.Model(&channel).Update("status", common.ChannelStatusManuallyDisabled).Error)
	out = post(desktop+"CreateAssetGroup", createGroup, bearer, nil, "")
	assert.Equal(t, http.StatusBadRequest, out.Code)
	assert.Contains(t, out.Body.String(), `"Code":"ChannelBindingRequired"`)
	assert.Equal(t, http.StatusOK, post(desktop+"GetAssetGroup", getGroup, bearer, nil, "").Code)

	require.NoError(t, db.Model(&model.DesktopAuthSession{}).Where("digest = ?", hex.EncodeToString(digest[:])).Update("user_id", other.Id).Error)
	assert.Equal(t, http.StatusNotFound, post(desktop+"GetAssetGroup", getGroup, bearer, nil, "").Code)
	require.NoError(t, db.Delete(&model.DesktopAuthSession{}, "digest = ?", hex.EncodeToString(digest[:])).Error)
	assert.Equal(t, http.StatusUnauthorized, post(desktop+"GetAssetGroup", getGroup, bearer, nil, "").Code)
}
