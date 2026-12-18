package model

import (
	"fmt"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// sharedSourceAsset 保留共享库原有的智能素材结构，不把独立素材库的扩展字段带入旧表。
type sharedSourceAsset struct {
	ID        int64  `gorm:"primaryKey"`
	RefID     string `gorm:"type:varchar(64);uniqueIndex"`
	UserID    int    `gorm:"index"`
	Name      string `gorm:"type:varchar(191)"`
	AssetType string `gorm:"type:varchar(20)"`
	SourceURL string `gorm:"type:text"`
	FileSize  int64
	Status    string `gorm:"type:varchar(20);index"`
	CreatedAt int64  `gorm:"index"`
	UpdatedAt int64
}

// TableName 与智能素材的业务读写使用同一张表。
func (sharedSourceAsset) TableName() string { return (SourceAsset{}).TableName() }

// prepareTables 按模型补齐缺表和缺列。已有列和索引可能由其他版本维护，不能用完整 AutoMigrate 改写。
func prepareTables(models ...any) error {
	m := DB.Migrator()
	tables, err := m.GetTables()
	if err != nil {
		return fmt.Errorf("读取数据库表清单: %w", err)
	}
	for _, model := range models {
		stmt := &gorm.Statement{DB: DB}
		if err := stmt.Parse(model); err != nil {
			return err
		}
		table := stmt.Schema.Table
		if !slices.Contains(tables, table) {
			// MySQL 在建表语句内创建索引。其他方言的多条语句放入同一事务，避免留下不完整的新表。
			if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
				err = m.CreateTable(model)
			} else {
				err = DB.Transaction(func(tx *gorm.DB) error { return tx.Migrator().CreateTable(model) })
			}
			if err == nil {
				common.SysLog("database: created table " + table)
				continue
			}
			// 多实例可能同时启动，另一实例已建表时继续核对真实列。
			if !m.HasTable(model) {
				return fmt.Errorf("创建表 %s: %w", table, err)
			}
		}
		// 一次读取列名，不加载业务数据。执行 DDL 前释放连接，兼容单连接 SQLite。
		rows, err := DB.Table(table).Limit(0).Rows()
		if err != nil {
			return fmt.Errorf("读取表 %s: %w", table, err)
		}
		columns, err := rows.Columns()
		rows.Close()
		if err != nil {
			return fmt.Errorf("读取列 %s: %w", table, err)
		}
		for _, name := range stmt.Schema.DBNames {
			field := stmt.Schema.FieldsByDBName[name]
			if field.IgnoreMigration || slices.Contains(columns, name) {
				continue
			}
			// 旧智能素材库允许没有 ref_id。单加列却不建唯一索引会破坏原有引用分配逻辑。
			if _, shared := model.(*sharedSourceAsset); shared && name == "ref_id" {
				continue
			}
			// AddColumn 不创建 uniqueIndex，不能让账本等业务在缺少幂等约束时继续运行。
			if field.PrimaryKey || field.AutoIncrement || field.Unique || field.TagSettings["UNIQUEINDEX"] != "" {
				return fmt.Errorf("%s.%s 需要变更键约束，请人工核对", table, name)
			}
			// 不为旧记录猜测必填值，避免 MySQL 隐式填入零值。
			if field.NotNull && !field.HasDefaultValue {
				var exists int
				if err := DB.Table(table).Select("1").Limit(1).Scan(&exists).Error; err != nil {
					return fmt.Errorf("检查表 %s: %w", table, err)
				}
				if exists != 0 {
					return fmt.Errorf("%s.%s 缺少安全默认值，已保留原数据", table, name)
				}
			}
			if err := m.AddColumn(model, name); err != nil {
				if m.HasColumn(model, name) {
					continue
				}
				return fmt.Errorf("添加列 %s.%s: %w", table, name, err)
			}
			common.SysLog("database: added column " + table + "." + name)
		}
	}
	return nil
}
