package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// workbenchExtraTables 迁移 TestMain 未覆盖的充值侧表，并在用例结束后清空。
func workbenchExtraTables(t *testing.T) {
	t.Helper()
	require.NoError(t, DB.AutoMigrate(&Option{}, &Redemption{}, &QuotaAdjustMark{}))
	t.Cleanup(func() {
		DB.Exec("DELETE FROM options")
		DB.Exec("DELETE FROM redemptions")
		DB.Exec("DELETE FROM quota_adjust_marks")
	})
}

// TestWorkbenchConsumptionOrgCaliber 锁定企业口径：个人钱包 = quota−coupon−org_paid
// （全部行，企业成员回落个人钱包归个人、池实付剔除）；企业池只认 org_paid；
// 上游成本含企业池；时间范围按 created_at 收窄。
func TestWorkbenchConsumptionOrgCaliber(t *testing.T) {
	truncateTables(t)
	hour := int64(1_700_000_000) - (int64(1_700_000_000) % 3600)
	seed := []QuotaData{
		{UserID: 1, OrgId: 0, Username: "u1", ModelName: "m1", CreatedAt: hour, UseGroup: "default", Quota: 1000, CouponQuota: 200, SubscriptionQuota: 50, Count: 3, UpstreamPaidQuota: 80},
		// 企业池实付：org_paid=400，个人钱包剔除。
		{UserID: 1, OrgId: 7, Username: "u1", ModelName: "m1", CreatedAt: hour, UseGroup: "default", TokenID: 1, Quota: 400, OrgPaidQuota: 400, Count: 2, UpstreamPaidQuota: 30},
		// 企业成员回落个人钱包：org7 但 org_paid=0，归个人钱包。
		{UserID: 1, OrgId: 7, Username: "u1", ModelName: "m1", CreatedAt: hour, UseGroup: "default", TokenID: 2, Quota: 150, Count: 1, UpstreamPaidQuota: 10},
		{UserID: 2, OrgId: 0, Username: "u2", ModelName: "m1", CreatedAt: hour, UseGroup: "default", Quota: 500, SubscriptionQuota: 10, Count: 1},
		{UserID: 1, OrgId: 0, Username: "u1", ModelName: "m1", CreatedAt: hour - 86400, UseGroup: "default", Quota: 999, Count: 9, UpstreamPaidQuota: 999},
	}
	for i := range seed {
		require.NoError(t, DB.Create(&seed[i]).Error)
	}

	rows, err := GetWorkbenchConsumptionByUser(WorkbenchFilter{Start: hour, End: hour + 3600})
	require.NoError(t, err)
	byUser := make(map[int]WorkbenchConsumptionRow, len(rows))
	for _, row := range rows {
		byUser[row.UserID] = row
	}
	require.Len(t, byUser, 2)
	assert.Equal(t, WorkbenchConsumptionRow{
		UserID: 1, WalletQuota: 950, CouponQuota: 200, SubscriptionQuota: 50,
		OrgPaidQuota: 400, UpstreamPaidQuota: 120, RequestCount: 3, OrgRequestCount: 3,
	}, byUser[1])
	assert.Equal(t, WorkbenchConsumptionRow{
		UserID: 2, WalletQuota: 500, SubscriptionQuota: 10, RequestCount: 1,
	}, byUser[2])

	all, err := GetWorkbenchConsumptionByUser(WorkbenchFilter{})
	require.NoError(t, err)
	var total int64
	for _, row := range all {
		total += row.UpstreamPaidQuota
	}
	assert.Equal(t, int64(1119), total)
}

// TestWorkbenchWalletUsedCumBoundaries 锁定累计差值法的两个边界：
// start  exclusive（< until）、end inclusive（<= until）；0 表示无界/空。
func TestWorkbenchWalletUsedCumBoundaries(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Create(&QuotaData{UserID: 1, CreatedAt: 100, Quota: 300, Count: 1}).Error)
	require.NoError(t, DB.Create(&QuotaData{UserID: 1, CreatedAt: 200, Quota: 400, Count: 1}).Error)
	require.NoError(t, DB.Create(&QuotaData{UserID: 1, OrgId: 7, CreatedAt: 200, Quota: 900, OrgPaidQuota: 900, Count: 1}).Error)

	exclusive, err := GetWorkbenchWalletUsedCum(200, false)
	require.NoError(t, err)
	assert.Equal(t, int64(300), exclusive[1])

	inclusive, err := GetWorkbenchWalletUsedCum(200, true)
	require.NoError(t, err)
	assert.Equal(t, int64(700), inclusive[1])

	unbounded, err := GetWorkbenchWalletUsedCum(0, true)
	require.NoError(t, err)
	assert.Equal(t, int64(700), unbounded[1])

	empty, err := GetWorkbenchWalletUsedCum(0, false)
	require.NoError(t, err)
	assert.Empty(t, empty)
}

