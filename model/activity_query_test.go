package model

import (
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"sync/atomic"
	"testing"
	"time"
)

// TestActivitySnapshotQueries 检查同一事实命中多个活动时，按事发版本取证且不逐活动查库。
func TestActivitySnapshotQueries(t *testing.T) {
	root, u, _ := activityFixture(t)
	var ids []int64
	for i := 0; i < 8; i++ {
		in := activityDraft()
		in.Rule.Stack = true
		a := publishRule(t, root, in)
		var v ActivityVersion
		require.NoError(t, DB.Where("activity_id=? AND status=?", a.ID, "published").First(&v).Error)
		ids = append(ids, v.ID)
	}
	var n atomic.Int64
	require.NoError(t, DB.Callback().Query().Before("gorm:query").Register("test:snapshot", func(tx *gorm.DB) {
		if !tx.DryRun && tx.Statement.Table == "activity_snapshot" {
			n.Add(1)
		}
	}))
	var event ActivityEvent
	at := time.Now().Add(time.Second)
	event.OccurredAt = at.UnixMilli()
	var c OperationConfig
	require.NoError(t, DB.First(&c).Error)
	subject, err := operationSubject(DB, u.Id)
	require.NoError(t, err)
	require.NoError(t, matchVersions(DB, &c, ActivityFact{UserID: u.Id, Kind: "USER_CHECK_IN", Source: "user", At: at}, subject, &event))
	t.Logf("snapshot queries=%d", n.Load())
	assert.Equal(t, ids, event.Snapshots.Data)
	assert.Equal(t, int64(1), n.Load())
}
