package model

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrShop = errors.New("商品不可用、订单状态或交易参数无效")
var ErrReview = errors.New("资产已使用或存在关联权益，需要人工核对")

// ProductRule 同一商品快照同时约束销售、积分与固定期限会员权益。金额单位为分。
type ProductRule struct {
	Kind, Name, Description, Currency, Scope, BonusScope string
	Price, Points, Bonus                                 int64
	PointDays, BonusDays                                 int
	Level, Badge, Cycle, Grant                           string
	Days, Interval, Jobs, Rate                           int
	Models, Activities                                   []string
	Visible, First                                       bool
	Start, End, Stock, Limit, Sort                       int64
	Users                                                []int
}

// ShopPolicy 商业化配置默认关闭。销售开关不影响已受理的交易。
type ShopPolicy struct {
	Visible, Recharge, Membership, Channel bool
	Categories                             []string
	Timeout                                int
}

// CommerceConfig 是跨实例的商品版本、限售、交易与会员写锁。
type CommerceConfig struct {
	PointAudit
	Scope    string `gorm:"size:24;uniqueIndex:uk_commerce_config_scope"`
	Revision int64
	Policy   ConfigJSON[ShopPolicy] `gorm:"type:text"`
}

func (CommerceConfig) TableName() string { return "commerce_config" }

// Product 保存当前商品，草稿编辑和上架权限分离。
type Product struct {
	PointAudit
	Code     string `gorm:"size:60;uniqueIndex:uk_product_info_code"`
	Revision int64
	Status   string `gorm:"size:24"`
	Kind     string `gorm:"size:24"`
	Sort     int64
	Rule     ConfigJSON[ProductRule] `gorm:"type:text"`
}

func (Product) TableName() string { return "product_info" }

// ProductVersion 每次编辑及启停都追加新版本，订单独立保留完整规则。
type ProductVersion struct {
	PointAudit
	ProductID          int64                   `json:",string" gorm:"uniqueIndex:uk_product_snapshot_product_id_revision"`
	Revision           int64                   `gorm:"uniqueIndex:uk_product_snapshot_product_id_revision"`
	Status, Kind, Code string                  `gorm:"size:64"`
	Rule               ConfigJSON[ProductRule] `gorm:"type:text"`
}

func (ProductVersion) TableName() string { return "product_snapshot" }

// PaymentOrder 交易状态与履约状态分离，支付凭证只接受经过渠道认证的事实。
type PaymentOrder struct {
	PointAudit
	UserID                                        int    `gorm:"uniqueIndex:uk_payment_order_info_user_id_request_key"`
	RequestKey                                    string `gorm:"size:64;uniqueIndex:uk_payment_order_info_user_id_request_key" json:"-"`
	ProductID                                     int64  `json:",string" gorm:"index:idx_payment_order_info_product_id"`
	Revision, Amount, Deadline, PaidAt, NextRetry int64
	Attempts                                      int
	Terms                                         ConfigJSON[ProductRule] `gorm:"type:text"`
	Kind, Status, Channel, Currency               string                  `gorm:"size:24"`
	Trade                                         string                  `gorm:"size:120"`
	Issue                                         string                  `gorm:"size:160"`
	First                                         bool                    `gorm:"column:is_first"`
	FirstRecharge                                 bool                    `gorm:"column:is_first_recharge"`
}

func (PaymentOrder) TableName() string { return "payment_order_info" }

// PaymentNotice 按渠道事件唯一标识去重，外部流水不能跨订单重复入账。
type PaymentNotice struct {
	PointAudit
	PaymentOrderID   int64   `json:",string" gorm:"index:idx_payment_notice_record_payment_order_id"`
	Event            string  `gorm:"size:128;uniqueIndex:uk_payment_notice_record_event"`
	Trade            string  `gorm:"size:120"`
	Reference        *string `gorm:"size:64;uniqueIndex:uk_payment_notice_record_reference" json:"-"`
	Currency, Status string  `gorm:"size:24"`
	Amount           int64
}

