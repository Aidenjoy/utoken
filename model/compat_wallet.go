package model

import (
	"context"
	"strconv"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CompatWalletOrder 是只追加的充值订单快照，单位分别为本地积分和人民币分。
type CompatWalletOrder struct {
	PointAudit
	UserID     int    `gorm:"not null;uniqueIndex:uk_point_topup_user_request"`
	RequestKey string `gorm:"size:64;not null;uniqueIndex:uk_point_topup_user_request" json:"-"`
	TradeNo    string `gorm:"size:40;not null;uniqueIndex:uk_point_topup_trade"`
	Merchant   string `gorm:"size:32;not null" json:"-"`
	Method     string `gorm:"size:32;not null"`
	Amount     int64  `gorm:"not null"`
	MoneyFen   int64  `gorm:"not null"`
}

// TableName 将桌面充值与原站额度订单隔离。
func (CompatWalletOrder) TableName() string { return "point_topup_record" }

// CompatWalletReceipt 是支付成功凭据。只在积分入账的同一事务内追加，不冗余订单状态。
type CompatWalletReceipt struct {
	PointAudit
	OrderID         int64  `gorm:"not null;uniqueIndex:uk_point_receipt_order"`
	Merchant        string `gorm:"size:32;not null;uniqueIndex:uk_point_receipt_provider"`
	ProviderTradeNo string `gorm:"size:96;not null;uniqueIndex:uk_point_receipt_provider"`
	PointRecordID   int64  `gorm:"not null;uniqueIndex:uk_point_receipt_grant"`
	PaidFen         int64  `gorm:"not null"`
}

// TableName 返回网关到账凭据表名。
func (CompatWalletReceipt) TableName() string { return "point_topup_receipt_record" }

// epayTradeRecord 是两个业务共用的易支付收款凭据。仅追加，入账仍在各自订单内完成。
type epayTradeRecord struct {
	PointAudit
	Merchant        string `gorm:"size:32;not null;uniqueIndex:uk_epay_trade_record_merchant_provider_trade_no"`
	ProviderTradeNo string `gorm:"size:96;not null;uniqueIndex:uk_epay_trade_record_merchant_provider_trade_no"`
	TradeNo         string `gorm:"size:40;not null;uniqueIndex:uk_epay_trade_record_trade_no"`
	PaidFen         int64  `gorm:"not null"`
}

// TableName 使去重记录独立于桌面充值和画布履约，历史充值凭据不搬迁。
func (epayTradeRecord) TableName() string { return "epay_trade_record" }

// claimEpayTrade 在各自业务验单后、同一收款事务内抢占网关流水，冲突时整笔回滚。
func claimEpayTrade(tx *gorm.DB, merchant, providerTradeNo, tradeNo string, paidFen int64) error {
	err := tx.Create(&epayTradeRecord{
		PointAudit: pointAudit("epay"), Merchant: merchant, ProviderTradeNo: providerTradeNo,
		TradeNo: tradeNo, PaidFen: paidFen,
	}).Error
	if isUniqueViolation(err) {
		return ErrPointConflict
	}
	return err
}

// CreateCompatWalletOrder 按用户和请求键复用原单，不允许同键修改金额、商户或支付方式。
func CreateCompatWalletOrder(ctx context.Context, order CompatWalletOrder) (CompatWalletOrder, error) {
	if !pointsReady || order.UserID <= 0 || order.Amount <= 0 || order.MoneyFen <= 0 ||
		order.RequestKey == "" || order.TradeNo == "" || order.Merchant == "" || order.Method == "" {
		return CompatWalletOrder{}, ErrPointInput
	}
	order.PointAudit = pointAudit(strconv.Itoa(order.UserID))
	db := DB.WithContext(ctx)
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&order).Error; err != nil {
		return CompatWalletOrder{}, err
	}
	// MySQL 对重复键返回的影响行数受连接参数影响，以唯一键重读持久化快照。
	var stored CompatWalletOrder
	if err := db.Where("user_id = ? AND request_key = ? AND deleted = 0", order.UserID, order.RequestKey).First(&stored).Error; err != nil {
		return CompatWalletOrder{}, err
	}
	if stored.Merchant != order.Merchant || stored.Method != order.Method || stored.Amount != order.Amount || stored.MoneyFen != order.MoneyFen {
		return CompatWalletOrder{}, ErrPointConflict
	}
	return stored, nil
}

