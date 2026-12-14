package model

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestSaveAndGetLogBody 锁定使用日志请求/返回体快照的存取往返：SaveLogBody 落库后
// GetLogBodyByRequestId 能按 request_id 原样取回两侧文本，且 CreatedAt 被写入。
func TestSaveAndGetLogBody(t *testing.T) {
	truncateTables(t)

	req := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`)
	resp := []byte(`{"choices":[{"message":{"content":"hello"}}]}`)
	require.NoError(t, SaveLogBody("req-roundtrip", req, resp))

	body, ok, err := GetLogBodyByRequestId("req-roundtrip")
	require.NoError(t, err)
	require.True(t, ok)
	require.NotNil(t, body)
	assert.Equal(t, "req-roundtrip", body.RequestId)
	assert.Equal(t, string(req), body.RequestData)
	assert.Equal(t, string(resp), body.ResponseData)
	assert.Greater(t, body.CreatedAt, int64(0))
}

// TestSaveLogBodySkipsEmpty 锁定跳过硬边界：requestId 为空、或两侧皆空时直接返回 nil
// 且不落库（不产生空行，也不因缺 request_id 触发唯一索引冲突）；单侧非空仍应保留。
func TestSaveLogBodySkipsEmpty(t *testing.T) {
	truncateTables(t)

	// requestId 为空 → 跳过
	require.NoError(t, SaveLogBody("", []byte("req"), []byte("resp")))
	_, ok, err := GetLogBodyByRequestId("")
	require.NoError(t, err)
	assert.False(t, ok)

	// 两侧皆空 → 跳过（即使 requestId 非空）
	require.NoError(t, SaveLogBody("req-empty", nil, nil))
	_, ok, err = GetLogBodyByRequestId("req-empty")
	require.NoError(t, err)
	assert.False(t, ok)

	// 单侧非空 → 落库（返回体为空也应保留请求体）
	require.NoError(t, SaveLogBody("req-only", []byte("req"), nil))
	body, ok, err := GetLogBodyByRequestId("req-only")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "req", body.RequestData)
	assert.Empty(t, body.ResponseData)
}

// TestSaveLogBodyDuplicateRequestIdIdempotent 锁定幂等防重：同一 request_id 重复写入
// 不报错（OnConflict DoNothing），且只保留第一条内容——重试不会覆盖已有快照。
func TestSaveLogBodyDuplicateRequestIdIdempotent(t *testing.T) {
	truncateTables(t)

	require.NoError(t, SaveLogBody("req-dup", []byte("first-req"), []byte("first-resp")))
	// 重复写入同一 request_id：不报错，且不覆盖第一条
	require.NoError(t, SaveLogBody("req-dup", []byte("second-req"), []byte("second-resp")))

	body, ok, err := GetLogBodyByRequestId("req-dup")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "first-req", body.RequestData)
	assert.Equal(t, "first-resp", body.ResponseData)

	// 唯一索引保证只有一行
	var count int64
	require.NoError(t, DB.Model(&LogBody{}).Where("request_id = ?", "req-dup").Count(&count).Error)
	assert.Equal(t, int64(1), count)
}

// TestGetLogBodyByRequestIdMissing 锁定未命中语义：不存在的 request_id 返回
// (nil, false, nil)——历史日志无快照时详情接口据此回空，而非报错。
func TestGetLogBodyByRequestIdMissing(t *testing.T) {
	truncateTables(t)

	body, ok, err := GetLogBodyByRequestId("does-not-exist")
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Nil(t, body)
}

// TestGetLogUserIdByRequestId 锁定 bodies 接口鉴权所依赖的归属查询：命中返回该日志行的
// user_id 与 true；空 requestId 或未命中返回 (0, false, nil)（handler 据此回 404）。
func TestGetLogUserIdByRequestId(t *testing.T) {
	truncateTables(t)

	require.NoError(t, DB.Create(&Log{UserId: 42, RequestId: "req-owner", Type: LogTypeConsume}).Error)

	userId, found, err := GetLogUserIdByRequestId("req-owner")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, 42, userId)

	// 未命中
	userId, found, err = GetLogUserIdByRequestId("nope")
	require.NoError(t, err)
	assert.False(t, found)
	assert.Equal(t, 0, userId)

	// 空 requestId
	userId, found, err = GetLogUserIdByRequestId("")
	require.NoError(t, err)
	assert.False(t, found)
	assert.Equal(t, 0, userId)
}

// TestArchiveOldLogBodiesPreservesAllData 锁定热表过期归档的核心不变量：过期行分批
// 移入冷表，边界及新行留在热表，迁移前后总条数与正文完全一致，历史读取透明回退。
func TestArchiveOldLogBodiesPreservesAllData(t *testing.T) {
	truncateTables(t)

	cutoff := time.Now().Add(-30 * 24 * time.Hour).Unix()
	bodies := []LogBody{
		{RequestId: "req-old-1", RequestData: "old-request-1", ResponseData: "old-response-1", CreatedAt: cutoff - 100},
		{RequestId: "req-old-2", RequestData: "old-request-2", ResponseData: "old-response-2", CreatedAt: cutoff - 1},
		{RequestId: "req-boundary", RequestData: "new-request", ResponseData: "new-response", CreatedAt: cutoff},
	}
	require.NoError(t, DB.Create(&bodies).Error)

	archived, err := ArchiveOldLogBodies(context.Background(), cutoff, 1)
	require.NoError(t, err)
	assert.Equal(t, int64(1), archived)
	archived, err = ArchiveOldLogBodies(context.Background(), cutoff, 1)
	require.NoError(t, err)
	assert.Equal(t, int64(1), archived)
	archived, err = ArchiveOldLogBodies(context.Background(), cutoff, 1)
	require.NoError(t, err)
	assert.Zero(t, archived)

	var hotCount, archiveCount int64
	require.NoError(t, DB.Model(&LogBody{}).Count(&hotCount).Error)
	require.NoError(t, DB.Model(&LogBodyArchive{}).Count(&archiveCount).Error)
	assert.Equal(t, int64(1), hotCount)
	assert.Equal(t, int64(2), archiveCount)
	assert.Equal(t, int64(len(bodies)), hotCount+archiveCount)

	for _, expected := range bodies {
		actual, ok, err := GetLogBodyByRequestId(expected.RequestId)
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, expected.RequestData, actual.RequestData)
		assert.Equal(t, expected.ResponseData, actual.ResponseData)
		assert.Equal(t, expected.CreatedAt, actual.CreatedAt)
	}
}

// TestArchiveOldLogBodiesRetryKeepsExistingArchive 模拟冷表已写入后的重试：热表存在
// 同一 request_id 时不重复插冷表，但仍能移除热表，最终只保留一份完整快照。
func TestArchiveOldLogBodiesRetryKeepsExistingArchive(t *testing.T) {
	truncateTables(t)

	const cutoff = int64(1000)
	require.NoError(t, DB.Create(&LogBodyArchive{
		RequestId: "req-retry", RequestData: "saved-request", ResponseData: "saved-response", CreatedAt: cutoff - 1,
	}).Error)
	require.NoError(t, DB.Create(&LogBody{
		RequestId: "req-retry", RequestData: "saved-request", ResponseData: "saved-response", CreatedAt: cutoff - 1,
	}).Error)

	archived, err := ArchiveOldLogBodies(context.Background(), cutoff, 100)
	require.NoError(t, err)
	assert.Equal(t, int64(1), archived)

	var hotCount, archiveCount int64
	require.NoError(t, DB.Model(&LogBody{}).Count(&hotCount).Error)
	require.NoError(t, DB.Model(&LogBodyArchive{}).Count(&archiveCount).Error)
	assert.Zero(t, hotCount)
	assert.Equal(t, int64(1), archiveCount)

	body, ok, err := GetLogBodyByRequestId("req-retry")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "saved-request", body.RequestData)
	assert.Equal(t, "saved-response", body.ResponseData)
}

// TestArchiveOldLogBodiesRejectsMismatchedArchive 锁定异常归档的保护边界：同一
// request_id 的冷表内容若与原行不同，归档必须失败并保留热表，不能用旧副本覆盖事实。
func TestArchiveOldLogBodiesRejectsMismatchedArchive(t *testing.T) {
	truncateTables(t)

	const cutoff = int64(1000)
	require.NoError(t, DB.Create(&LogBodyArchive{
		RequestId: "req-mismatch", RequestData: "different-request", ResponseData: "different-response", CreatedAt: cutoff - 1,
	}).Error)
	require.NoError(t, DB.Create(&LogBody{
		RequestId: "req-mismatch", RequestData: "original-request", ResponseData: "original-response", CreatedAt: cutoff - 1,
	}).Error)

	archived, err := ArchiveOldLogBodies(context.Background(), cutoff, 10)
	require.ErrorContains(t, err, "archive verification failed")
	assert.Zero(t, archived)

	body, ok, err := GetLogBodyByRequestId("req-mismatch")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "original-request", body.RequestData)
	assert.Equal(t, "original-response", body.ResponseData)
	var archiveCount int64
	require.NoError(t, DB.Model(&LogBodyArchive{}).Count(&archiveCount).Error)
	assert.Equal(t, int64(1), archiveCount)
}

// TestArchiveOldLogBodiesFailureKeepsHotRows 用数据库主动拒绝冷表写入模拟故障：
// 整个批次必须回滚，热表原行仍在，绝不能出现“冷表没写入、热表却删了”。
func TestArchiveOldLogBodiesFailureKeepsHotRows(t *testing.T) {
	truncateTables(t)

	const cutoff = int64(1000)
	require.NoError(t, DB.Create(&LogBody{
		RequestId: "req-failure", RequestData: "request", ResponseData: "response", CreatedAt: cutoff - 1,
	}).Error)
	require.NoError(t, DB.Exec(`CREATE TRIGGER fail_log_body_archive BEFORE INSERT ON log_bodies_archive
		BEGIN SELECT RAISE(FAIL, 'forced archive failure'); END`).Error)
	t.Cleanup(func() {
		require.NoError(t, DB.Exec("DROP TRIGGER fail_log_body_archive").Error)
	})

	archived, err := ArchiveOldLogBodies(context.Background(), cutoff, 10)
	require.Error(t, err)
	assert.Zero(t, archived)

	var hotCount, archiveCount int64
	require.NoError(t, DB.Model(&LogBody{}).Count(&hotCount).Error)
	require.NoError(t, DB.Model(&LogBodyArchive{}).Count(&archiveCount).Error)
	assert.Equal(t, int64(1), hotCount)
	assert.Zero(t, archiveCount)
}

// TestGetLogBodyByRequestIdColdTableDroppedDegrades 锁定冷数据被清空（删表）后的优雅
// 降级：归档后冷表被删，读取必须返回「无数据」(nil,false,nil) 而非报错；热表读取不受影响。
func TestGetLogBodyByRequestIdColdTableDroppedDegrades(t *testing.T) {
	truncateTables(t)

	require.NoError(t, DB.Create(&LogBody{
		RequestId: "req-cold-gone", RequestData: "cold-req", ResponseData: "cold-resp", CreatedAt: 900,
	}).Error)
	archived, err := ArchiveOldLogBodies(context.Background(), 1000, 10)
	require.NoError(t, err)
	require.Equal(t, int64(1), archived)

	require.NoError(t, DB.Migrator().DropTable(&LogBodyArchive{}))
	t.Cleanup(func() { require.NoError(t, DB.AutoMigrate(&LogBodyArchive{})) })

	body, ok, err := GetLogBodyByRequestId("req-cold-gone")
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Nil(t, body)

	// 热表命中不受冷表缺失影响
	require.NoError(t, SaveLogBody("req-hot-alive", []byte("hot-req"), []byte("hot-resp")))
	body, ok, err = GetLogBodyByRequestId("req-hot-alive")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "hot-req", body.RequestData)
}

// TestGetLogBodyByRequestIdExternalArchiveFallback 锁定外接冷库回退：本地冷表未命中时
// 回查外接库（LOG_BODY_ARCHIVE_SQL_DSN 对应的连接），快照原样取回。
func TestGetLogBodyByRequestIdExternalArchiveFallback(t *testing.T) {
	truncateTables(t)

	external, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "cold.db")), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, external.AutoMigrate(&LogBodyArchive{}))
	require.NoError(t, external.Create(&LogBodyArchive{
		RequestId: "req-external", RequestData: "ext-req", ResponseData: "ext-resp", CreatedAt: 123,
	}).Error)
	saved := logBodyArchiveExternalDB
	logBodyArchiveExternalDB = external
	t.Cleanup(func() {
		logBodyArchiveExternalDB = saved
		if sqlDB, dbErr := external.DB(); dbErr == nil {
			require.NoError(t, sqlDB.Close())
		}
	})

	body, ok, err := GetLogBodyByRequestId("req-external")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "ext-req", body.RequestData)
	assert.Equal(t, "ext-resp", body.ResponseData)
	assert.Equal(t, int64(123), body.CreatedAt)
}

// TestGetLogBodyByRequestIdExternalUnavailableDegrades 锁定外接冷库不可达时的降级：
// 连接已关闭、查询必然失败，但读取返回「无数据」，绝不报错。
func TestGetLogBodyByRequestIdExternalUnavailableDegrades(t *testing.T) {
	truncateTables(t)

	external, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "cold.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := external.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())
	saved := logBodyArchiveExternalDB
	logBodyArchiveExternalDB = external
	t.Cleanup(func() { logBodyArchiveExternalDB = saved })

	body, ok, err := GetLogBodyByRequestId("req-any")
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Nil(t, body)
}

// TestGetLogBodyByRequestIdColdReadDisabled 锁定冷读总开关：LOG_BODY_ARCHIVE_READ_ENABLED=false
// 时只读热表，冷表已有数据一律按「无数据」降级。
func TestGetLogBodyByRequestIdColdReadDisabled(t *testing.T) {
	truncateTables(t)
	t.Setenv("LOG_BODY_ARCHIVE_READ_ENABLED", "false")

	require.NoError(t, DB.Create(&LogBodyArchive{
		RequestId: "req-cold-off", RequestData: "cold-req", ResponseData: "cold-resp", CreatedAt: 1,
	}).Error)
	body, ok, err := GetLogBodyByRequestId("req-cold-off")
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Nil(t, body)

	require.NoError(t, SaveLogBody("req-hot-on", []byte("hot-req"), nil))
	body, ok, err = GetLogBodyByRequestId("req-hot-on")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "hot-req", body.RequestData)
}
