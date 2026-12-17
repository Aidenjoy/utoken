package model

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 券消耗统计口径：总额（Quota/ConsumeQuota）保持含券不变，CouponQuota 单列其中的
// 券消耗；订阅点数、退款、充值不得混入券口径。other JSON 允许带空格（历史写入格式）。
func TestSumUsedQuotaCouponSplit(t *testing.T) {
	truncateTables(t)

	now := time.Now().Unix()
	mk := func(typ int, quota int64, subscriptionQuota int64, other string) *Log {
		return &Log{UserId: 1, Type: typ, Quota: quota, SubscriptionQuota: subscriptionQuota, CreatedAt: now, Other: other}
	}
	require.NoError(t, DB.Create(mk(LogTypeConsume, 100, 0, `{}`)).Error)
	require.NoError(t, DB.Create(mk(LogTypeConsume, 30, 0, `{"billing_source": "coupon", "coupon_id": 1}`)).Error)
	require.NoError(t, DB.Create(mk(LogTypeConsume, 0, 50, `{"billing_source":"subscription"}`)).Error)
	require.NoError(t, DB.Create(mk(LogTypeRefund, 7, 0, `{"billing_source":"coupon"}`)).Error)
	require.NoError(t, DB.Create(mk(LogTypeTopup, 9, 0, `{}`)).Error)

	stat, err := SumUsedQuota(LogTypeConsume, 0, 0, "", "", "", 0, "")
	require.NoError(t, err)
	assert.Equal(t, int64(130), stat.Quota, "总额口径保持含券")
	assert.Equal(t, int64(30), stat.CouponQuota)
	assert.Equal(t, int64(50), stat.SubscriptionQuota)
}

func TestSumUsedQuotaByUserIdsCouponSplit(t *testing.T) {
	truncateTables(t)

	now := time.Now().Unix()
	require.NoError(t, DB.Create(&Log{UserId: 1, Type: LogTypeConsume, Quota: 100, CreatedAt: now, Other: `{}`}).Error)
	require.NoError(t, DB.Create(&Log{UserId: 1, Type: LogTypeConsume, Quota: 30, CreatedAt: now, Other: `{"billing_source":"coupon"}`}).Error)
	require.NoError(t, DB.Create(&Log{UserId: 1, Type: LogTypeRefund, Quota: 7, CreatedAt: now, Other: `{"billing_source":"coupon"}`}).Error)
	require.NoError(t, DB.Create(&Log{UserId: 2, Type: LogTypeConsume, Quota: 40, CreatedAt: now, Other: `{"billing_source":"coupon"}`}).Error)

	stat, err := SumUsedQuotaByUserIds([]int{1}, LogTypeConsume, 0, 0, "", "", "")
	require.NoError(t, err)
	assert.Equal(t, int64(130), stat.Quota)
	assert.Equal(t, int64(30), stat.CouponQuota, "范围外用户的券消耗不得计入")

	stat, err = SumUsedQuotaByUserIds(nil, LogTypeConsume, 0, 0, "", "", "")
	require.NoError(t, err)
	assert.Equal(t, Stat{}, stat, "空 ids 返回零值，不回退全量")
}

func TestSumCouponQuotaByUserIds(t *testing.T) {
	truncateTables(t)

	now := time.Now().Unix()
	mk := func(uid int, typ int, quota int64, other string) *Log {
		return &Log{UserId: uid, Type: typ, Quota: quota, CreatedAt: now, Other: other}
	}
	require.NoError(t, DB.Create(mk(1, LogTypeConsume, 30, `{"billing_source": "coupon"}`)).Error)
	require.NoError(t, DB.Create(mk(1, LogTypeConsume, 20, `{"billing_source":"coupon"}`)).Error)
	require.NoError(t, DB.Create(mk(1, LogTypeConsume, 100, `{}`)).Error)
	require.NoError(t, DB.Create(mk(1, LogTypeRefund, 7, `{"billing_source":"coupon"}`)).Error)
	require.NoError(t, DB.Create(mk(2, LogTypeConsume, 10, `{"billing_source":"coupon"}`)).Error)
	require.NoError(t, DB.Create(mk(3, LogTypeConsume, 999, `{"billing_source":"coupon"}`)).Error)

	sums, err := SumCouponQuotaByUserIds([]int{1, 2})
	require.NoError(t, err)
	assert.Equal(t, map[int]int64{1: 50, 2: 10}, sums, "只累计范围内用户的消费日志，退款与钱包消耗不计入")

	sums, err = SumCouponQuotaByUserIds(nil)
	require.NoError(t, err)
	assert.Empty(t, sums, "空 ids 返回空 map，不回退全量")
}