// TestWorkbenchDailyConsumptionUTCBuckets 日桶必须按 UTC 午夜切分，
// 跨本地时区不漂移；个人钱包剔除企业池实付，企业池单列。
func TestWorkbenchDailyConsumptionUTCBuckets(t *testing.T) {
	truncateTables(t)
	day1 := int64(86400 * 100)
	day2 := int64(86400 * 101)
	require.NoError(t, DB.Create(&QuotaData{UserID: 1, CreatedAt: day1 + 23*3600, Quota: 100, CouponQuota: 40, Count: 1, UpstreamPaidQuota: 10}).Error)
	require.NoError(t, DB.Create(&QuotaData{UserID: 1, CreatedAt: day2 + 3600, Quota: 200, Count: 1, UpstreamPaidQuota: 20}).Error)
	require.NoError(t, DB.Create(&QuotaData{UserID: 1, OrgId: 7, CreatedAt: day2 + 3600, Quota: 500, OrgPaidQuota: 500, Count: 1, UpstreamPaidQuota: 5}).Error)

	rows, err := GetWorkbenchDailyConsumption(WorkbenchFilter{})
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, day1, rows[0].Day)
	assert.Equal(t, int64(60), rows[0].WalletQuota)
	assert.Equal(t, int64(40), rows[0].CouponQuota)
	assert.Equal(t, int64(10), rows[0].UpstreamPaidQuota)
	assert.Equal(t, day2, rows[1].Day)
	assert.Equal(t, int64(200), rows[1].WalletQuota)
	assert.Equal(t, int64(500), rows[1].OrgPaidQuota)
	assert.Equal(t, int64(25), rows[1].UpstreamPaidQuota)
}

func seedWorkbenchAdjust(t *testing.T, createdAt int64, action string, quota int, mark string, targetUser int) {
	t.Helper()
	params := map[string]interface{}{"target_user_id": targetUser, "quota_value": quota}
	if mark != "" {
		params["mark"] = mark
	}
	otherMap := map[string]interface{}{
		"op": map[string]interface{}{"action": action, "params": params},
	}
	MarkLogMoneyMicro(otherMap)
	other, err := common.Marshal(otherMap)
	require.NoError(t, err)
	require.NoError(t, LOG_DB.Create(&Log{
		UserId: 0, Username: "root", Type: LogTypeManage, CreatedAt: createdAt, Other: string(other),
	}).Error)
}

// TestWorkbenchRechargeSplit 锁定充值三分：现金=线上+线下标记+兑换码−线下退款，
// 测试=未标记调额净额；兑换码按 redeemed_time 落范围。
func TestWorkbenchRechargeSplit(t *testing.T) {
	truncateTables(t)
	workbenchExtraTables(t)
	start, end := int64(1000), int64(2000)

	require.NoError(t, DB.Create(&TopUp{UserId: 1, Amount: 500, Status: common.TopUpStatusSuccess,
		PaymentProvider: PaymentProviderCreem, CreateTime: 1500, CompleteTime: 1500}).Error)
	seedWorkbenchAdjust(t, 1500, "user.quota_add", 300, "", 1)
	seedWorkbenchAdjust(t, 1600, "user.quota_add", 200, QuotaAdjustMarkOfflineRecharge, 1)
	seedWorkbenchAdjust(t, 1700, "user.quota_subtract", 100, QuotaAdjustMarkOfflineRefund, 1)
	require.NoError(t, DB.Create(&Redemption{UserId: 1, Key: "k1", Status: common.RedemptionCodeStatusUsed,
		Quota: 150, CreatedTime: 1400, RedeemedTime: 1800}).Error)
	// 范围外：未使用兑换码、过期订单、范围外调额都不计入。
	require.NoError(t, DB.Create(&Redemption{UserId: 1, Key: "k2", Status: common.RedemptionCodeStatusUsed,
		Quota: 999, CreatedTime: 1400, RedeemedTime: 2500}).Error)
	require.NoError(t, DB.Create(&Redemption{UserId: 1, Key: "k3", Status: common.RedemptionCodeStatusEnabled,
		Quota: 888, CreatedTime: 1400}).Error)
	seedWorkbenchAdjust(t, 2500, "user.quota_add", 777, "", 1)

	split, err := GetWorkbenchRechargeSplit(start, end)
	require.NoError(t, err)
	assert.Equal(t, WorkbenchRechargeSplit{
		OnlineQuota: 500, OfflineQuota: 200, RedemptionQuota: 150, RefundQuota: 100, TestQuota: 300,
	}, split)
	assert.Equal(t, int64(750), split.CashQuota())

	// 事后覆盖标记：未标记调额被改判线下充值后不再算测试额度。
	var adjustLog Log
	require.NoError(t, LOG_DB.Where("type = ?", LogTypeManage).Order("id ASC").First(&adjustLog).Error)
	require.NoError(t, DB.Create(&QuotaAdjustMark{LogId: adjustLog.Id, Mark: QuotaAdjustMarkOfflineRecharge}).Error)
	split, err = GetWorkbenchRechargeSplit(start, end)
	require.NoError(t, err)
	assert.Equal(t, int64(0), split.TestQuota)
	assert.Equal(t, int64(500), split.OfflineQuota)
	assert.Equal(t, int64(1050), split.CashQuota())
}

