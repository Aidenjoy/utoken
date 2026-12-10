package model

import (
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

// InitDB 打开独立数据库并只迁移创作平台自有表。
// 不创建任何中转站计费、渠道、令牌、订阅、支付或资金表。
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
	DB = db
	sqlDB, err := DB.DB()
	if err != nil {
		return err
	}
	sqlDB.SetMaxIdleConns(common.GetEnvOrDefault("SQL_MAX_IDLE_CONNS", 100))
	sqlDB.SetMaxOpenConns(common.GetEnvOrDefault("SQL_MAX_OPEN_CONNS", 1000))
	sqlDB.SetConnMaxLifetime(time.Second * time.Duration(common.GetEnvOrDefault("SQL_MAX_LIFETIME", 60)))

	common.SysLog("database migration started")
	if err = migrateDB(); err != nil {
		return err
	}
	return createRootAccountIfNeed()
}

// MigrateCreativeTables 只迁移创作平台自有表。
// 导出供迁移工具在独立目标库上复用，业务进程仍通过 InitDB 调用。
func MigrateCreativeTables() error {
	return migrateDB()
}

func migrateDB() error {
	if err := migrateSourceAssets(); err != nil {
		return err
	}
	return DB.AutoMigrate(
		&User{},
		&UtokenBinding{},
		&Option{},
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
		&DirectorAsset{},
		&DirectorAssetCategory{},
		&DirectorModelSettings{},
		&CreativeModelService{},
		&CreativeModelCredential{},
		&CreativeModelCategoryOverride{},
		&CanvasProject{},
		&CanvasGeneration{},
	)
}

func createRootAccountIfNeed() error {
	var count int64
	if err := DB.Model(&User{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	password := os.Getenv("CREATIVE_ROOT_PASSWORD")
	if password == "" {
		password = "123456"
		common.SysLog("no user exists, create a root user for you: username is root, password is 123456 (set CREATIVE_ROOT_PASSWORD to override)")
	}
	hashed, err := common.Password2Hash(password)
	if err != nil {
		return err
	}
	return DB.Create(&User{
		Username:    "root",
		Password:    hashed,
		Role:        common.RoleRootUser,
		Status:      common.UserStatusEnabled,
		DisplayName: "Root User",
	}).Error
}

func CheckSetup() {
	if GetSetup() != nil {
		constant.Setup = true
		return
	}
	if RootUserExists() {
		if err := DB.Create(&Setup{Version: common.Version, InitializedAt: time.Now().Unix()}).Error; err != nil {
			common.SysLog("failed to create setup record: " + err.Error())
		}
		constant.Setup = true
		return
	}
	common.SysLog("system is not initialized and no root user exists")
	constant.Setup = false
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
