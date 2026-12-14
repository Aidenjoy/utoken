package model

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// resetColdStorageState 清理页面配置与只读回退连接的全局状态，避免测试间串扰。
func resetColdStorageState(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		DB.Exec("DELETE FROM cold_storage_config")
		swapLogBodyArchiveExternalDB(nil)
		logBodyArchiveExternalStamp = -1
	})
}

// TestColdStorageConfigPasswordHandling 锁定密码契约：加密落库、JSON 序列化
// 不携带密文、留空保存沿用已存密码、启用时必须有密码。
func TestColdStorageConfigPasswordHandling(t *testing.T) {
	truncateTables(t)
	resetColdStorageState(t)

	cfg := &ColdStorageConfig{
		Enabled:      true,
		Host:         "127.0.0.1",
		Port:         13306,
		Username:     "cold_user",
		DatabaseName: "cold_db",
	}
	require.NoError(t, SaveColdStorageConfig(cfg, "p@ss:w?rd"))

	stored, err := GetColdStorageConfig()
	require.NoError(t, err)
	require.NotNil(t, stored)
	assert.NotEmpty(t, stored.PasswordEncrypted)
	assert.NotEqual(t, "p@ss:w?rd", stored.PasswordEncrypted)

	decrypted, err := common.DecryptSecret(stored.PasswordEncrypted)
	require.NoError(t, err)
	assert.Equal(t, "p@ss:w?rd", decrypted)

	serialized, err := common.Marshal(stored)
	require.NoError(t, err)
	assert.NotContains(t, string(serialized), stored.PasswordEncrypted, "API serialization must never expose the ciphertext")

	dsn, err := stored.BuildDSN()
	require.NoError(t, err)
	assert.Contains(t, dsn, "cold_user")
	assert.Contains(t, dsn, "tcp(127.0.0.1:13306)")
	assert.Contains(t, dsn, "timeout=5s")

	// 留空密码保存 → 沿用已存密码。
	updated := &ColdStorageConfig{
		Enabled:      true,
		Host:         "127.0.0.1",
		Port:         13306,
		Username:     "cold_user",
		DatabaseName: "cold_db",
	}
	require.NoError(t, SaveColdStorageConfig(updated, ""))
	stored, err = GetColdStorageConfig()
	require.NoError(t, err)
	decrypted, err = common.DecryptSecret(stored.PasswordEncrypted)
	require.NoError(t, err)
	assert.Equal(t, "p@ss:w?rd", decrypted)

	// 从未设置过密码时启用必须被拒绝。
	DB.Exec("DELETE FROM cold_storage_config")
	err = SaveColdStorageConfig(&ColdStorageConfig{
		Enabled:      true,
		Host:         "127.0.0.1",
		Port:         13306,
		Username:     "cold_user",
		DatabaseName: "cold_db",
	}, "")
	assert.Error(t, err)
}

// TestResolveColdStorageDSNPrecedence 锁定 DSN 来源优先级：启用的页面配置 >
// LOG_BODY_ARCHIVE_SQL_DSN 环境变量 > 无。
func TestResolveColdStorageDSNPrecedence(t *testing.T) {
	truncateTables(t)
	resetColdStorageState(t)
	t.Setenv("LOG_BODY_ARCHIVE_SQL_DSN", "sqlite://"+filepath.Join(t.TempDir(), "env.db"))

	dsn, source := ResolveLogBodyArchiveExternalDSN()
	assert.Equal(t, "env", source)
	assert.True(t, strings.HasPrefix(dsn, "sqlite://"))

	cfg := &ColdStorageConfig{
		Enabled:      true,
		Host:         "127.0.0.1",
		Port:         13306,
		Username:     "cold_user",
		DatabaseName: "cold_db",
	}
	require.NoError(t, SaveColdStorageConfig(cfg, "pw"))
	dsn, source = ResolveLogBodyArchiveExternalDSN()
	assert.Equal(t, "config", source)
	assert.Contains(t, dsn, "tcp(127.0.0.1:13306)")

	cfg.Enabled = false
	require.NoError(t, SaveColdStorageConfig(cfg, ""))
	_, source = ResolveLogBodyArchiveExternalDSN()
	assert.Equal(t, "env", source)

	t.Setenv("LOG_BODY_ARCHIVE_SQL_DSN", "")
	dsn, source = ResolveLogBodyArchiveExternalDSN()
	assert.Equal(t, "none", source)
	assert.Empty(t, dsn)
}

