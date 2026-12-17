package controller

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const controllerVideoModel = "doubao-seedance-2-0"

type videoTokenAPIItem struct {
	ID                 int    `json:"id"`
	Name               string `json:"name"`
	ChannelID          int    `json:"channel_id"`
	KeyType            string `json:"key_type"`
	VideoModel         string `json:"video_model"`
	Video4K            bool   `json:"video_4k"`
	Group              string `json:"group"`
	ModelLimitsEnabled bool   `json:"model_limits_enabled"`
	ModelLimits        string `json:"model_limits"`
}

type videoTokenPage struct {
	Items []videoTokenAPIItem `json:"items"`
}

func setupVideoTokenControllerTest(t *testing.T) *gorm.DB {
	t.Helper()
	db := setupTokenControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Channel{}, &model.Ability{}, &model.Agent{}))
	model.InitCol()
	oldMemoryCache := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() {
		common.MemoryCacheEnabled = oldMemoryCache
	})
	return db
}

func seedVideoTokenUser(t *testing.T, db *gorm.DB, id, role, agentID int) {
	t.Helper()
	require.NoError(t, db.Create(&model.User{
		Id:       id,
		Username: fmt.Sprintf("video-token-user-%d", id),
		AffCode:  fmt.Sprintf("video-token-aff-%d", id),
		Role:     role,
		Status:   common.UserStatusEnabled,
		Group:    "default",
		AgentId:  agentID,
	}).Error)
}

func videoTokenChannelSetting(t *testing.T, modelName string, priority *int, supports4K bool) string {
	t.Helper()
	payload, err := common.Marshal(dto.ChannelSettings{
		ModelRouteConfigs: map[string]dto.ChannelModelRouteConfig{
			modelName: {Priority: priority, Supports4K: supports4K},
		},
	})
	require.NoError(t, err)
	return string(payload)
}

func seedVideoTokenChannel(t *testing.T, db *gorm.DB, id int, priority *int, supports4K bool) {
	t.Helper()
	seedVideoTokenModelChannel(t, db, id, controllerVideoModel, priority, supports4K)
}

func seedVideoTokenModelChannel(t *testing.T, db *gorm.DB, id int, modelName string, priority *int, supports4K bool) {
	t.Helper()
	mappingPayload, err := common.Marshal(map[string]string{modelName: modelName + "-upstream"})
	require.NoError(t, err)
	mapping := string(mappingPayload)
	otherSettings, err := common.Marshal(dto.ChannelOtherSettings{AssetUploadProtocol: dto.AssetUploadProtocolRelay})
	require.NoError(t, err)
	setting := videoTokenChannelSetting(t, modelName, priority, supports4K)
	require.NoError(t, db.Create(&model.Channel{
		Id:            id,
		Name:          fmt.Sprintf("video-token-channel-%d", id),
		Key:           "sk-video-token-test",
		Status:        common.ChannelStatusEnabled,
		Group:         "default",
		Models:        modelName,
		ModelMapping:  &mapping,
		Setting:       &setting,
		OtherSettings: string(otherSettings),
	}).Error)
	require.NoError(t, db.Create(&model.Ability{
		Group:     "default",
		Model:     modelName,
		ChannelId: id,
		Enabled:   true,
	}).Error)
}

func videoTokenPriority(value int) *int {
	return &value
}

func createVideoToken(t *testing.T, userID int, body map[string]any) videoTokenAPIItem {
	t.Helper()
	ctx, recorder := newAuthenticatedContext(t, http.MethodPost, "/api/token/", body, userID)
	AddToken(ctx)
	response := decodeAPIResponse(t, recorder)
	require.True(t, response.Success, response.Message)
	var item videoTokenAPIItem
	require.NoError(t, common.Unmarshal(response.Data, &item))
	return item
}

func loadVideoToken(t *testing.T, db *gorm.DB, id int) model.Token {
	t.Helper()
	var token model.Token
	require.NoError(t, db.First(&token, id).Error)
	return token
}

