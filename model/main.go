package model

import (
	"fmt"
	"log"
	"math"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/billing_setting"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/clickhouse"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var commonGroupCol string
var commonKeyCol string
var commonTrueVal string
var commonFalseVal string

var logKeyCol string
var logGroupCol string

// jsonScanBytes 归一化 json 列的驱动返回值:不同驱动/协议模式下同一列可能
// 以 []byte 或 string 返回,静默丢弃 string 会导致字段被清零而不报错。
func jsonScanBytes(value any) []byte {
	switch v := value.(type) {
	case []byte:
		return v
	case string:
		return []byte(v)
	default:
		return nil
	}
}

// InitCol 初始化数据库方言相关的列名常量。InitDB 内部会调用；
// 测试包自行搭建 DB（不走 InitDB）时也须调用，否则 `group` 等保留列名为空导致查询失败。
func InitCol() {
	// init common column names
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
	switch common.LogDatabaseType() {
	case common.DatabaseTypePostgreSQL:
		logGroupCol = `"group"`
		logKeyCol = `"key"`
	default:
		logGroupCol = "`group`"
		logKeyCol = "`key`"
	}
}

var DB *gorm.DB

var LOG_DB *gorm.DB

func createRootAccountIfNeed() error {
	var user User
	//if user.Status != common.UserStatusEnabled {
	if err := DB.First(&user).Error; err != nil {
		common.SysLog(common.LogText("no user exists, create a root user for you: username is root, password is 123456"))
		hashedPassword, err := common.Password2Hash("123456")
		if err != nil {
			return err
		}
		rootUser := User{
			Username:    "root",
			Password:    hashedPassword,
			Role:        common.RoleRootUser,
			Status:      common.UserStatusEnabled,
			DisplayName: "Root User",
			AccessToken: nil,
			Quota:       100000000 * common.MicroPerQuota,
		}
		DB.Create(&rootUser)
	}
	return nil
}

func CheckSetup() {
	setup := GetSetup()
	if setup == nil {
		// No setup record exists, check if we have a root user
		if RootUserExists() {
			common.SysLog(common.LogText("system is not initialized, but root user exists"))
			// Create setup record
			newSetup := Setup{
				Version:       common.Version,
				InitializedAt: time.Now().Unix(),
			}
			err := DB.Create(&newSetup).Error
			if err != nil {
				common.SysLog(common.LogText("failed to create setup record: %s", err.Error()))
			}
			constant.Setup = true
		} else {
			common.SysLog(common.LogText("system is not initialized and no root user exists"))
			constant.Setup = false
		}
	} else {
		// Setup record exists, system is initialized
		common.SysLog(common.LogText("system is already initialized at: %s", time.Unix(setup.InitializedAt, 0).String()))
		constant.Setup = true
	}
}

func isClickHouseDSN(dsn string) bool {
	return strings.HasPrefix(dsn, "clickhouse://") ||
		strings.HasPrefix(dsn, "tcp://") ||
		strings.HasPrefix(dsn, "http://") ||
		strings.HasPrefix(dsn, "https://")
}

func normalizeClickHouseDSN(dsn string) string {
	parsed, err := url.Parse(dsn)
	if err != nil || parsed.Scheme != "https" {
		return dsn
	}
	query := parsed.Query()
	if _, ok := query["secure"]; !ok {
		query.Set("secure", "true")
		parsed.RawQuery = query.Encode()
	}
	return parsed.String()
}

func chooseDB(envName string, isLog bool) (*gorm.DB, common.DatabaseType, error) {
	dsn := os.Getenv(envName)
	if dsn != "" {
		if isClickHouseDSN(dsn) {
			if !isLog {
				return nil, "", fmt.Errorf("%s does not support ClickHouse; use SQLite, MySQL, or PostgreSQL for the primary database and LOG_SQL_DSN for ClickHouse logs", envName)
			}
			common.SysLog(common.LogText("using ClickHouse as log database"))
			dialect := clickHouseDialector{&clickhouse.Dialector{Config: &clickhouse.Config{DSN: normalizeClickHouseDSN(dsn)}}}
			db, err := openDatabase(dialect, false)
			return db, common.DatabaseTypeClickHouse, err
		}
		if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
			// Use PostgreSQL
			common.SysLog(common.LogText("using PostgreSQL as database"))
			// 同时关闭 pgx 隐式与 GORM 显式预处理语句:命名 prepared statement 与
			// 事务池代理(PgBouncer/Neon/Supabase)不兼容,会触发 FATAL 08P01/42P05。
			db, err := openDatabase(postgresMigrationDialector{postgres.Dialector{Config: &postgres.Config{
				DSN:                  dsn,
				PreferSimpleProtocol: true,
			}}}, false)
			return db, common.DatabaseTypePostgreSQL, err
		}
		if strings.HasPrefix(dsn, "local") {
			common.SysLog(common.LogText("SQL_DSN not set, using SQLite as database"))
			db, err := openDatabase(sqliteDialector{sqlite.Dialector{DSN: common.SQLitePath}}, true)
			return db, common.DatabaseTypeSQLite, err
		}
		if strings.HasPrefix(dsn, "sqlite://") {
			// fork：显式 sqlite:// 文件 DSN（与外接冷库 openDBByDSN 同一约定）。
			common.SysLog(common.LogText("using SQLite as database"))
			db, err := openDatabase(sqliteDialector{sqlite.Dialector{DSN: strings.TrimPrefix(dsn, "sqlite://")}}, true)
			return db, common.DatabaseTypeSQLite, err
		}
		// Use MySQL
		common.SysLog(common.LogText("using MySQL as database"))
		// check parseTime
		if !strings.Contains(dsn, "parseTime") {
			if strings.Contains(dsn, "?") {
				dsn += "&parseTime=true"
			} else {
				dsn += "?parseTime=true"
			}
		}
		db, err := openDatabase(mysqlMigrationDialector{mysql.Dialector{Config: &mysql.Config{DSN: dsn}}}, true)
		return db, common.DatabaseTypeMySQL, err
	}
	// Use SQLite
	common.SysLog(common.LogText("SQL_DSN not set, using SQLite as database"))
	db, err := openDatabase(sqliteDialector{sqlite.Dialector{DSN: common.SQLitePath}}, true)
	return db, common.DatabaseTypeSQLite, err
}

