// cmd/creative-migrate 把原中转站中的创作业务数据迁移到独立库。
//
// 只迁移历史用户资料与创作业务数据；口令、角色、资金、额度、渠道、令牌、订阅、支付、账单与消费日志一律不迁。
// 源库全程只读，任何写入都只发生在目标库。
//
// 用法：
//
//	go run ./cmd/creative-migrate \
//	  --source 'user:pass@tcp(127.0.0.1:3306)/legacy?parseTime=true' \
//	  --target 'user:pass@tcp(127.0.0.1:3306)/creative?parseTime=true' \
//	  --mode preview
//
// 模式：
//   - preview：只读统计待迁行数、冲突、孤儿记录与异常账号，不写目标库
//   - apply：按用户维度事务写入，单个用户失败只回滚该用户
//   - verify：逐表比对行数与归属，并确认目标库不含资金/渠道类表
//   - reset：清空目标库中的创作表（仅限迁移专用目标库）
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/model"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"

	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 迁移范围内的表。顺序即写入顺序：先身份，再主表，最后依赖主表的明细。
var migratedTables = []string{
	"users",
	"director_projects",
	"director_episodes",
	"director_characters",
	"director_scenes",
	"director_props",
	"director_storyboards",
	"director_image_generations",
	"director_video_generations",
	"director_edit_projects",
	"source_assets",
	"director_asset_categories",
}

// 目标库中一旦出现这些表，说明混入了中转站能力，校验必须失败。
// 使用精确表名匹配，避免把 director_image_generations 等业务表误判。
var forbiddenTables = map[string]bool{
	"channels":            true,
	"abilities":           true,
	"tokens":              true,
	"redemptions":         true,
	"users_quota":         true,
	"wallet_summaries":    true,
	"funding_sources":     true,
	"topups":              true,
	"payment_orders":      true,
	"subscriptions":       true,
	"subscription_orders": true,
	"coupons":             true,
	"logs":                true,
	"quota_logs":          true,
	"task_billing":        true,
	"model_prices":        true,
	"token_rates":         true,
	"organizations":       true,
	"agents":              true,
}

func main() {
	source := flag.String("source", "", "源库 DSN（只读）")
	target := flag.String("target", "", "目标库 DSN（独立创作库）")
	mode := flag.String("mode", "preview", "preview | apply | verify | reset")
	flag.Parse()

	if *target == "" {
		fatal("--target 不能为空")
	}
	if *mode != "reset" && *source == "" {
		fatal("--source 不能为空")
	}

	if (*mode == "apply" || *mode == "reset") && os.Getenv("YH_ASSET_MODE") != "isolated" {
		fatal("共享库禁止导入或重置")
	}
	targetDB, err := openDB(*target)
	if err != nil {
		fatal("打开目标库失败: %v", err)
	}
	// 预览和校验绝不建表；写入命令仅允许明确核验过的独立目标。
	if *mode == "apply" || *mode == "reset" {
		if ok, err := model.AssetDatabaseMode(targetDB); err != nil || !ok {
			fatal("共享库或未核验的目标不允许导入、清空")
		}
	}

	switch *mode {
	case "preview":
		src, err := openDB(*source)
		if err != nil {
			fatal("打开源库失败: %v", err)
		}
		runPreview(src, targetDB)
	case "apply":
		src, err := openDB(*source)
		if err != nil {
			fatal("打开源库失败: %v", err)
		}
		runApply(src, targetDB)
	case "verify":
		src, err := openDB(*source)
		if err != nil {
			fatal("打开源库失败: %v", err)
		}
		if err = runVerify(src, targetDB); err != nil {
			fatal("校验失败: %v", err)
		}
	case "reset":
		if err = runReset(targetDB); err != nil {
			fatal("清空失败: %v", err)
		}
	default:
		fatal("未知模式: %s", *mode)
	}
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

func openDB(dsn string) (*gorm.DB, error) {
	cfg := &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		return gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), cfg)
	}
	// 与 model.chooseDB 保持一致：local 前缀或 sqlite 路径使用 SQLite
	if strings.HasPrefix(dsn, "local") || strings.HasSuffix(dsn, ".db") || strings.HasPrefix(dsn, "file:") {
		return gorm.Open(sqlite.Open(dsn), cfg)
	}
	if !strings.Contains(dsn, "parseTime") {
		if strings.Contains(dsn, "?") {
			dsn += "&parseTime=true"
		} else {
			dsn += "?parseTime=true"
		}
	}
	return gorm.Open(mysql.Open(dsn), cfg)
}

