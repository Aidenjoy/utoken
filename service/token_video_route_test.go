package service

import (
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	videoRouteModel20 = "doubao-seedance-2-0"
	videoRouteModel25 = "doubao-seedance-2-5"
)

type videoRouteChannelFixture struct {
	id            int
	modelName     string
	group         string
	priority      *int
	supports4K    bool
	status        int
	channelType   int
	noProtocol    bool
	noAbility     bool
	noMapping     bool
	noRouteConfig bool
}

func videoRoutePriority(value int) *int {
	return &value
}

func setupVideoRouteTest(t *testing.T) {
	t.Helper()
	model.InitCol()
	require.NoError(t, model.DB.AutoMigrate(&model.User{}, &model.Channel{}, &model.Ability{}, &model.Agent{}, &model.Token{}))

	oldMemoryCache := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() {
		common.MemoryCacheEnabled = oldMemoryCache
	})

	tables := []string{"abilities", "agents", "tokens", "channels", "users"}
	for _, table := range tables {
		require.NoError(t, model.DB.Exec("DELETE FROM "+table).Error)
	}
	t.Cleanup(func() {
		for _, table := range tables {
			_ = model.DB.Exec("DELETE FROM " + table).Error
		}
	})
}

func seedVideoRouteUser(t *testing.T, id int, group string, agentID int) {
	t.Helper()
	if group == "" {
		group = "default"
	}
	user := &model.User{
		Id:       id,
		Username: fmt.Sprintf("video-route-user-%d", id),
		Role:     common.RoleCommonUser,
		Status:   common.UserStatusEnabled,
		Group:    group,
		AgentId:  agentID,
	}
	require.NoError(t, model.DB.Create(user).Error)
}

func seedVideoRouteChannel(t *testing.T, fixture videoRouteChannelFixture) {
	t.Helper()
	if fixture.group == "" {
		fixture.group = "default"
	}
	if fixture.status == 0 {
		fixture.status = common.ChannelStatusEnabled
	}

	mapping := map[string]string{}
	if !fixture.noMapping {
		mapping[fixture.modelName] = fixture.modelName + "-upstream"
	}
	mappingJSON, err := common.Marshal(mapping)
	require.NoError(t, err)
	var routeConfigs map[string]dto.ChannelModelRouteConfig
	if !fixture.noRouteConfig {
		routeConfigs = map[string]dto.ChannelModelRouteConfig{
			fixture.modelName: {
				Priority:   fixture.priority,
				Supports4K: fixture.supports4K,
			},
		}
	}
	settingJSON, err := common.Marshal(dto.ChannelSettings{ModelRouteConfigs: routeConfigs})
	require.NoError(t, err)
	protocol := dto.AssetUploadProtocolRelay
	if fixture.noProtocol {
		protocol = dto.AssetUploadProtocolNone
	}
	otherSettingsJSON, err := common.Marshal(dto.ChannelOtherSettings{AssetUploadProtocol: protocol})
	require.NoError(t, err)

	channel := &model.Channel{
		Id:            fixture.id,
		Name:          fmt.Sprintf("video-route-channel-%d", fixture.id),
		Type:          fixture.channelType,
		Key:           "sk-video-route-test",
		Status:        fixture.status,
		Group:         fixture.group,
		Models:        fixture.modelName,
		ModelMapping:  common.GetPointer(string(mappingJSON)),
		Setting:       common.GetPointer(string(settingJSON)),
		OtherSettings: string(otherSettingsJSON),
	}
	require.NoError(t, model.DB.Create(channel).Error)
	if !fixture.noAbility {
		require.NoError(t, model.DB.Create(&model.Ability{
			Group:     fixture.group,
			Model:     fixture.modelName,
			ChannelId: fixture.id,
			Enabled:   true,
		}).Error)
	}
}