func TestAddVideoTokenCreatesSnapshotAndIgnoresInjectedRouting(t *testing.T) {
	db := setupVideoTokenControllerTest(t)
	seedVideoTokenUser(t, db, 1, common.RoleCommonUser, 0)
	seedVideoTokenChannel(t, db, 1, videoTokenPriority(80), false)
	seedVideoTokenChannel(t, db, 2, videoTokenPriority(20), true)

	created := createVideoToken(t, 1, map[string]any{
		"name":                 "standard-video",
		"key_type":             model.TokenKeyTypeVideo,
		"video_model":          controllerVideoModel,
		"video_4k":             false,
		"channel_id":           999,
		"model_limits_enabled": false,
		"model_limits":         "gpt-4o,doubao-seedance-2-5",
		"group":                "default",
		"expired_time":         -1,
		"unlimited_quota":      true,
	})
	assert.Zero(t, created.ChannelID, "ordinary create response must hide channel")
	stored := loadVideoToken(t, db, created.ID)
	assert.Equal(t, 1, stored.ChannelId)
	assert.Equal(t, model.TokenKeyTypeVideo, stored.KeyType)
	assert.Equal(t, controllerVideoModel, stored.VideoModel)
	assert.False(t, stored.Video4K)
	assert.True(t, stored.ModelLimitsEnabled)
	assert.Equal(t, controllerVideoModel, stored.ModelLimits)

	// 创建后优先级变化只影响新 Key，不回写已有 Key 的渠道快照。
	newSetting := videoTokenChannelSetting(t, controllerVideoModel, videoTokenPriority(10), false)
	require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", 1).Update("setting", newSetting).Error)
	second := createVideoToken(t, 1, map[string]any{
		"name":            "after-priority-change",
		"key_type":        model.TokenKeyTypeVideo,
		"video_model":     controllerVideoModel,
		"group":           "default",
		"expired_time":    -1,
		"unlimited_quota": true,
	})
	assert.Equal(t, 2, loadVideoToken(t, db, second.ID).ChannelId)
	assert.Equal(t, 1, loadVideoToken(t, db, created.ID).ChannelId)
}

func TestAddVideoTokenAsAdminUsesTargetUserPermissions(t *testing.T) {
	db := setupVideoTokenControllerTest(t)
	seedVideoTokenUser(t, db, 10, common.RoleAdminUser, 0)
	seedVideoTokenUser(t, db, 2, common.RoleCommonUser, 1)
	require.NoError(t, db.Create(&model.Agent{
		Id:             1,
		UserId:         99,
		ModelDiscounts: `{"doubao-seedance-2-0":0.8}`,
		Status:         model.AgentStatusEnabled,
	}).Error)
	seedVideoTokenChannel(t, db, 1, videoTokenPriority(8), true)
	seedVideoTokenModelChannel(t, db, 2, "doubao-seedance-2-5", videoTokenPriority(1), true)

	deniedCtx, deniedRecorder := newAuthenticatedContext(t, http.MethodPost, "/api/token/", map[string]any{
		"user_id":         2,
		"name":            "outside-agent-allowlist",
		"key_type":        model.TokenKeyTypeVideo,
		"video_model":     "doubao-seedance-2-5",
		"group":           "default",
		"expired_time":    -1,
		"unlimited_quota": true,
	}, 10)
	AddToken(deniedCtx)
	assert.False(t, decodeAPIResponse(t, deniedRecorder).Success)
	var deniedCount int64
	require.NoError(t, db.Model(&model.Token{}).Where("user_id = ?", 2).Count(&deniedCount).Error)
	assert.Zero(t, deniedCount)

	created := createVideoToken(t, 10, map[string]any{
		"user_id":         2,
		"name":            "target-user-video",
		"key_type":        model.TokenKeyTypeVideo,
		"video_model":     controllerVideoModel,
		"video_4k":        true,
		"group":           "default",
		"expired_time":    -1,
		"unlimited_quota": true,
	})
	assert.Equal(t, 1, created.ChannelID, "admin response keeps channel visible")
	stored := loadVideoToken(t, db, created.ID)
	assert.Equal(t, 2, stored.UserId)
	assert.Equal(t, controllerVideoModel, stored.ModelLimits)
}

