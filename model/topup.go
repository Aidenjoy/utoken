package model

import (
	"errors"
	"fmt"
	"maps"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type TopUp struct {
	Id              int     `json:"id"`
	UserId          int     `json:"user_id" gorm:"index"`
	Amount          int64   `json:"amount"`
	Money           float64 `json:"money"`
	TradeNo         string  `json:"trade_no" gorm:"unique;type:varchar(255);index"`
	PaymentMethod   string  `json:"payment_method" gorm:"type:varchar(50)"`
	PaymentProvider string  `json:"payment_provider" gorm:"type:varchar(50);default:''"`
	// OrgId 是下单时的企业归属快照：>0 表示该笔充值由企业管理员发起，
	// 入账时直接计入企业额度池而非个人钱包。下单后成员关系变化不影响路由
	//（回调重试/退企后仍按快照入账）；0=入个人钱包（含存量订单）。
	OrgId        int    `json:"org_id" gorm:"type:int;index;default:0"`
	CreateTime   int64  `json:"create_time" gorm:"index"`
	CompleteTime int64  `json:"complete_time"`
	Status       string `json:"status"`
}

const (
	PaymentMethodStripe       = "stripe"
	PaymentMethodCreem        = "creem"
	PaymentMethodWaffo        = "waffo"
	PaymentMethodWaffoPancake = "waffo_pancake"
	PaymentMethodBalance      = "balance"
)

const (
	PaymentProviderEpay         = "epay"
	PaymentProviderStripe       = "stripe"
	PaymentProviderCreem        = "creem"
	PaymentProviderWaffo        = "waffo"
	PaymentProviderWaffoPancake = "waffo_pancake"
	PaymentProviderBalance      = "balance"
)

var (
	ErrPaymentMethodMismatch = errors.New("payment method mismatch")
	ErrTopUpNotFound         = errors.New("topup not found")
	ErrTopUpStatusInvalid    = errors.New("topup status invalid")
	// The quota errors reach the web console, so they carry message keys.
	ErrInvalidTopUpQuota        error = common.NewMessage("Invalid top-up quota")
	ErrTopUpQuotaLimitExceeded  error = common.NewMessage("Top-up quota limit exceeded")
	ErrWalletQuotaLimitExceeded error = common.NewMessage("Wallet quota limit exceeded")
)

func (topUp *TopUp) Insert() error {
	var err error
	err = DB.Create(topUp).Error
	return err
}

func topUpQuotaMaxCurrent(creditedQuota int64) (int64, error) {
	if creditedQuota <= 0 || creditedQuota > common.MaxWalletQuota {
		return 0, ErrInvalidTopUpQuota
	}
	return common.MaxWalletQuota - creditedQuota, nil
}

// ValidateTopUpQuotaCapacity performs the user-facing pre-payment check. The
// settlement path repeats the same invariant with an atomic conditional
// update, because the wallet balance can change after checkout creation.
func ValidateTopUpQuotaCapacity(userId int, creditedQuota int64) error {
	maxCurrentQuota, err := topUpQuotaMaxCurrent(creditedQuota)
	if err != nil {
		return err
	}

	var user User
	if err := DB.Select("quota").Where("id = ?", userId).First(&user).Error; err != nil {
		return err
	}
	if user.Quota > maxCurrentQuota {
		return ErrTopUpQuotaLimitExceeded
	}
	return nil
}

// creditTopUpQuota atomically enforces the wallet ceiling while adding quota.
// Keeping the predicate and increment in one UPDATE prevents two
// concurrent callbacks from both passing a separate read/check.
func creditTopUpQuota(tx *gorm.DB, userId int, creditedQuota int64, updates map[string]any) error {
	maxCurrentQuota, err := topUpQuotaMaxCurrent(creditedQuota)
	if err != nil {
		return err
	}

	updateFields := make(map[string]any, len(updates)+1)
	maps.Copy(updateFields, updates)
	updateFields["quota"] = gorm.Expr("quota + ?", creditedQuota)

	result := tx.Model(&User{}).
		Where("id = ? AND quota <= ?", userId, maxCurrentQuota).
		Updates(updateFields)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 1 {
		return nil
	}

	var count int64
	if err := tx.Model(&User{}).Where("id = ?", userId).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return gorm.ErrRecordNotFound
	}
	return ErrTopUpQuotaLimitExceeded
}

func (topUp *TopUp) Update() error {
	var err error
	err = DB.Save(topUp).Error
	return err
}

func GetTopUpById(id int) *TopUp {
	var topUp *TopUp
	var err error
	err = DB.Where("id = ?", id).First(&topUp).Error
	if err != nil {
		return nil
	}
	return topUp
}