func TestMagiVideoKeyOptionsAndBinding(t *testing.T) {
	setupVideoRouteTest(t)
	seedVideoRouteUser(t, 1, "default", 0)
	seedVideoRouteChannel(t, videoRouteChannelFixture{
		id: 58, modelName: "magi-2-5", channelType: constant.ChannelTypeSandAI,
		noProtocol: true, noMapping: true, noRouteConfig: true,
	})
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 58).
		Update("models", "magi-2-5,doubao-seedream-4-0-250828").Error)
	require.NoError(t, model.DB.Create(&model.Ability{
		Group: "default", Model: "doubao-seedream-4-0-250828", ChannelId: 58, Enabled: true,
	}).Error)

	channels, err := ListVideoKeyChannels(1, "default")
	require.NoError(t, err)
	require.Len(t, channels, 1)
	assert.Equal(t, []string{"magi-2-5"}, channels[0].Models)
	channel, err := model.GetChannelById(58, true)
	require.NoError(t, err)
	assert.True(t, VideoChannelAllowsModel(channel, "magi-2-5"))
	assert.False(t, VideoChannelAllowsModel(channel, "doubao-seedream-4-0-250828"))
	assert.Equal(t, model.ModelCategoryVideo, model.GetModelCategory("magi-2-5"))

	// Automatic selection still requires the administrator's routing priority.
	options, err := ListVideoKeyOptions(1, "default")
	require.NoError(t, err)
	assert.Empty(t, options)
	settings, err := common.Marshal(dto.ChannelSettings{ModelRouteConfigs: map[string]dto.ChannelModelRouteConfig{
		"magi-2-5": {Priority: videoRoutePriority(50)},
	}})
	require.NoError(t, err)
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 58).Updates(map[string]any{
		"model_mapping": `{"magi-2-5":"magi-2-5"}`, "setting": string(settings),
	}).Error)
	options, err = ListVideoKeyOptions(1, "default")
	require.NoError(t, err)
	assert.Equal(t, []VideoKeyOption{{Model: "magi-2-5", Supports4K: false}}, options)
}

func TestMatchVideoKeyChannelSelectsHighestPriorityAndFiltersCandidates(t *testing.T) {
	setupVideoRouteTest(t)
	seedVideoRouteUser(t, 1, "default", 0)

	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 1, modelName: videoRouteModel20, priority: videoRoutePriority(80)})
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 2, modelName: videoRouteModel20, priority: videoRoutePriority(60), supports4K: true})
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 3, modelName: videoRouteModel25, priority: videoRoutePriority(60), supports4K: true})
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 4, modelName: videoRouteModel25, priority: videoRoutePriority(80)})

	// 以下渠道若未被排除，都会以更高优先级改变匹配结果。
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 5, modelName: videoRouteModel20, priority: videoRoutePriority(100), status: common.ChannelStatusManuallyDisabled})
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 7, modelName: videoRouteModel20, priority: videoRoutePriority(100), noAbility: true})
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 8, modelName: videoRouteModel20})
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 9, modelName: videoRouteModel20, priority: videoRoutePriority(100), noMapping: true})

	tests := []struct {
		name      string
		modelName string
		video4K   bool
		wantID    int
	}{
		{name: "2.0 standard selects highest priority", modelName: videoRouteModel20, wantID: 1},
		{name: "2.0 4k selects capable channel", modelName: videoRouteModel20, video4K: true, wantID: 2},
		{name: "2.5 standard uses its own priority", modelName: videoRouteModel25, wantID: 4},
		{name: "2.5 4k uses its own capable channel", modelName: videoRouteModel25, video4K: true, wantID: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			channel, err := MatchVideoKeyChannel(1, "default", tt.modelName, tt.video4K)
			require.NoError(t, err)
			assert.Equal(t, tt.wantID, channel.Id)
		})
	}

	options, err := ListVideoKeyOptions(1, "default")
	require.NoError(t, err)
	assert.Equal(t, []VideoKeyOption{
		{Model: videoRouteModel20, Supports4K: true},
		{Model: videoRouteModel25, Supports4K: true},
	}, options)

	_, err = MatchVideoKeyChannel(1, "default", "doubao-seedance-3-0", false)
	assert.ErrorIs(t, err, ErrNoVideoKeyChannel)
}

func TestMatchVideoKeyChannelBreaksPriorityTieByChannelID(t *testing.T) {
	setupVideoRouteTest(t)
	seedVideoRouteUser(t, 1, "default", 0)
	modelName := "doubao-seedance-tie"
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 22, modelName: modelName, priority: videoRoutePriority(7)})
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 11, modelName: modelName, priority: videoRoutePriority(7)})

	channel, err := MatchVideoKeyChannel(1, "default", modelName, false)
	require.NoError(t, err)
	assert.Equal(t, 11, channel.Id)
}

func TestMatchVideoKeyChannelUsesTargetUserAgentAndAutoGroups(t *testing.T) {
	setupVideoRouteTest(t)
	oldAutoGroups := setting.AutoGroups2JsonString()
	require.NoError(t, setting.UpdateAutoGroupsByJsonString(`["default","vip"]`))
	t.Cleanup(func() {
		require.NoError(t, setting.UpdateAutoGroupsByJsonString(oldAutoGroups))
	})

	require.NoError(t, model.DB.Create(&model.Agent{
		Id:             1,
		UserId:         99,
		ModelDiscounts: `{"doubao-seedance-2-0":0.8}`,
		Status:         model.AgentStatusEnabled,
	}).Error)
	seedVideoRouteUser(t, 1, "vip", 1)
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 1, modelName: videoRouteModel20, priority: videoRoutePriority(60)})
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 2, modelName: videoRouteModel20, group: "vip", priority: videoRoutePriority(80)})
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 3, modelName: videoRouteModel25, group: "vip", priority: videoRoutePriority(100)})

	channel, err := MatchVideoKeyChannel(1, "auto", videoRouteModel20, false)
	require.NoError(t, err)
	assert.Equal(t, 2, channel.Id)

	_, err = MatchVideoKeyChannel(1, "auto", videoRouteModel25, false)
	assert.ErrorIs(t, err, ErrNoVideoKeyChannel)
}

