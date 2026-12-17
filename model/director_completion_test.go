package model

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestDirectorCompletion 验证素材登记失败回滚、同一任务重放与错误上游编号隔离。
func TestDirectorCompletion(t *testing.T) {
	ledgerDB(t)
	require.NoError(t, DB.AutoMigrate(&DirectorImageGeneration{}, &DirectorVideoGeneration{}, &DirectorStoryboard{}, &SourceAsset{}))
	sb := DirectorStoryboard{UserID: 71, EpisodeID: 1, StoryboardNumber: 3}
	require.NoError(t, DB.Create(&sb).Error)
	g := DirectorImageGeneration{UserID: 71, StoryboardID: &sb.ID, ImageType: "storyboard", Status: DirectorGenStatusProcessing}
	require.NoError(t, g.Insert())
	failure := errors.New("fixture: asset unavailable")
	reject := true
	require.NoError(t, DB.Callback().Create().Before("gorm:create").Register("test:asset", func(tx *gorm.DB) {
		if tx.Statement.Table == "source_assets" && reject {
			tx.AddError(failure)
		}
	}))
	asset := DirectorAsset{Name: "首帧", EpisodeID: &sb.EpisodeID}
	require.ErrorIs(t, CompleteDirectorImage(g, asset, "initial"), failure)
	var read DirectorImageGeneration
	require.NoError(t, DB.First(&read, g.ID).Error)
	assert.Equal(t, DirectorGenStatusProcessing, read.Status)
	require.NoError(t, DB.First(&sb, sb.ID).Error)
	assert.Empty(t, sb.FirstFrameImage)
	reject = false
	require.NoError(t, CompleteDirectorImage(g, asset, "initial"))
	require.NoError(t, CompleteDirectorImage(g, asset, "ignored"))
	v := DirectorVideoGeneration{UserID: 71, StoryboardID: &sb.ID, Status: DirectorGenStatusProcessing, TaskID: "approved"}
	require.NoError(t, v.Insert())
	require.NoError(t, CompleteDirectorVideo(v.ID, 71, sb.ID, 1, "other", "wrong"))
	require.NoError(t, CompleteDirectorVideo(v.ID, 72, sb.ID, 1, "approved", "wrong"))
	reject = true
	require.ErrorIs(t, CompleteDirectorVideo(v.ID, 71, sb.ID, 1, "approved", "movie"), failure)
	reject = false
	require.NoError(t, CompleteDirectorVideo(v.ID, 71, sb.ID, 1, "approved", "movie"))
	require.NoError(t, CompleteDirectorVideo(v.ID, 71, sb.ID, 1, "approved", "ignored"))
	require.NoError(t, DB.First(&sb, sb.ID).Error)
	assert.Equal(t, "initial", sb.FirstFrameImage)
	assert.Equal(t, "movie", sb.VideoURL)
	var urls []string
	require.NoError(t, DB.Model(&SourceAsset{}).Where("storyboard_id=? AND user_id=?", sb.ID, 71).Order("id").Pluck("source_url", &urls).Error)
	assert.Equal(t, []string{"initial", "movie"}, urls)
}