// tableExists 判断表是否存在，兼容三种数据库。
func tableExists(db *gorm.DB, name string) bool {
	return db.Migrator().HasTable(name)
}

// creativeRows 保持旧工具的导演迁移范围，不能顺带搬运共享表中的智能原件、渠道或桌面数据。
func creativeRows(db *gorm.DB, table string) *gorm.DB {
	q := db.Table(table)
	if table == "source_assets" {
		q = q.Where("library=? AND director_asset_id IS NOT NULL", "director")
	}
	return q
}

// sourceRowCount 统计源表行数；表不存在时返回 0。
func sourceRowCount(db *gorm.DB, table string) int64 {
	if !tableExists(db, table) {
		return 0
	}
	var count int64
	if err := creativeRows(db, table).Count(&count).Error; err != nil {
		return 0
	}
	return count
}

func runPreview(src, target *gorm.DB) {
	fmt.Println("== 迁移预览（源库只读，不写目标库） ==")

	fmt.Println("\n-- 待迁行数 --")
	for _, table := range migratedTables {
		fmt.Printf("%-32s %d\n", table, sourceRowCount(src, table))
	}

	fmt.Println("\n-- 按用户分布（前 10） --")
	if tableExists(src, "director_projects") {
		type row struct {
			UserID int
			Count  int64
		}
		var rows []row
		src.Table("director_projects").
			Select("user_id, COUNT(*) AS count").
			Group("user_id").Order("count DESC").Limit(10).Scan(&rows)
		for _, r := range rows {
			fmt.Printf("user_id=%-8d %d 个项目\n", r.UserID, r.Count)
		}
	}

	fmt.Println("\n-- 目标库同 ID 冲突 --")
	conflicts := 0
	for _, table := range migratedTables {
		if !tableExists(src, table) || !tableExists(target, table) {
			continue
		}
		var count int64
		// 源库和目标库是两个连接，不可用目标连接执行源表子查询。
		var after int64
		for {
			var ids []int64
			if err := creativeRows(src, table).Where("id>?", after).Order("id").Limit(400).Pluck("id", &ids).Error; err != nil {
				fatal("无法预检 %s: %v", table, err)
			}
			if len(ids) == 0 {
				break
			}
			var hits int64
			if err := target.Table(table).Where("id IN ?", ids).Count(&hits).Error; err != nil {
				fatal("无法比对 %s: %v", table, err)
			}
			count += hits
			after = ids[len(ids)-1]
		}
		if count > 0 {
			fmt.Printf("%-32s 已存在 %d 条\n", table, count)
			conflicts += int(count)
		}
	}
	if conflicts == 0 {
		fmt.Println("无冲突")
	}

	fmt.Println("\n-- 孤儿记录（引用了不存在的用户） --")
	orphans := 0
	for _, table := range migratedTables {
		if table == "users" || !tableExists(src, table) || !tableExists(src, "users") {
			continue
		}
		if !hasColumn(src, table, "user_id") {
			continue
		}
		var count int64
		creativeRows(src, table).
			Where("user_id NOT IN (SELECT id FROM users)").
			Count(&count)
		if count > 0 {
			fmt.Printf("%-32s %d 条\n", table, count)
			orphans += int(count)
		}
	}
	if orphans == 0 {
		fmt.Println("无孤儿记录")
	}

	fmt.Println("\n-- 异常账号 --")
	if tableExists(src, "users") {
		var missingName int64
		src.Table("users").Where("username IS NULL OR username = ''").Count(&missingName)
		fmt.Printf("缺少用户名: %d（历史口令不会导入）\n", missingName)
	}

	fmt.Println("\n-- 素材 URL 域名分布（前 10） --")
	if tableExists(src, "source_assets") && src.Dialector.Name() == "mysql" {
		type row struct {
			Host  string
			Count int64
		}
		var rows []row
		creativeRows(src, "source_assets").
			Select("SUBSTRING_INDEX(SUBSTRING_INDEX(source_url, '/', 3), '/', -1) AS host, COUNT(*) AS count").
			Where("source_url IS NOT NULL AND source_url <> ''").
			Group("host").Order("count DESC").Limit(10).Scan(&rows)
		for _, r := range rows {
			fmt.Printf("%-48s %d\n", r.Host, r.Count)
		}
	}

	fmt.Println("\n预览完成。共享库禁止导入或重置。")
}