func TestValidateVideoTokenChannelIgnoresPriorityButChecksCapability(t *testing.T) {
	setupVideoRouteTest(t)
	seedVideoRouteUser(t, 1, "default", 0)
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 1, modelName: videoRouteModel20, supports4K: true})
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 2, modelName: videoRouteModel20})
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 3, modelName: videoRouteModel20, supports4K: true, noMapping: true})

	token := &model.Token{
		UserId:     1,
		Group:      "default",
		KeyType:    model.TokenKeyTypeVideo,
		VideoModel: videoRouteModel20,
		Video4K:    true,
	}

	// 空优先级不参与自动匹配，但模型在渠道上且分组能力合法时允许管理员手动改派；
	// 模型映射不再是改派前提，4K 能力仅在配置了路由时校验。
	_, err := MatchVideoKeyChannel(1, "default", videoRouteModel20, true)
	assert.ErrorIs(t, err, ErrNoVideoKeyChannel)
	assert.NoError(t, ValidateVideoTokenChannel(token, 1))
	assert.Error(t, ValidateVideoTokenChannel(token, 2))
	assert.NoError(t, ValidateVideoTokenChannel(token, 3))
}

// TestVideoKeyChannelSelectableWithoutAssetProtocol 锁定视频 Key 绑定门槛回归：
// 素材上传协议不再是绑定条件，任意启用渠道（含万相系与普通渠道）
// 只要在 Key 分组下有可用视频模型即可进入候选并被绑定/改派。
func TestVideoKeyChannelSelectableWithoutAssetProtocol(t *testing.T) {
	setupVideoRouteTest(t)
	seedVideoRouteUser(t, 1, "default", 0)
	wanModel := "wan3.0-video"
	seedVideoRouteChannel(t, videoRouteChannelFixture{
		id: 1, modelName: wanModel, channelType: constant.ChannelTypeWanNative,
		priority: videoRoutePriority(50), supports4K: true, noProtocol: true,
	})
	seedVideoRouteChannel(t, videoRouteChannelFixture{
		id: 2, modelName: videoRouteModel20, priority: videoRoutePriority(50), noProtocol: true,
	})

	options, err := ListVideoKeyOptions(1, "default")
	require.NoError(t, err)
	assert.Equal(t, []VideoKeyOption{
		{Model: videoRouteModel20},
		{Model: wanModel, Supports4K: true},
	}, options)

	channel, err := MatchVideoKeyChannel(1, "default", wanModel, false)
	require.NoError(t, err)
	assert.Equal(t, 1, channel.Id)
	channel, err = MatchVideoKeyChannel(1, "default", videoRouteModel20, false)
	require.NoError(t, err)
	assert.Equal(t, 2, channel.Id)

	token := &model.Token{
		UserId: 1, Group: "default", KeyType: model.TokenKeyTypeVideo, VideoModel: wanModel,
	}
	assert.NoError(t, ValidateVideoTokenChannel(token, 1))
	token.VideoModel = videoRouteModel20
	assert.NoError(t, ValidateVideoTokenChannel(token, 2))
}

// TestDreaminaChannelSelectableAsVideoKeyCandidate 锁定 dreamina 系模型回归：
// 模型名不含 seedance/video 等关键词时也必须被识别为视频模型；
// 且「按渠道」候选不要求素材上传协议、模型映射或路由配置，
// 启用渠道只要在 Key 分组下有视频模型就能被选择绑定。
func TestDreaminaChannelSelectableAsVideoKeyCandidate(t *testing.T) {
	setupVideoRouteTest(t)
	seedVideoRouteUser(t, 1, "default", 0)
	dreaminaModel := "dreamina-3-0"
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 50, modelName: dreaminaModel, priority: videoRoutePriority(50)})
	// 未开素材协议、未配映射与路由的 dreamina 渠道同样可被「按渠道」绑定。
	seedVideoRouteChannel(t, videoRouteChannelFixture{
		id: 51, modelName: "dreamina-2-0", noProtocol: true, noMapping: true, noRouteConfig: true,
	})

	options, err := ListVideoKeyOptions(1, "default")
	require.NoError(t, err)
	assert.Equal(t, []VideoKeyOption{{Model: dreaminaModel}}, options)

	channels, err := ListVideoKeyChannels(1, "default")
	require.NoError(t, err)
	assert.Equal(t, []VideoKeyChannelOption{
		{Id: 50, Name: "video-route-channel-50", Models: []string{dreaminaModel}},
		{Id: 51, Name: "video-route-channel-51", Models: []string{"dreamina-2-0"}},
	}, channels)

	token := &model.Token{UserId: 1, Group: "default", KeyType: model.TokenKeyTypeVideo}
	assert.NoError(t, ValidateVideoTokenChannel(token, 51))
	channel, err := model.GetChannelById(51, true)
	require.NoError(t, err)
	assert.True(t, VideoChannelAllowsModel(channel, "dreamina-2-0"))
}

