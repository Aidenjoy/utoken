package model

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var (
	ErrCanvasPending   = errors.New("业务规则待确认")
	ErrCanvasPayment   = errors.New("支付渠道未开通")
	ErrCanvasPurchase  = errors.New("当前档位不可购买")
	ErrCanvasPrice     = errors.New("模型价格未配置")
	ErrCanvasNotFound  = errors.New("记录不存在")
	ErrCanvasForbidden = errors.New("需要管理员权限")
	canvasDatabase     *gorm.DB
)

// CanvasConfig 以作用域和版本唯一标识一份只追加的配置，保留操作者和完整历史。
type CanvasConfig struct {
	PointAudit
	Scope    string `gorm:"size:24;not null;uniqueIndex:uk_canvas_config_scope_revision"`
	Revision int64  `gorm:"not null;uniqueIndex:uk_canvas_config_scope_revision"`
	Content  string `gorm:"type:text;not null"`
}

// TableName 画布价格、礼品、商品配置与旧运营活动隔离。
func (CanvasConfig) TableName() string { return "canvas_config" }

// InitCanvasMembership 在账本初始化后单独补齐画布表。失败不影响历史订单和用户登录。
func InitCanvasMembership() error {
	canvasDatabase = nil
	if !pointsReady || DB == nil {
		return ErrDatabase
	}
	if err := prepareTables(&CanvasConfig{}, &OperationAudit{}, &CanvasUsageLog{}, &canvasEmailRecord{}, &canvasRoleRel{}); err != nil {
		return err
	}
	if err := initCanvasShop(); err != nil {
		return err
	}
	// MySQL 5.7 的库默认字符集可能是 latin1，连接的 charset 不会改变列字符集。
	// 启用前检查实际列，避免账户已创建但中文赠送明细或付款快照无法落库。禁止自动转换旧表。
	if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
		var incompatible int64
		err := DB.Table("information_schema.columns").
			Where("table_schema = DATABASE() AND character_set_name NOT IN ?", []string{"utf8", "utf8mb3", "utf8mb4"}).
			Where("(table_name = ? AND column_name IN ?) OR (table_name = ? AND column_name = ?) OR (table_name = ? AND column_name = ?) OR (table_name = ? AND column_name = ?) OR (table_name = ? AND column_name = ?)",
				"point_record", []string{"detail", "project", "model"}, "point_batch_info", "canvas_models",
				"canvas_config", "content", "canvas_order_record", "quote_snapshot", "compat_request_record", "canvas_terms").
			Count(&incompatible).Error
		if err != nil {
			return err
		}
		if incompatible != 0 {
			return errors.New("画布积分相关文本列需支持中文，请核对 MySQL utf8mb4 字符集")
		}
	}
	if err := backfillCanvasUnitPrices(DB); err != nil {
		return err
	}
	canvasDatabase = DB
	return nil
}

// CanvasMembershipReady 限制新业务只能使用已完成迁移的连接。
func CanvasMembershipReady() bool { return pointsReady && DB != nil && canvasDatabase == DB }

// readCanvasConfig 按最新版本覆盖调用方的类型化配置；无记录时保留内置默认值。
func readCanvasConfig(tx *gorm.DB, scope string, out any) (int64, error) {
	var row CanvasConfig
	q := tx.Where("scope = ?", scope).Order("revision DESC").Limit(1).Find(&row)
	if q.Error != nil || q.RowsAffected == 0 {
		return 0, q.Error
	}
	return row.Revision, common.UnmarshalJsonStr(row.Content, out)
}

