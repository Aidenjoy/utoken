package controller

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 渠道下线守卫接口的回归契约：下线前必须准确暴露绑定密钥影响面（跨用户、
// 脱敏、候选排除源渠道与禁用渠道），批量改派必须逐 Key 校验兼容性且不
// 兼容的 Key 保持原绑定，改派不得覆盖额度等其他字段。

type boundTokensAPIPayload struct {
	Total  int `json:"total"`
	Tokens []struct {
		ID        int    `json:"id"`
		Name      string `json:"name"`
		UserID    int    `json:"user_id"`
		Username  string `json:"username"`
		Key       string `json:"key"`
		ChannelID int    `json:"channel_id"`
	} `json:"tokens"`
	Candidates []struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"candidates"`
}

type rebindTokensAPIPayload struct {
	Total   int `json:"total"`
	Rebound int `json:"rebound"`
	Failed  []struct {
		ID     int    `json:"id"`
		Name   string `json:"name"`
		Reason string `json:"reason"`
	} `json:"failed"`
}

func seedBoundVideoToken(t *testing.T, userID int, name string, rawKey string, channelID int, video4K bool) *model.Token {
	t.Helper()
	token := seedToken(t, model.DB, userID, name, rawKey)
	require.NoError(t, model.DB.Model(token).Updates(map[string]any{
		"key_type":             model.TokenKeyTypeVideo,
		"video_model":          controllerVideoModel,
		"video_4k":             video4K,
		"channel_id":           channelID,
		"model_limits_enabled": true,
		"model_limits":         controllerVideoModel,
	}).Error)
	return token
}

func TestParseBoundTokensChannelIds(t *testing.T) {
	atLimit := make([]string, 0, boundTokensChannelIdsLimit)
	for i := 1; i <= boundTokensChannelIdsLimit; i++ {
		atLimit = append(atLimit, fmt.Sprint(i))
	}
	overLimit := append(append([]string{}, atLimit...), fmt.Sprint(boundTokensChannelIdsLimit+1))

	for _, testCase := range []struct {
		name    string
		raw     string
		want    []int
		wantErr bool
	}{
		{name: "dedup and trim", raw: " 3, 1,3 ,2 ", want: []int{3, 1, 2}},
		{name: "at limit accepted", raw: strings.Join(atLimit, ","), want: nil},
		{name: "empty rejected", raw: "", wantErr: true},
		{name: "non numeric rejected", raw: "1,abc", wantErr: true},
		{name: "zero rejected", raw: "0", wantErr: true},
		{name: "negative rejected", raw: "-2", wantErr: true},
		{name: "over limit rejected", raw: strings.Join(overLimit, ","), wantErr: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			ids, err := parseBoundTokensChannelIds(testCase.raw)
			if testCase.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			if testCase.want != nil {
				assert.Equal(t, testCase.want, ids)
			} else {
				assert.Len(t, ids, boundTokensChannelIdsLimit)
			}
		})
	}
}

func TestGetChannelBoundTokensReportsImpactAndCandidates(t *testing.T) {
	db := setupVideoTokenControllerTest(t)
	seedVideoTokenUser(t, db, 1, common.RoleCommonUser, 0)
	seedVideoTokenUser(t, db, 2, common.RoleCommonUser, 0)
	seedVideoTokenChannel(t, db, 1, nil, true) // 即将下线的源渠道（评估时仍启用）
	seedVideoTokenChannel(t, db, 2, nil, true) // 合法改派候选
	seedVideoTokenChannel(t, db, 3, nil, true) // 已禁用，不得成为候选
	require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", 3).
		Update("status", common.ChannelStatusManuallyDisabled).Error)

	rawKeyA := "bound-impact-key-aaa111"
	rawKeyB := "bound-impact-key-bbb222"
	seedBoundVideoToken(t, 1, "impact-a", rawKeyA, 1, false)
	seedBoundVideoToken(t, 2, "impact-b", rawKeyB, 1, true)
	seedBoundVideoToken(t, 1, "other-channel", "bound-impact-key-ccc333", 2, false)

	ctx, recorder := newAuthenticatedContext(t, http.MethodGet, "/api/channel/bound_tokens?ids=1,1", nil, 10)
	GetChannelBoundTokens(ctx)
	response := decodeAPIResponse(t, recorder)
	require.True(t, response.Success, response.Message)
	var payload boundTokensAPIPayload
	require.NoError(t, common.Unmarshal(response.Data, &payload))

	require.Equal(t, 2, payload.Total)
	require.Len(t, payload.Tokens, 2)
	byName := map[string]int{}
	for _, item := range payload.Tokens {
		assert.Equal(t, 1, item.ChannelID)
		assert.NotEmpty(t, item.Username, "impact list must attribute keys to owners")
		assert.NotContains(t, []string{rawKeyA, rawKeyB}, item.Key, "impact list must mask raw keys")
		byName[item.Name] = item.UserID
	}
	assert.Equal(t, 1, byName["impact-a"])
	assert.Equal(t, 2, byName["impact-b"])

	candidateIds := make([]int, 0, len(payload.Candidates))
	for _, candidate := range payload.Candidates {
		candidateIds = append(candidateIds, candidate.ID)
	}
	assert.Contains(t, candidateIds, 2)
	assert.NotContains(t, candidateIds, 1, "source channel going offline must not be a candidate")
	assert.NotContains(t, candidateIds, 3, "disabled channel must not be a candidate")

	for _, raw := range []string{"", "abc", "0", "-1"} {
		t.Run("invalid ids "+raw, func(t *testing.T) {
			invalidCtx, invalidRecorder := newAuthenticatedContext(t, http.MethodGet, "/api/channel/bound_tokens?ids="+raw, nil, 10)
			GetChannelBoundTokens(invalidCtx)
			assert.False(t, decodeAPIResponse(t, invalidRecorder).Success)
		})
	}
}

func TestRebindChannelTokensValidatesPerKeyCompatibility(t *testing.T) {
	db := setupVideoTokenControllerTest(t)
	require.NoError(t, db.AutoMigrate(&model.Log{}))
	seedVideoTokenUser(t, db, 1, common.RoleCommonUser, 0)
	seedVideoTokenChannel(t, db, 1, nil, false) // 改派目标：不支持 4K
	seedVideoTokenChannel(t, db, 2, nil, true)  // 即将下线的源渠道

	token4K := seedBoundVideoToken(t, 1, "rebind-4k", "rebind-batch-key-4k-111", 2, true)
	tokenHD := seedBoundVideoToken(t, 1, "rebind-hd", "rebind-batch-key-hd-222", 2, false)
	quotaBefore := loadVideoToken(t, db, tokenHD.Id).RemainQuota

	ctx, recorder := newAuthenticatedContext(t, http.MethodPost, "/api/channel/rebind_tokens", map[string]any{
		"channel_ids":       []int{2},
		"target_channel_id": 1,
	}, 10)
	RebindChannelTokens(ctx)
	response := decodeAPIResponse(t, recorder)
	require.True(t, response.Success, response.Message)
	var payload rebindTokensAPIPayload
	require.NoError(t, common.Unmarshal(response.Data, &payload))

	assert.Equal(t, 2, payload.Total)
	assert.Equal(t, 1, payload.Rebound)
	require.Len(t, payload.Failed, 1)
	assert.Equal(t, token4K.Id, payload.Failed[0].ID)
	assert.NotEmpty(t, payload.Failed[0].Reason, "incompatible key must report a reason")

	assert.Equal(t, 2, loadVideoToken(t, db, token4K.Id).ChannelId, "incompatible key keeps its original binding")
	rebound := loadVideoToken(t, db, tokenHD.Id)
	assert.Equal(t, 1, rebound.ChannelId)
	assert.Equal(t, quotaBefore, rebound.RemainQuota, "rebind must not clobber quota fields")

	t.Run("target inside source channels rejected", func(t *testing.T) {
		deniedCtx, deniedRecorder := newAuthenticatedContext(t, http.MethodPost, "/api/channel/rebind_tokens", map[string]any{
			"channel_ids":       []int{1, 2},
			"target_channel_id": 2,
		}, 10)
		RebindChannelTokens(deniedCtx)
		assert.False(t, decodeAPIResponse(t, deniedRecorder).Success)
		assert.Equal(t, 1, loadVideoToken(t, db, tokenHD.Id).ChannelId)
	})

	t.Run("invalid params rejected", func(t *testing.T) {
		for _, body := range []map[string]any{
			{"channel_ids": []int{}, "target_channel_id": 1},
			{"channel_ids": []int{2}, "target_channel_id": 0},
			{"channel_ids": []int{-1}, "target_channel_id": 1},
		} {
			invalidCtx, invalidRecorder := newAuthenticatedContext(t, http.MethodPost, "/api/channel/rebind_tokens", body, 10)
			RebindChannelTokens(invalidCtx)
			assert.False(t, decodeAPIResponse(t, invalidRecorder).Success)
		}
	})
}
