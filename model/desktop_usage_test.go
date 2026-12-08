package model

import (
	"context"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGetDesktopUsageLogsColdUnavailableDegrades 锁定桌面端使用日志输入预览的降级：
// 快照归档后冷表被删（冷数据迁走/清空），日志页本身必须正常返回、仅丢失输入预览，
// 绝不报错。
func TestGetDesktopUsageLogsColdUnavailableDegrades(t *testing.T) {
	truncateTables(t)

	now := time.Now().Unix()
	require.NoError(t, DB.Create(&Log{
		UserId: 7, Type: LogTypeConsume, ModelName: "gpt-test", RequestId: "req-desktop-cold", CreatedAt: now - 100,
	}).Error)
	require.NoError(t, DB.Create(&LogBody{
		RequestId:   "req-desktop-cold",
		RequestData: `{"messages":[{"role":"user","content":"hello preview"}]}`,
		CreatedAt:   now - 100,
	}).Error)
	archived, err := ArchiveOldLogBodies(context.Background(), now, 10)
	require.NoError(t, err)
	require.Equal(t, int64(1), archived)

	query := dto.DesktopUsageLogQuery{Limit: 10}
	items, total, err := GetDesktopUsageLogs(context.Background(), 7, query)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Len(t, items, 1)
	require.NotNil(t, items[0].UserInput)
	assert.Equal(t, "hello preview", *items[0].UserInput)

	require.NoError(t, DB.Migrator().DropTable(&LogBodyArchive{}))
	t.Cleanup(func() { require.NoError(t, DB.AutoMigrate(&LogBodyArchive{})) })

	items, total, err = GetDesktopUsageLogs(context.Background(), 7, query)
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)
	require.Len(t, items, 1)
	assert.Nil(t, items[0].UserInput)
}