// saveCanvasConfig 保存已通过业务校验的整组配置。唯一键防止多个管理员同时覆盖同一版。
func saveCanvasConfig(ctx context.Context, uid int, scope string, revision int64, value any) error {
	if uid <= 0 || revision < 0 || revision == math.MaxInt64 {
		return ErrPointInput
	}
	raw, err := common.Marshal(value)
	if err != nil {
		return err
	}
	// MySQL TEXT 的字节上限在三个方言保持一致，防止配置内容被截断。
	if len(raw) > 65535 {
		return ErrPointInput
	}
	row := CanvasConfig{PointAudit: pointAudit(strconv.Itoa(uid)), Scope: scope, Revision: revision + 1, Content: string(raw)}
	// 并发保存导致唯一键冲突时，避免 SQL 日志带出客服地址或整份价目。
	err = DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		// 步骤1：先竞争目标版本。SQLite 不支持行锁，首条语句写入避免读事务升级。
		if e := tx.Create(&row).Error; e != nil {
			if isUniqueViolation(e) {
				return ErrPointConflict
			}
			return e
		}
		// 步骤2：提交前复核实时权限及前一版本。跳号、撤权均回滚，版本 0 代表出厂值。
		var user User
		if e := lockForUpdate(tx).Select("id", "status", "role").First(&user, uid).Error; e != nil {
			return e
		}
		if user.Status != common.UserStatusEnabled || (user.Role != common.RoleAdminUser && user.Role != common.RoleRootUser) {
			return ErrCanvasForbidden
		}
		// 操作开始后如已撤销写权限，不能提交更改。access 本身须按旧版授权，不能用新版本自我授权。
		if scope != "access" {
			perms, e := EffectiveCanvasPermissions(tx, uid, user.Role)
			if e != nil {
				return e
			}
			if !slices.Contains(perms.Permissions, scope+".write") {
				return ErrCanvasForbidden
			}
		}
		previous := CanvasConfig{Scope: scope, Revision: revision}
		if revision != 0 {
			result := tx.Select("content").Where("scope = ? AND revision = ?", scope, revision).Limit(1).Find(&previous)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return ErrPointConflict
			}
		}
		if scope == "access" && user.Role != common.RoleRootUser {
			prior := defaultCanvasAccess()
			if revision != 0 {
				if err := common.UnmarshalJsonStr(previous.Content, &prior); err != nil {
					return err
				}
			}
			old, err := prior.permissions(tx, uid, user.Role)
			if err != nil {
				return err
			}
			if !slices.Contains(old.Permissions, "access.write") {
				return ErrCanvasForbidden
			}
			// 允许主动撤权，禁止通过编辑角色或重新启用菜单扩大自己的权限。
			next, err := value.(CanvasAccessConfig).permissions(tx, uid, user.Role)
			if err != nil {
				return err
			}
			for _, key := range next.Permissions {
				if !slices.Contains(old.Permissions, key) {
					return ErrCanvasForbidden
				}
			}
		}
		// 步骤3：前后版本与日志原子提交。版本号由服务端确定，独立于管理命令的请求号空间。
		before, err := previous.auditSnapshot()
		if err != nil {
			return err
		}
		after, err := row.auditSnapshot()
		if err != nil {
			return err
		}
		request := fmt.Sprintf("canvas:%s:%d", scope, row.Revision)
		if scope == "products" {
			return auditCanvasProducts(tx, &user, request, before.([]CanvasProduct), after.([]CanvasProduct))
		}
		if scope == "pricing" {
			return auditCanvasPricing(tx, &user, request, before.(CanvasPricing), after.(CanvasPricing))
		}
		return auditOperation(tx, &user, "canvas."+scope, "canvas/"+scope, "", request, before, after)
	})
	if err == nil {
		common.SysLog(fmt.Sprintf("canvas config scope=%s revision=%d actor=%d", scope, row.Revision, uid))
	}
	return err
}

// CanvasSupport 只保存管理员确认的联系方式，空值表示暂未提供。
type CanvasSupport struct {
	QRURL string `json:"qr_url"`
	Email string `json:"email"`
}

// CanvasBenefits 是注册、每日赠送与客服的整组配置，不承载用户领取状态。
type CanvasBenefits struct {
	NonMemberStorageGB   int64         `json:"non_member_storage_gb"`
	NonMemberConcurrency int64         `json:"non_member_concurrency"`
	Revision             int64         `json:"revision"`
	RegisterEnabled      bool          `json:"register_enabled"`
	RegisterPoints       int64         `json:"register_points,string"`
	RegisterDays         int           `json:"register_days"`
	LoginEnabled         bool          `json:"login_enabled"`
	LoginPoints          int64         `json:"login_points,string"`
	Support              CanvasSupport `json:"support"`
}

// defaultCanvasBenefits 供首次读取和首次修改前的审计快照使用。
func defaultCanvasBenefits() CanvasBenefits {
	return CanvasBenefits{NonMemberStorageGB: 3, Support: CanvasSupport{QRURL: "https://resseedance.tos-cn-beijing.volces.com/2026-09-28/1_director/qun_kefu.jpg", Email: "server@yundashi.com"}, NonMemberConcurrency: 4, RegisterEnabled: true, RegisterDays: 31, RegisterPoints: 80, LoginEnabled: true, LoginPoints: 20}
}

// ReadCanvasBenefits 支持在赠送事务内读取；读取失败不得以默认策略继续发放。
func ReadCanvasBenefits(tx *gorm.DB) (CanvasBenefits, error) {
	cfg := defaultCanvasBenefits()
	revision, err := readCanvasConfig(tx, "benefits", &cfg)
	cfg.Revision = revision
	return cfg, err
}

