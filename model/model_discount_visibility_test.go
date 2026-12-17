package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setupOnlineModels 建立「在线模型」判定所需的最小状态：abilities 决定渠道启用，
// models.status 决定管理员上下架，两者共同构成模型广场口径。
func setupOnlineModels(t *testing.T, abilities []Ability, metas []Model) {
	t.Helper()
	require.NoError(t, DB.AutoMigrate(&Model{}, &Vendor{}))
	require.NoError(t, DB.Exec("DELETE FROM abilities").Error)
	require.NoError(t, DB.Exec("DELETE FROM models").Error)
	for i := range abilities {
		require.NoError(t, DB.Create(&abilities[i]).Error)
	}
	for i := range metas {
		// GORM 会把零值 Status 换成列默认值 1 并写回结构体，下架状态必须在 Create 前留存
		status := metas[i].Status
		require.NoError(t, DB.Create(&metas[i]).Error)
		require.NoError(t, DB.Model(&Model{}).Where("id = ?", metas[i].Id).
			Update("status", status).Error)
	}
	InvalidatePricingCache()
	t.Cleanup(func() {
		DB.Exec("DELETE FROM abilities")
		DB.Exec("DELETE FROM models")
		InvalidatePricingCache()
	})
}

func TestFilterDiscountsToOnlineModelsHidesOfflineModels(t *testing.T) {
	setupOnlineModels(t,
		[]Ability{
			{Group: "default", Model: "gpt-4o", ChannelId: 1, Enabled: true},
			{Group: "default", Model: "gpt-4o-mini", ChannelId: 1, Enabled: true},
			{Group: "default", Model: "claude-opus-5", ChannelId: 2, Enabled: true},
			{Group: "default", Model: "channel-disabled", ChannelId: 3, Enabled: false},
			{Group: "default", Model: "delisted", ChannelId: 4, Enabled: true},
		},
		[]Model{
			{ModelName: "delisted", Status: 0},
		},
	)

	cases := []struct {
		name      string
		discounts map[string]float64
		want      map[string]float64
	}{
		{
			name:      "online exact keys survive",
			discounts: map[string]float64{"gpt-4o": 0.5, "claude-opus-5": 0.9},
			want:      map[string]float64{"gpt-4o": 0.5, "claude-opus-5": 0.9},
		},
		{
			name:      "disabled channel model is hidden",
			discounts: map[string]float64{"channel-disabled": 0.5, "gpt-4o": 0.8},
			want:      map[string]float64{"gpt-4o": 0.8},
		},
		{
			name:      "admin delisted model is hidden",
			discounts: map[string]float64{"delisted": 0.5, "gpt-4o": 0.8},
			want:      map[string]float64{"gpt-4o": 0.8},
		},
		{
			name:      "unknown model is hidden",
			discounts: map[string]float64{"never-existed": 0.5},
			want:      map[string]float64{},
		},
		{
			name:      "wildcard survives while its prefix matches an online model",
			discounts: map[string]float64{"gpt-4*": 0.7, "claude*": 0.6},
			want:      map[string]float64{"gpt-4*": 0.7, "claude*": 0.6},
		},
		{
			name:      "wildcard is hidden once no online model matches its prefix",
			discounts: map[string]float64{"delisted*": 0.7, "channel-disabled*": 0.7, "zzz*": 0.7},
			want:      map[string]float64{},
		},
		{
			name:      "bare wildcard is never a valid discount key",
			discounts: map[string]float64{"*": 0.5, "gpt-4o": 0.8},
			want:      map[string]float64{"gpt-4o": 0.8},
		},
		{
			name:      "empty input yields an empty non-nil map",
			discounts: nil,
			want:      map[string]float64{},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := FilterDiscountsToOnlineModels(tc.discounts)
			require.NotNil(t, got)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestFilterDiscountsToOnlineModelsRestoresDiscountWhenModelReturns(t *testing.T) {
	setupOnlineModels(t,
		[]Ability{{Group: "default", Model: "gpt-4o", ChannelId: 1, Enabled: true}},
		nil,
	)

	stored := map[string]float64{"gpt-4o": 0.5}
	assert.Equal(t, stored, FilterDiscountsToOnlineModels(stored))

	require.NoError(t, DB.Model(&Ability{}).Where("model = ?", "gpt-4o").Update("enabled", false).Error)
	InvalidatePricingCache()
	assert.Empty(t, FilterDiscountsToOnlineModels(stored), "过滤只影响读取，不改写存储")
	assert.Equal(t, 0.5, stored["gpt-4o"])

	require.NoError(t, DB.Model(&Ability{}).Where("model = ?", "gpt-4o").Update("enabled", true).Error)
	InvalidatePricingCache()
	assert.Equal(t, stored, FilterDiscountsToOnlineModels(stored), "模型重新上线后折扣自动恢复")
}

func TestFilterDiscountsJSONToOnlineModels(t *testing.T) {
	setupOnlineModels(t,
		[]Ability{{Group: "default", Model: "gpt-4o", ChannelId: 1, Enabled: true}},
		nil,
	)

	assert.Equal(t, "", FilterDiscountsJSONToOnlineModels(""))
	assert.Equal(t, "", FilterDiscountsJSONToOnlineModels(`{"offline-model":0.5}`))
	assert.Equal(t, `{"gpt-4o":0.5}`, FilterDiscountsJSONToOnlineModels(`{"gpt-4o":0.5,"offline-model":0.6}`))
}

func TestListDiscountTemplatesHidesOfflineModelDiscounts(t *testing.T) {
	setupDiscountTemplates(t)
	setupOnlineModels(t,
		[]Ability{{Group: "default", Model: "gpt-4o", ChannelId: 1, Enabled: true}},
		nil,
	)

	require.NoError(t, CreateDiscountTemplate(&DiscountTemplate{
		Name:      "VIP",
		Discounts: `{"gpt-4o":0.5,"offline-model":0.6}`,
	}))

	all, err := GetAllDiscountTemplates()
	require.NoError(t, err)
	require.Len(t, all, 1)
	assert.Equal(t, `{"gpt-4o":0.5}`, all[0].Discounts)

	page := &common.PageInfo{Page: 1, PageSize: 10}
	require.NoError(t, ListDiscountTemplates("", page))
	items, ok := page.Items.([]DiscountTemplate)
	require.True(t, ok)
	require.Len(t, items, 1)
	assert.Equal(t, `{"gpt-4o":0.5}`, items[0].Discounts)

	stored, err := GetDiscountTemplateById(all[0].Id)
	require.NoError(t, err)
	assert.Equal(t, `{"gpt-4o":0.5,"offline-model":0.6}`, stored.Discounts,
		"落库折扣保留，模型重新上线后模板折扣自动恢复")
}
