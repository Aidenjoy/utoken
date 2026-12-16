package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// 全局 micro 金额迁移：把存量「额度金额」列、金额型选项与调整链 JSON 里的金额键
// 由整数 quota 换算成 micro（×MicroPerQuota），金额不变、口径变细。
//
// 约束：
//   - 只在主节点、对外服务之前执行；升级时必须停掉全部旧节点——旧节点仍按整数
//     quota 写入，迁移后再写入的旧口径行无法与新行区分。
//   - 幂等：主库迁移与标记写在同一事务，标记缺失即整体重跑；独立日志库用日志库
//     内的标记表；ClickHouse 无事务，用「标记先落库 + system.mutations 判定是否已
//     下发」保证同一 mutation 绝不下发两次（重复下发会把金额再乘一次 1e6）。
//   - 历史日志行 other JSON 里的金额键不改写（新旧行无法区分），由读路径
//     NormalizeLogMoney 按 money_unit marker 归一化。
const (
	microQuotaMigrationOption    = "MicroQuotaMigrationV1"
	microQuotaLogMigrationOption = "MicroQuotaLogMigrationV1"
	microQuotaMigrationDone      = "done"
)

// microMoneyModel 是一张表里需要 ×MicroPerQuota 的金额列（列名用落库列名）。
type microMoneyModel struct {
	Model   any
	Columns []string
}

var microMoneyModels = []microMoneyModel{
	{&User{}, []string{"quota", "used_quota", "aff_quota", "aff_history"}},
	{&Token{}, []string{"remain_quota", "used_quota"}},
	{&Channel{}, []string{"used_quota", "upstream_trial_cost", "upstream_paid_cost", "channel_receivable_total", "channel_credit_used_total"}},
	{&Redemption{}, []string{"quota"}},
	{&QuotaTransfer{}, []string{"quota"}},
	{&Organization{}, []string{"quota", "used_quota", "warning_threshold", "daily_usage_alert"}},
	{&OrgMember{}, []string{"quota_limit", "quota_used"}},
	{&Checkin{}, []string{"quota_awarded"}},
	{&Coupon{}, []string{"amount_total", "amount_used"}},
	{&CouponPreConsumeRecord{}, []string{"pre_consumed", "post_delta"}},
	{&SubscriptionPlan{}, []string{"total_amount"}},
	{&UserSubscription{}, []string{"amount_total", "amount_used"}},
	{&SubscriptionPreConsumeRecord{}, []string{"pre_consumed"}},
	{&Midjourney{}, []string{"quota"}},
	{&Task{}, []string{"quota", "upstream_paid_quota", "upstream_receivable_quota", "upstream_credit_deducted"}},
	{&QuotaData{}, []string{"quota", "subscription_quota", "coupon_quota", "cache_saved_quota", "upstream_paid_quota", "org_paid_quota"}},
	{&ChannelDiscountRecord{}, []string{"amount_quota"}},
	{&ChannelUpstreamRecharge{}, []string{"amount_quota"}},
	{&ChannelUpstreamReconciliation{}, []string{"actual_balance_quota", "expected_balance_quota", "diff_quota", "tolerance_quota"}},
	{&UpstreamTrialPlan{}, []string{"quota_limit", "quota_used"}},
	{&UpstreamGraduationRecord{}, []string{"quota_used", "credit_quota"}},
}

var microMoneyLogModels = []microMoneyModel{
	{&Log{}, []string{"quota", "subscription_quota"}},
}

// 金额型选项（值为整数 quota 字符串）。最小充值额等展示金额不在此列。
var microMoneyOptionKeys = []string{
	"QuotaForNewUser",
	"QuotaForInviter",
	"QuotaForInvitee",
	"QuotaRemindThreshold",
	"checkin_setting.min_quota",
	"checkin_setting.max_quota",
}

// 上游调整链快照里的金额键（old_value/new_value JSON）。
var microMoneyAdjustmentKeys = []string{"amount_quota", "quota_used", "credit_quota"}

// logMoneyMigrationMarker 是独立日志库内的迁移标记：主库 options 表与日志库不在
// 同一事务，标记必须与金额换算同库同事务提交。
type logMoneyMigrationMarker struct {
	Name  string `gorm:"primaryKey"`
	Value string
}

func (logMoneyMigrationMarker) TableName() string {
	return "log_money_migrations"
}

// migrateMicroQuotaMainDB 把主库（单库部署时含 logs）的金额口径换算为 micro。
func migrateMicroQuotaMainDB() error {
	var marker Option
	if err := DB.Where(commonKeyCol+" = ?", microQuotaMigrationOption).First(&marker).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if marker.Value == microQuotaMigrationDone {
		return nil
	}
	if err := widenMicroMoneyColumns(DB, common.MainDatabaseType(), microMoneyModels); err != nil {
		return err
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := scaleMicroMoneyColumns(tx, microMoneyModels); err != nil {
			return err
		}
		if err := scaleMicroMoneyTopUps(tx); err != nil {
			return err
		}
		if os.Getenv("LOG_SQL_DSN") == "" {
			if err := scaleMicroMoneyColumns(tx, microMoneyLogModels); err != nil {
				return err
			}
		}
		if err := scaleMicroMoneyOptions(tx); err != nil {
			return err
		}
		if err := scaleMicroMoneyAdjustments(tx); err != nil {
			return err
		}
		return tx.Save(&Option{Key: microQuotaMigrationOption, Value: microQuotaMigrationDone}).Error
	})
}

