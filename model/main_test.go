package model

import (
	"os"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// TestMain 为模型层测试搭建独立的内存数据库，只迁移创作平台自有表。
func TestMain(m *testing.M) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		panic("failed to open test db: " + err.Error())
	}
	DB = db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled = false
	common.CryptoSecret = "creative-test-secret"
	InitCol()

	sqlDB, err := db.DB()
	if err != nil {
		panic("failed to get sql.DB: " + err.Error())
	}
	sqlDB.SetMaxOpenConns(1)

	if err := db.AutoMigrate(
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
	); err != nil {
		panic("failed to migrate: " + err.Error())
	}

	os.Exit(m.Run())
}