// SaveCanvasBenefits 校验数量、日期及展示地址，禁止配置携带登录凭据的二维码链接。
func SaveCanvasBenefits(ctx context.Context, uid int, cfg CanvasBenefits) error {
	if cfg.NonMemberConcurrency < 1 || cfg.NonMemberConcurrency > 10000 || cfg.NonMemberStorageGB < 0 || cfg.NonMemberStorageGB > 1000000 || cfg.RegisterDays < 0 || cfg.RegisterDays > 36500 || cfg.RegisterEnabled && (cfg.RegisterDays == 0 || cfg.RegisterPoints < 1) || cfg.LoginEnabled && cfg.LoginPoints < 1 || !validLimits(cfg.RegisterPoints, cfg.LoginPoints) {
		return ErrPointInput
	}
	if raw := cfg.Support.QRURL; raw != "" {
		u, err := url.Parse(raw)
		if err != nil || len(raw) > 2048 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, " \t\r\n") {
			return ErrPointInput
		}
	}
	if raw := cfg.Support.Email; raw != "" {
		addr, err := mail.ParseAddress(raw)
		if err != nil || addr.Address != raw || len(raw) > 254 {
			return ErrPointInput
		}
	}
	return saveCanvasConfig(ctx, uid, "benefits", cfg.Revision, cfg)
}

// auditSnapshot 以行版本为准还原生效值。客服邮箱和可能带签名的二维码地址只留变更指纹。
func (row CanvasConfig) auditSnapshot() (any, error) {
	switch row.Scope {
	case "benefits":
		cfg := defaultCanvasBenefits()
		if row.Revision > 0 {
			if err := common.UnmarshalJsonStr(row.Content, &cfg); err != nil {
				return nil, err
			}
		}
		cfg.Revision = row.Revision
		for _, field := range []*string{&cfg.Support.Email, &cfg.Support.QRURL} {
			if *field != "" {
				sum := sha256.Sum256([]byte(*field))
				*field = fmt.Sprintf("*** (%x)", sum[:6])
			}
		}
		return cfg, nil
	case "pricing":
		if row.Revision == 0 {
			return defaultCanvasPricing(), nil
		}
		var prices CanvasPricing
		if err := common.UnmarshalJsonStr(row.Content, &prices); err != nil {
			return nil, err
		}
		prices.Revision = row.Revision
		return prices, nil
	case "access":
		if row.Revision == 0 {
			return defaultCanvasAccess(), nil
		}
		var cfg CanvasAccessConfig
		if err := common.UnmarshalJsonStr(row.Content, &cfg); err != nil {
			return nil, err
		}
		cfg.Revision = row.Revision
		return cfg, nil
	case "products":
		if row.Revision == 0 {
			return defaultCanvasProducts(), nil
		}
		var products []CanvasProduct
		if err := common.UnmarshalJsonStr(row.Content, &products); err != nil {
			return nil, err
		}
		return products, nil
	default:
		return nil, ErrOperation
	}
}

// backfillCanvasUnitPrices 只补缺失的锁价字段。已有单价直接换算折扣，不查当前配置。
// 旧批次缺价时，赠送按到账时免费价还原，购买积分只取原合同。
func backfillCanvasUnitPrices(db *gorm.DB) error {
	const missingPrice = "(unit_price IS NULL OR unit_price='')"
	const missingDiscount = "(discount IS NULL OR discount='')"
	var cursor, adminCount int64
	for {
		var rows []PointBatch
		if err := canvasPointScope(db.Table("point_batch_info AS b")).
			Where("b.id>? AND ("+missingPrice+" OR "+missingDiscount+")", cursor).Order("b.id").Limit(200).Find(&rows).Error; err != nil {
			return err
		}
		for _, b := range rows {
			cursor = b.ID
			var free string
			b.Source = canvasPointSource(b.Source)
			if b.UnitPrice == "" && (b.canvasCategory() == "free" || b.Source == "admin") {
				var history CanvasConfig
				err := db.Select("content,revision").Where("scope=? AND deleted=0 AND (create_time<? OR (create_time=? AND id<=?))", "pricing", b.CreateTime, b.CreateTime, b.ID).Order("revision DESC").Limit(1).Find(&history).Error
				if err != nil {
					return err
				}
				free = "0.032"
				if history.Revision > 0 {
					var p CanvasPricing
					if err := common.UnmarshalJsonStr(history.Content, &p); err != nil {
						return err
					}
					free = p.FreeUnitPrice
				}
			}
			// 只更新缺失列，避免其他实例刚刚补齐的价格或折扣被覆盖。
			update := db.Model(&PointBatch{}).Where("id=?", b.ID)
			needPrice, needDiscount := b.UnitPrice == "", b.Discount == ""
			if err := b.lockCanvasPrice(free); err != nil {
				common.SysError(fmt.Sprintf("legacy canvas unit price unavailable batch=%d", b.ID))
				continue
			}
			fields := map[string]any{}
			if needPrice {
				update = update.Where(missingPrice)
				fields["unit_price"] = b.UnitPrice
			}
			if needDiscount {
				update = update.Where(missingDiscount)
				fields["discount"] = b.Discount
			}
			updated := update.UpdateColumns(fields)
			if updated.Error != nil {
				return updated.Error
			}
			if b.Source == "admin" {
				adminCount += updated.RowsAffected
			}
		}
		if len(rows) < 200 {
			if adminCount > 0 {
				common.SysLog(fmt.Sprintf("画布人工积分历史单价补齐 batches=%d", adminCount))
			}
			return nil
		}
	}
}
