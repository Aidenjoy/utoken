package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 渠道测试行不扣任何用户/企业资金：两个子列必须恒 0，不能把名义金额记到任一池子上。
func TestCreateLogChannelTestZeroesBothColumns(t *testing.T) {
	setupWalletSummary(t)

	require.NoError(t, createLog(&Log{
		UserId: 7, Type: LogTypeConsume, Quota: 300, TestQuota: 120, FundingSource: FundingSourceMixed,
	}))
	require.NoError(t, createLog(&Log{
		UserId: 7, Type: LogTypeConsume, Quota: 200, TestQuota: 200, FundingSource: FundingSourceChannelTest,
	}))

	var rows []Log
	require.NoError(t, LOG_DB.Where("user_id = ?", 7).Order("id").Find(&rows).Error)
	require.Len(t, rows, 2)
	assert.Equal(t, 120, rows[0].TestQuota)
	assert.Equal(t, 180, rows[0].BalanceQuota, "钱包行：充值金额 = 金额 − 测试金额")
	assert.Equal(t, 0, rows[1].TestQuota)
	assert.Equal(t, 0, rows[1].BalanceQuota, "渠道测试行：两个子列恒 0")
}

// 逐用户重放只清洗个人钱包：企业池行既不推进钱包测试池也不改写（企业池拆分取决于
// 企业资金各自来源，需按企业整体重放），渠道测试行两个子列恒 0。
func TestApplyFundingLogEventLeavesNonWalletRowsUntouched(t *testing.T) {
	scope := FundingBackfillScope{SourceMaxLogId: 100}

	pool := 500
	updates := make([]fundingLogUpdate, 0)
	result := FundingBackfillUserResult{}
	applyFundingLogEvent(&fundingLogEvent{
		id: 1, logType: LogTypeConsume, quota: 300, inScope: true, notWallet: true,
	}, &pool, map[string]int{}, &updates, &result, scope)
	assert.Equal(t, 500, pool, "企业池行不动钱包测试池")
	assert.Empty(t, updates, "企业池行不改写")
	assert.Equal(t, 1, result.LogNotWallet)

	applyFundingLogEvent(&fundingLogEvent{
		id: 2, logType: LogTypeConsume, quota: 300, inScope: true, fixedSource: FundingSourceChannelTest,
	}, &pool, map[string]int{}, &updates, &result, scope)
	assert.Equal(t, 500, pool)
	require.Len(t, updates, 1)
	assert.Equal(t, FundingSourceChannelTest, updates[0].source)
	assert.Equal(t, 0, updates[0].test)
	assert.Equal(t, 0, updates[0].balance)

	pool = 500
	updates = updates[:0]
	applyFundingLogEvent(&fundingLogEvent{
		id: 3, logType: LogTypeConsume, quota: 300, inScope: true,
	}, &pool, map[string]int{}, &updates, &result, scope)
	assert.Equal(t, 200, pool, "钱包行先扣测试池")
	require.Len(t, updates, 1)
	assert.Equal(t, FundingSourceTestQuota, updates[0].source)
	assert.Equal(t, 300, updates[0].test)
	assert.Equal(t, 0, updates[0].balance)
}

// 任务行以 tasks.private_data 为权威（other 常常不带 billing_source），查不到任务时
// 无法判定归属，一律不碰钱包。
func TestApplyFundingTaskSourceTakesTaskAsAuthoritative(t *testing.T) {
	event := &fundingLogEvent{id: 1, taskId: "t1"}
	applyFundingTaskSource(event, map[string]fundingTaskMeta{
		"t1": {BillingSource: FundingSourceOrganization, OrgId: 10},
	})
	assert.True(t, event.notWallet, "任务标企业池 → 不碰钱包")

	event = &fundingLogEvent{id: 2, taskId: "t2", fixedSource: FundingSourceOrganization}
	applyFundingTaskSource(event, map[string]fundingTaskMeta{
		"t2": {BillingSource: "wallet"},
	})
	assert.False(t, event.notWallet, "任务标钱包 → 按钱包重放")
	assert.Empty(t, event.fixedSource)

	event = &fundingLogEvent{id: 3, taskId: "t3", fixedSource: FundingSourceOrganization}
	applyFundingTaskSource(event, map[string]fundingTaskMeta{})
	assert.True(t, event.notWallet, "查不到任务 → 不碰钱包")
	assert.Empty(t, event.fixedSource)
}