// TestWorkbenchTestGrantedCum 锁定测试授予累计边界：grantStart 只含 start 之前，
// grantEnd 含范围内；线下标记行不算测试额度。
func TestWorkbenchTestGrantedCum(t *testing.T) {
	truncateTables(t)
	workbenchExtraTables(t)
	seedWorkbenchAdjust(t, 500, "user.quota_add", 400, "", 1)
	seedWorkbenchAdjust(t, 1500, "user.quota_add", 300, "", 1)
	seedWorkbenchAdjust(t, 1600, "user.quota_add", 200, QuotaAdjustMarkOfflineRecharge, 1)
	seedWorkbenchAdjust(t, 2500, "user.quota_add", 900, "", 1)

	grantStart, grantEnd, err := GetWorkbenchTestGrantedCum(1000, 2000)
	require.NoError(t, err)
	assert.Equal(t, int64(400), grantStart[1])
	assert.Equal(t, int64(700), grantEnd[1])
}

// TestBackfillQuotaDataUpstreamPaid 保护历史上游成本回填：只复制已有快照、
// 退款负快照落任务提交小时桶、缓存命中/结算行排除、匹配行只改上游列不动资金列，
// 且中断重跑 overwrite 收敛（不累加）。
func TestBackfillQuotaDataUpstreamPaid(t *testing.T) {
	truncateTables(t)
	workbenchExtraTables(t)
	base := common.GetTimestamp() - 7200
	hour := base - (base % 3600)
	nextHour := hour + 3600

	require.NoError(t, DB.Create(&Task{TaskID: "t1", SubmitTime: hour + 10}).Error)
	require.NoError(t, LOG_DB.Create(&Log{UserId: 1, Username: "u1", ModelName: "m1", Type: LogTypeConsume,
		CreatedAt: hour + 100, Group: "default", Other: `{"money_unit":"micro","admin_info":{"upstream_paid_quota":80}}`}).Error)
	require.NoError(t, LOG_DB.Create(&Log{UserId: 1, Username: "u1", ModelName: "m1", Type: LogTypeRefund,
		CreatedAt: nextHour + 50, Group: "default", Other: `{"money_unit":"micro","admin_info":{"upstream_paid_quota":-30},"task_id":"t1"}`}).Error)
	// 无快照的行绝不为未配置折扣的模型造成本。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 1, Username: "u1", ModelName: "m2", Type: LogTypeConsume,
		CreatedAt: hour + 100, Group: "default", Other: `{"model_ratio":2}`}).Error)
	// 缓存命中与任务结算行排除，避免双计。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 1, Username: "u1", ModelName: "m1", Type: LogTypeConsume,
		CreatedAt: hour + 100, Group: "default", CacheHit: true, Other: `{"money_unit":"micro","admin_info":{"upstream_paid_quota":999}}`}).Error)
	require.NoError(t, LOG_DB.Create(&Log{UserId: 1, Username: "u1", ModelName: "m1", Type: LogTypeConsume,
		CreatedAt: hour + 100, Group: "default", TaskSettle: true, Other: `{"money_unit":"micro","admin_info":{"upstream_paid_quota":888}}`}).Error)
	// 另一个小时桶没有既有聚合行 → 新建纯上游行。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 2, Username: "u2", ModelName: "m1", Type: LogTypeConsume,
		CreatedAt: nextHour + 100, Group: "default", Other: `{"money_unit":"micro","admin_info":{"upstream_paid_quota":20}}`}).Error)
	// 既有资金行：回填只改上游列。
	require.NoError(t, DB.Create(&QuotaData{UserID: 1, OrgId: 0, Username: "u1", ModelName: "m1",
		CreatedAt: hour, UseGroup: "default", Quota: 1000, Count: 1, TokenUsed: 50}).Error)

	require.NoError(t, backfillQuotaDataPaidColumns())

	var money QuotaData
	require.NoError(t, DB.Where("user_id = ? and model_name = ? and created_at = ?", 1, "m1", hour).First(&money).Error)
	assert.Equal(t, int64(50), money.UpstreamPaidQuota)
	assert.Equal(t, int64(1000), money.Quota)
	assert.Equal(t, 1, money.Count)
	assert.Equal(t, 50, money.TokenUsed)

	var pure QuotaData
	require.NoError(t, DB.Where("user_id = ? and created_at = ?", 2, nextHour).First(&pure).Error)
	assert.Equal(t, int64(20), pure.UpstreamPaidQuota)
	assert.Equal(t, int64(0), pure.Quota)
	assert.Equal(t, 0, pure.Count)

	var noCost int64
	require.NoError(t, DB.Model(&QuotaData{}).Where("model_name = ?", "m2").Count(&noCost).Error)
	assert.Equal(t, int64(0), noCost)

	// 模拟中断重跑：清掉 done 标记后再跑一遍，overwrite 收敛而非累加。
	require.NoError(t, DB.Where(commonKeyCol+" = ?", quotaDataBackfillOption).Delete(&Option{}).Error)
	require.NoError(t, backfillQuotaDataPaidColumns())
	require.NoError(t, DB.Where("user_id = ? and model_name = ? and created_at = ?", 1, "m1", hour).First(&money).Error)
	assert.Equal(t, int64(50), money.UpstreamPaidQuota)
	assert.Equal(t, int64(1000), money.Quota)
	var rows int64
	require.NoError(t, DB.Model(&QuotaData{}).Count(&rows).Error)
	assert.Equal(t, int64(2), rows)
}

