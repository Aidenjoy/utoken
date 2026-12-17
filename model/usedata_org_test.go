package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLogQuotaDataOrgPaid 锁定企业池实付列的写入/落库口径：池扣费累加、退款负修正
// 折回原小时桶且不计次数、缓存命中照记池实付（上游成本仍为 0）、成员回落个人钱包的
// 行 OrgPaidQuota=0，券/订阅列互不串。落库后读工作台，个人钱包必须精确剔除池实付。
func TestLogQuotaDataOrgPaid(t *testing.T) {
	truncateTables(t)
	resetFlowQuotaDataCache()

	base := QuotaDataLogParams{
		UserID: 1, OrgId: 7, Username: "alice", ModelName: "gpt-a",
		CreatedAt: 3661, UseGroup: "default", TokenID: 3, ChannelID: 5,
	}
	pool := base
	pool.Quota, pool.OrgPaidQuota, pool.UpstreamPaidQuota = 400, 400, 80
	LogQuotaData(pool)

	hit := base
	hit.CreatedAt = 3700
	hit.CacheHit, hit.CacheSavedQuota, hit.OrgPaidQuota = true, 60, 100
	LogQuotaData(hit)

	refund := base
	refund.CreatedAt = 3900
	refund.Adjustment = true
	refund.Quota, refund.OrgPaidQuota, refund.UpstreamPaidQuota = -150, -150, -30
	LogQuotaData(refund)

	// 企业成员但池不足回落个人钱包：OrgId>0、OrgPaidQuota=0。
	fallback := base
	fallback.CreatedAt = 4000
	fallback.Quota, fallback.UpstreamPaidQuota = 150, 10
	LogQuotaData(fallback)

	coupon := base
	coupon.Quota, coupon.CouponQuota = 30, 30
	LogQuotaData(coupon)

	subscription := base
	subscription.SubscriptionQuota = 50
	LogQuotaData(subscription)

	SaveQuotaDataCache()

	var rows []QuotaData
	require.NoError(t, DB.Find(&rows).Error)
	require.Len(t, rows, 1, "同一缓存键折回同一小时桶")
	assert.Equal(t, int64(430), rows[0].Quota)
	assert.Equal(t, int64(350), rows[0].OrgPaidQuota)
	assert.Equal(t, int64(60), rows[0].UpstreamPaidQuota)
	assert.Equal(t, int64(30), rows[0].CouponQuota)
	assert.Equal(t, int64(50), rows[0].SubscriptionQuota)
	assert.Equal(t, 5, rows[0].Count, "退款修正行不计请求次数")
	assert.Equal(t, 1, rows[0].CacheHits)
	assert.Equal(t, int64(60), rows[0].CacheSavedQuota)

	// 二次落库走 increase 路径：累加而非覆盖。
	again := base
	again.Quota, again.OrgPaidQuota = 100, 100
	LogQuotaData(again)
	SaveQuotaDataCache()
	require.NoError(t, DB.Find(&rows).Error)
	require.Len(t, rows, 1)
	assert.Equal(t, int64(530), rows[0].Quota)
	assert.Equal(t, int64(450), rows[0].OrgPaidQuota)
	assert.Equal(t, 6, rows[0].Count)

	consume, err := GetWorkbenchConsumptionByUser(WorkbenchFilter{})
	require.NoError(t, err)
	require.Len(t, consume, 1)
	assert.Equal(t, int64(50), consume[0].WalletQuota, "个人钱包 = quota − coupon − org_paid")
	assert.Equal(t, int64(450), consume[0].OrgPaidQuota)
	assert.Equal(t, int64(60), consume[0].UpstreamPaidQuota)
	assert.Equal(t, int64(0), consume[0].RequestCount, "企业成员行不计个人次数")
	assert.Equal(t, int64(6), consume[0].OrgRequestCount)
}