func TestVideoTokenResponsesHideChannelFromOrdinaryUsers(t *testing.T) {
	db := setupVideoTokenControllerTest(t)
	seedVideoTokenUser(t, db, 1, common.RoleCommonUser, 0)
	seedVideoTokenUser(t, db, 10, common.RoleAdminUser, 0)
	token := seedToken(t, db, 1, "masked-video", "video-token-key-123456")
	require.NoError(t, db.Model(token).Updates(map[string]any{
		"key_type":             model.TokenKeyTypeVideo,
		"video_model":          controllerVideoModel,
		"video_4k":             false,
		"channel_id":           7,
		"model_limits_enabled": true,
		"model_limits":         controllerVideoModel,
	}).Error)

	t.Run("list", func(t *testing.T) {
		ctx, recorder := newAuthenticatedContext(t, http.MethodGet, "/api/token/?p=1&size=10", nil, 1)
		GetAllTokens(ctx)
		response := decodeAPIResponse(t, recorder)
		require.True(t, response.Success, response.Message)
		var page videoTokenPage
		require.NoError(t, common.Unmarshal(response.Data, &page))
		require.Len(t, page.Items, 1)
		assert.Zero(t, page.Items[0].ChannelID)
	})

	t.Run("search", func(t *testing.T) {
		ctx, recorder := newAuthenticatedContext(t, http.MethodGet, "/api/token/search?keyword=masked-video&p=1&size=10", nil, 1)
		SearchTokens(ctx)
		response := decodeAPIResponse(t, recorder)
		require.True(t, response.Success, response.Message)
		var page videoTokenPage
		require.NoError(t, common.Unmarshal(response.Data, &page))
		require.Len(t, page.Items, 1)
		assert.Zero(t, page.Items[0].ChannelID)
	})

	t.Run("detail and admin visibility", func(t *testing.T) {
		for _, testCase := range []struct {
			userID      int
			wantChannel int
		}{{userID: 1, wantChannel: 0}, {userID: 10, wantChannel: 7}} {
			ctx, recorder := newAuthenticatedContext(t, http.MethodGet, "/api/token/"+strconv.Itoa(token.Id), nil, testCase.userID)
			ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(token.Id)}}
			GetToken(ctx)
			response := decodeAPIResponse(t, recorder)
			require.True(t, response.Success, response.Message)
			var item videoTokenAPIItem
			require.NoError(t, common.Unmarshal(response.Data, &item))
			assert.Equal(t, testCase.wantChannel, item.ChannelID)
		}
	})

	t.Run("ordinary update masks channel and preserves video configuration", func(t *testing.T) {
		ctx, recorder := newAuthenticatedContext(t, http.MethodPut, "/api/token/", map[string]any{
			"id":                   token.Id,
			"name":                 "ordinary-update",
			"status":               common.TokenStatusEnabled,
			"expired_time":         -1,
			"unlimited_quota":      true,
			"key_type":             model.TokenKeyTypeLanguage,
			"video_model":          "doubao-seedance-2-5",
			"video_4k":             true,
			"channel_id":           99,
			"group":                "vip",
			"model_limits_enabled": false,
			"model_limits":         "gpt-4o,doubao-seedance-2-5",
		}, 1)
		UpdateToken(ctx)
		response := decodeAPIResponse(t, recorder)
		require.True(t, response.Success, response.Message)
		var item videoTokenAPIItem
		require.NoError(t, common.Unmarshal(response.Data, &item))
		assert.Zero(t, item.ChannelID)

		stored := loadVideoToken(t, db, token.Id)
		assert.Equal(t, "ordinary-update", stored.Name)
		assert.Equal(t, model.TokenKeyTypeVideo, stored.KeyType)
		assert.Equal(t, controllerVideoModel, stored.VideoModel)
		assert.False(t, stored.Video4K)
		assert.Equal(t, "default", stored.Group)
		assert.Equal(t, 7, stored.ChannelId)
		assert.True(t, stored.ModelLimitsEnabled)
		assert.Equal(t, controllerVideoModel, stored.ModelLimits)
	})

	t.Run("ordinary user cannot reassign channel", func(t *testing.T) {
		ctx, recorder := newAuthenticatedContext(t, http.MethodPut, "/api/token/?channel_only=true", map[string]any{
			"id":              token.Id,
			"channel_id":      99,
			"unlimited_quota": true,
			"expired_time":    -1,
		}, 1)
		UpdateToken(ctx)
		assert.False(t, decodeAPIResponse(t, recorder).Success)
		assert.Equal(t, 7, loadVideoToken(t, db, token.Id).ChannelId)
	})
}

