package model

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
)

// ColdStorageConfig 是页面配置的外接冷库（单行表，Id 恒为 1）。密码以
// AES-256-GCM 密文落库（common.EncryptSecret），任何接口都不回显明文或密文。
// 保存即生效：本节点立即重建外接冷库连接，并经 Redis 广播让其它节点同步重建；
// SyncOptions 周期轮询按 UpdatedAt 兜底刷新（广播丢失时最终一致）。
type ColdStorageConfig struct {
	Id                int    `json:"id" gorm:"primaryKey"`
	Enabled           bool   `json:"enabled"`
	Host              string `json:"host" gorm:"type:varchar(255)"`
	Port              int    `json:"port"`
	Username          string `json:"username" gorm:"type:varchar(128)"`
	PasswordEncrypted string `json:"-" gorm:"type:varchar(1024)"`
	DatabaseName      string `json:"database_name" gorm:"type:varchar(128)"`
	UpdatedAt         int64  `json:"updated_at"`
}

func (ColdStorageConfig) TableName() string {
	return "cold_storage_config"
}

// GetColdStorageConfig 读取页面配置；未配置时返回 (nil, nil)。
func GetColdStorageConfig() (*ColdStorageConfig, error) {
	var cfg ColdStorageConfig
	err := DB.Where("id = ?", 1).First(&cfg).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &cfg, nil
}

// SaveColdStorageConfig 保存配置（upsert 单行）。password 为空表示沿用已存密码；
// 写入成功后立即重建本节点外接冷库连接并广播其它节点。
func SaveColdStorageConfig(cfg *ColdStorageConfig, password string) error {
	if cfg == nil {
		return errors.New("cold storage config is required")
	}
	existing, err := GetColdStorageConfig()
	if err != nil {
		return err
	}
	if password != "" {
		encrypted, encErr := common.EncryptSecret(password)
		if encErr != nil {
			return encErr
		}
		cfg.PasswordEncrypted = encrypted
	} else if existing != nil {
		cfg.PasswordEncrypted = existing.PasswordEncrypted
	}
	if cfg.Enabled && cfg.PasswordEncrypted == "" {
		return errors.New("password is required when cold storage is enabled")
	}
	cfg.Id = 1
	cfg.UpdatedAt = common.GetTimestamp()
	if err := DB.Save(cfg).Error; err != nil {
		return err
	}
	ReloadLogBodyArchiveExternalDB()
	publishColdStorageInvalidation()
	return nil
}

// BuildDSN 生成 MySQL DSN。用 mysql.Config.FormatDSN 构造，密码中的特殊字符
// （@ / : ? 等）由驱动正确转义；带连接/读写超时，避免冷库故障拖死查询。
func (cfg *ColdStorageConfig) BuildDSN() (string, error) {
	password, err := common.DecryptSecret(cfg.PasswordEncrypted)
	if err != nil {
		return "", fmt.Errorf("decrypt cold storage password failed: %w", err)
	}
	return BuildColdStorageMySQLDSN(cfg.Host, cfg.Port, cfg.Username, password, cfg.DatabaseName), nil
}

// BuildColdStorageMySQLDSN 用明文连接参数构造 MySQL DSN（保存配置与测试连接共用）。
func BuildColdStorageMySQLDSN(host string, port int, username, password, database string) string {
	driverCfg := mysql.NewConfig()
	driverCfg.User = username
	driverCfg.Passwd = password
	driverCfg.Net = "tcp"
	driverCfg.Addr = fmt.Sprintf("%s:%d", host, port)
	driverCfg.DBName = database
	driverCfg.ParseTime = true
	driverCfg.Timeout = 5 * time.Second
	driverCfg.ReadTimeout = 10 * time.Second
	driverCfg.WriteTimeout = 10 * time.Second
	driverCfg.Params = map[string]string{"charset": "utf8mb4"}
	return driverCfg.FormatDSN()
}

// TestColdStorageConnection 用给定 DSN 做一次性连通性测试：单连接、5s 超时，
// 测完即关，不触碰只读回退连接。返回握手耗时（毫秒）。
func TestColdStorageConnection(dsn string) (int64, error) {
	db, _, err := openDBByDSN(dsn)
	if err != nil {
		return 0, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return 0, err
	}
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	if err := sqlDB.PingContext(ctx); err != nil {
		return 0, err
	}
	return time.Since(start).Milliseconds(), nil
}

// LogBodyArchiveExternalReady 报告只读回退连接是否就绪（页面状态展示用）。
func LogBodyArchiveExternalReady() bool {
	return getLogBodyArchiveExternalDB() != nil
}

// ResolveLogBodyArchiveExternalDSN 解析外接冷库 DSN：页面配置（启用）优先，
// 其次 LOG_BODY_ARCHIVE_SQL_DSN 环境变量。返回 (dsn, 来源 config|env|none)。
// 配置解密失败只记日志并回落环境变量，绝不影响启动与在线请求。
func ResolveLogBodyArchiveExternalDSN() (string, string) {
	cfg, err := GetColdStorageConfig()
	if err != nil {
		common.SysError("read cold storage config failed: " + err.Error())
	}
	if cfg != nil && cfg.Enabled {
		dsn, buildErr := cfg.BuildDSN()
		if buildErr == nil {
			return dsn, "config"
		}
		common.SysError("build cold storage DSN failed, fallback to env: " + buildErr.Error())
	}
	if dsn := os.Getenv("LOG_BODY_ARCHIVE_SQL_DSN"); dsn != "" {
		return dsn, "env"
	}
	return "", "none"
}

