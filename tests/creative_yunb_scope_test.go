package tests

import (
	"os"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestYunbCreativeTaskScope can also run against an isolated checkout of the account site.
func TestYunbCreativeTaskScope(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })
	original := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = original })
	require.NoError(t, db.AutoMigrate(&model.Task{}, &model.DirectorVideoGeneration{}, &model.CanvasGeneration{}))
	const creative = "task_creative-fixture"
	// The X verifies that the underscore in the prefix is matched literally.
	const legacy = "taskXcreative-fixture"
	for _, id := range []string{creative, legacy} {
		require.NoError(t, db.Create(&model.Task{TaskID: id, Status: model.TaskStatusSubmitted, Progress: "10%", SubmitTime: 1}).Error)
		require.NoError(t, db.Create(&model.DirectorVideoGeneration{TaskID: id, Status: model.DirectorGenStatusProcessing}).Error)
		require.NoError(t, db.Create(&model.CanvasGeneration{TaskID: id, Status: model.DirectorGenStatusProcessing, Kind: "video"}).Error)
	}
	first, count := legacy, 1
	if os.Getenv("YUNB_COMPAT_EXPECT_UNPATCHED") == "true" {
		first, count = creative, 2
	}
	for _, rows := range [][]*model.Task{model.GetAllUnFinishSyncTasks(1), model.GetTimedOutUnfinishedTasks(2, 1)} {
		require.Len(t, rows, 1)
		assert.Equal(t, first, rows[0].TaskID)
	}
	director, err := model.ListPendingDirectorVideoGenerations()
	require.NoError(t, err)
	require.Len(t, director, count)
	assert.Equal(t, first, director[0].TaskID)
	canvas, err := model.ListPendingCanvasVideoGenerations()
	require.NoError(t, err)
	require.Len(t, canvas, count)
	assert.Equal(t, first, canvas[0].TaskID)
	assert.True(t, model.HasUnfinishedSyncTasks())
	require.NoError(t, db.Where("task_id = ?", legacy).Delete(&model.Task{}).Error)
	assert.Equal(t, count == 2, model.HasUnfinishedSyncTasks())
}
