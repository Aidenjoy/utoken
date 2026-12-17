package middleware

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateVideoTokenRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name       string
		keyType    string
		videoModel string
		video4K    bool
		modelName  string
		resolution string
		wantError  bool
	}{
		{
			name:       "legacy key keeps existing behavior",
			videoModel: "doubao-seedance-2-0",
			modelName:  "another-model",
			resolution: "4k",
		},
		{
			name:      "language key cannot submit video",
			keyType:   model.TokenKeyTypeLanguage,
			modelName: "doubao-seedance-2-0",
			wantError: true,
		},
		{
			name:      "image key cannot submit video",
			keyType:   model.TokenKeyTypeImage,
			modelName: "doubao-seedance-2-0",
			wantError: true,
		},
		{
			name:       "video key rejects another model",
			keyType:    model.TokenKeyTypeVideo,
			videoModel: "doubao-seedance-2-0",
			modelName:  "doubao-seedance-2-5",
			wantError:  true,
		},
		{
			name:       "standard key rejects explicit 4k",
			keyType:    model.TokenKeyTypeVideo,
			videoModel: "doubao-seedance-2-0",
			modelName:  "doubao-seedance-2-0",
			resolution: "4k",
			wantError:  true,
		},
		{
			name:       "standard key accepts omitted resolution",
			keyType:    model.TokenKeyTypeVideo,
			videoModel: "doubao-seedance-2-0",
			modelName:  "doubao-seedance-2-0",
		},
		{
			name:       "standard key accepts ordinary resolution",
			keyType:    model.TokenKeyTypeVideo,
			videoModel: "doubao-seedance-2-0",
			modelName:  "doubao-seedance-2-0",
			resolution: "1080p",
		},
		{
			name:       "4k key rejects omitted resolution",
			keyType:    model.TokenKeyTypeVideo,
			videoModel: "doubao-seedance-2-0",
			video4K:    true,
			modelName:  "doubao-seedance-2-0",
			wantError:  true,
		},
		{
			name:       "4k key rejects ordinary resolution",
			keyType:    model.TokenKeyTypeVideo,
			videoModel: "doubao-seedance-2-0",
			video4K:    true,
			modelName:  "doubao-seedance-2-0",
			resolution: "1080p",
			wantError:  true,
		},
		{
			name:       "4k key accepts normalized explicit 4k",
			keyType:    model.TokenKeyTypeVideo,
			videoModel: "doubao-seedance-2-0",
			video4K:    true,
			modelName:  "doubao-seedance-2-0",
			resolution: "  4K  ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Set("token_key_type", tt.keyType)
			ctx.Set("token_video_model", tt.videoModel)
			ctx.Set("token_video_4k", tt.video4K)

			err := validateVideoTokenRequest(ctx, tt.modelName, tt.resolution)
			if tt.wantError {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

// TestValidateVideoTokenRequestChannelBoundKey 锁定渠道型视频 Key（未绑定单一模型）
// 的运行时契约：未绑定渠道报 ErrTokenChannelBindingRequired；已绑定则模型
// 跟随渠道、不锁 4K 档位（分辨率由分发层按渠道能力逐请求校验）。
func TestValidateVideoTokenRequestChannelBoundKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	model.InitCol()
	require.NoError(t, model.DB.AutoMigrate(&model.Channel{}))

	savedCache := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() {
		common.MemoryCacheEnabled = savedCache
		model.DB.Exec("DELETE FROM channels")
	})

	mappingJSON, err := common.Marshal(map[string]string{"doubao-seedance-2-0": "doubao-seedance-2-0-upstream"})
	require.NoError(t, err)
	settingJSON, err := common.Marshal(dto.ChannelSettings{
		ModelRouteConfigs: map[string]dto.ChannelModelRouteConfig{
			"doubao-seedance-2-0": {},
		},
	})
	require.NoError(t, err)
	require.NoError(t, model.DB.Create(&model.Channel{
		Id: 1, Name: "video-channel", Key: "sk-test", Status: common.ChannelStatusEnabled,
		Models:       "doubao-seedance-2-0",
		ModelMapping: common.GetPointer(string(mappingJSON)),
		Setting:      common.GetPointer(string(settingJSON)),
	}).Error)
	require.NoError(t, model.DB.Create(&model.Channel{
		Id: 2, Name: "video-channel-disabled", Key: "sk-test", Status: common.ChannelStatusManuallyDisabled,
		Models: "doubao-seedance-2-0",
	}).Error)

	newContext := func(channelId int) *gin.Context {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Set("token_key_type", model.TokenKeyTypeVideo)
		ctx.Set("token_video_model", "")
		ctx.Set("token_video_4k", false)
		ctx.Set("token_channel_id", channelId)
		return ctx
	}

	// 未绑定渠道的 Key 不能回落平台默认路由，必须提示先绑定。
	err = validateVideoTokenRequest(newContext(0), "doubao-seedance-2-0", "")
	assert.ErrorIs(t, err, service.ErrTokenChannelBindingRequired)

	tests := []struct {
		name       string
		channelId  int
		modelName  string
		resolution string
		wantError  bool
	}{
		{name: "bound key accepts omitted resolution", channelId: 1, modelName: "doubao-seedance-2-0"},
		{name: "bound key accepts ordinary resolution", channelId: 1, modelName: "doubao-seedance-2-0", resolution: "1080p"},
		{name: "bound key does not lock out 4k", channelId: 1, modelName: "doubao-seedance-2-0", resolution: "4k"},
		{name: "model absent from channel rejected", channelId: 1, modelName: "doubao-seedance-2-5", wantError: true},
		{name: "non video model rejected", channelId: 1, modelName: "gpt-4o", wantError: true},
		{name: "missing channel rejected", channelId: 999, modelName: "doubao-seedance-2-0", wantError: true},
		{name: "disabled channel rejected", channelId: 2, modelName: "doubao-seedance-2-0", wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateVideoTokenRequest(newContext(tt.channelId), tt.modelName, tt.resolution)
			if tt.wantError {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}