// TestColdStorageReloadDegradesAndRecovers 端到端覆盖「保存即生效 + 故障降级」：
// 环境变量 sqlite 外库可回查；启用指向不可达 MySQL 的页面配置后回退连接置空、
// 详情回查降级为未找到而非报错；停用配置后环境变量外库自动恢复。
func TestColdStorageReloadDegradesAndRecovers(t *testing.T) {
	truncateTables(t)
	resetColdStorageState(t)

	path := filepath.Join(t.TempDir(), "ext.db")
	ext, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, ext.AutoMigrate(&LogBodyArchive{}))
	require.NoError(t, ext.Create(&LogBodyArchive{
		Id: 7, RequestId: "ext-row", RequestData: "ext-req", ResponseData: "ext-resp", CreatedAt: 100,
	}).Error)
	extSQL, err := ext.DB()
	require.NoError(t, err)
	require.NoError(t, extSQL.Close())

	t.Setenv("LOG_BODY_ARCHIVE_SQL_DSN", "sqlite://"+path)
	ReloadLogBodyArchiveExternalDB()
	require.True(t, LogBodyArchiveExternalReady())

	body, found, err := GetLogBodyByRequestId("ext-row")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "ext-req", body.RequestData)

	// 启用不可达的页面配置：连接打开失败 → 回退连接置空，冷读降级为未找到。
	require.NoError(t, SaveColdStorageConfig(&ColdStorageConfig{
		Enabled:      true,
		Host:         "127.0.0.1",
		Port:         1,
		Username:     "cold_user",
		DatabaseName: "cold_db",
	}, "pw"))
	assert.False(t, LogBodyArchiveExternalReady())
	body, found, err = GetLogBodyByRequestId("ext-row")
	require.NoError(t, err, "cold read degradation must not surface errors to callers")
	assert.False(t, found)
	assert.Nil(t, body)

	// 停用页面配置 → 环境变量外库恢复。
	stored, err := GetColdStorageConfig()
	require.NoError(t, err)
	stored.Enabled = false
	require.NoError(t, SaveColdStorageConfig(stored, ""))
	assert.True(t, LogBodyArchiveExternalReady())
	_, found, err = GetLogBodyByRequestId("ext-row")
	require.NoError(t, err)
	assert.True(t, found)
}

// TestColdMigrateSharesArchiveLockGroup 锁定互斥契约：冷迁移与日志体归档共用
// log_body_archive 锁组，任一持锁时另一方不得领取任务；锁释放后可领取。
func TestColdMigrateSharesArchiveLockGroup(t *testing.T) {
	truncateTables(t)
	lockUntil := common.GetTimestamp() + 60

	archiveTask, err := CreateSystemTask(SystemTaskTypeLogBodyArchive, map[string]any{}, map[string]any{})
	require.NoError(t, err)
	migrateTask, err := CreateSystemTask(SystemTaskTypeLogBodyColdMigrate, map[string]any{}, map[string]any{})
	require.NoError(t, err)

	_, claimed, err := ClaimSystemTask(archiveTask.ID, archiveTask.Type, "runner-archive", lockUntil)
	require.NoError(t, err)
	require.True(t, claimed)

	_, claimed, err = ClaimSystemTaskWithLockGroup(migrateTask.ID, migrateTask.Type, SystemTaskTypeLogBodyArchive, "runner-migrate", lockUntil)
	require.NoError(t, err)
	assert.False(t, claimed, "migration must not run while archive holds the shared lock")

	require.NoError(t, FinishSystemTask(archiveTask.TaskID, "runner-archive", SystemTaskStatusSucceeded, map[string]any{}, ""))

	_, claimed, err = ClaimSystemTaskWithLockGroup(migrateTask.ID, migrateTask.Type, SystemTaskTypeLogBodyArchive, "runner-migrate", lockUntil)
	require.NoError(t, err)
	require.True(t, claimed, "migration must acquire the lock after archive finishes")

	// 反向：迁移持锁期间新的归档任务同样被阻塞。
	archiveTask2, err := CreateSystemTask(SystemTaskTypeLogBodyArchive, map[string]any{}, map[string]any{})
	require.NoError(t, err)
	_, claimed, err = ClaimSystemTask(archiveTask2.ID, archiveTask2.Type, "runner-archive-2", lockUntil)
	require.NoError(t, err)
	assert.False(t, claimed, "archive must not run while migration holds the shared lock")
}
