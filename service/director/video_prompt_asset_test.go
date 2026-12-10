package director

import (
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestVideoPromptAssetReferencesBecomeMediaInputs(t *testing.T) {
	previous := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	model.DB = db
	t.Cleanup(func() { model.DB = previous; _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.SourceAsset{}, &model.Asset{}))
	assets := []*model.SourceAsset{
		{UserID: 21, AssetType: model.AssetTypeImage},
		{UserID: 21, AssetType: model.AssetTypeVideo},
		{UserID: 21, AssetType: model.AssetTypeAudio},
	}
	for _, a := range assets {
		require.NoError(t, a.Insert())
	}
	image := "asset://" + assets[0].RefID
	video := fmt.Sprintf("asset://yun-%d", assets[1].ID)
	audio := "asset://" + assets[2].RefID
	input := VideoGenRequest{Prompt: image + " " + video + " " + audio + " " + image}
	foreign := input
	require.Error(t, foreign.attachPromptAssets(22))
	require.NoError(t, input.attachPromptAssets(21))
	assert.Equal(t, "参考图1 参考视频1 参考音频1 参考图1", input.Prompt)
	assert.Equal(t, []string{image}, input.ReferenceImages)
	assert.Equal(t, []string{video}, input.ReferenceVideos)
	assert.Equal(t, []string{audio}, input.ReferenceAudio)
}