func TestAdminVideoTokenReassignmentChecksCapabilities(t *testing.T) {
	db := setupVideoTokenControllerTest(t)
	seedVideoTokenUser(t, db, 1, common.RoleCommonUser, 0)
	seedVideoTokenUser(t, db, 10, common.RoleAdminUser, 0)
	seedVideoTokenChannel(t, db, 1, nil, false)
	seedVideoTokenChannel(t, db, 2, nil, true)
	seedVideoTokenChannel(t, db, 3, nil, true)
	token := seedToken(t, db, 1, "reassign-video", "reassign-video-key-123")
	require.NoError(t, db.Model(token).Updates(map[string]any{
		"key_type":             model.TokenKeyTypeVideo,
		"video_model":          controllerVideoModel,
		"video_4k":             true,
		"channel_id":           2,
		"model_limits_enabled": true,
		"model_limits":         controllerVideoModel,
	}).Error)

	deniedCtx, deniedRecorder := newAuthenticatedContext(t, http.MethodPut, "/api/token/?channel_only=true", map[string]any{
		"id":              token.Id,
		"channel_id":      1,
		"unlimited_quota": true,
		"expired_time":    -1,
	}, 10)
	UpdateToken(deniedCtx)
	assert.False(t, decodeAPIResponse(t, deniedRecorder).Success)
	assert.Equal(t, 2, loadVideoToken(t, db, token.Id).ChannelId)

	allowedCtx, allowedRecorder := newAuthenticatedContext(t, http.MethodPut, "/api/token/?channel_only=true", map[string]any{
		"id":              token.Id,
		"channel_id":      3,
		"unlimited_quota": true,
		"expired_time":    -1,
	}, 10)
	UpdateToken(allowedCtx)
	response := decodeAPIResponse(t, allowedRecorder)
	require.True(t, response.Success, response.Message)
	var item videoTokenAPIItem
	require.NoError(t, common.Unmarshal(response.Data, &item))
	assert.Equal(t, 3, item.ChannelID)
	assert.Equal(t, 3, loadVideoToken(t, db, token.Id).ChannelId)
}

// TestAddChannelBoundVideoTokenPermissions 锁定「按渠道创建」的权限矩阵：
// 普通用户仍必须选模型且注入的 channel_id 被忽略；超管可不选模型创建
// （未指定渠道时保持未绑定），也可显式指定渠道（含单模型 Key 手动选路）。
func TestAddChannelBoundVideoTokenPermissions(t *testing.T) {
	db := setupVideoTokenControllerTest(t)
	seedVideoTokenUser(t, db, 1, common.RoleCommonUser, 0)
	seedVideoTokenUser(t, db, 10, common.RoleAdminUser, 0)
	seedVideoTokenChannel(t, db, 1, videoTokenPriority(80), false)
	seedVideoTokenChannel(t, db, 2, videoTokenPriority(20), true)
	seedVideoTokenModelChannel(t, db, 3, "gpt-4o", videoTokenPriority(50), false)

	baseBody := func() map[string]any {
		return map[string]any{
			"name":            "channel-bound",
			"key_type":        model.TokenKeyTypeVideo,
			"group":           "default",
			"expired_time":    -1,
			"unlimited_quota": true,
		}
	}

	t.Run("ordinary user still requires a model", func(t *testing.T) {
		deniedCtx, deniedRecorder := newAuthenticatedContext(t, http.MethodPost, "/api/token/", baseBody(), 1)
		AddToken(deniedCtx)
		assert.False(t, decodeAPIResponse(t, deniedRecorder).Success)
	})

	t.Run("admin without model and channel stays unbound", func(t *testing.T) {
		created := createVideoToken(t, 10, baseBody())
		stored := loadVideoToken(t, db, created.ID)
		assert.Zero(t, stored.ChannelId)
		assert.Empty(t, stored.VideoModel)
		assert.False(t, stored.Video4K)
		assert.False(t, stored.ModelLimitsEnabled)
		assert.Empty(t, stored.ModelLimits)
	})

	t.Run("admin binds explicit channel without model", func(t *testing.T) {
		body := baseBody()
		body["channel_id"] = 2
		created := createVideoToken(t, 10, body)
		assert.Equal(t, 2, created.ChannelID)
		stored := loadVideoToken(t, db, created.ID)
		assert.Equal(t, 2, stored.ChannelId)
		assert.Empty(t, stored.VideoModel)
		assert.False(t, stored.ModelLimitsEnabled)
	})

	t.Run("admin can create channel-bound key for target user", func(t *testing.T) {
		body := baseBody()
		body["user_id"] = 1
		body["channel_id"] = 1
		created := createVideoToken(t, 10, body)
		stored := loadVideoToken(t, db, created.ID)
		assert.Equal(t, 1, stored.UserId)
		assert.Equal(t, 1, stored.ChannelId)
	})

	t.Run("admin explicit channel overrides auto match for single model", func(t *testing.T) {
		body := baseBody()
		body["video_model"] = controllerVideoModel
		body["channel_id"] = 2
		created := createVideoToken(t, 10, body)
		stored := loadVideoToken(t, db, created.ID)
		assert.Equal(t, 2, stored.ChannelId)
		assert.True(t, stored.ModelLimitsEnabled)
		assert.Equal(t, controllerVideoModel, stored.ModelLimits)
	})

	t.Run("channel without video models rejected for channel-bound key", func(t *testing.T) {
		body := baseBody()
		body["channel_id"] = 3
		deniedCtx, deniedRecorder := newAuthenticatedContext(t, http.MethodPost, "/api/token/", body, 10)
		AddToken(deniedCtx)
		assert.False(t, decodeAPIResponse(t, deniedRecorder).Success)
	})

	t.Run("ordinary user injected channel still ignored", func(t *testing.T) {
		body := baseBody()
		body["video_model"] = controllerVideoModel
		body["channel_id"] = 2
		created := createVideoToken(t, 1, body)
		assert.Equal(t, 1, loadVideoToken(t, db, created.ID).ChannelId)
	})
}