// CompatWalletStatus 仅查询本人的订单和到账时间。时间为零表示尚未收到已核实的付款。
func CompatWalletStatus(ctx context.Context, uid int, tradeNo string) (CompatWalletOrder, int64, error) {
	var order CompatWalletOrder
	db := DB.WithContext(ctx)
	if err := db.Where("user_id = ? AND trade_no = ? AND deleted = 0", uid, tradeNo).First(&order).Error; err != nil {
		return order, 0, err
	}
	if order.TradeNo != tradeNo {
		return order, 0, gorm.ErrRecordNotFound
	}
	var receipt CompatWalletReceipt
	if err := db.Select("create_time").Where("order_id = ? AND deleted = 0", order.ID).Limit(1).Find(&receipt).Error; err != nil {
		return order, 0, err
	}
	if receipt.CreateTime.IsZero() {
		return order, 0, nil
	}
	return order, receipt.CreateTime.Unix(), nil
}

// CreditCompatWallet 接受已验签的付款事实。回调不决定用户或发放积分，重放只确认原凭据。
func CreditCompatWallet(ctx context.Context, tradeNo, merchant, method, providerTradeNo string, paidFen int64) error {
	if !pointsReady || providerTradeNo == "" || paidFen <= 0 {
		return ErrPointInput
	}
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 步骤1：锁定本地商户订单并逐项比对原始快照，避免数据库排序规则放宽字符串匹配。
		var order CompatWalletOrder
		if err := lockForUpdate(tx).Where("trade_no = ? AND deleted = 0", tradeNo).First(&order).Error; err != nil {
			return err
		}
		if order.TradeNo != tradeNo || order.Merchant != merchant || order.Method != method || order.MoneyFen != paidFen {
			return ErrPointConflict
		}

		// 步骤2：相同支付凭据可重试。不同网关流水不能覆盖原凭据。
		var receipt CompatWalletReceipt
		if err := tx.Where("order_id = ? OR (merchant = ? AND provider_trade_no = ?)", order.ID, merchant, providerTradeNo).Limit(1).Find(&receipt).Error; err != nil {
			return err
		}
		if receipt.ID != 0 {
			if receipt.OrderID != order.ID || receipt.Deleted != 0 || receipt.ProviderTradeNo != providerTradeNo || receipt.Merchant != merchant || receipt.PaidFen != paidFen {
				return ErrPointConflict
			}
			return nil
		}

		// 步骤3：未部署画布表时保留原逻辑。部署后两个业务使用同一网关流水唯一键。
		if CanvasMembershipReady() || tx.Migrator().HasTable(&epayTradeRecord{}) {
			if err := claimEpayTrade(tx, merchant, providerTradeNo, tradeNo, paidFen); err != nil {
				return err
			}
		}
		// 步骤4：只通过已有账本入账。重复使用同一网关流水等唯一键冲突会连同积分一起回滚。
		credit, err := ledgerOn(tx).Apply(order.UserID, order.UserID, PointCommand{
			Action: "grant", Source: "topup", RequestKey: "epay_" + strconv.FormatInt(order.ID, 10), Amount: order.Amount,
		})
		if err != nil {
			return err
		}
		return tx.Create(&CompatWalletReceipt{
			PointAudit: pointAudit("epay"), OrderID: order.ID, Merchant: merchant, ProviderTradeNo: providerTradeNo,
			PaidFen: paidFen, PointRecordID: credit.Entry.ID,
		}).Error
	})
}