// openDBByDSN 按显式 DSN 打开数据库（PostgreSQL / SQLite / 默认 MySQL），
// 供 chooseDB 与外接冷库（页面配置或 LOG_BODY_ARCHIVE_SQL_DSN）共用。
// sqlite:// 前缀后是文件路径（或 :memory:），MySQL DSN 自动补 parseTime。
func openDBByDSN(dsn string) (*gorm.DB, common.DatabaseType, error) {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		db, err := gorm.Open(postgres.New(postgres.Config{
			DSN:                  dsn,
			PreferSimpleProtocol: true, // disables implicit prepared statement usage
		}), &gorm.Config{
			PrepareStmt: true, // precompile SQL
		})
		return db, common.DatabaseTypePostgreSQL, err
	}
	if strings.HasPrefix(dsn, "sqlite://") {
		db, err := gorm.Open(sqlite.Open(strings.TrimPrefix(dsn, "sqlite://")), &gorm.Config{
			PrepareStmt: true, // precompile SQL
		})
		return db, common.DatabaseTypeSQLite, err
	}
	// check parseTime
	if !strings.Contains(dsn, "parseTime") {
		if strings.Contains(dsn, "?") {
			dsn += "&parseTime=true"
		} else {
			dsn += "?parseTime=true"
		}
	}
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
		PrepareStmt: true, // precompile SQL
	})
	return db, common.DatabaseTypeMySQL, err
}

func InitDB() (err error) {
	db, dbType, err := chooseDB("SQL_DSN", false)
	if err == nil {
		common.SetMainDatabaseType(dbType)
		if os.Getenv("LOG_SQL_DSN") == "" {
			common.SetLogDatabaseType(dbType)
		}
		InitCol()
		if common.DebugEnabled {
			db = db.Debug()
		}
		DB = db
		// MySQL charset/collation startup check: ensure Chinese-capable charset
		if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
			if err := checkMySQLChineseSupport(DB); err != nil {
				panic(err)
			}
		}
		if err := ensureUserQuotaColumns(DB, common.MainDatabaseType()); err != nil {
			return err
		}
		sqlDB, err := DB.DB()
		if err != nil {
			return err
		}
		sqlDB.SetMaxIdleConns(common.GetEnvOrDefault("SQL_MAX_IDLE_CONNS", 100))
		sqlDB.SetMaxOpenConns(common.GetEnvOrDefault("SQL_MAX_OPEN_CONNS", 1000))
		sqlDB.SetConnMaxLifetime(time.Second * time.Duration(common.GetEnvOrDefault("SQL_MAX_LIFETIME", 60)))

		if !common.IsMasterNode {
			// Only the master node migrates. A node that cannot read the deadline
			// keeps rejecting legacy access tokens instead of refusing to start.
			if err := EnsureLegacyAccessTokenRetireAt(common.GetTimestamp()); err != nil {
				common.SysError(common.LogText("initialize legacy access token deadline: %s", err.Error()))
			}
			return nil
		}
		if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
			//_, _ = sqlDB.Exec("ALTER TABLE channels MODIFY model_mapping TEXT;") // TODO: delete this line when most users have upgraded
		}
		common.SysLog(common.LogText("database migration started"))
		err = migrateDB()
		return err
	} else {
		common.FatalLog(err)
	}
	return err
}

func InitLogDB() (err error) {
	if os.Getenv("LOG_SQL_DSN") == "" {
		LOG_DB = DB
		common.SetLogDatabaseType(common.MainDatabaseType())
		InitCol()
		// 单库部署不走 migrateLOGDB，审计日志迁移与运营工作台快照回填仍需执行（主库已迁移）。
		if common.IsMasterNode {
			if err := MigrateAuditLogs(); err != nil {
				return err
			}
			if err := backfillQuotaDataPaidColumns(); err != nil {
				return err
			}
			return correctUserUsedQuotaOrgPaid()
		}
		return nil
	}
	db, dbType, err := chooseDB("LOG_SQL_DSN", true)
	if err == nil {
		common.SetLogDatabaseType(dbType)
		InitCol()
		if common.DebugEnabled {
			db = db.Debug()
		}
		LOG_DB = db
		// If log DB is MySQL, also ensure Chinese-capable charset
		if common.UsingLogDatabase(common.DatabaseTypeMySQL) {
			if err := checkMySQLChineseSupport(LOG_DB); err != nil {
				panic(err)
			}
		}
		sqlDB, err := LOG_DB.DB()
		if err != nil {
			return err
		}
		sqlDB.SetMaxIdleConns(common.GetEnvOrDefault("SQL_MAX_IDLE_CONNS", 100))
		sqlDB.SetMaxOpenConns(common.GetEnvOrDefault("SQL_MAX_OPEN_CONNS", 1000))
		sqlDB.SetConnMaxLifetime(time.Second * time.Duration(common.GetEnvOrDefault("SQL_MAX_LIFETIME", 60)))

		if !common.IsMasterNode {
			return nil
		}
		common.SysLog(common.LogText("database migration started"))
		err = migrateLOGDB()
		if err != nil {
			return err
		}
		// 日志库迁移完成后回填主库 quota_data 快照列（覆盖 ClickHouse 与关系型日志库），
		// 再一次性修正历史个人钱包用量里误计的企业池实付。
		if err := backfillQuotaDataPaidColumns(); err != nil {
			return err
		}
		return correctUserUsedQuotaOrgPaid()
	} else {
		common.FatalLog(err)
	}
	return err
}

var userQuotaColumns = []string{"quota", "used_quota", "aff_quota", "aff_history"}

// ensureUserQuotaColumns rejects a legacy 32-bit wallet schema before any
// migrations run. The 64-bit-only build intentionally does not auto-upgrade
// an existing wallet; operators must migrate it explicitly before starting.
func ensureUserQuotaColumns(db *gorm.DB, dbType common.DatabaseType) error {
	if common.GetEnvOrDefaultBool("SKIP_64BIT_QUOTA_SCHEMA_CHECK", false) {
		common.SysLog(common.LogText("SKIP_64BIT_QUOTA_SCHEMA_CHECK=true; skipping user quota schema check"))
		return nil
	}
	if db == nil || dbType == common.DatabaseTypeSQLite {
		return nil
	}
	if !db.Migrator().HasTable(&User{}) {
		return nil
	}
	columnTypes, err := db.Migrator().ColumnTypes(&User{})
	if err != nil {
		return fmt.Errorf("failed to inspect users schema: %w", err)
	}
	for _, expected := range userQuotaColumns {
		for _, actual := range columnTypes {
			if !strings.EqualFold(actual.Name(), expected) {
				continue
			}
			dataType := actual.DatabaseTypeName()
			if !is64BitIntegerType(dbType, dataType) {
				return fmt.Errorf("users.%s uses %s; 32-bit is not supported", expected, dataType)
			}
		}
	}
	return nil
}