// TestChannelBoundVideoKeyFollowsChannelModels 锁定渠道型视频 Key（VideoModel 为空）契约：
// 模型跟随绑定渠道而非创建时快照，候选/改派校验只要求渠道在 Key 分组下
// 至少有一个可用视频模型；渠道后续新增模型后，同一 Key 无需改动即可调用。
func TestChannelBoundVideoKeyFollowsChannelModels(t *testing.T) {
	setupVideoRouteTest(t)
	seedVideoRouteUser(t, 1, "default", 0)
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 1, modelName: videoRouteModel20, priority: videoRoutePriority(80)})
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 2, modelName: videoRouteModel25, supports4K: true})
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 3, modelName: videoRouteModel20, noProtocol: true})
	seedVideoRouteChannel(t, videoRouteChannelFixture{id: 4, modelName: "gpt-4o"})

	token := &model.Token{UserId: 1, Group: "default", KeyType: model.TokenKeyTypeVideo}
	assert.NoError(t, ValidateVideoTokenChannel(token, 1))
	assert.NoError(t, ValidateVideoTokenChannel(token, 2))
	// 未开素材协议的渠道也可绑定；没有视频模型的渠道不能承接渠道型 Key。
	assert.NoError(t, ValidateVideoTokenChannel(token, 3))
	assert.Error(t, ValidateVideoTokenChannel(token, 4))
	// 解绑（channelID 0）合法，对应「暂不绑定」创建。
	assert.NoError(t, ValidateVideoTokenChannel(token, 0))

	options, err := ListVideoKeyChannels(1, "default")
	require.NoError(t, err)
	assert.Equal(t, []VideoKeyChannelOption{
		{Id: 1, Name: "video-route-channel-1", Models: []string{videoRouteModel20}},
		{Id: 2, Name: "video-route-channel-2", Models: []string{videoRouteModel25}},
		{Id: 3, Name: "video-route-channel-3", Models: []string{videoRouteModel20}},
	}, options)

	channel, err := model.GetChannelById(1, true)
	require.NoError(t, err)
	assert.True(t, VideoChannelAllowsModel(channel, videoRouteModel20))
	assert.False(t, VideoChannelAllowsModel(channel, videoRouteModel25))
	assert.False(t, VideoChannelAllowsModel(channel, "gpt-4o"))

	// 渠道 1 追加第二个视频模型（含映射、路由配置与分组能力）后，候选与校验动态跟随。
	mappingJSON, err := common.Marshal(map[string]string{
		videoRouteModel20: videoRouteModel20 + "-upstream",
		videoRouteModel25: videoRouteModel25 + "-upstream",
	})
	require.NoError(t, err)
	settingJSON, err := common.Marshal(dto.ChannelSettings{
		ModelRouteConfigs: map[string]dto.ChannelModelRouteConfig{
			videoRouteModel20: {Priority: videoRoutePriority(80)},
			videoRouteModel25: {},
		},
	})
	require.NoError(t, err)
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 1).Updates(map[string]interface{}{
		"models":        videoRouteModel20 + "," + videoRouteModel25,
		"model_mapping": string(mappingJSON),
		"setting":       string(settingJSON),
	}).Error)
	require.NoError(t, model.DB.Create(&model.Ability{
		Group: "default", Model: videoRouteModel25, ChannelId: 1, Enabled: true,
	}).Error)

	options, err = ListVideoKeyChannels(1, "default")
	require.NoError(t, err)
	require.Len(t, options, 3)
	assert.Equal(t, []string{videoRouteModel20, videoRouteModel25}, options[0].Models)

	channel, err = model.GetChannelById(1, true)
	require.NoError(t, err)
	assert.True(t, VideoChannelAllowsModel(channel, videoRouteModel25))
	assert.NoError(t, ValidateVideoTokenChannel(token, 1))
}