// TestBackfillQuotaDataOrgPaid 保护企业池历史回填：没有上游快照的 org 行也要回填池实付、
// 任务退款回查 tasks 落提交小时桶与企业归属、成员回落个人钱包的行不被造出池实付、
// 既有资金行只改快照列，且中断重跑 overwrite 收敛。
func TestBackfillQuotaDataOrgPaid(t *testing.T) {
	truncateTables(t)
	workbenchExtraTables(t)
	base := common.GetTimestamp() - 7200
	hour := base - (base % 3600)
	nextHour := hour + 3600

	require.NoError(t, DB.Create(&Task{TaskID: "t-org", SubmitTime: hour + 10,
		PrivateData: TaskPrivateData{OrgId: 7, BillingSource: "organization"}}).Error)
	// 中继企业池消费：other.org_id 直取，无上游快照也要回填。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 1, Username: "u1", ModelName: "m1", Type: LogTypeConsume,
		CreatedAt: hour + 100, Group: "default", TokenId: 3, ChannelId: 5, Quota: 400,
		Other: `{"org_id":7,"billing_source":"organization"}`}).Error)
	// 任务退款：日志 other 不带 org_id，企业归属与小时桶都回查 tasks。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 1, Username: "u1", ModelName: "m1", Type: LogTypeRefund,
		CreatedAt: nextHour + 50, Group: "default", TokenId: 3, ChannelId: 5, Quota: 150,
		Other: `{"billing_source":"organization","task_id":"t-org"}`}).Error)
	// 另一个企业：既有资金行缺失 → 新建纯快照行。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 2, Username: "u2", ModelName: "m1", Type: LogTypeConsume,
		CreatedAt: nextHour + 100, Group: "default", Quota: 500,
		Other: `{"money_unit":"micro","org_id":9,"billing_source":"organization","admin_info":{"upstream_paid_quota":20}}`}).Error)
	// 企业成员回落个人钱包：既不匹配扫描条件，也不得被造出池实付。
	require.NoError(t, LOG_DB.Create(&Log{UserId: 1, Username: "u1", ModelName: "m1", Type: LogTypeConsume,
		CreatedAt: hour + 200, Group: "default", TokenId: 4, ChannelId: 5, Quota: 150,
		Other: `{"org_id":7,"billing_source":"wallet"}`}).Error)

	require.NoError(t, DB.Create(&QuotaData{UserID: 1, OrgId: 7, Username: "u1", ModelName: "m1",
		CreatedAt: hour, UseGroup: "default", TokenID: 3, ChannelID: 5, Quota: 550, Count: 2, TokenUsed: 90}).Error)
	require.NoError(t, DB.Create(&QuotaData{UserID: 1, OrgId: 7, Username: "u1", ModelName: "m1",
		CreatedAt: hour, UseGroup: "default", TokenID: 4, ChannelID: 5, Quota: 150, Count: 1}).Error)

	require.NoError(t, backfillQuotaDataPaidColumns())

	var pool QuotaData
	require.NoError(t, DB.Where("user_id = ? and token_id = ? and created_at = ?", 1, 3, hour).First(&pool).Error)
	assert.Equal(t, int64(250), pool.OrgPaidQuota, "池消费 400 − 任务退款 150")
	assert.Equal(t, int64(0), pool.UpstreamPaidQuota)
	assert.Equal(t, int64(550), pool.Quota)
	assert.Equal(t, 2, pool.Count)
	assert.Equal(t, 90, pool.TokenUsed)

	var fallback QuotaData
	require.NoError(t, DB.Where("user_id = ? and token_id = ? and created_at = ?", 1, 4, hour).First(&fallback).Error)
	assert.Equal(t, int64(0), fallback.OrgPaidQuota)
	assert.Equal(t, int64(150), fallback.Quota)

	var pure QuotaData
	require.NoError(t, DB.Where("user_id = ? and org_id = ?", 2, 9).First(&pure).Error)
	assert.Equal(t, nextHour, pure.CreatedAt)
	assert.Equal(t, int64(500), pure.OrgPaidQuota)
	assert.Equal(t, int64(20), pure.UpstreamPaidQuota)
	assert.Equal(t, int64(0), pure.Quota)
	assert.Equal(t, 0, pure.Count)

	// 中断重跑：清掉 done 标记后再跑一遍，overwrite 收敛而非累加。
	require.NoError(t, DB.Where(commonKeyCol+" = ?", quotaDataBackfillOption).Delete(&Option{}).Error)
	require.NoError(t, backfillQuotaDataPaidColumns())
	require.NoError(t, DB.Where("user_id = ? and token_id = ? and created_at = ?", 1, 3, hour).First(&pool).Error)
	assert.Equal(t, int64(250), pool.OrgPaidQuota)
	assert.Equal(t, int64(550), pool.Quota)
	var total int64
	require.NoError(t, DB.Model(&QuotaData{}).Count(&total).Error)
	assert.Equal(t, int64(3), total)
}