func GetTopUpByTradeNo(tradeNo string) *TopUp {
	var topUp *TopUp
	var err error
	err = DB.Where("trade_no = ?", tradeNo).First(&topUp).Error
	if err != nil {
		return nil
	}
	return topUp
}

func UpdatePendingTopUpStatus(tradeNo string, expectedPaymentProvider string, targetStatus string) error {
	if tradeNo == "" {
		return errors.New("payment order number not provided")
	}

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	return DB.Transaction(func(tx *gorm.DB) error {
		topUp := &TopUp{}
		if err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(topUp).Error; err != nil {
			return ErrTopUpNotFound
		}
		if expectedPaymentProvider != "" && topUp.PaymentProvider != expectedPaymentProvider {
			return ErrPaymentMethodMismatch
		}
		if topUp.Status != common.TopUpStatusPending {
			return ErrTopUpStatusInvalid
		}

		topUp.Status = targetStatus
		return tx.Save(topUp).Error
	})
}

// CreditQuota 返回订单应入账的额度（micro）：
//   - Creem：Amount 即产品配置的充值额度，原值入账
//   - Stripe：Money 是经分组倍率换算后的美元数量，* MicroPerUnit
//   - 其他（易支付/Waffo 等）：Amount 为美元数量，* MicroPerUnit
//
// 超出钱包上限或非法金额返回 0，由 SettleTopUpCredit 拒绝入账，不做饱和截断。
func (topUp *TopUp) CreditQuota() int64 {
	dMicroPerUnit := decimal.NewFromFloat(common.MicroPerUnit())
	var micro decimal.Decimal
	switch topUp.PaymentProvider {
	case PaymentProviderCreem:
		return topUp.Amount
	case PaymentProviderStripe:
		micro = decimal.NewFromFloat(topUp.Money).Mul(dMicroPerUnit)
	default:
		micro = decimal.NewFromInt(topUp.Amount).Mul(dMicroPerUnit)
	}
	quota, err := common.WalletQuotaFromDecimalStrict(micro)
	if err != nil {
		return 0
	}
	return quota
}

// SettleTopUpCredit 单一入账函数（事务内调用，调用方已持有订单行锁）：
// 按下单时的 OrgId 快照路由——企业池入账（锁企业行后 quota+）或个人钱包入账。
// 企业行缺失（下单后被删）时降级入个人钱包并记错误日志，资金不丢失。
func SettleTopUpCredit(tx *gorm.DB, topUp *TopUp, quota int64) error {
	if quota <= 0 || quota > common.MaxWalletQuota {
		return ErrInvalidTopUpQuota
	}
	if topUp.OrgId > 0 {
		var org Organization
		if err := lockForUpdate(tx).Where("id = ?", topUp.OrgId).First(&org).Error; err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			common.SysError(fmt.Sprintf("topup org missing, credit to personal wallet instead: org_id=%d trade_no=%s", topUp.OrgId, topUp.TradeNo))
		} else {
			return tx.Model(&Organization{}).Where("id = ?", org.Id).
				Update("quota", gorm.Expr("quota + ?", quota)).Error
		}
	}
	return creditTopUpQuota(tx, topUp.UserId, quota, nil)
}

// SettleTopUpByTradeNo 统一的订单确认入账入口：单事务内锁订单行 → 校验支付网关 →
// 状态机幂等（success 直接返回 settled=false）→ 执行 hook（各网关的附加写入）→
// 标记完成 → SettleTopUpCredit 按 OrgId 快照入账。6 处确认/补单路径全部收敛到这里，
// 顺带修复历史上「先改订单再入账」两步不原子的缺陷。
func SettleTopUpByTradeNo(tradeNo string, expectedProvider string, hook func(tx *gorm.DB, topUp *TopUp) error) (*TopUp, bool, error) {
	if tradeNo == "" {
		return nil, false, errors.New("未提供支付单号")
	}

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	topUp := &TopUp{}
	settled := false
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(topUp).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrTopUpNotFound
			}
			return err
		}
		if expectedProvider != "" && topUp.PaymentProvider != expectedProvider {
			return ErrPaymentMethodMismatch
		}
		if topUp.Status == common.TopUpStatusSuccess {
			return nil // 幂等：已成功直接返回，不重复入账
		}
		if topUp.Status != common.TopUpStatusPending {
			return ErrTopUpStatusInvalid
		}
		if hook != nil {
			if err := hook(tx, topUp); err != nil {
				return err
			}
		}
		topUp.CompleteTime = common.GetTimestamp()
		topUp.Status = common.TopUpStatusSuccess
		if err := tx.Save(topUp).Error; err != nil {
			return err
		}
		if err := SettleTopUpCredit(tx, topUp, topUp.CreditQuota()); err != nil {
			return err
		}
		settled = true
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	// 企业池在线充值入账后补记一条系统审计（事务已提交，避免与入账同事务争锁）。
	if settled && topUp.OrgId > 0 {
		recordOrgPoolTopUpAudit(topUp)
	}
	if settled && topUp.OrgId == 0 {
		syncCreditUserQuotaCache(topUp.UserId, topUp.CreditQuota(), common.LogText("topup"))
	}
	return topUp, settled, nil
}