// migrateMicroQuotaLogDB 把独立关系型日志库的 logs 金额列换算为 micro。
func migrateMicroQuotaLogDB() error {
	if err := LOG_DB.AutoMigrate(&logMoneyMigrationMarker{}); err != nil {
		return err
	}
	var marker logMoneyMigrationMarker
	if err := LOG_DB.Where("name = ?", microQuotaMigrationOption).First(&marker).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if marker.Value == microQuotaMigrationDone {
		return nil
	}
	if err := widenMicroMoneyColumns(LOG_DB, common.LogDatabaseType(), microMoneyLogModels); err != nil {
		return err
	}
	return LOG_DB.Transaction(func(tx *gorm.DB) error {
		if err := scaleMicroMoneyColumns(tx, microMoneyLogModels); err != nil {
			return err
		}
		return tx.Save(&logMoneyMigrationMarker{Name: microQuotaMigrationOption, Value: microQuotaMigrationDone}).Error
	})
}

// migrateMicroQuotaClickHouse 加宽 ClickHouse logs 金额列并下发一次性换算 mutation。
func migrateMicroQuotaClickHouse() error {
	if err := LOG_DB.Exec("ALTER TABLE logs MODIFY COLUMN quota Int64").Error; err != nil {
		return err
	}
	if err := LOG_DB.Exec("ALTER TABLE logs MODIFY COLUMN subscription_quota Int64").Error; err != nil {
		return err
	}
	var marker Option
	if err := DB.Where(commonKeyCol+" = ?", microQuotaLogMigrationOption).First(&marker).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if marker.Value == microQuotaMigrationDone {
		return nil
	}
	cutoff := int64(0)
	if strings.HasPrefix(marker.Value, "pending:") {
		cutoff, _ = strconv.ParseInt(strings.TrimPrefix(marker.Value, "pending:"), 10, 64)
	}
	if cutoff <= 0 {
		cutoff = common.GetTimestamp()
		marker = Option{Key: microQuotaLogMigrationOption, Value: fmt.Sprintf("pending:%d", cutoff)}
		if err := DB.Save(&marker).Error; err != nil {
			return err
		}
	}
	var mutation struct {
		Running int64
		Total   int64
	}
	if err := LOG_DB.Raw(
		"SELECT countIf(is_done = 0) AS running, count() AS total FROM system.mutations WHERE database = currentDatabase() AND table = 'logs' AND command LIKE ?",
		"%"+strconv.FormatInt(cutoff, 10)+"%",
	).Scan(&mutation).Error; err != nil {
		return err
	}
	if mutation.Running > 0 {
		return fmt.Errorf("micro quota migration: clickhouse logs mutation (cutoff %d) is still running, retry after it finishes", cutoff)
	}
	if mutation.Total == 0 {
		command := fmt.Sprintf(
			"ALTER TABLE logs UPDATE quota = quota * %d, subscription_quota = subscription_quota * %d WHERE created_at < %d SETTINGS mutations_sync = 2",
			common.MicroPerQuota, common.MicroPerQuota, cutoff,
		)
		if err := LOG_DB.Exec(command).Error; err != nil {
			return err
		}
	}
	return DB.Save(&Option{Key: microQuotaLogMigrationOption, Value: microQuotaMigrationDone}).Error
}

// widenMicroMoneyColumns 在 ×1e6 之前把仍是 32 位的金额列加宽为 64 位。AutoMigrate
// 通常已完成加宽，这里兜底：窄列上直接乘 1e6 会溢出或截断成错误金额。
func widenMicroMoneyColumns(db *gorm.DB, dbType common.DatabaseType, models []microMoneyModel) error {
	if dbType == common.DatabaseTypeSQLite {
		return nil
	}
	migrator := db.Migrator()
	for _, entry := range models {
		if !migrator.HasTable(entry.Model) {
			continue
		}
		columnTypes, err := migrator.ColumnTypes(entry.Model)
		if err != nil {
			return fmt.Errorf("read column types: %w", err)
		}
		for _, columnType := range columnTypes {
			column := columnType.Name()
			if !slices.Contains(entry.Columns, column) || !microMoneyColumnNeedsWidening(columnType.DatabaseTypeName()) {
				continue
			}
			if err := migrator.AlterColumn(entry.Model, column); err != nil {
				return fmt.Errorf("widen money column %s: %w", column, err)
			}
		}
	}
	return nil
}

