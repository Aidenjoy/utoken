package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigrateMicroQuotaMainDB 锁定金额口径迁移：金额列、金额型选项、Creem 商品
// 配置与调整链 JSON 一次性 ×MicroPerQuota；非 Creem 订单面额不动；重复执行不再
// 二次放大（幂等）。
func TestMigrateMicroQuotaMainDB(t *testing.T) {
	t.Setenv("LOG_SQL_DSN", "")
	require.NoError(t, DB.AutoMigrate(
		&Option{}, &Redemption{}, &QuotaTransfer{}, &Organization{}, &OrgMember{},
		&Checkin{}, &SubscriptionPreConsumeRecord{},
	))
	t.Cleanup(func() {
		DB.Exec("DELETE FROM options")
		DB.Exec("DELETE FROM redemptions")
		DB.Exec("DELETE FROM quota_transfers")
		DB.Exec("DELETE FROM organizations")
		DB.Exec("DELETE FROM org_members")
		DB.Exec("DELETE FROM checkins")
		DB.Exec("DELETE FROM subscription_pre_consume_records")
		DB.Exec("DELETE FROM top_ups")
		DB.Exec("DELETE FROM users")
		DB.Exec("DELETE FROM tokens")
		DB.Exec("DELETE FROM channels")
		DB.Exec("DELETE FROM logs")
		DB.Exec("DELETE FROM quota_data")
		DB.Exec("DELETE FROM upstream_adjustment_records")
	})

	require.NoError(t, DB.Create(&User{Id: 1, Username: "micro-user", Quota: 1000, UsedQuota: 20, AffQuota: 30, AffHistoryQuota: 40}).Error)
	require.NoError(t, DB.Create(&Token{Id: 1, UserId: 1, Key: "micro-token", RemainQuota: 500, UsedQuota: 60}).Error)
	require.NoError(t, DB.Create(&Channel{Id: 1, Name: "micro-channel", Key: "sk-micro", UsedQuota: 7, UpstreamPaidCost: 8, ChannelCreditUsedTotal: 9}).Error)
	require.NoError(t, DB.Create(&QuotaData{Id: 1, UserID: 1, ModelName: "gpt-micro", Quota: 3, SubscriptionQuota: 4, OrgPaidQuota: 5}).Error)
	require.NoError(t, DB.Create(&Log{Id: 1, UserId: 1, Quota: 8927, SubscriptionQuota: 4464}).Error)
	require.NoError(t, DB.Create(&TopUp{Id: 1, UserId: 1, Amount: 2500, TradeNo: "micro-creem", PaymentProvider: PaymentProviderCreem, Status: common.TopUpStatusSuccess}).Error)
	require.NoError(t, DB.Create(&TopUp{Id: 2, UserId: 1, Amount: 10, TradeNo: "micro-epay", PaymentProvider: PaymentProviderEpay, Status: common.TopUpStatusSuccess}).Error)
	require.NoError(t, DB.Create(&UpstreamAdjustmentRecord{
		Id: 1, ChannelId: 1, TargetType: UpstreamAdjustTargetChannelDiscount, TargetId: 1,
		OldValue: `{"amount_quota":100,"start_at":5}`,
		NewValue: `{"amount_quota":1000,"note":"keep"}`,
	}).Error)
	for key, value := range map[string]string{
		"QuotaForNewUser":           "500",
		"checkin_setting.min_quota": "1000",
		"MinTopUp":                  "10",
		"CreemProducts":             `[{"quota":2000,"price":9.9}]`,
	} {
		require.NoError(t, DB.Create(&Option{Key: key, Value: value}).Error)
	}

	require.NoError(t, migrateMicroQuotaMainDB())

	var user User
	require.NoError(t, DB.First(&user, 1).Error)
	assert.Equal(t, int64(1000)*common.MicroPerQuota, user.Quota)
	assert.Equal(t, int64(20)*common.MicroPerQuota, user.UsedQuota)
	assert.Equal(t, int64(30)*common.MicroPerQuota, user.AffQuota)
	assert.Equal(t, int64(40)*common.MicroPerQuota, user.AffHistoryQuota)

	var token Token
	require.NoError(t, DB.First(&token, 1).Error)
	assert.Equal(t, int64(500)*common.MicroPerQuota, token.RemainQuota)

	var channel Channel
	require.NoError(t, DB.First(&channel, 1).Error)
	assert.Equal(t, int64(7)*common.MicroPerQuota, channel.UsedQuota)
	assert.Equal(t, int64(9)*common.MicroPerQuota, channel.ChannelCreditUsedTotal)

	var quotaData QuotaData
	require.NoError(t, DB.First(&quotaData, 1).Error)
	assert.Equal(t, int64(3)*common.MicroPerQuota, quotaData.Quota)
	assert.Equal(t, int64(5)*common.MicroPerQuota, quotaData.OrgPaidQuota)

	var log Log
	require.NoError(t, DB.First(&log, 1).Error)
	assert.Equal(t, int64(8927)*common.MicroPerQuota, log.Quota)
	assert.Equal(t, int64(4464)*common.MicroPerQuota, log.SubscriptionQuota)

	var creemTopUp, epayTopUp TopUp
	require.NoError(t, DB.First(&creemTopUp, 1).Error)
	require.NoError(t, DB.First(&epayTopUp, 2).Error)
	assert.Equal(t, int64(2500)*common.MicroPerQuota, creemTopUp.Amount, "Creem 订单 Amount 即入账额度")
	assert.Equal(t, int64(10), epayTopUp.Amount, "其余渠道 Amount 是美元面额，不参与换算")

	var adjustment UpstreamAdjustmentRecord
	require.NoError(t, DB.First(&adjustment, 1).Error)
	assert.JSONEq(t, `{"amount_quota":100000000,"start_at":5}`, adjustment.OldValue)
	assert.JSONEq(t, `{"amount_quota":1000000000,"note":"keep"}`, adjustment.NewValue)

	var newUserQuota, minTopUp, creemProducts Option
	require.NoError(t, DB.Where(commonKeyCol+" = ?", "QuotaForNewUser").First(&newUserQuota).Error)
	assert.Equal(t, "500000000", newUserQuota.Value)
	require.NoError(t, DB.Where(commonKeyCol+" = ?", "MinTopUp").First(&minTopUp).Error)
	assert.Equal(t, "10", minTopUp.Value, "最小充值额是展示金额，不参与换算")
	require.NoError(t, DB.Where(commonKeyCol+" = ?", "CreemProducts").First(&creemProducts).Error)
	assert.JSONEq(t, `[{"quota":2000000000,"price":9.9}]`, creemProducts.Value)

	require.NoError(t, migrateMicroQuotaMainDB(), "标记已落库，重跑必须是无操作")
	require.NoError(t, DB.First(&user, 1).Error)
	assert.Equal(t, int64(1000)*common.MicroPerQuota, user.Quota)
}