// recordOrgPoolTopUpAudit 为直入企业池的在线充值补记审计事件 org.pool_topup。
// 归属发起充值的企业管理员（topUp.UserId）；异步回调无请求上下文，IP 留空。
// content 为英文兜底，本地化由前端按 action+params 渲染。
func recordOrgPoolTopUpAudit(topUp *TopUp) {
	orgName := ""
	if org, err := GetOrganizationById(topUp.OrgId); err == nil {
		orgName = org.DisplayName
		if orgName == "" {
			orgName = org.Name
		}
	}
	quota := topUp.CreditQuota()
	params := map[string]any{
		"name":     orgName,
		"org_id":   topUp.OrgId,
		"quota":    quota,
		"trade_no": topUp.TradeNo,
	}
	content := common.NewMessage("Organization {{name}} pool received online top-up of {{quota}} (order {{trade_no}})", map[string]any{"name": orgName, "quota": quota, "trade_no": topUp.TradeNo})
	RecordOperationAuditLog(topUp.UserId, common.RoleAdminUser, content.Error(), "", "org.pool_topup", params, nil, nil)
}

func Recharge(referenceId string, customerId string, callerIp string) (err error) {
	topUp, settled, err := SettleTopUpByTradeNo(referenceId, PaymentProviderStripe, func(tx *gorm.DB, t *TopUp) error {
		return tx.Model(&User{}).Where("id = ?", t.UserId).Update("stripe_customer", customerId).Error
	})
	if err != nil {
		common.SysError(common.LogText("topup failed: %s", err.Error()))
		return errors.New("top-up failed")
	}
	if settled {
		RecordTopupLog(topUp.UserId, common.NewMessage("Online top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}", map[string]any{"quota": logger.FormatQuota(topUp.CreditQuota()), "amount": topUp.Amount}), callerIp, topUp.PaymentMethod, PaymentMethodStripe)
	}

	return nil
}

// topUpQueryWindowSeconds 限制充值记录查询的时间窗口（秒）。
const topUpQueryWindowSeconds int64 = 30 * 24 * 60 * 60

// topUpQueryCutoff 返回允许查询的最早 create_time（秒级 Unix 时间戳）。
func topUpQueryCutoff() int64 {
	return common.GetTimestamp() - topUpQueryWindowSeconds
}

func GetUserTopUps(userId int, pageInfo *common.PageInfo) (topups []*TopUp, total int64, err error) {
	// Start transaction
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	cutoff := topUpQueryCutoff()

	// Get total count within transaction
	err = tx.Model(&TopUp{}).Where("user_id = ? AND create_time >= ?", userId, cutoff).Count(&total).Error
	if err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	// Get paginated topups within same transaction
	err = tx.Where("user_id = ? AND create_time >= ?", userId, cutoff).Order("id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&topups).Error
	if err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	// Commit transaction
	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}

	return topups, total, nil
}

// GetAllTopUps 获取全平台的充值记录（管理员使用，不限制时间窗口）
func GetAllTopUps(pageInfo *common.PageInfo) (topups []*TopUp, total int64, err error) {
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	if err = tx.Model(&TopUp{}).Count(&total).Error; err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	if err = tx.Order("id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&topups).Error; err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}

	return topups, total, nil
}

// searchTopUpCountHardLimit 搜索充值记录时 COUNT 的安全上限，
// 防止对超大表执行无界 COUNT 触发 DoS。
const searchTopUpCountHardLimit = 10000

// SearchUserTopUps 按订单号搜索某用户的充值记录
func SearchUserTopUps(userId int, keyword string, pageInfo *common.PageInfo) (topups []*TopUp, total int64, err error) {
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	query := tx.Model(&TopUp{}).Where("user_id = ? AND create_time >= ?", userId, topUpQueryCutoff())
	if keyword != "" {
		pattern, perr := sanitizeLikePattern(keyword)
		if perr != nil {
			tx.Rollback()
			return nil, 0, perr
		}
		query = query.Where("trade_no LIKE ? ESCAPE '!'", pattern)
	}

	if err = query.Limit(searchTopUpCountHardLimit).Count(&total).Error; err != nil {
		tx.Rollback()
		common.SysError(common.LogText("failed to count search topups: %s", err.Error()))
		return nil, 0, common.NewMessage("Failed to search top-up records")
	}

	if err = query.Order("id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&topups).Error; err != nil {
		tx.Rollback()
		common.SysError(common.LogText("failed to search topups: %s", err.Error()))
		return nil, 0, common.NewMessage("Failed to search top-up records")
	}

	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}
	return topups, total, nil
}