func microMoneyColumnNeedsWidening(databaseTypeName string) bool {
	name := strings.ToLower(databaseTypeName)
	return strings.Contains(name, "int") && !strings.Contains(name, "bigint")
}

func scaleMicroMoneyColumns(tx *gorm.DB, models []microMoneyModel) error {
	migrator := tx.Migrator()
	for _, entry := range models {
		if !migrator.HasTable(entry.Model) {
			continue
		}
		for _, column := range entry.Columns {
			if !migrator.HasColumn(entry.Model, column) {
				continue
			}
			if err := tx.Model(entry.Model).Where(column+" <> 0").
				UpdateColumn(column, gorm.Expr(column+" * ?", common.MicroPerQuota)).Error; err != nil {
				return fmt.Errorf("scale money column %s: %w", column, err)
			}
		}
	}
	return nil
}

// scaleMicroMoneyTopUps 只换算 Creem 订单：其 Amount 即入账额度，其余渠道的 Amount
// 是美元面值（入账时再乘 QuotaPerUnit），不是额度。
func scaleMicroMoneyTopUps(tx *gorm.DB) error {
	if !tx.Migrator().HasTable(&TopUp{}) {
		return nil
	}
	return tx.Model(&TopUp{}).
		Where("payment_provider = ? AND amount <> 0", PaymentProviderCreem).
		UpdateColumn("amount", gorm.Expr("amount * ?", common.MicroPerQuota)).Error
}

func scaleMicroMoneyOptions(tx *gorm.DB) error {
	for _, key := range microMoneyOptionKeys {
		var option Option
		if err := tx.Where(commonKeyCol+" = ?", key).First(&option).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return err
		}
		value, err := strconv.ParseInt(strings.TrimSpace(option.Value), 10, 64)
		if err != nil || value == 0 {
			continue
		}
		if err := tx.Model(&Option{}).Where(commonKeyCol+" = ?", key).
			Update("value", strconv.FormatInt(value*common.MicroPerQuota, 10)).Error; err != nil {
			return err
		}
	}
	return scaleCreemProductsOption(tx)
}

// scaleCreemProductsOption 换算 Creem 商品配置里的 quota；其余字段按原始 JSON 保留。
func scaleCreemProductsOption(tx *gorm.DB) error {
	var option Option
	if err := tx.Where(commonKeyCol+" = ?", "CreemProducts").First(&option).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	var products []map[string]json.RawMessage
	if err := common.UnmarshalJsonStr(option.Value, &products); err != nil {
		return nil
	}
	changed := false
	for _, product := range products {
		raw, exists := product["quota"]
		if !exists {
			continue
		}
		var quota int64
		if err := common.Unmarshal(raw, &quota); err != nil || quota == 0 {
			continue
		}
		product["quota"] = json.RawMessage(strconv.FormatInt(quota*common.MicroPerQuota, 10))
		changed = true
	}
	if !changed {
		return nil
	}
	data, err := common.Marshal(products)
	if err != nil {
		return err
	}
	return tx.Model(&Option{}).Where(commonKeyCol+" = ?", "CreemProducts").
		Update("value", string(data)).Error
}

func scaleMicroMoneyAdjustments(tx *gorm.DB) error {
	if !tx.Migrator().HasTable(&UpstreamAdjustmentRecord{}) {
		return nil
	}
	var records []UpstreamAdjustmentRecord
	if err := tx.Select("id", "old_value", "new_value").Find(&records).Error; err != nil {
		return err
	}
	for _, record := range records {
		oldValue, oldChanged := scaleMicroMoneyJSON(record.OldValue)
		newValue, newChanged := scaleMicroMoneyJSON(record.NewValue)
		if !oldChanged && !newChanged {
			continue
		}
		updates := map[string]any{}
		if oldChanged {
			updates["old_value"] = oldValue
		}
		if newChanged {
			updates["new_value"] = newValue
		}
		if err := tx.Model(&UpstreamAdjustmentRecord{}).Where("id = ?", record.Id).
			Updates(updates).Error; err != nil {
			return err
		}
	}
	return nil
}

func scaleMicroMoneyJSON(raw string) (string, bool) {
	if strings.TrimSpace(raw) == "" {
		return raw, false
	}
	holder := map[string]json.RawMessage{}
	if err := common.UnmarshalJsonStr(raw, &holder); err != nil {
		return raw, false
	}
	changed := false
	for _, key := range microMoneyAdjustmentKeys {
		value, exists := holder[key]
		if !exists {
			continue
		}
		var amount int64
		if err := common.Unmarshal(value, &amount); err != nil || amount == 0 {
			continue
		}
		holder[key] = json.RawMessage(strconv.FormatInt(amount*common.MicroPerQuota, 10))
		changed = true
	}
	if !changed {
		return raw, false
	}
	data, err := common.Marshal(holder)
	if err != nil {
		return raw, false
	}
	return string(data), true
}
