package model

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"gorm.io/gorm"
)

// AssetDatabaseMode 只读核对部署指定的库身份与结构，不扫描、迁移或更新任何素材。
// 共享库是默认值。显式独立模式缺少任一前提时拒绝启动，避免向错误的表写入业务数据。
func AssetDatabaseMode(db *gorm.DB) (bool, error) {
	switch strings.TrimSpace(os.Getenv("YH_ASSET_MODE")) {
	case "", "shared":
		return false, nil
	case "isolated":
	default:
		return false, errors.New("YH_ASSET_MODE 仅支持 shared 或 isolated")
	}
	expected := strings.TrimSpace(os.Getenv("YH_ISOLATED_DB_NAME"))
	if expected == "" {
		return false, errors.New("独立素材库必须明确指定 YH_ISOLATED_DB_NAME")
	}
	// 步骤1。库名或 SQLite 绝对文件路径必须与服务器实际连接一致。
	m := db.Migrator()
	var actual string
	if db.Dialector.Name() == "sqlite" {
		var files []struct{ Name, File string }
		if err := db.Raw("PRAGMA database_list").Scan(&files).Error; err != nil {
			return false, err
		}
		for _, f := range files {
			if f.Name == "main" {
				actual = f.File
			}
		}
	} else {
		actual = m.CurrentDatabase()
	}
	if expected != actual {
		return false, errors.New("当前连接与指定独立素材库不一致")
	}
	// 步骤2。即使旧表为空也不允许新旧布局共用，绝不通过删除旧表解决。
	tables, err := m.GetTables()
	if err != nil {
		return false, err
	}
	for _, table := range tables {
		if strings.EqualFold(table, "director_assets") {
			return false, errors.New("存在旧导演素材表，请保持共享模式，独立模式需使用单独准备的数据库")
		}
	}
	// 步骤3。仅检查元数据。缺少结构时不发出 ALTER、CREATE 或回填语句。
	var source SourceAsset
	stmt := gorm.Statement{DB: db}
	if err := stmt.Parse(&source); err != nil {
		return false, err
	}
	cols, err := m.ColumnTypes(&source)
	if err != nil {
		return false, err
	}
	present := make(map[string]bool, len(cols))
	for _, col := range cols {
		present[col.Name()] = true
	}
	for _, field := range stmt.Schema.Fields {
		if field.DBName != "" && !field.IgnoreMigration && !present[field.DBName] {
			return false, fmt.Errorf("独立素材库缺少字段 %s，未进行任何迁移", field.DBName)
		}
	}
	for _, index := range stmt.Schema.ParseIndexes() {
		if index.Class == "UNIQUE" && !m.HasIndex(&source, index.Name) {
			return false, fmt.Errorf("独立素材库缺少唯一索引 %s", index.Name)
		}
	}
	if !m.HasTable(&Asset{}) || !m.HasTable(&AssetGroup{}) || !m.HasTable(&DirectorAssetCategory{}) {
		return false, errors.New("独立素材库缺少渠道或分类表")
	}
	return true, nil
}