func is64BitIntegerType(dbType common.DatabaseType, dataType string) bool {
	normalized := strings.ToLower(strings.TrimSpace(dataType))
	switch dbType {
	case common.DatabaseTypeMySQL:
		return normalized == "bigint" || normalized == "unsigned bigint" || normalized == "bigint unsigned"
	case common.DatabaseTypePostgreSQL:
		return normalized == "bigint" || normalized == "int8"
	default:
		return false
	}
}

func migrateDB() error {
	if err := migrateTokenKeyUniqueness(DB); err != nil {
		return err
	}
	if err := migratePrefillGroupUniqueness(DB); err != nil {
		return err
	}
	// Migrate price_amount column from float/double to decimal for existing tables
	migrateSubscriptionPlanPriceAmount()
	// Migrate model_limits column from varchar to text for existing tables
	if err := migrateTokenModelLimitsToText(); err != nil {
		return err
	}
	// SQLite 存量 tokens 表预加 Ark AK/SK 普通列，规避 ADD COLUMN ... UNIQUE 限制
	if err := EnsureTokenArkColumnsSQLite(); err != nil {
		return err
	}
	// SQLite 存量 user_subscriptions 去掉遗留 float 默认值，规避 AutoMigrate 重建 decimal 列崩溃
	if err := normalizeUserSubscriptionFloatDefaultsSQLite(); err != nil {
		return err
	}
	if err := migrateOptionPrimaryKey(DB); err != nil {
		common.SysError(common.LogText("failed to migrate options primary key: %s", err.Error()))
	}

	err := DB.AutoMigrate(
		&Channel{},
		&Token{},
		&User{},
		&DesktopAuthCode{},
		&DesktopAuthSession{},
		&ConversationInfo{},
		&ConversationMessageDetail{},
		&UserSession{},
		&AuthFlow{},
		&ExternalIdentityClaim{},
		&PasskeyCredential{},
		&Option{},
		&LoginEncryptionKey{},
		&Redemption{},
		&Ability{},
		&Log{},
		&LogBody{},
		&LogBodyArchive{},
		&ColdStorageConfig{},
		&Midjourney{},
		&TopUp{},
		&QuotaData{},
		&Task{},
		&TaskPlugin{},
		&Model{},
		&ModelInfo{},
		&Vendor{},
		&PrefillGroup{},
		&Setup{},
		&TwoFA{},
		&TwoFABackupCode{},
		&Checkin{},
		&SubscriptionOrder{},
		&UserSubscription{},
		&SubscriptionPreConsumeRecord{},
		&Coupon{},
		&CouponPreConsumeRecord{},
		&DiscountTemplate{},
		&DiscountTemplateUser{},
		&CustomOAuthProvider{},
		&UserOAuthBinding{},
		&PerfMetric{},
		&SystemInstance{},
		&SystemTask{},
		&SystemTaskLock{},
		&CasbinRule{},
		&AuthzRole{},
		&Asset{},
		&SourceAsset{},
		&AssetGroup{},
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
		&DirectorUserToken{},
		&DirectorEntityAsset{},
		&CanvasProject{},
		&CanvasGeneration{},
		&Organization{},
		&OrgMember{},
		&QuotaTransfer{},
		&QuotaAdjustMark{},
		&Agent{},
		&InviteCode{},
		&PromptTemplate{},
		&ChannelUpstreamRecharge{},
		&ChannelUpstreamReconciliation{},
		&UpstreamTrialPlan{},
		&UpstreamGraduationRecord{},
		&UpstreamAdjustmentRecord{},
		&ChannelDiscountRecord{},
		&UserAccessToken{},
	)
	if err != nil {
		return err
	}
	if err := InitializeUserAuthVersions(); err != nil {
		return err
	}
	if err := EnsureLegacyAccessTokenRetireAt(common.GetTimestamp()); err != nil {
		return fmt.Errorf("initialize legacy access token deadline: %w", err)
	}
	if err := InitializeExternalIdentityClaims(); err != nil {
		return err
	}
	// 「折扣邀请码」已降级为纯邀请码：码不再携带折扣，改由代理商的按模型授权决定
	// 成员能调哪些模型、能享多少折扣。旧表 discount_invite_codes 的 discount 列已无意义，
	// 整体废弃并换成新表 invite_codes。
	if err := dropObsoleteDiscountCodeTable(); err != nil {
		return err
	}
	// 「设置费率」由单字段改为期望折扣/采购折扣两字段：为已有 token_rate 的旧数据反推分子分母
	if err := backfillTokenRateDiscounts(); err != nil {
		return err
	}
	// 智能素材对外引用由 yun-<id> 改为 asset-<时间戳>-sm<三位数字>：为历史源素材补发 ref_id
	if err := backfillSourceAssetRefIDs(); err != nil {
		return err
	}
	// 渠道优惠统一口径：旧手工补录/渠道级测试计划映射进新表（幂等，旧表保留）
	if err := migrateChannelDiscountRecords(); err != nil {
		return err
	}
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		if err := ensureSubscriptionPlanTableSQLite(); err != nil {
			return err
		}
	} else {
		if err := DB.AutoMigrate(&SubscriptionPlan{}); err != nil {
			return err
		}
	}
	// 归一化历史脏状态：AI 改写曾把分集 status 写成枚举外的 "rewritten"，改写进度现由 script_content 判断
	if err := DB.Model(&DirectorEpisode{}).Where("status = ?", "rewritten").
		Update("status", DirectorStatusDraft).Error; err != nil {
		return err
	}
	// 归一化历史素材：scene 列为后加的可空列，旧行为 NULL/空串，统一归属视频工厂
	if err := DB.Model(&DirectorAsset{}).Where("scene IS NULL OR scene = ''").
		Update("scene", AssetSceneVideoFactory).Error; err != nil {
		return err
	}
	// 金额口径换算为 micro：必须在渠道优惠记录迁移之后（其产物按旧口径落库）、
	// 任何按金额回填（InitLogDB 内的 backfill*）之前完成。
	if err := migrateMicroQuotaMainDB(); err != nil {
		return err
	}
	return dropDirectorRedundantColumns()
}