// OpenColdMigrationTargetDB 为迁移任务打开独立的目标库连接：连接池刻意很小
// （最多 2 个连接），与详情回查用的只读连接互不抢占。调用方负责 Close。
func OpenColdMigrationTargetDB() (*gorm.DB, error) {
	dsn, _ := ResolveLogBodyArchiveExternalDSN()
	if dsn == "" {
		return nil, errors.New("cold storage is not configured")
	}
	db, _, err := openDBByDSN(dsn)
	if err != nil {
		return nil, err
	}
	if sqlDB, dbErr := db.DB(); dbErr == nil {
		sqlDB.SetMaxIdleConns(1)
		sqlDB.SetMaxOpenConns(2)
		sqlDB.SetConnMaxLifetime(time.Minute)
	}
	return db, nil
}

// logBodyArchiveExternalMu 保护只读回退连接的读写；reload 串行化由
// logBodyArchiveExternalReloadMu 保证。测试可直接替换 logBodyArchiveExternalDB。
var logBodyArchiveExternalMu sync.RWMutex

var (
	logBodyArchiveExternalReloadMu sync.Mutex
	// logBodyArchiveExternalStamp 记录当前连接对应的配置版本（UpdatedAt），
	// 0 表示无页面配置（未配置或仅环境变量）。-1 表示尚未加载。
	logBodyArchiveExternalStamp int64 = -1
)

func getLogBodyArchiveExternalDB() *gorm.DB {
	logBodyArchiveExternalMu.RLock()
	defer logBodyArchiveExternalMu.RUnlock()
	return logBodyArchiveExternalDB
}

// ReloadLogBodyArchiveExternalDB 按最新配置/环境变量重建外接冷库只读连接。
// 打开失败时置空连接（冷读降级为「无数据」），不保留指向旧库的过期连接。
// 旧连接延迟 30s 关闭，让在途查询自然结束。
func ReloadLogBodyArchiveExternalDB() {
	logBodyArchiveExternalReloadMu.Lock()
	defer logBodyArchiveExternalReloadMu.Unlock()
	reloadLogBodyArchiveExternalDBLocked()
}

func reloadLogBodyArchiveExternalDBLocked() {
	dsn, _ := ResolveLogBodyArchiveExternalDSN()
	stamp := coldStorageConfigStamp()
	if dsn == "" {
		swapLogBodyArchiveExternalDB(nil)
		logBodyArchiveExternalStamp = stamp
		return
	}
	// 环境变量 DSN 可能没带网络超时：MySQL 目标补上，作为 SQL 超时之外的硬兜底。
	if !strings.HasPrefix(dsn, "postgres://") && !strings.HasPrefix(dsn, "postgresql://") && !strings.HasPrefix(dsn, "sqlite://") {
		separator := "?"
		if strings.Contains(dsn, "?") {
			separator = "&"
		}
		if !strings.Contains(dsn, "timeout=") {
			dsn += separator + "timeout=5s"
			separator = "&"
		}
		if !strings.Contains(dsn, "readTimeout=") {
			dsn += separator + "readTimeout=10s"
			separator = "&"
		}
		if !strings.Contains(dsn, "writeTimeout=") {
			dsn += separator + "writeTimeout=10s"
		}
	}
	db, _, err := openDBByDSN(dsn)
	if err != nil {
		common.SysError("external log body archive database unavailable, cold reads will degrade to no data: " + err.Error())
		swapLogBodyArchiveExternalDB(nil)
		logBodyArchiveExternalStamp = stamp
		return
	}
	if sqlDB, dbErr := db.DB(); dbErr == nil {
		sqlDB.SetMaxIdleConns(2)
		sqlDB.SetMaxOpenConns(5)
		sqlDB.SetConnMaxLifetime(time.Minute)
	}
	swapLogBodyArchiveExternalDB(db)
	logBodyArchiveExternalStamp = stamp
	common.SysLog("external log body archive database enabled (read-only fallback)")
}

func swapLogBodyArchiveExternalDB(db *gorm.DB) {
	logBodyArchiveExternalMu.Lock()
	old := logBodyArchiveExternalDB
	logBodyArchiveExternalDB = db
	logBodyArchiveExternalMu.Unlock()
	if old != nil && old != db {
		time.AfterFunc(30*time.Second, func() {
			if sqlDB, err := old.DB(); err == nil {
				_ = sqlDB.Close()
			}
		})
	}
}

func coldStorageConfigStamp() int64 {
	cfg, err := GetColdStorageConfig()
	if err != nil || cfg == nil || !cfg.Enabled {
		return 0
	}
	return cfg.UpdatedAt
}

// RefreshLogBodyArchiveExternalDBIfChanged 供 SyncOptions 周期调用：配置版本
// 变化（保存/停用/删除）才重建连接，平时只做一次主键查询，成本可忽略。
func RefreshLogBodyArchiveExternalDBIfChanged() {
	logBodyArchiveExternalReloadMu.Lock()
	defer logBodyArchiveExternalReloadMu.Unlock()
	if coldStorageConfigStamp() != logBodyArchiveExternalStamp {
		reloadLogBodyArchiveExternalDBLocked()
	}
}