func (PaymentNotice) TableName() string { return "payment_notice_record" }

// PaymentRefund 每张订单只支持一笔全额退款。
type PaymentRefund struct {
	Partial bool  `gorm:"column:is_partial"`
	Held    int64 `json:",string"`
	PointAudit
	PaymentOrderID int64 `json:",string" gorm:"uniqueIndex:uk_payment_refund_record_payment_order_id"`
	UserID         int
	Amount         int64
	Reason         string `gorm:"size:500"`
	Status         string `gorm:"size:24"`
	Trade          string `gorm:"size:120"`
}

func (PaymentRefund) TableName() string { return "payment_refund_record" }

// ShopCommand 所有接口只接受商品或订单标识，金额和用户身份来自服务端。
type ShopCommand struct {
	// 仅用于识别退款请求中的部分金额，绝不能作为订单定价依据。
	Amount                  *int64
	ID                      int64 `json:",string"`
	UserID                  int
	Revision                int64
	Code, RequestID, Reason string
	Confirm                 bool
	Rule                    ProductRule
	Policy                  ShopPolicy
}

var commerceDB atomic.Pointer[gorm.DB]

// InitCommerce 增量创建交易表，不自动启用渠道或销售。
func InitCommerce() error {
	if err := DB.AutoMigrate(&CommerceConfig{}, &Product{}, &ProductVersion{}, &PaymentOrder{}, &PaymentNotice{}, &PaymentRefund{}, &PaymentLog{}); err != nil {
		return err
	}
	c := CommerceConfig{PointAudit: pointAudit("system"), Scope: "shop", Revision: 1}
	if err := DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&c).Error; err != nil {
		return err
	}
	if err := InitMembership(); err != nil {
		return err
	}
	commerceDB.Store(DB)
	return nil
}

// commerceTx 先锁全局配置，再读交易。支付网络请求均在事务外执行。
func commerceTx(ctx context.Context, fn func(*gorm.DB, *CommerceConfig) error) error {
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
			if err := tx.Model(&CommerceConfig{}).Where("scope=?", "shop").UpdateColumn("revision", gorm.Expr("revision")).Error; err != nil {
				return err
			}
		}
		var c CommerceConfig
		if err := lockForUpdate(tx).Where("scope=?", "shop").First(&c).Error; err != nil {
			return err
		}
		return fn(tx, &c)
	})
}

// lockCommerceOperation 在商业化事务中协调活动资格与退款。
func lockCommerceOperation(tx *gorm.DB) error {
	var cfg OperationConfig
	return lockForUpdate(tx).Where("scope=?", "global").First(&cfg).Error
}

// Validate 对积分和时间边界使用整数校验。当前仅接受人民币和一次一件。
func (r ProductRule) Validate() error {
	if !validPointScope(r.BonusScope) || strings.TrimSpace(r.Name) == "" || len(r.Name) > 160 || len(r.Description) > 2000 || r.Currency != "CNY" || !slices.Contains([]string{"all", "image", "video"}, r.Scope) || !validLimits(r.Price, r.Points, r.Bonus, r.Start, r.End, r.Stock, r.Limit, r.Sort) || r.Price < 1 || r.Points+r.Bonus > 9007199254740991 || r.End != 0 && r.End <= r.Start || r.End > 253402300799 || r.Start > 253402300799 || min(r.PointDays, r.BonusDays) < 0 || max(r.PointDays, r.BonusDays) > 36500 || len(r.Users) > 1000 {
		return ErrShop
	}
	for _, id := range r.Users {
		if id <= 0 {
			return ErrShop
		}
	}
	if r.Kind == "member" {
		if !validateMember(r) {
			return ErrShop
		}
	} else if r.Kind != "recharge" || r.Points == 0 {
		return ErrShop
	}
	raw, err := common.Marshal(r)
	if err != nil || len(raw) > 48000 {
		return ErrShop
	}
	return nil
}

