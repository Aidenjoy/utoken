package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 回归：阿里百炼渠道的 wan/qwq/qvq 等模型必须映射到阿里巴巴供应商，
// 否则模型广场供应商列表缺失该供应商、价格页供应商列显示 "-"。
func TestInitDefaultVendorMapping(t *testing.T) {
	const aliVendorID = 7
	const openAIVendorID = 9
	const miniMaxVendorID = 11

	tests := []struct {
		name           string
		modelName      string
		existingMeta   *Model
		expectedVendor int
	}{
		{
			name:           "wan video model without meta",
			modelName:      "wan2.5-t2v-preview",
			expectedVendor: aliVendorID,
		},
		{
			name:           "wanx image model without meta",
			modelName:      "wanx2.1-t2i-turbo",
			expectedVendor: aliVendorID,
		},
		{
			name:           "qwq reasoning model without meta",
			modelName:      "qwq-plus",
			expectedVendor: aliVendorID,
		},
		{
			name:           "existing meta without vendor gets backfilled",
			modelName:      "wan2.2-t2v-plus",
			existingMeta:   &Model{ModelName: "wan2.2-t2v-plus", VendorID: 0, Status: 1},
			expectedVendor: aliVendorID,
		},
		{
			name:           "existing meta with vendor is preserved",
			modelName:      "wan2.2-t2v-plus",
			existingMeta:   &Model{ModelName: "wan2.2-t2v-plus", VendorID: openAIVendorID, Status: 1},
			expectedVendor: openAIVendorID,
		},
		{
			name:           "qwen still maps to ali vendor",
			modelName:      "qwen-max",
			expectedVendor: aliVendorID,
		},
		{
			name:           "minimax model without meta",
			modelName:      "MiniMax-M4",
			expectedVendor: miniMaxVendorID,
		},
		{
			name:           "minimax existing meta without vendor gets backfilled",
			modelName:      "MiniMax-M4",
			existingMeta:   &Model{ModelName: "MiniMax-M4", VendorID: 0, Status: 1},
			expectedVendor: miniMaxVendorID,
		},
		{
			name:           "unknown model keeps zero vendor",
			modelName:      "some-unknown-model",
			expectedVendor: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vendorMap := map[int]*Vendor{
				aliVendorID:     {Id: aliVendorID, Name: "阿里巴巴", Status: 1},
				openAIVendorID:  {Id: openAIVendorID, Name: "OpenAI", Status: 1},
				miniMaxVendorID: {Id: miniMaxVendorID, Name: "MiniMax", Status: 1},
			}
			metaMap := make(map[string]*Model)
			if tt.existingMeta != nil {
				metaMap[tt.modelName] = tt.existingMeta
			}
			abilities := []AbilityWithChannel{
				{Ability: Ability{Model: tt.modelName}},
			}

			initDefaultVendorMapping(metaMap, vendorMap, abilities)

			meta, ok := metaMap[tt.modelName]
			require.True(t, ok)
			assert.Equal(t, tt.expectedVendor, meta.VendorID)
		})
	}
}

// 前缀/包含规则的元数据指针会被多个模型共享，补齐供应商时不得污染共享指针。
func TestInitDefaultVendorMappingSharedMetaNotMutated(t *testing.T) {
	const aliVendorID = 7
	vendorMap := map[int]*Vendor{
		aliVendorID: {Id: aliVendorID, Name: "阿里巴巴", Status: 1},
	}
	shared := &Model{ModelName: "wan", NameRule: NameRulePrefix, VendorID: 0, Status: 1}
	metaMap := map[string]*Model{
		"wan2.2-t2v-plus":    shared,
		"wan2.5-t2v-preview": shared,
	}
	abilities := []AbilityWithChannel{
		{Ability: Ability{Model: "wan2.2-t2v-plus"}},
		{Ability: Ability{Model: "wan2.5-t2v-preview"}},
	}

	initDefaultVendorMapping(metaMap, vendorMap, abilities)

	assert.Equal(t, aliVendorID, metaMap["wan2.2-t2v-plus"].VendorID)
	assert.Equal(t, aliVendorID, metaMap["wan2.5-t2v-preview"].VendorID)
	assert.Equal(t, 0, shared.VendorID)
}