// dropObsoleteDiscountCodeTable 删除废弃的 discount_invite_codes 表。
// 该表在下线前已整体清空（折扣码功能改由 invite_codes 承接），因此直接删表而非迁移数据；
// 幂等：表不存在时跳过。Migrator.DropTable 按方言生成 DROP TABLE，三库通用。
func dropObsoleteDiscountCodeTable() error {
	m := DB.Migrator()
	if !m.HasTable("discount_invite_codes") {
		return nil
	}
	if err := m.DropTable("discount_invite_codes"); err != nil {
		return fmt.Errorf("drop table discount_invite_codes: %w", err)
	}
	common.SysLog("dropped obsolete table: discount_invite_codes")
	return nil
}

// dropDirectorRedundantColumns 清理云导演实体表的冗余列（外观/描述等已统一合并进 prompt 列）。
// 先将旧列内容回填到空的 prompt，再删列；幂等：列不存在时跳过。
// GORM Migrator 按方言生成 DROP COLUMN（SQLite 需 3.35+）。
func dropDirectorRedundantColumns() error {
	// 回填：旧行 prompt 为空但外观/描述有值时，先搬进 prompt
	backfills := []struct {
		model  any
		source string
	}{
		{&DirectorCharacter{}, "appearance"},
		{&DirectorProp{}, "description"},
	}
	m := DB.Migrator()
	for _, b := range backfills {
		if m.HasColumn(b.model, b.source) {
			table := DB.Model(b.model)
			if err := table.Where("prompt = '' AND "+b.source+" <> ''").
				Update("prompt", gorm.Expr(b.source)).Error; err != nil {
				return fmt.Errorf("backfill %s: %w", b.source, err)
			}
		}
	}
	drops := []struct {
		model  any
		column string
	}{
		{&DirectorCharacter{}, "description"},
		{&DirectorCharacter{}, "appearance"},
		{&DirectorCharacter{}, "personality"},
		{&DirectorCharacter{}, "reference_images"},
		{&DirectorCharacter{}, "seed_value"},
		{&DirectorCharacter{}, "sort_order"},
		{&DirectorScene{}, "storyboard_count"},
		{&DirectorProp{}, "description"},
		{&DirectorProp{}, "reference_images"},
		{&DirectorProject{}, "total_duration"},
		{&DirectorProject{}, "metadata"},
		{&DirectorEpisode{}, "duration"},
		{&DirectorEpisode{}, "thumbnail"},
		{&DirectorEpisode{}, "video_url"},
		{&DirectorStoryboard{}, "sound_effect"},
		{&DirectorStoryboard{}, "description"},
		{&DirectorStoryboard{}, "last_frame_image"},
		{&DirectorStoryboard{}, "composed_image"},
		{&DirectorStoryboard{}, "reference_images"},
		{&DirectorStoryboard{}, "subtitle_url"},
		{&DirectorStoryboard{}, "composed_video_url"},
		{&DirectorImageGeneration{}, "frame_type"},
		{&DirectorImageGeneration{}, "negative_prompt"},
		{&DirectorImageGeneration{}, "seed"},
		{&DirectorVideoGeneration{}, "image_gen_id"},
		{&DirectorVideoGeneration{}, "image_url"},
		{&DirectorVideoGeneration{}, "seed"},
	}
	for _, d := range drops {
		if !m.HasColumn(d.model, d.column) {
			continue
		}
		if err := m.DropColumn(d.model, d.column); err != nil {
			return fmt.Errorf("drop column %s: %w", d.column, err)
		}
		common.SysLog("dropped redundant director column: " + d.column)
	}
	// 整集拼接功能已被在线剪辑取代，废弃表整体删除
	if m.HasTable("director_video_merges") {
		if err := m.DropTable("director_video_merges"); err != nil {
			return fmt.Errorf("drop table director_video_merges: %w", err)
		}
		common.SysLog("dropped obsolete director table: director_video_merges")
	}
	return nil
}

// backfillTokenRateDiscounts 为「设置费率」改造前已有 token_rate 的用户/企业回填折扣分子分母。
// 旧数据只有费率 R，按当时公式（费率=期望折扣/采购折扣）以「分母=1、分子=R」反推（R = R/1），管理员后续可再修改。
// 费率公式后改为 渠道采购折扣/客户期望折扣，本回填产生的 (期望=R, 采购=1) 不再复现 R；但 token_rate 是
// 持久化计费真源、不随公式重算，故存量费率不受影响，仅下次保存才按新公式生效。
// 幂等：purchase_discount=0 仅表示未经新 UI 设置过；回填后置 1，新 UI 保存时两折扣均 >0，都不会再次命中。
func backfillTokenRateDiscounts() error {
	backfill := map[string]any{
		"purchase_discount": 1,
		"expected_discount": gorm.Expr("token_rate"),
	}
	if err := DB.Model(&User{}).
		Where("token_rate > 0 AND purchase_discount = 0").
		Updates(backfill).Error; err != nil {
		return err
	}
	return DB.Model(&Organization{}).
		Where("token_rate > 0 AND purchase_discount = 0").
		Updates(backfill).Error
}

func migrateLOGDB() error {
	if err := MigrateAuditLogs(); err != nil {
		return err
	}
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		return migrateClickHouseLogDB()
	}
	if err := LOG_DB.AutoMigrate(&Log{}); err != nil {
		return err
	}
	// 金额口径换算为 micro：必须在下面所有按金额回填之前完成。
	if err := migrateMicroQuotaLogDB(); err != nil {
		return err
	}
	// 为改造前已存在、被用户费率缩放过的 seedance 消耗行回填 upstream_* 与费率快照。
	// 依赖 billing_setting（InitLogDB 在 InitOptionMap 之后调用，此时已加载）。
	if err := backfillLogUpstreamTokens(); err != nil {
		return err
	}
	// 为历史差额结算/退款行补写折前原价（有 discount 但缺 original_quota 的行）。
	if err := backfillLogDiscountOriginalQuota(); err != nil {
		return err
	}
	// 为历史任务消耗/退款行按 tasks.data 上游响应快照回填视频计费秒数。
	return backfillLogVideoSeconds()
}

// seedanceBillingModeOf 是 billing_setting.GetBillingMode 的可测试替身（仅测试覆盖）。
var seedanceBillingModeOf = billing_setting.GetBillingMode