// 看板小时桶（quota_data）：券消耗随 Quota 累计入总额，同时单列 coupon_quota；
// 任务差额结算的负修正行同时扣减两者，读取端必须带出该列。
func TestLogQuotaDataCouponQuota(t *testing.T) {
	truncateTables(t)
	resetFlowQuotaDataCache()

	base := QuotaDataLogParams{
		UserID:    1,
		Username:  "alice",
		ModelName: "gpt-a",
		CreatedAt: 3661,
		UseGroup:  "default",
	}
	wallet := base
	wallet.Quota = 100
	LogQuotaData(wallet)
	coupon := base
	coupon.CreatedAt = 3700
	coupon.Quota = 30
	coupon.CouponQuota = 30
	LogQuotaData(coupon)
	SaveQuotaDataCache()

	var rows []QuotaData
	require.NoError(t, DB.Find(&rows).Error)
	require.Len(t, rows, 1)
	assert.Equal(t, int64(130), rows[0].Quota)
	assert.Equal(t, int64(30), rows[0].CouponQuota)

	adjust := base
	adjust.Quota = -7
	adjust.CouponQuota = -7
	adjust.Adjustment = true
	LogQuotaData(adjust)
	SaveQuotaDataCache()

	require.NoError(t, DB.Find(&rows).Error)
	require.Len(t, rows, 1, "修正行折回原小时桶")
	assert.Equal(t, int64(123), rows[0].Quota)
	assert.Equal(t, int64(23), rows[0].CouponQuota)
	assert.Equal(t, 2, rows[0].Count, "修正行不计请求次数")

	byUser, err := GetQuotaDataByUserId(1, 3600, 3600)
	require.NoError(t, err)
	require.Len(t, byUser, 1)
	assert.Equal(t, int64(23), byUser[0].CouponQuota)

	byRank, err := GetQuotaDataGroupByUser(3600, 3600, 0)
	require.NoError(t, err)
	require.Len(t, byRank, 1)
	assert.Equal(t, int64(23), byRank[0].CouponQuota)
}

// 账单中心金额台账：ConsumeQuota 含券不变，CouponQuota 单列消费日志中的券消耗；
// 券退款计入 RefundQuota 但不计入 CouponQuota，订阅点数整体排除在金额台账外。
func TestGetBillingConsumptionCouponStat(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&Organization{}))

	now := time.Now().Unix()
	mk := func(typ int, quota int64, subscriptionQuota int64, other string) *Log {
		return &Log{UserId: 1, Type: typ, Quota: quota, SubscriptionQuota: subscriptionQuota, CreatedAt: now, Other: other}
	}
	require.NoError(t, DB.Create(mk(LogTypeConsume, 100, 0, `{}`)).Error)
	require.NoError(t, DB.Create(mk(LogTypeConsume, 30, 0, `{"billing_source": "coupon"}`)).Error)
	require.NoError(t, DB.Create(mk(LogTypeRefund, 7, 0, `{"billing_source":"coupon"}`)).Error)
	require.NoError(t, DB.Create(mk(LogTypeConsume, 0, 50, `{"billing_source":"subscription"}`)).Error)

	all := BillingScope{Mode: BillingScopeAll}
	_, _, stat, _, _, err := GetBillingConsumption(all, all, 0, 0, &common.PageInfo{Page: 1, PageSize: 10})
	require.NoError(t, err)
	assert.Equal(t, int64(130), stat.ConsumeQuota, "金额台账总额保持含券")
	assert.Equal(t, int64(30), stat.CouponQuota)
	assert.Equal(t, int64(7), stat.RefundQuota)
	assert.Equal(t, int64(2), stat.RequestCount)
}
