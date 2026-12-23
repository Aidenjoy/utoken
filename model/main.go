package model

import (
	"errors"
	"os"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var commonGroupCol string
var commonKeyCol string
var commonTrueVal string
var commonFalseVal string

// InitCol 初始化数据库方言相关的列名常量。InitDB 内部会调用；
// 测试包自行搭建 DB（不走 InitDB）时也须调用，否则 `group` 等保留列名为空导致查询失败。
func InitCol() {
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		commonGroupCol = `"group"`
		commonKeyCol = `"key"`
		commonTrueVal = "true"
		commonFalseVal = "false"
	} else {
		commonGroupCol = "`group`"
		commonKeyCol = "`key`"
		commonTrueVal = "1"
		commonFalseVal = "0"
	}
}

var DB *gorm.DB

func chooseDB(envName string) (*gorm.DB, common.DatabaseType, error) {
	dsn := os.Getenv(envName)
	if dsn == "" || strings.HasPrefix(dsn, "local") {
		// 运行库必须已存在。SQLite 默认会在路径错误时静默创建新数据库文件。
		path, _, _ := strings.Cut(strings.TrimPrefix(common.SQLitePath, "file:"), "?")
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			return nil, common.DatabaseTypeSQLite, errors.New("SQLite 数据库文件不存在或不可访问，禁止自动新建")
		}
		common.SysLog("SQL_DSN not set, using SQLite as database")
		db, err := gorm.Open(sqlite.Open(common.SQLitePath), &gorm.Config{PrepareStmt: true})
		return db, common.DatabaseTypeSQLite, err
	}
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		common.SysLog("using PostgreSQL as database")
		db, err := gorm.Open(postgres.New(postgres.Config{
			DSN:                  dsn,
			PreferSimpleProtocol: true,
		}), &gorm.Config{PrepareStmt: true})
		return db, common.DatabaseTypePostgreSQL, err
	}
	common.SysLog("using MySQL as database")
	if !strings.Contains(dsn, "parseTime") {
		if strings.Contains(dsn, "?") {
			dsn += "&parseTime=true"
		} else {
			dsn += "?parseTime=true"
		}
	}
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{PrepareStmt: true})
	return db, common.DatabaseTypeMySQL, err
}

// runningDB 仅由 InitDB 绑定，应用启动后模式不可变。测试通过显式注入独立连接构建夹具。
var runningDB *gorm.DB
var isolatedAssets bool

// runtimeDatabase 标识由 InitDB 打开的实际服务连接，用于区分素材表布局。
func runtimeDatabase() bool {
	return runningDB != nil
}

// SharedCreativeDB 共享库始终使用既有两表。不能根据表中是否有数据自动决定切换。
func SharedCreativeDB() bool {
	return runtimeDatabase() && !isolatedAssets
}

// InitDB 连接现有业务库。无论哪种素材模式，均不建表、改表、补数据或创建默认账号。
func InitDB() error {
	db, dbType, err := chooseDB("SQL_DSN")
	if err != nil {
		common.FatalLog(err)
		return err
	}
	common.SetMainDatabaseType(dbType)
	common.SetLogDatabaseType(dbType)
	InitCol()
	if common.DebugEnabled {
		db = db.Debug()
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	sqlDB.SetMaxIdleConns(common.GetEnvOrDefault("SQL_MAX_IDLE_CONNS", 100))
	sqlDB.SetMaxOpenConns(common.GetEnvOrDefault("SQL_MAX_OPEN_CONNS", 1000))
	sqlDB.SetConnMaxLifetime(time.Second * time.Duration(common.GetEnvOrDefault("SQL_MAX_LIFETIME", 60)))

	isolated, err := AssetDatabaseMode(db)
	if err != nil {
		_ = sqlDB.Close()
		return err
	}
	DB, runningDB, isolatedAssets = db, db, isolated
	if isolated {
		common.SysLog("asset storage: verified isolated schema")
	} else {
		common.SysLog("asset storage: shared, original tables")
	}
	return nil
}

// MigrateCreativeTables 补齐创作平台表结构并清除已废弃的桌面分项密钥，不搬运素材。
func MigrateCreativeTables() error {
	if DB == nil {
		return errors.New("数据库尚未初始化")
	}
	tables := []any{
		&Asset{}, &AssetGroup{},
		&User{},
		&UtokenBinding{},
		&Option{},
		&OperationAudit{}, // 超管渠道配置及首次同步使用审计表，不依赖积分服务初始化。
		&Setup{},
		&DirectorProject{},
		&DirectorEpisode{},
		&DirectorCharacter{},
		&DirectorScene{},
		&DirectorProp{},
		&DirectorStoryboard{},
		&DirectorImageGeneration{},
		&DirectorVideoGeneration{},
		&DirectorEditProject{},
		&DirectorAssetCategory{},
		&DirectorModelSettings{},
		&CreativeModelService{},
		&CreativeModelCredential{},
		&CreativeModelCategoryOverride{},
		&CompatCredential{}, &CompatWalletOrder{}, &CompatWalletReceipt{},
		&PromptTemplate{}, &CompatRequest{}, &DesktopAuthCode{},
	}
	if SharedCreativeDB() {
		tables = append(tables, &sharedSourceAsset{}, &DirectorAsset{})
	} else {
		tables = append(tables, &SourceAsset{})
	}
	if err := prepareTables(tables...); err != nil {
		return err
	}
	return retireDesktopModelKeys()
}

// CheckSetup 只读检查已有安装状态，缺少 setup 行时沿用原有 root 判断，不补行。
func CheckSetup() {
	constant.Setup = GetSetup() != nil || RootUserExists()
	if !constant.Setup {
		common.SysLog("system is not initialized and no root user exists")
	}
}

func CloseDB() error {
	if DB == nil {
		return nil
	}
	sqlDB, err := DB.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

var ()