// hasColumn 判断列是否存在，兼容三种数据库。
func hasColumn(db *gorm.DB, table, column string) bool {
	return db.Migrator().HasColumn(table, column)
}

func runApply(src, target *gorm.DB) {
	if tableExists(src, "director_assets") || !hasColumn(src, "source_assets", "director_asset_id") {
		fatal("旧布局或共享源库不支持此导入命令")
	}

	fmt.Println("== 执行迁移（按用户事务写入，源库只读） ==")

	userIDs, err := distinctUserIDs(src)
	if err != nil {
		fatal("读取用户列表失败: %v", err)
	}
	fmt.Printf("待迁用户数: %d\n", len(userIDs))

	failed := 0
	for _, userID := range userIDs {
		if err = migrateUser(src, target, userID); err != nil {
			failed++
			fmt.Printf("user_id=%d 迁移失败并已回滚: %v\n", userID, err)
			continue
		}
		fmt.Printf("user_id=%d 完成\n", userID)
	}

	fmt.Printf("\n迁移结束：成功 %d，失败 %d\n", len(userIDs)-failed, failed)
	if failed > 0 {
		fatal("存在失败用户，请修复后重跑（已成功的用户可安全跳过）")
	}
	fmt.Println("请执行 --mode verify 做校验。")
}

// distinctUserIDs 汇总所有迁移表中出现过的用户 ID。
func distinctUserIDs(src *gorm.DB) ([]int, error) {
	seen := map[int]bool{}
	for _, table := range migratedTables {
		if !tableExists(src, table) || !hasColumn(src, table, "user_id") {
			continue
		}
		var ids []int
		if err := creativeRows(src, table).Distinct("user_id").Pluck("user_id", &ids).Error; err != nil {
			return nil, err
		}
		for _, id := range ids {
			if id > 0 {
				seen[id] = true
			}
		}
	}
	if tableExists(src, "users") {
		var ids []int
		if err := src.Table("users").Pluck("id", &ids).Error; err != nil {
			return nil, err
		}
		for _, id := range ids {
			if id > 0 {
				seen[id] = true
			}
		}
	}

	result := make([]int, 0, len(seen))
	for id := range seen {
		result = append(result, id)
	}
	sort.Ints(result)
	return result, nil
}

// migrateUser 在单个事务内迁移一个用户的全部创作数据。
// 只复制迁移范围内的列，目标库中不存在的中转站列自然被忽略。
func migrateUser(src, target *gorm.DB, userID int) error {
	return target.Transaction(func(tx *gorm.DB) error {
		if tableExists(src, "users") {
			if err := copyRows(src, tx, "users", "id = ?", userID); err != nil {
				return err
			}
		}
		for _, table := range migratedTables {
			if table == "users" || !tableExists(src, table) || !hasColumn(src, table, "user_id") {
				continue
			}
			if err := copyRows(src, tx, table, "user_id = ?", userID); err != nil {
				return err
			}
		}
		return nil
	})
}

// copyRows 按目标表实际存在的列复制数据，避免把源库的中转站列带入独立库。
func copyRows(src, tx *gorm.DB, table, where string, arg any) error {
	targetColumns, err := columnNames(tx, table)
	if err != nil {
		return err
	}
	sourceColumns, err := columnNames(src, table)
	if err != nil {
		return err
	}

	sourceSet := map[string]bool{}
	for _, name := range sourceColumns {
		sourceSet[strings.ToLower(name)] = true
	}

	var selected []string
	for _, name := range targetColumns {
		// 源库只提供归属资料。禁止带入登录凭据或管理角色。
		if table == "users" && (strings.EqualFold(name, "password") || strings.EqualFold(name, "role")) {
			continue
		}
		if sourceSet[strings.ToLower(name)] {
			selected = append(selected, name)
		}
	}
	if len(selected) == 0 {
		return nil
	}

	// 主键冲突必须由目标库拒绝，不自动覆盖。
	rows := []map[string]any{}
	if err := creativeRows(src, table).Select(selected).Where(where, arg).Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	if table == "users" {
		for _, row := range rows {
			row["password"] = "!inactive"
			row["role"] = common.RoleCommonUser
		}
	}
	return tx.Table(table).CreateInBatches(rows, 100).Error
}