// backfillLogUpstreamTokens 为「上游对账」改造前已存在、且被用户 token 费率缩放过的
// seedance 消耗行回填 upstream_* 列与费率快照（改造后的新任务由 UpdateTaskConsumeLogUsage
// 在预扣回填时写入，超管即可在消耗行看到「原始 tokens / 费率」）。
//
// 口径严格，避免污染其它日志：
//   - 只处理 token_rate 非 1.0 的用户：费率 1.0 的行 upstream_* 保持 0/NULL，展示层
//     自动回退计费 tokens（原始==计费、费率 1.0），无需写库；
//   - 只处理计费模式为 seedance 的模型行：费率缩放只发生在 seedance 链路，同一用户的
//     对话/图片等未被缩放的行绝不能按费率折算，否则会把真实用量改小；
//   - 只处理 type=consume、非结算行、且尚未记录 upstream_* 的行，绝不触碰结算/退款行。
//
// 用当前 token_rate 反推原始 tokens（original = round(billed / rate)），假设历史费率未变；
// 仅测试用户受影响。幂等：回填后 upstream_* 非 0，不再命中。
func backfillLogUpstreamTokens() error {
	var users []struct {
		Id        int
		TokenRate float64
	}
	if err := DB.Model(&User{}).
		Where("token_rate > 0 AND token_rate <> 1").
		Select("id", "token_rate").
		Scan(&users).Error; err != nil {
		return err
	}
	for _, u := range users {
		var logs []Log
		if err := LOG_DB.
			Where("type = ?", LogTypeConsume).
			Where("user_id = ?", u.Id).
			Where("task_settle IS NULL OR task_settle = ?", false).
			Where("COALESCE(upstream_prompt_tokens, 0) = 0").
			Where("COALESCE(upstream_completion_tokens, 0) = 0").
			Find(&logs).Error; err != nil {
			return err
		}
		for _, lg := range logs {
			if seedanceBillingModeOf(lg.ModelName) != billing_setting.BillingModeSeedance {
				continue
			}
			rate := u.TokenRate
			origCompletion := int64(math.Round(float64(lg.CompletionTokens) / rate))
			origTotal := int64(math.Round(float64(lg.PromptTokens+lg.CompletionTokens) / rate))
			origPrompt := origTotal - origCompletion
			if origPrompt < 0 {
				origPrompt = 0
			}
			scale := &TaskTokenRateScale{
				Rate:                     rate,
				OriginalCompletionTokens: origCompletion,
				OriginalTotalTokens:      origTotal,
			}
			updates := map[string]any{
				"upstream_prompt_tokens":     origPrompt,
				"upstream_completion_tokens": origCompletion,
				"other":                      mergeTokenRateScaleIntoOther(lg.Other, scale),
			}
			if err := LOG_DB.Model(&Log{}).Where("id = ?", lg.Id).Updates(updates).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// backfillLogDiscountOriginalQuota 为「有 discount 但 original_quota 缺失（或误等于
// 折后 quota）」的历史结算/退款行补写折前原价。taskBillingOther 历史上只写 discount
// 不写 original_quota，前端「原价」列回退为「原价 = 费用」，退款行原价显示成折后额、
// 与预扣行上下对不上。折前额度 = 折后 quota / discount（退款/结算行 quota 均存正数）。
//
// 核对口径：已有 original_quota 且等于推算值的行跳过；已有且不等折后 quota 的视为
// 其它来源正确值不动；仅修缺失或「原价 = 费用」的回退误写。幂等：修复后不再命中。
func backfillLogDiscountOriginalQuota() error {
	var logs []Log
	if err := LOG_DB.
		Where("type IN ?", []int{LogTypeConsume, LogTypeRefund}).
		Where("quota > 0").
		Where("other LIKE ?", `%"discount":%`).
		Select("id", "quota", "other").
		Find(&logs).Error; err != nil {
		return err
	}
	for _, lg := range logs {
		if strings.TrimSpace(lg.Other) == "" {
			continue
		}
		other := map[string]interface{}{}
		if err := common.UnmarshalJsonStr(lg.Other, &other); err != nil {
			continue
		}
		NormalizeLogMoney(other)
		discount, ok := other["discount"].(float64)
		if !ok || !(discount > 0 && discount < 1) {
			continue
		}
		original := int64(math.Round(float64(lg.Quota) / discount))
		if existing, exists := microFromJSONValue(other["original_quota"]); exists {
			if existing == original || existing != lg.Quota {
				continue
			}
		}
		other["original_quota"] = original
		data, err := common.Marshal(other)
		if err != nil {
			continue
		}
		if err := LOG_DB.Model(&Log{}).Where("id = ?", lg.Id).
			Update("other", string(data)).Error; err != nil {
			return err
		}
	}
	return nil
}

func migrateClickHouseLogDB() error {
	ttlDays := clickHouseLogTTLDays()
	if err := LOG_DB.Exec(clickHouseLogCreateTableSQL(ttlDays)).Error; err != nil {
		return err
	}
	if err := LOG_DB.Exec("ALTER TABLE logs ADD COLUMN IF NOT EXISTS subscription_quota Int64 DEFAULT 0").Error; err != nil {
		return err
	}
	if err := migrateMicroQuotaClickHouse(); err != nil {
		return err
	}
	return syncClickHouseLogTTL(ttlDays)
}

func clickHouseLogTTLDays() int {
	ttlDays := common.GetEnvOrDefault("LOG_SQL_CLICKHOUSE_TTL_DAYS", 0)
	if ttlDays < 0 {
		return 0
	}
	return ttlDays
}

func clickHouseLogTTLExpression(ttlDays int) string {
	if ttlDays <= 0 {
		return ""
	}
	return fmt.Sprintf("toDateTime(created_at) + INTERVAL %d DAY DELETE", ttlDays)
}

func clickHouseLogTTLClause(ttlDays int) string {
	expression := clickHouseLogTTLExpression(ttlDays)
	if expression == "" {
		return ""
	}
	return "\nTTL " + expression
}

func clickHouseLogCreateTableSQL(ttlDays int) string {
	return fmt.Sprintf(`
CREATE TABLE IF NOT EXISTS logs (
	id Int64 DEFAULT 0,
	user_id Int32 DEFAULT 0,
	created_at Int64 DEFAULT 0,
	type Int32 DEFAULT 0,
	content String DEFAULT '',
	username String DEFAULT '',
	token_name String DEFAULT '',
	model_name String DEFAULT '',
	quota Int64 DEFAULT 0,
	subscription_quota Int64 DEFAULT 0,
	prompt_tokens Int32 DEFAULT 0,
	completion_tokens Int32 DEFAULT 0,
	use_time Int32 DEFAULT 0,
	is_stream UInt8 DEFAULT 0,
	channel_id Int32 DEFAULT 0,
	token_id Int32 DEFAULT 0,
	`+"`group`"+` String DEFAULT '',
	ip String DEFAULT '',
	request_id String DEFAULT '',
	upstream_request_id String DEFAULT '',
	other String DEFAULT ''
)
ENGINE = MergeTree()
PARTITION BY toYYYYMM(toDateTime(created_at))
ORDER BY (created_at, request_id)%s`, clickHouseLogTTLClause(ttlDays))
}

func syncClickHouseLogTTL(ttlDays int) error {
	expression := clickHouseLogTTLExpression(ttlDays)
	if expression != "" {
		return LOG_DB.Exec("ALTER TABLE logs MODIFY TTL " + expression).Error
	}

	hasTTL, err := clickHouseLogTableHasTTL()
	if err != nil {
		return err
	}
	if !hasTTL {
		return nil
	}
	return LOG_DB.Exec("ALTER TABLE logs REMOVE TTL").Error
}

func clickHouseLogTableHasTTL() (bool, error) {
	var createTableSQL string
	if err := LOG_DB.Raw("SHOW CREATE TABLE logs").Scan(&createTableSQL).Error; err != nil {
		return false, err
	}
	return clickHouseCreateTableHasTTL(createTableSQL), nil
}

func clickHouseCreateTableHasTTL(createTableSQL string) bool {
	upperSQL := strings.ToUpper(createTableSQL)
	return strings.Contains(upperSQL, "\nTTL ") || strings.Contains(upperSQL, " TTL ")
}

type sqliteColumnDef struct {
	Name string
	DDL  string
}

func ensureSubscriptionPlanTableSQLite() error {
	if !common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		return nil
	}
	tableName := "subscription_plans"
	if !DB.Migrator().HasTable(tableName) {
		createSQL := `CREATE TABLE ` + "`" + tableName + "`" + ` (
` + "`id`" + ` integer,
` + "`title`" + ` varchar(128) NOT NULL,
` + "`subtitle`" + ` varchar(255) DEFAULT '',
` + "`price_amount`" + ` decimal(10,6) NOT NULL,
` + "`points_ratio`" + ` decimal(18,8) NOT NULL DEFAULT 0,
` + "`gross_profit_percent`" + ` decimal(5,2) DEFAULT 0,
` + "`currency`" + ` varchar(8) NOT NULL DEFAULT 'USD',
` + "`duration_unit`" + ` varchar(16) NOT NULL DEFAULT 'month',
` + "`duration_value`" + ` integer NOT NULL DEFAULT 1,
` + "`custom_seconds`" + ` bigint NOT NULL DEFAULT 0,
` + "`enabled`" + ` numeric DEFAULT 1,
` + "`sort_order`" + ` integer DEFAULT 0,
` + "`allow_balance_pay`" + ` numeric DEFAULT 1,
` + "`allow_wallet_overflow`" + ` numeric DEFAULT 1,
` + "`stripe_price_id`" + ` varchar(128) DEFAULT '',
` + "`creem_product_id`" + ` varchar(128) DEFAULT '',
` + "`waffo_pancake_product_id`" + ` varchar(128) DEFAULT '',
` + "`max_purchase_per_user`" + ` integer DEFAULT 0,
` + "`upgrade_group`" + ` varchar(64) DEFAULT '',
` + "`downgrade_group`" + ` varchar(64) DEFAULT '',
` + "`total_amount`" + ` bigint NOT NULL DEFAULT 0,
` + "`quota_reset_period`" + ` varchar(16) DEFAULT 'never',
` + "`quota_reset_custom_seconds`" + ` bigint DEFAULT 0,
` + "`created_at`" + ` bigint,
` + "`updated_at`" + ` bigint,
PRIMARY KEY (` + "`id`" + `)
)`
		return DB.Exec(createSQL).Error
	}
	var cols []struct {
		Name string `gorm:"column:name"`
	}
	if err := DB.Raw("PRAGMA table_info(`" + tableName + "`)").Scan(&cols).Error; err != nil {
		return err
	}
	existing := make(map[string]struct{}, len(cols))
	for _, c := range cols {
		existing[c.Name] = struct{}{}
	}
	required := []sqliteColumnDef{
		{Name: "title", DDL: "`title` varchar(128) NOT NULL"},
		{Name: "subtitle", DDL: "`subtitle` varchar(255) DEFAULT ''"},
		{Name: "price_amount", DDL: "`price_amount` decimal(10,6) NOT NULL"},
		{Name: "points_ratio", DDL: "`points_ratio` decimal(18,8) NOT NULL DEFAULT 0"},
		{Name: "gross_profit_percent", DDL: "`gross_profit_percent` decimal(5,2) DEFAULT 0"},
		{Name: "currency", DDL: "`currency` varchar(8) NOT NULL DEFAULT 'USD'"},
		{Name: "duration_unit", DDL: "`duration_unit` varchar(16) NOT NULL DEFAULT 'month'"},
		{Name: "duration_value", DDL: "`duration_value` integer NOT NULL DEFAULT 1"},
		{Name: "custom_seconds", DDL: "`custom_seconds` bigint NOT NULL DEFAULT 0"},
		{Name: "enabled", DDL: "`enabled` numeric DEFAULT 1"},
		{Name: "sort_order", DDL: "`sort_order` integer DEFAULT 0"},
		{Name: "allow_balance_pay", DDL: "`allow_balance_pay` numeric DEFAULT 1"},
		{Name: "allow_wallet_overflow", DDL: "`allow_wallet_overflow` numeric DEFAULT 1"},
		{Name: "stripe_price_id", DDL: "`stripe_price_id` varchar(128) DEFAULT ''"},
		{Name: "creem_product_id", DDL: "`creem_product_id` varchar(128) DEFAULT ''"},
		{Name: "waffo_pancake_product_id", DDL: "`waffo_pancake_product_id` varchar(128) DEFAULT ''"},
		{Name: "max_purchase_per_user", DDL: "`max_purchase_per_user` integer DEFAULT 0"},
		{Name: "upgrade_group", DDL: "`upgrade_group` varchar(64) DEFAULT ''"},
		{Name: "downgrade_group", DDL: "`downgrade_group` varchar(64) DEFAULT ''"},
		{Name: "total_amount", DDL: "`total_amount` bigint NOT NULL DEFAULT 0"},
		{Name: "quota_reset_period", DDL: "`quota_reset_period` varchar(16) DEFAULT 'never'"},
		{Name: "quota_reset_custom_seconds", DDL: "`quota_reset_custom_seconds` bigint DEFAULT 0"},
		{Name: "created_at", DDL: "`created_at` bigint"},
		{Name: "updated_at", DDL: "`updated_at` bigint"},
	}
	for _, col := range required {
		if _, ok := existing[col.Name]; ok {
			continue
		}
		if err := DB.Exec("ALTER TABLE `" + tableName + "` ADD COLUMN " + col.DDL).Error; err != nil {
			return err
		}
	}
	return nil
}

// EnsureTokenArkColumnsSQLite 在 SQLite 上为存量 tokens 表预加 access_key / secret_key
// 两个普通列（不带 UNIQUE）。SQLite 不支持 ALTER TABLE ADD COLUMN 时追加 UNIQUE 约束，
// 而 GORM 对带唯一索引的新列会在 ADD COLUMN 内联 UNIQUE，导致存量库 AutoMigrate 直接失败
// （"Cannot add a UNIQUE column"）。先以普通列补齐，AutoMigrate 随后单独 CREATE UNIQUE INDEX
// （存量行 access_key 均为 NULL，SQLite 唯一索引允许多个 NULL，成立）。
// MySQL/PG 原生支持 ADD COLUMN ... UNIQUE，故仅 SQLite 需要此补偿；新建库（表不存在）
// 走 AutoMigrate 的 CREATE TABLE（内联 UNIQUE 合法），亦无需补偿。
func EnsureTokenArkColumnsSQLite() error {
	if !common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		return nil
	}
	tableName := "tokens"
	if !DB.Migrator().HasTable(tableName) {
		return nil
	}
	var cols []struct {
		Name string `gorm:"column:name"`
	}
	if err := DB.Raw("PRAGMA table_info(`" + tableName + "`)").Scan(&cols).Error; err != nil {
		return err
	}
	existing := make(map[string]struct{}, len(cols))
	for _, c := range cols {
		existing[c.Name] = struct{}{}
	}
	required := []sqliteColumnDef{
		{Name: "access_key", DDL: "`access_key` varchar(64)"},
		{Name: "secret_key", DDL: "`secret_key` varchar(128)"},
	}
	for _, col := range required {
		if _, ok := existing[col.Name]; ok {
			continue
		}
		if err := DB.Exec("ALTER TABLE `" + tableName + "` ADD COLUMN " + col.DDL).Error; err != nil {
			return err
		}
	}
	return nil
}

// normalizeUserSubscriptionFloatDefaultsSQLite 清理存量 user_subscriptions 表中
// points_ratio / gross_profit_percent 的遗留 DEFAULT 0.000000。旧版模型带 default:0
// 标签，GORM 以 %.6f 内联 float 默认值，SQLite 把 0.000000 写进表 DDL；标签移除后
// AutoMigrate 会试图 AlterColumn 去掉默认值，而 glebarez 驱动的列替换正则遇到
// decimal(18,8) 的逗号会截断出未闭合括号，启动直接 FATAL。SQLite 无 ALTER COLUMN，
// 故在 AutoMigrate 之前整表重建去掉默认值，保留数据与索引；幂等：DDL 不含
// DEFAULT 0.000000 时跳过。MySQL/PG 的 AlterColumn 原生可用，无需此补偿。
func normalizeUserSubscriptionFloatDefaultsSQLite() error {
	if !common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		return nil
	}
	tableName := "user_subscriptions"
	if !DB.Migrator().HasTable(tableName) {
		return nil
	}
	var rawDDL string
	if err := DB.Raw("SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?", tableName).Row().Scan(&rawDDL); err != nil {
		return err
	}
	if !strings.Contains(rawDDL, "DEFAULT 0.000000") {
		return nil
	}
	var cols []struct {
		Name string `gorm:"column:name"`
	}
	if err := DB.Raw("PRAGMA table_info(`" + tableName + "`)").Scan(&cols).Error; err != nil {
		return err
	}
	quoted := make([]string, 0, len(cols))
	for _, c := range cols {
		quoted = append(quoted, "`"+c.Name+"`")
	}
	var indexes []string
	if err := DB.Raw("SELECT sql FROM sqlite_master WHERE type = 'index' AND tbl_name = ? AND sql IS NOT NULL", tableName).Scan(&indexes).Error; err != nil {
		return err
	}
	newDDL := strings.ReplaceAll(rawDDL, " DEFAULT 0.000000", "")
	legacy := tableName + "__legacy"
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("ALTER TABLE `" + tableName + "` RENAME TO `" + legacy + "`").Error; err != nil {
			return err
		}
		if err := tx.Exec(newDDL).Error; err != nil {
			return err
		}
		colList := strings.Join(quoted, ",")
		if err := tx.Exec("INSERT INTO `" + tableName + "` (" + colList + ") SELECT " + colList + " FROM `" + legacy + "`").Error; err != nil {
			return err
		}
		if err := tx.Exec("DROP TABLE `" + legacy + "`").Error; err != nil {
			return err
		}
		for _, idx := range indexes {
			if err := tx.Exec(idx).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// migrateTokenModelLimitsToText migrates model_limits column from varchar(1024) to text
// This is safe to run multiple times - it checks the column type first
func migrateTokenModelLimitsToText() error {
	// SQLite uses type affinity, so TEXT and VARCHAR are effectively the same — no migration needed
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		return nil
	}

	tableName := "tokens"
	columnName := "model_limits"

	if !DB.Migrator().HasTable(tableName) {
		return nil
	}

	if !DB.Migrator().HasColumn(&Token{}, columnName) {
		return nil
	}

	var alterSQL string
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		var dataType string
		if err := DB.Raw(`SELECT data_type FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?`,
			tableName, columnName).Scan(&dataType).Error; err != nil {
			common.SysLog(common.LogText("Warning: failed to query metadata for %s.%s: %v", tableName, columnName, err))
		} else if dataType == "text" {
			return nil
		}
		alterSQL = fmt.Sprintf(`ALTER TABLE %s ALTER COLUMN %s TYPE text`, tableName, columnName)
	} else if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
		var columnType string
		if err := DB.Raw(`SELECT COLUMN_TYPE FROM information_schema.columns
				WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?`,
			tableName, columnName).Scan(&columnType).Error; err != nil {
			common.SysLog(common.LogText("Warning: failed to query metadata for %s.%s: %v", tableName, columnName, err))
		} else if strings.ToLower(columnType) == "text" {
			return nil
		}
		alterSQL = fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s text", tableName, columnName)
	} else {
		return nil
	}

	if alterSQL != "" {
		if err := DB.Exec(alterSQL).Error; err != nil {
			return fmt.Errorf("failed to migrate %s.%s to text: %w", tableName, columnName, err)
		}
		common.SysLog(common.LogText("Successfully migrated %s.%s to text", tableName, columnName))
	}
	return nil
}

