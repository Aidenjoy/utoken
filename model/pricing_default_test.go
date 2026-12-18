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

// 回归：MiniMax-M4 等模型的默认供应商必须以展示态条目出现在 vendorMap 中并带官方
// Minimax.Color 图标，否则模型广场没有 logo、价格页供应商列显示 "-"；同时读定价
// 不得落库重建供应商记录。
func TestInitDefaultVendorMappingUsesDisplayVendorWithoutWriting(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&Vendor{}, &Option{}))
	var before int64
	require.NoError(t, DB.Model(&Vendor{}).Where("name = ?", "MiniMax").Count(&before).Error)

	vendorMap := make(map[int]*Vendor)
	metaMap := make(map[string]*Model)
	abilities := []AbilityWithChannel{
		{Ability: Ability{Model: "MiniMax-M4"}},
	}

	initDefaultVendorMapping(metaMap, vendorMap, abilities)

	meta, ok := metaMap["MiniMax-M4"]
	require.True(t, ok)
	require.Equal(t, defaultVendorDisplayIDs["MiniMax"], meta.VendorID)

	// 展示态条目仅存在于本次构建的 vendorMap，供定价响应与模型行取名称与图标。
	cached, ok := vendorMap[meta.VendorID]
	require.True(t, ok)
	assert.Equal(t, "MiniMax", cached.Name)
	assert.Equal(t, "Minimax.Color", cached.Icon)

	var after int64
	require.NoError(t, DB.Model(&Vendor{}).Where("name = ?", "MiniMax").Count(&after).Error)
	assert.Equal(t, before, after, "reading pricing must never create a vendor record")
}

// 回归：dreamina-seedance 系列（BytePlus 海外版）必须映射到 BytePlus 供应商并带官方图标，
// 否则价格页供应商列显示 "-"、模型行无 logo；存量未关联供应商的元数据须被补齐。
func TestInitDefaultVendorMappingUsesBytePlusDisplayVendor(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&Vendor{}, &Option{}))
	var before int64
	require.NoError(t, DB.Model(&Vendor{}).Where("name = ?", "BytePlus").Count(&before).Error)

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
	require.Equal(t, defaultVendorDisplayIDs["BytePlus"], meta.VendorID)
	assert.Equal(t, meta.VendorID, metaMap["dreamina-seedance-2.5-flash"].VendorID)

	cached, ok := vendorMap[meta.VendorID]
	require.True(t, ok)
	assert.Equal(t, "BytePlus", cached.Name)
	assert.Equal(t, "BytePlus", cached.Icon)

	var after int64
	require.NoError(t, DB.Model(&Vendor{}).Where("name = ?", "BytePlus").Count(&after).Error)
	assert.Equal(t, before, after, "reading pricing must never create a vendor record")
}

// 回归：定价缓存刷新全程持有 updatePricingLock，构建默认供应商映射时不得写入数据库，
// 否则任何会刷新缓存的写入路径都会对同一把不可重入锁二次加锁，GetPricing/RefreshPricing
// 永久挂死（合并 main 给 Vendor.Insert 加的 RefreshPricing 曾触发该死锁）。
func TestRefreshPricingDoesNotDeadlockOrWriteVendors(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&Vendor{}, &Ability{}, &Option{}))
	require.NoError(t, DB.Unscoped().Where("model = ?", "viduq1-t2v").Delete(&Ability{}).Error)
	require.NoError(t, DB.Unscoped().Where("name = ?", "Vidu").Delete(&Vendor{}).Error)
	require.NoError(t, DB.Create(&Ability{Group: "default", Model: "viduq1-t2v", ChannelId: 4242, Enabled: true}).Error)
	t.Cleanup(func() {
		DB.Unscoped().Where("model = ?", "viduq1-t2v").Delete(&Ability{})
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
		t.Fatal("RefreshPricing deadlocked: default vendor mapping must not write inside updatePricing")
	}

	var count int64
	require.NoError(t, DB.Model(&Vendor{}).Where("name = ?", "Vidu").Count(&count).Error)
	assert.Zero(t, count, "refresh must not recreate a deleted vendor record")

	pricings := GetPricing()
	var found *Pricing
	for i := range pricings {
		if pricings[i].ModelName == "viduq1-t2v" {
			found = &pricings[i]
			break
		}
	}
	require.NotNil(t, found, "enabled ability must be listed in the pricing cache")
	assert.Equal(t, defaultVendorDisplayIDs["Vidu"], found.VendorID, "pricing must link the display vendor")
}