// TestChannelBoundVideoTokenUpdateAndRebind 锁定渠道型 Key 的后续管理契约：
// 普通用户编辑不得启用模型白名单或改绑定；超管行内改派只要求渠道有可用视频模型。
func TestChannelBoundVideoTokenUpdateAndRebind(t *testing.T) {
	db := setupVideoTokenControllerTest(t)
	seedVideoTokenUser(t, db, 1, common.RoleCommonUser, 0)
	seedVideoTokenUser(t, db, 10, common.RoleAdminUser, 0)
	seedVideoTokenChannel(t, db, 1, nil, false)
	seedVideoTokenChannel(t, db, 2, nil, true)
	token := seedToken(t, db, 1, "channel-type", "channel-type-key-12345")
	require.NoError(t, db.Model(token).Updates(map[string]any{
		"key_type":   model.TokenKeyTypeVideo,
		"channel_id": 1,
	}).Error)

	ctx, recorder := newAuthenticatedContext(t, http.MethodPut, "/api/token/", map[string]any{
		"id":                   token.Id,
		"name":                 "renamed",
		"status":               common.TokenStatusEnabled,
		"expired_time":         -1,
		"unlimited_quota":      true,
		"model_limits_enabled": true,
		"model_limits":         "gpt-4o",
		"channel_id":           2,
	}, 1)
	UpdateToken(ctx)
	require.True(t, decodeAPIResponse(t, recorder).Success)
	stored := loadVideoToken(t, db, token.Id)
	assert.False(t, stored.ModelLimitsEnabled)
	assert.Empty(t, stored.ModelLimits)
	assert.Equal(t, 1, stored.ChannelId)

	rebindCtx, rebindRecorder := newAuthenticatedContext(t, http.MethodPut, "/api/token/?channel_only=true", map[string]any{
		"id":              token.Id,
		"channel_id":      2,
		"unlimited_quota": true,
		"expired_time":    -1,
	}, 10)
	UpdateToken(rebindCtx)
	require.True(t, decodeAPIResponse(t, rebindRecorder).Success)
	assert.Equal(t, 2, loadVideoToken(t, db, token.Id).ChannelId)
}

// TestGetVideoKeyChannelsAdminOnly 锁定渠道候选接口的权限与输出口径：
// 普通用户拒绝；超管拿到可绑定渠道及其视频模型，不含进价/路由细节。
func TestGetVideoKeyChannelsAdminOnly(t *testing.T) {
	db := setupVideoTokenControllerTest(t)
	seedVideoTokenUser(t, db, 1, common.RoleCommonUser, 0)
	seedVideoTokenUser(t, db, 10, common.RoleAdminUser, 0)
	seedVideoTokenChannel(t, db, 1, videoTokenPriority(5), false)

	deniedCtx, deniedRecorder := newAuthenticatedContext(t, http.MethodGet, "/api/token/video-channels", nil, 1)
	GetVideoKeyChannels(deniedCtx)
	assert.False(t, decodeAPIResponse(t, deniedRecorder).Success)

	ctx, recorder := newAuthenticatedContext(t, http.MethodGet, "/api/token/video-channels?group=default", nil, 10)
	GetVideoKeyChannels(ctx)
	response := decodeAPIResponse(t, recorder)
	require.True(t, response.Success, response.Message)
	var options []service.VideoKeyChannelOption
	require.NoError(t, common.Unmarshal(response.Data, &options))
	require.Len(t, options, 1)
	assert.Equal(t, 1, options[0].Id)
	assert.Equal(t, []string{controllerVideoModel}, options[0].Models)
}
