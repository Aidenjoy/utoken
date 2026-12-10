package tests

import (
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// 创作平台不再有中转站任务表：未完成的视频任务按业务表自身状态恢复，
// 外部任务 ID 的前缀不参与任何筛选，历史任务与新任务一视同仁。
func TestPendingVideoRecoveryIsPrefixAgnostic(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })
	original := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = original })
	require.NoError(t, db.AutoMigrate(&model.DirectorVideoGeneration{}, &model.CanvasGeneration{}))

	const legacy = "task_creative-fixture"
	const external = "ark-123456"
	for _, id := range []string{legacy, external} {
		require.NoError(t, db.Create(&model.DirectorVideoGeneration{
			TaskID: id, Status: model.DirectorGenStatusProcessing, UserID: 1,
		}).Error)
		require.NoError(t, db.Create(&model.CanvasGeneration{
			TaskID: id, Status: model.DirectorGenStatusProcessing, Kind: "video", UserID: 1,
		}).Error)
	}
	// 提交中但尚未拿到外部任务 ID 的记录同样要被发现，由恢复流程标记为待核查。
	require.NoError(t, db.Create(&model.DirectorVideoGeneration{
		Status: model.DirectorGenStatusProcessing, UserID: 1, SubmissionStatus: model.SubmissionDispatching,
	}).Error)

	director, err := model.ListPendingDirectorVideoGenerations()
	require.NoError(t, err)
	require.Len(t, director, 3)

	canvas, err := model.ListPendingCanvasVideoGenerations()
	require.NoError(t, err)
	require.Len(t, canvas, 2)

	// 已结束的任务不再进入恢复列表
	require.NoError(t, db.Model(&model.DirectorVideoGeneration{}).Where("task_id = ?", legacy).
		Update("status", model.DirectorGenStatusSuccess).Error)
	director, err = model.ListPendingDirectorVideoGenerations()
	require.NoError(t, err)
	assert.Len(t, director, 2)
}