// TestCorrectUserUsedQuotaOrgPaid 保护历史 users.used_quota 一次性修正：按全时段
// org_paid_quota 合计扣回、clamp 到 0、无企业池的用户不动，done 标记后重跑不再扣。
func TestCorrectUserUsedQuotaOrgPaid(t *testing.T) {
	truncateTables(t)
	workbenchExtraTables(t)
	require.NoError(t, DB.Create(&User{Id: 1, Username: "u1", AffCode: "aff-org-1", UsedQuota: 1000}).Error)
	require.NoError(t, DB.Create(&User{Id: 2, Username: "u2", AffCode: "aff-org-2", UsedQuota: 100}).Error)
	require.NoError(t, DB.Create(&User{Id: 3, Username: "u3", AffCode: "aff-org-3", UsedQuota: 300}).Error)
	require.NoError(t, DB.Create(&QuotaData{UserID: 1, OrgId: 7, CreatedAt: 3600, Quota: 400, OrgPaidQuota: 400, Count: 1}).Error)
	require.NoError(t, DB.Create(&QuotaData{UserID: 1, OrgId: 0, CreatedAt: 7200, Quota: 600, Count: 1}).Error)
	// 池实付超过历史 used_quota（数据缺失/退款）→ clamp 0，绝不为负。
	require.NoError(t, DB.Create(&QuotaData{UserID: 2, OrgId: 7, CreatedAt: 3600, Quota: 500, OrgPaidQuota: 500, Count: 1}).Error)
	require.NoError(t, DB.Create(&QuotaData{UserID: 3, OrgId: 0, CreatedAt: 3600, Quota: 300, Count: 1}).Error)

	require.NoError(t, correctUserUsedQuotaOrgPaid())
	used := make(map[int]int64)
	var users []User
	require.NoError(t, DB.Find(&users).Error)
	for _, u := range users {
		used[u.Id] = u.UsedQuota
	}
	assert.Equal(t, map[int]int64{1: 600, 2: 0, 3: 300}, used)

	require.NoError(t, correctUserUsedQuotaOrgPaid())
	users = nil
	require.NoError(t, DB.Find(&users).Error)
	for _, u := range users {
		assert.Equal(t, used[u.Id], u.UsedQuota, "done 标记后重跑不得重复扣减")
	}
}