// columnNames 读取表列名，兼容三种数据库。
func columnNames(db *gorm.DB, table string) ([]string, error) {
	columns, err := db.Migrator().ColumnTypes(table)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(columns))
	for _, column := range columns {
		names = append(names, column.Name())
	}
	return names, nil
}

func runVerify(src, target *gorm.DB) error {
	fmt.Println("== 迁移校验 ==")
	ok := true

	fmt.Println("\n-- 行数比对 --")
	for _, table := range migratedTables {
		sourceCount := sourceRowCount(src, table)
		targetCount := sourceRowCount(target, table)
		status := "OK"
		if targetCount < sourceCount {
			status = "不足"
			ok = false
		}
		fmt.Printf("%-32s 源 %-8d 目标 %-8d %s\n", table, sourceCount, targetCount, status)
	}

	fmt.Println("\n-- 归属比对 --")
	for _, table := range migratedTables {
		if table == "users" || !tableExists(target, table) || !hasColumn(target, table, "user_id") {
			continue
		}
		type row struct {
			UserID int
			Count  int64
		}
		var sourceRows, targetRows []row
		creativeRows(src, table).Select("user_id, COUNT(*) AS count").Group("user_id").Scan(&sourceRows)
		creativeRows(target, table).Select("user_id, COUNT(*) AS count").Group("user_id").Scan(&targetRows)

		targetMap := map[int]int64{}
		for _, r := range targetRows {
			targetMap[r.UserID] = r.Count
		}
		mismatch := 0
		for _, r := range sourceRows {
			if targetMap[r.UserID] != r.Count {
				mismatch++
			}
		}
		if mismatch > 0 {
			ok = false
			fmt.Printf("%-32s %d 个用户的归属或数量不一致\n", table, mismatch)
		}
	}

	fmt.Println("\n-- 资金与中转站表残留 --")
	residual := false
	for _, table := range listTables(target) {
		if forbiddenTables[strings.ToLower(table)] {
			fmt.Printf("发现禁止表: %s\n", table)
			residual = true
		}
	}
	if residual {
		ok = false
	} else {
		fmt.Println("无资金、渠道、令牌、订阅、支付或日志表")
	}

	fmt.Println("\n-- 关联完整性 --")
	broken := 0
	for _, check := range []struct{ table, column, ref string }{
		{"director_episodes", "project_id", "director_projects"},
		{"source_assets", "project_id", "director_projects"},
	} {
		if !tableExists(target, check.table) || !tableExists(target, check.ref) {
			continue
		}
		var count int64
		target.Table(check.table).
			Where(check.column + " IS NOT NULL AND " + check.column + " NOT IN (SELECT id FROM " + check.ref + ")").
			Count(&count)
		if count > 0 {
			broken += int(count)
			fmt.Printf("%s.%s 有 %d 条悬空引用\n", check.table, check.column, count)
		}
	}
	if broken > 0 {
		ok = false
	}

	if !ok {
		return errors.New("校验未通过")
	}
	fmt.Println("\n校验通过。")
	return nil
}

// listTables 列出目标库中的全部表。
func listTables(db *gorm.DB) []string {
	var tables []string
	if db.Migrator().HasTable("information_schema.tables") {
		db.Raw("SELECT table_name FROM information_schema.tables WHERE table_schema = CURRENT_SCHEMA()").Scan(&tables)
	}
	if len(tables) == 0 {
		// SQLite
		db.Raw("SELECT name FROM sqlite_master WHERE type = 'table'").Scan(&tables)
	}
	return tables
}

func runReset(target *gorm.DB) error {
	// 合并后同表还有智能原件，旧工具绝不能清空共享表或其所有者。
	var n int64
	if err := target.Model(&model.SourceAsset{}).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("目标库含共享素材，请使用空的独立迁移库")
	}

	fmt.Println("== 清空目标库创作表（仅限迁移专用目标库） ==")
	for i := len(migratedTables) - 1; i >= 0; i-- {
		table := migratedTables[i]
		if table == "source_assets" {
			continue
		}
		if !tableExists(target, table) {
			continue
		}
		if err := target.Exec("DELETE FROM " + table).Error; err != nil {
			return err
		}
		fmt.Printf("已清空 %s\n", table)
	}
	return nil
}