// 回归：MiniMax-M4 等模型自动创建的 MiniMax 供应商必须带官方 Minimax.Color 图标，
// 否则模型广场没有 logo、价格页供应商列显示 "-"。
func TestInitDefaultVendorMappingCreatesMiniMaxVendorWithIcon(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&Vendor{}, &Option{}))
	require.NoError(t, DB.Unscoped().Where("name = ?", "MiniMax").Delete(&Vendor{}).Error)

	vendorMap := make(map[int]*Vendor)
	metaMap := make(map[string]*Model)
	abilities := []AbilityWithChannel{
		{Ability: Ability{Model: "MiniMax-M4"}},
	}

	initDefaultVendorMapping(metaMap, vendorMap, abilities)

	meta, ok := metaMap["MiniMax-M4"]
	require.True(t, ok)
	require.NotZero(t, meta.VendorID, "vendor auto-creation must succeed")
	t.Cleanup(func() { DB.Unscoped().Delete(&Vendor{}, meta.VendorID) })

	var vendor Vendor
	require.NoError(t, DB.First(&vendor, meta.VendorID).Error)
	assert.Equal(t, "MiniMax", vendor.Name)
	assert.Equal(t, "Minimax.Color", vendor.Icon)
	assert.Equal(t, 1, vendor.Status)
	// 供应商列表直接从 vendorMap 构建，缓存条目也必须带图标
	cached, ok := vendorMap[meta.VendorID]
	require.True(t, ok)
	assert.Equal(t, "Minimax.Color", cached.Icon)
}

// 回归：dreamina-seedance 系列（BytePlus 海外版）必须映射到 BytePlus 供应商并带官方图标，
// 否则价格页供应商列显示 "-"、模型行无 logo；存量未关联供应商的元数据须被补齐。
func TestInitDefaultVendorMappingCreatesBytePlusVendorWithIcon(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&Vendor{}, &Option{}))
	require.NoError(t, DB.Unscoped().Where("name = ?", "BytePlus").Delete(&Vendor{}).Error)

	vendorMap := make(map[int]*Vendor)
	metaMap := map[string]*Model{
		"dreamina-seedance-2.5-flash": {ModelName: "dreamina-seedance-2.5-flash", VendorID: 0, Status: 1},
	}
	abilities := []AbilityWithChannel{
		{Ability: Ability{Model: "dreamina-seedance-2.5"}},
		{Ability: Ability{Model: "dreamina-seedance-2.5-flash"}},
	}

	initDefaultVendorMapping(metaMap, vendorMap, abilities)

	meta, ok := metaMap["dreamina-seedance-2.5"]
	require.True(t, ok)
	require.NotZero(t, meta.VendorID, "vendor auto-creation must succeed")
	t.Cleanup(func() { DB.Unscoped().Delete(&Vendor{}, meta.VendorID) })
	assert.Equal(t, meta.VendorID, metaMap["dreamina-seedance-2.5-flash"].VendorID)

	var vendor Vendor
	require.NoError(t, DB.First(&vendor, meta.VendorID).Error)
	assert.Equal(t, "BytePlus", vendor.Name)
	assert.Equal(t, "BytePlus", vendor.Icon)
	assert.Equal(t, 1, vendor.Status)
	cached, ok := vendorMap[meta.VendorID]
	require.True(t, ok)
	assert.Equal(t, "BytePlus", cached.Icon)
}

// 回归：本分支在定价缓存刷新内部自动落库创建供应商（getOrCreateVendor），而刷新全程
// 持有 updatePricingLock。写入路径若再走会刷新缓存的 Vendor.Insert，就会对同一把不可
// 重入锁二次加锁，GetPricing/RefreshPricing 永久挂死（合并 main 给 Vendor.Insert 加的
// RefreshPricing 曾触发该死锁，表现为 TestListAgentMembers 超时）。
func TestRefreshPricingAutoCreatesVendorDoesNotDeadlock(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&Vendor{}, &Ability{}, &Option{}))
	require.NoError(t, DB.Unscoped().Where("model = ?", "viduq1-t2v").Delete(&Ability{}).Error)
	require.NoError(t, DB.Unscoped().Where("name = ?", "Vidu").Delete(&Vendor{}).Error)
	require.NoError(t, DB.Create(&Ability{Group: "default", Model: "viduq1-t2v", ChannelId: 4242, Enabled: true}).Error)
	t.Cleanup(func() {
		DB.Unscoped().Where("model = ?", "viduq1-t2v").Delete(&Ability{})
		DB.Unscoped().Where("name = ?", "Vidu").Delete(&Vendor{})
		RefreshPricing()
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		RefreshPricing()
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("RefreshPricing deadlocked: vendor auto-creation inside updatePricing must not re-enter RefreshPricing")
	}

	// 缓存刷新完成后，自动创建的供应商仍须持久落库并带官方图标（本分支展示口径）
	var vendor Vendor
	require.NoError(t, DB.First(&vendor, "name = ?", "Vidu").Error)
	assert.Equal(t, "Vidu", vendor.Icon)
	assert.Equal(t, 1, vendor.Status)

	pricings := GetPricing()
	var found *Pricing
	for i := range pricings {
		if pricings[i].ModelName == "viduq1-t2v" {
			found = &pricings[i]
			break
		}
	}
	require.NotNil(t, found, "enabled ability must be listed in the pricing cache")
	assert.Equal(t, vendor.Id, found.VendorID, "auto-created vendor must be linked in the pricing cache")
}