// SearchAllTopUps 按订单号搜索全平台充值记录（管理员使用，不限制时间窗口）
func SearchAllTopUps(keyword string, pageInfo *common.PageInfo) (topups []*TopUp, total int64, err error) {
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	query := tx.Model(&TopUp{})
	if keyword != "" {
		pattern, perr := sanitizeLikePattern(keyword)
		if perr != nil {
			tx.Rollback()
			return nil, 0, perr
		}
		query = query.Where("trade_no LIKE ? ESCAPE '!'", pattern)
	}

	if err = query.Limit(searchTopUpCountHardLimit).Count(&total).Error; err != nil {
		tx.Rollback()
		common.SysError(common.LogText("failed to count search topups: %s", err.Error()))
		return nil, 0, common.NewMessage("Failed to search top-up records")
	}

	if err = query.Order("id desc").Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&topups).Error; err != nil {
		tx.Rollback()
		common.SysError(common.LogText("failed to search topups: %s", err.Error()))
		return nil, 0, common.NewMessage("Failed to search top-up records")
	}

	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}
	return topups, total, nil
}

// ManualCompleteTopUp 管理员手动完成订单并入账（按 OrgId 快照入企业池或个人钱包）
func ManualCompleteTopUp(tradeNo string, callerIp string) error {
	topUp, settled, err := SettleTopUpByTradeNo(tradeNo, "", nil)
	if err != nil {
		return err
	}
	if settled {
		// 事务外记录日志，避免阻塞
		RecordTopupLog(topUp.UserId, common.NewMessage("Admin completed the top-up manually, amount added: {{quota}}, payment amount: {{amount}}", map[string]any{"quota": logger.FormatQuota(topUp.CreditQuota()), "amount": fmt.Sprintf("%f", topUp.Money)}), callerIp, topUp.PaymentMethod, "admin")
	}
	return nil
}
func RechargeCreem(referenceId string, customerEmail string, customerName string, callerIp string) (err error) {
	topUp, settled, err := SettleTopUpByTradeNo(referenceId, PaymentProviderCreem, func(tx *gorm.DB, t *TopUp) error {
		// 如果有客户邮箱且用户邮箱为空，补写为支付时使用的邮箱
		if customerEmail == "" {
			return nil
		}
		var user User
		if err := tx.Select("id, email").Where("id = ?", t.UserId).First(&user).Error; err != nil {
			return err
		}
		if user.Email != "" {
			return nil
		}
		return tx.Model(&User{}).Where("id = ?", t.UserId).Update("email", customerEmail).Error
	})
	if err != nil {
		common.SysError(common.LogText("creem topup failed: %s", err.Error()))
		return errors.New("top-up failed")
	}
	if settled {
		RecordTopupLog(topUp.UserId, common.NewMessage("{{provider}} top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}", map[string]any{"provider": "Creem", "quota": logger.FormatQuota(topUp.CreditQuota()), "amount": fmt.Sprintf("%.2f", topUp.Money)}), callerIp, topUp.PaymentMethod, PaymentMethodCreem)
	}

	return nil
}

func RechargeWaffo(tradeNo string, callerIp string) (err error) {
	topUp, settled, err := SettleTopUpByTradeNo(tradeNo, PaymentProviderWaffo, nil)
	if err != nil {
		common.SysError(common.LogText("waffo topup failed: %s", err.Error()))
		return errors.New("top-up failed")
	}
	if settled {
		RecordTopupLog(topUp.UserId, common.NewMessage("{{provider}} top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}", map[string]any{"provider": "Waffo", "quota": logger.FormatQuota(topUp.CreditQuota()), "amount": fmt.Sprintf("%.2f", topUp.Money)}), callerIp, topUp.PaymentMethod, PaymentMethodWaffo)
	}

	return nil
}

func RechargeWaffoPancake(tradeNo string) (err error) {
	topUp, settled, err := SettleTopUpByTradeNo(tradeNo, PaymentProviderWaffoPancake, nil)
	if err != nil {
		common.SysError(common.LogText("waffo pancake topup failed: %s", err.Error()))
		return errors.New("top-up failed")
	}
	if settled {
		RecordLog(topUp.UserId, LogTypeTopup, common.NewMessage("{{provider}} top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}", map[string]any{"provider": "Waffo Pancake", "quota": logger.FormatQuota(topUp.CreditQuota()), "amount": fmt.Sprintf("%.2f", topUp.Money)}))
	}

	return nil
}
