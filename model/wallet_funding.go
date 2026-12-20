package model

import (
	"errors"
	"fmt"

	"github.com/QuantumNous/new-api/common"

	"github.com/bytedance/gopkg/util/gopool"
	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// 钱包测试额度子池
//
// users.quota 是钱包总额，users.test_quota 是其中的「测试额度」子池余额，
// 恒满足 0 <= test_quota <= quota；余额池 = quota - test_quota。
//
// 测试额度只来自「管理员未标记线下性质的调额」（与 GetUserQuotaAdjustment 口径一致），
// 充值/兑换码/签到/已标记线下调额一律进余额池。扣减一律先扣测试额度、不足再扣余额池，
// 退款按原扣减拆分对称回补，因此每条消费/退款日志在写入时就能确定资金来源
// （logs.funding_source + logs.test_quota），统计与账单直接读原始列而不必现场推算。
// ---------------------------------------------------------------------------

// WalletSplit 一次钱包变动在两个子池间的拆分，恒满足 Test + Balance == 变动金额。
type WalletSplit struct {
	Test    int
	Balance int
}

// 资金来源取值（logs.funding_source）。空串表示历史行无法重建，由读取侧回退 other JSON。
const (
	FundingSourceCoupon       = "coupon"
	FundingSourceSubscription = "subscription"
	FundingSourceOrganization = "organization"
	// FundingSourceTestQuota 本行全额由测试额度子池承担。
	FundingSourceTestQuota = "test_quota"
	// FundingSourceBalance 本行全额由余额池（充值/兑换码/签到/线下调额）承担。
	FundingSourceBalance = "balance"
	// FundingSourceMixed 本行由测试额度与余额池共同承担。
	FundingSourceMixed = "mixed"
	// FundingSourceChannelTest 渠道测试行：不扣任何用户资金。
	FundingSourceChannelTest = "channel_test"
)

// walletChargeRetryLimit 拆分扣减在并发下重读重试的次数上限：
// 单条 UPDATE 的 WHERE 同时校验 quota 与 test_quota，并发授予测试额度会让
// RowsAffected 归零，此时重读后重新计算拆分再试，而不是直接判定余额不足。
const walletChargeRetryLimit = 3

// DeriveWalletFundingSource 按钱包扣减拆分派生 funding_source（写入时一次算定）。
// quota 为本行金额（退款行存正数），test 为其中由测试额度子池承担的金额。
func DeriveWalletFundingSource(quota int, test int) string {
	if quota <= 0 {
		// 金额为 0 的钱包行（缓存命中等）不涉及任何池，按余额口径记账。
		return FundingSourceBalance
	}
	switch {
	case test <= 0:
		return FundingSourceBalance
	case test >= quota:
		return FundingSourceTestQuota
	default:
		return FundingSourceMixed
	}
}

// fundingSourceValues 全部合法取值（写入侧与查询筛选共用同一份枚举）。
var fundingSourceValues = []string{
	FundingSourceCoupon,
	FundingSourceSubscription,
	FundingSourceOrganization,
	FundingSourceTestQuota,
	FundingSourceBalance,
	FundingSourceMixed,
	FundingSourceChannelTest,
}

// IsFundingSource 校验 funding_source 查询参数取值（空串不合法：历史未标记行不参与筛选）。
func IsFundingSource(value string) bool {
	for _, source := range fundingSourceValues {
		if value == source {
			return true
		}
	}
	return false
}

// FundingSourceLabel 资金来源的中文展示名，供 CSV 导出使用（前端展示走 i18n）。
// 空串表示历史行尚未被清洗任务重建，导出时如实标记为「未标记」。
func FundingSourceLabel(source string) string {
	switch source {
	case FundingSourceCoupon:
		return "优惠券"
	case FundingSourceSubscription:
		return "订阅"
	case FundingSourceOrganization:
		return "企业池"
	case FundingSourceTestQuota:
		return "测试额度"
	case FundingSourceBalance:
		return "余额"
	case FundingSourceMixed:
		return "混合"
	case FundingSourceChannelTest:
		return "渠道测试"
	}
	return "未标记"
}

// readUserWalletPools 读取钱包两个子池的当前余额（一次查询）。
func readUserWalletPools(userId int) (quota int, test int, err error) {
	var row struct {
		Quota     int `gorm:"column:quota"`
		TestQuota int `gorm:"column:test_quota"`
	}
	if err = DB.Model(&User{}).Where("id = ?", userId).Select("quota, test_quota").Scan(&row).Error; err != nil {
		return 0, 0, err
	}
	return row.Quota, row.TestQuota, nil
}

// ChargeUserWallet 原子扣减钱包并返回两个子池的拆分：先扣测试额度，不足再扣余额池。
// 余额不足返回 ErrInsufficientUserQuota。
//
// 批量模式（BatchUpdateEnabled）下只有确认本笔完全不碰测试额度时才走累加器：
// 批量队列「判定与扣减异刻」，排队期间 test_quota 可能被并发授予，
// 无法保证拆分与实际池变动一致，因此 test > 0 时强制直连 DB。
func ChargeUserWallet(userId int, amount int, db bool) (WalletSplit, error) {
	if amount < 0 {
		return WalletSplit{}, errors.New("quota 不能为负数！")
	}
	if amount == 0 {
		return WalletSplit{}, nil
	}
	if !db && common.BatchUpdateEnabled {
		quota, test, err := readUserWalletPools(userId)
		if err != nil {
			return WalletSplit{}, err
		}
		if test <= 0 {
			if !tryQueueBatchDecrease(BatchUpdateTypeUserQuota, userId, quota, amount, false) {
				return WalletSplit{}, ErrInsufficientUserQuota
			}
			// 缓存必须同步更新：DB 要等下次刷写才变化，若缓存不同步，
			// 后续 GetUserQuota 会读到扣减前的旧值，导致基于旧余额的判断失真。
			gopool.Go(func() {
				if err := cacheDecrUserQuota(userId, int64(amount)); err != nil {
					common.SysLog("failed to decrease user quota cache: " + err.Error())
				}
			})
			return WalletSplit{Balance: amount}, nil
		}
	}
	split, err := chargeUserWalletDirect(userId, amount)
	if err != nil {
		return WalletSplit{}, err
	}
	gopool.Go(func() {
		if err := cacheDecrUserQuota(userId, int64(amount)); err != nil {
			common.SysLog("failed to decrease user quota cache: " + err.Error())
		}
	})
	return split, nil
}

// chargeUserWalletDirect 直连 DB 的原子拆分扣减：单条 UPDATE 同时校验两个池，
// 不加行锁，保持既有热点路径「无行锁、单语句原子」的特性。
func chargeUserWalletDirect(userId int, amount int) (WalletSplit, error) {
	lastErr := error(ErrInsufficientUserQuota)
	for attempt := 0; attempt < walletChargeRetryLimit; attempt++ {
		quota, test, err := readUserWalletPools(userId)
		if err != nil {
			return WalletSplit{}, err
		}
		if quota < amount {
			return WalletSplit{}, ErrInsufficientUserQuota
		}
		useTest := test
		if useTest > amount {
			useTest = amount
		}
		if useTest < 0 {
			useTest = 0
		}
		result := DB.Model(&User{}).
			Where("id = ? AND quota >= ? AND test_quota >= ?", userId, amount, useTest).
			Updates(map[string]interface{}{
				"quota":      gorm.Expr("quota - ?", amount),
				"test_quota": gorm.Expr("test_quota - ?", useTest),
			})
		if result.Error != nil {
			return WalletSplit{}, result.Error
		}
		if result.RowsAffected > 0 {
			return WalletSplit{Test: useTest, Balance: amount - useTest}, nil
		}
		// 并发授予测试额度/并发扣减让 WHERE 落空：重读后按最新池余额重算拆分。
		lastErr = ErrInsufficientUserQuota
	}
	return WalletSplit{}, lastErr
}

// RefundUserWallet 回补钱包：restoreTest 部分回测试额度子池，其余回余额池。
// restoreTest 必须满足 0 <= restoreTest <= amount（不变式 test_quota <= quota 天然成立）。
// 退款必须按原扣减拆分对称回补，否则会凭空创造或抹掉测试额度。
func RefundUserWallet(userId int, amount int, restoreTest int, db bool) error {
	if amount < 0 {
		return errors.New("quota 不能为负数！")
	}
	if restoreTest < 0 || restoreTest > amount {
		return fmt.Errorf("invalid test quota restore: restore=%d amount=%d", restoreTest, amount)
	}
	if amount == 0 {
		return nil
	}
	gopool.Go(func() {
		if err := cacheIncrUserQuota(userId, int64(amount)); err != nil {
			common.SysLog("failed to increase user quota: " + err.Error())
		}
	})
	if !db && common.BatchUpdateEnabled && restoreTest == 0 {
		addNewRecord(BatchUpdateTypeUserQuota, userId, amount)
		return nil
	}
	return DB.Model(&User{}).Where("id = ?", userId).Updates(map[string]interface{}{
		"quota":      gorm.Expr("quota + ?", amount),
		"test_quota": gorm.Expr("test_quota + ?", restoreTest),
	}).Error
}

// GrantUserTestQuota 发放测试额度：quota 与 test_quota 同增，余额池不变。
// 仅用于「管理员未标记线下性质的调额」，其余入账路径（充值/兑换码/签到）不动 test_quota。
func GrantUserTestQuota(userId int, amount int) error {
	if amount < 0 {
		return errors.New("quota 不能为负数！")
	}
	if amount == 0 {
		return nil
	}
	gopool.Go(func() {
		if err := cacheIncrUserQuota(userId, int64(amount)); err != nil {
			common.SysLog("failed to increase user quota: " + err.Error())
		}
	})
	return DB.Model(&User{}).Where("id = ?", userId).Updates(map[string]interface{}{
		"quota":      gorm.Expr("quota + ?", amount),
		"test_quota": gorm.Expr("test_quota + ?", amount),
	}).Error
}

// ShiftUserTestQuota 在两个子池之间平移 amount：test_quota 增（正）或减（负），
// quota 不变。用于管理员事后改标（quota_adjust_marks）与历史清洗收尾对齐，
// 恒钳制在 [0, quota] 区间内，保证不变式成立。
func ShiftUserTestQuota(userId int, amount int) error {
	if amount == 0 || userId <= 0 {
		return nil
	}
	return DB.Model(&User{}).Where("id = ?", userId).
		Update("test_quota", gorm.Expr(
			"CASE WHEN test_quota + ? < 0 THEN 0 WHEN test_quota + ? > quota THEN quota ELSE test_quota + ? END",
			amount, amount, amount)).Error
}

// ClampUserTestQuota 把 test_quota 钳制到 [0, quota]：兜底一切可能破坏不变式的路径
// （批量刷写、钱包直改、历史重放）。返回是否发生了钳制。
func ClampUserTestQuota(userId int) (bool, error) {
	if userId <= 0 {
		return false, nil
	}
	result := DB.Model(&User{}).Where("id = ? AND (test_quota < 0 OR test_quota > quota)").
		Updates(map[string]interface{}{
			"test_quota": gorm.Expr("CASE WHEN test_quota < 0 THEN 0 ELSE quota END"),
		})
	return result.RowsAffected > 0, result.Error
}