// migrateSubscriptionPlanPriceAmount migrates price_amount column from float/double to decimal(10,6)
// This is safe to run multiple times - it checks the column type first
func migrateSubscriptionPlanPriceAmount() {
	// SQLite doesn't support ALTER COLUMN, and its type affinity handles this automatically
	// Skip early to avoid GORM parsing the existing table DDL which may cause issues
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		return
	}

	tableName := "subscription_plans"
	columnName := "price_amount"

	// Check if table exists first
	if !DB.Migrator().HasTable(tableName) {
		return
	}

	// Check if column exists
	if !DB.Migrator().HasColumn(&SubscriptionPlan{}, columnName) {
		return
	}

	var alterSQL string
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		// PostgreSQL: Check if already decimal/numeric
		var dataType string
		if err := DB.Raw(`SELECT data_type FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?`,
			tableName, columnName).Scan(&dataType).Error; err != nil {
			common.SysLog(common.LogText("Warning: failed to query metadata for %s.%s: %v", tableName, columnName, err))
		} else if dataType == "numeric" {
			return // Already decimal/numeric
		}
		alterSQL = fmt.Sprintf(`ALTER TABLE %s ALTER COLUMN %s TYPE decimal(10,6) USING %s::decimal(10,6)`,
			tableName, columnName, columnName)
	} else if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
		// MySQL: Check if already decimal
		var columnType string
		if err := DB.Raw(`SELECT COLUMN_TYPE FROM information_schema.columns
				WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?`,
			tableName, columnName).Scan(&columnType).Error; err != nil {
			common.SysLog(common.LogText("Warning: failed to query metadata for %s.%s: %v", tableName, columnName, err))
		} else if strings.HasPrefix(strings.ToLower(columnType), "decimal") {
			return // Already decimal
		}
		alterSQL = fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s decimal(10,6) NOT NULL DEFAULT 0",
			tableName, columnName)
	} else {
		return
	}

	if alterSQL != "" {
		if err := DB.Exec(alterSQL).Error; err != nil {
			common.SysLog(common.LogText("Warning: failed to migrate %s.%s to decimal: %v", tableName, columnName, err))
		} else {
			common.SysLog(common.LogText("Successfully migrated %s.%s to decimal(10,6)", tableName, columnName))
		}
	}
}