// available 排除未验证渠道。用户范围和窗口每次创建订单都重查。
func (p Product) available(s ShopPolicy, uid int, now int64) bool {
	r := p.Rule.Data
	return ShopSandbox() && s.Channel && s.Visible && slices.Contains(s.Categories, r.Kind) && (r.Kind == "recharge" && s.Recharge || r.Kind == "member" && s.Membership) && p.Status == "on" && r.Visible && r.Start <= now && (r.End == 0 || r.End > now) && (len(r.Users) == 0 || slices.Contains(r.Users, uid))
}

func (in ShopCommand) valid() bool {
	return in.Confirm && codePattern.MatchString(in.RequestID) && strings.TrimSpace(in.Reason) != "" && len(in.Reason) <= 500
}

// SaveShop 保存销售策略或有版本的商品，任何已发布版本不能被运营角色覆盖。
func SaveShop(ctx context.Context, actor *User, action string, in ShopCommand) (Product, error) {
	var p Product
	if !in.valid() {
		return p, ErrOperation
	}
	err := commerceTx(ctx, func(tx *gorm.DB, c *CommerceConfig) error {
		role := 10
		if action == "save" {
			role = 5
		} else if action == "policy" {
			role = 100
		}
		if err := operationActor(tx, actor, role); err != nil {
			return err
		}
		who := strconv.Itoa(actor.Id)
		if action == "policy" {
			s := in.Policy
			if c.Revision != in.Revision {
				return ErrRevision
			}
			if (s.Channel || s.Recharge || s.Membership) && (!ShopSandbox() || s.Timeout < 1) || s.Timeout < 0 || s.Timeout > 1440 {
				return ErrShop
			}
			for _, kind := range s.Categories {
				if kind != "member" && kind != "recharge" {
					return ErrShop
				}
			}
			old := c.Policy.Data
			c.Policy.Data = s
			c.Revision++
			c.UpdateBy = who
			if err := tx.Save(c).Error; err != nil {
				return err
			}
			return auditOperation(tx, actor, "shop_policy", "shop", in.Reason, in.RequestID, old, s)
		}
		if in.ID != 0 {
			if err := tx.First(&p, in.ID).Error; err != nil {
				return err
			}
			if p.Revision != in.Revision {
				return ErrRevision
			}
			if actor.Role == 5 && p.Status != "draft" {
				return ErrOperation
			}
		} else if action != "save" || !codePattern.MatchString(in.Code) || in.Revision != 0 {
			return ErrShop
		}
		before := p
		switch action {
		case "save":
			if err := in.Rule.Validate(); err != nil {
				return err
			}
			if p.ID == 0 {
				p = Product{PointAudit: pointAudit(who), Status: "draft", Code: in.Code, Kind: in.Rule.Kind}
			} else if p.Kind != in.Rule.Kind {
				return ErrShop
			} else if p.Status != "draft" {
				p.Status = "off"
			}
			p.Rule.Data = in.Rule
			p.Sort = in.Rule.Sort
		case "on", "off":
			if p.Status == action || p.Status == "draft" && action == "off" {
				return ErrShop
			}
			if action == "on" {
				if err := p.Rule.Data.Validate(); err != nil {
					return err
				}
			}
			p.Status = action
		default:
			return ErrOperation
		}
		p.Revision++
		p.UpdateBy = who
		// 新建时只能插入，避免主键或商品编码冲突时由 Save 覆盖已有商品。
		if before.ID == 0 {
			if err := tx.Create(&p).Error; err != nil {
				return err
			}
		} else if err := tx.Select("*").Updates(&p).Error; err != nil {
			return err
		}
		v := ProductVersion{PointAudit: pointAudit(who), ProductID: p.ID, Revision: p.Revision, Code: p.Code, Kind: p.Kind, Rule: p.Rule, Status: p.Status}
		if err := tx.Create(&v).Error; err != nil {
			return err
		}
		return auditOperation(tx, actor, "shop_"+action, fmt.Sprint("product/", p.ID), in.Reason, in.RequestID, before, p)
	})
	return p, err
}