func closeDB(db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	err = sqlDB.Close()
	return err
}

func CloseDB() error {
	if LOG_DB != DB {
		err := closeDB(LOG_DB)
		if err != nil {
			return err
		}
	}
	return closeDB(DB)
}

// checkMySQLChineseSupport ensures the MySQL connection and current schema
// default charset/collation can store Chinese characters. It allows common
// Chinese-capable charsets (utf8mb4, utf8, gbk, big5, gb18030) and panics otherwise.
func checkMySQLChineseSupport(db *gorm.DB) error {
	// 仅检测：当前库默认字符集/排序规则 + 各表的排序规则（隐含字符集）

	// Read current schema defaults
	var schemaCharset, schemaCollation string
	err := db.Raw("SELECT DEFAULT_CHARACTER_SET_NAME, DEFAULT_COLLATION_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = DATABASE()").Row().Scan(&schemaCharset, &schemaCollation)
	if err != nil {
		return fmt.Errorf("Failed to read schema default charset/collation: %v", err)
	}

	toLower := func(s string) string { return strings.ToLower(s) }
	// Allowed charsets that can store Chinese text
	allowedCharsets := map[string]string{
		"utf8mb4": "utf8mb4_",
		"utf8":    "utf8_",
		"gbk":     "gbk_",
		"big5":    "big5_",
		"gb18030": "gb18030_",
	}
	isChineseCapable := func(cs, cl string) bool {
		csLower := toLower(cs)
		clLower := toLower(cl)
		if prefix, ok := allowedCharsets[csLower]; ok {
			if clLower == "" {
				return true
			}
			return strings.HasPrefix(clLower, prefix)
		}
		// 如果仅提供了排序规则，尝试按排序规则前缀判断
		for _, prefix := range allowedCharsets {
			if strings.HasPrefix(clLower, prefix) {
				return true
			}
		}
		return false
	}

	// 1) 当前库默认值必须支持中文
	if !isChineseCapable(schemaCharset, schemaCollation) {
		return fmt.Errorf("Schema default charset/collation is not Chinese-capable: schema(%s/%s). Please set to utf8mb4/utf8/gbk/big5/gb18030",
			schemaCharset, schemaCollation)
	}

	// 2) 所有物理表的排序规则（隐含字符集）必须支持中文
	type tableInfo struct {
		Name      string
		Collation *string
	}
	var tables []tableInfo
	if err := db.Raw("SELECT TABLE_NAME, TABLE_COLLATION FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_TYPE = 'BASE TABLE'").Scan(&tables).Error; err != nil {
		return fmt.Errorf("Failed to read table collations: %v", err)
	}

	var badTables []string
	for _, t := range tables {
		// NULL 或空表示继承库默认设置，已在上面校验库默认，视为通过
		if t.Collation == nil || *t.Collation == "" {
			continue
		}
		cl := *t.Collation
		// 仅凭排序规则判断是否中文可用
		ok := false
		lower := strings.ToLower(cl)
		for _, prefix := range allowedCharsets {
			if strings.HasPrefix(lower, prefix) {
				ok = true
				break
			}
		}
		if !ok {
			badTables = append(badTables, fmt.Sprintf("%s(%s)", t.Name, cl))
		}
	}

	if len(badTables) > 0 {
		// 限制输出数量以避免日志过长
		maxShow := 20
		shown := badTables
		if len(shown) > maxShow {
			shown = shown[:maxShow]
		}
		return fmt.Errorf(
			"Found tables not Chinese-capable. Please fix their collation/charset. Examples (showing up to %d): %v",
			maxShow, shown,
		)
	}
	return nil
}

var (
	lastPingTime time.Time
	pingMutex    sync.Mutex
)

func PingDB() error {
	pingMutex.Lock()
	defer pingMutex.Unlock()

	if time.Since(lastPingTime) < time.Second*10 {
		return nil
	}

	sqlDB, err := DB.DB()
	if err != nil {
		log.Print(common.LogText("Error getting sql.DB from GORM: %v", err))
		return protectDatabaseError(err)
	}

	err = sqlDB.Ping()
	if err != nil {
		log.Print(common.LogText("Error pinging DB: %v", err))
		return protectDatabaseError(err)
	}

	lastPingTime = time.Now()
	common.SysLog(common.LogText("Database pinged successfully"))
	return nil
}
