package model

import (
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNormalizeLogMoneyLegacyRow 锁定历史行读时兼容：无 marker 的 other 金额键
// 按整数 quota 写入，读出必须 ×MicroPerQuota 并补 marker；美元单价与倍率等
// 非金额键绝不换算；展示态字符串金额（调额审计参数）同样不换算。
func TestNormalizeLogMoneyLegacyRow(t *testing.T) {
	legacy := map[string]interface{}{
		"original_quota":            float64(12500),
		"model_price":               0.002,
		"subscription_pre_consumed": float64(300),
		"subscription_post_delta":   float64(-20),
		"subscription_consumed":     float64(280),
		"subscription_used":         float64(280),
		"subscription_remain":       float64(720),
		"subscription_total":        float64(1000),
		"admin_info": map[string]interface{}{
			"upstream_paid_quota":      float64(4464),
			"upstream_official_quota":  float64(8927),
			"channel_receivable_quota": float64(4464),
			"channel_credit_deducted":  float64(1000),
			"subscription_base_quota":  float64(2000),
			"model_ratio":              2.5,
			"quota_saturation": map[string]interface{}{
				"clamped":  float64(8927),
				"original": float64(8927),
				"op":       "QuotaFromDecimal",
			},
		},
		"op": map[string]interface{}{
			"params": map[string]interface{}{
				"quota_value": float64(100),
				"from_value":  float64(50),
				"to_value":    float64(150),
				"delta":       float64(100),
				"quota":       "100 点额度",
			},
		},
	}

	NormalizeLogMoney(legacy)

	assert.Equal(t, LogMoneyUnitMicro, legacy[LogMoneyUnitKey])
	assert.EqualValues(t, 12500*common.MicroPerQuota, legacy["original_quota"])
	assert.Equal(t, 0.002, legacy["model_price"], "美元单价不是金额键，不得换算")
	assert.EqualValues(t, 300*common.MicroPerQuota, legacy["subscription_pre_consumed"])
	assert.EqualValues(t, -20*common.MicroPerQuota, legacy["subscription_post_delta"])
	assert.EqualValues(t, 280*common.MicroPerQuota, legacy["subscription_consumed"])
	assert.EqualValues(t, 280*common.MicroPerQuota, legacy["subscription_used"])
	assert.EqualValues(t, 720*common.MicroPerQuota, legacy["subscription_remain"])
	assert.EqualValues(t, 1000*common.MicroPerQuota, legacy["subscription_total"])

	adminInfo := legacy["admin_info"].(map[string]interface{})
	assert.EqualValues(t, 4464*common.MicroPerQuota, adminInfo["upstream_paid_quota"])
	assert.EqualValues(t, 8927*common.MicroPerQuota, adminInfo["upstream_official_quota"])
	assert.EqualValues(t, 4464*common.MicroPerQuota, adminInfo["channel_receivable_quota"])
	assert.EqualValues(t, 1000*common.MicroPerQuota, adminInfo["channel_credit_deducted"])
	assert.EqualValues(t, 2000*common.MicroPerQuota, adminInfo["subscription_base_quota"])
	assert.Equal(t, 2.5, adminInfo["model_ratio"], "倍率不是金额键，不得换算")

	saturation := adminInfo["quota_saturation"].(map[string]interface{})
	assert.EqualValues(t, 8927*common.MicroPerQuota, saturation["clamped"])
	assert.EqualValues(t, 8927*common.MicroPerQuota, saturation["original"])
	assert.Equal(t, "QuotaFromDecimal", saturation["op"])

	params := legacy["op"].(map[string]interface{})["params"].(map[string]interface{})
	assert.EqualValues(t, 100*common.MicroPerQuota, params["quota_value"])
	assert.EqualValues(t, 50*common.MicroPerQuota, params["from_value"])
	assert.EqualValues(t, 150*common.MicroPerQuota, params["to_value"])
	assert.EqualValues(t, 100*common.MicroPerQuota, params["delta"])
	assert.Equal(t, "100 点额度", params["quota"], "展示态字符串金额不参与换算")

	// 幂等：已带 marker 的视图再归一化不得二次放大。
	NormalizeLogMoney(legacy)
	assert.EqualValues(t, 12500*common.MicroPerQuota, legacy["original_quota"])
}

// TestNormalizeLogMoneyAuditParams 锁定审计参数的历史行兼容：企业调额/转账、
// 成员子额度、优惠券与额度告警的金额键都要换算；成员用量告警的 threshold 是
// 百分比、批量操作的 total/count 是条数，绝不能放大。
func TestNormalizeLogMoneyAuditParams(t *testing.T) {
	cases := []struct {
		name      string
		action    string
		params    map[string]interface{}
		scaled    map[string]int64
		untouched map[string]interface{}
	}{
		{
			name:   "org.quota_adjust",
			action: "org.quota_adjust",
			params: map[string]interface{}{
				"delta":  float64(500),
				"before": float64(1000),
				"after":  float64(1500),
			},
			scaled: map[string]int64{"delta": 500, "before": 1000, "after": 1500},
		},
		{
			name:   "org.wallet_transfer",
			action: "org.wallet_transfer",
			params: map[string]interface{}{"quota": float64(200), "after": float64(1200)},
			scaled: map[string]int64{"quota": 200, "after": 1200},
		},
		{
			name:   "org.member.update",
			action: "org.member.update",
			params: map[string]interface{}{"quota_limit": float64(800)},
			scaled: map[string]int64{"quota_limit": 800},
		},
		{
			name:   "org.alert_config",
			action: "org.alert_config",
			params: map[string]interface{}{"threshold": float64(100), "daily": float64(900)},
			scaled: map[string]int64{"threshold": 100, "daily": 900},
		},
		{
			name:   "alert.org_daily_usage",
			action: "alert.org_daily_usage",
			params: map[string]interface{}{"threshold": float64(900), "used": float64(950)},
			scaled: map[string]int64{"threshold": 900, "used": 950},
		},
		{
			name:      "alert.member_quota threshold is a percent",
			action:    "alert.member_quota",
			params:    map[string]interface{}{"threshold": float64(80)},
			untouched: map[string]interface{}{"threshold": float64(80)},
		},
		{
			name:      "coupon.create",
			action:    "coupon.create",
			params:    map[string]interface{}{"amount": float64(300), "count": float64(5)},
			scaled:    map[string]int64{"amount": 300},
			untouched: map[string]interface{}{"count": float64(5)},
		},
		{
			name:   "coupon.revoke",
			action: "coupon.revoke",
			params: map[string]interface{}{"amount_total": float64(300), "amount_used": float64(120)},
			scaled: map[string]int64{"amount_total": 300, "amount_used": 120},
		},
		{
			name:      "channel.delete_batch total is a count",
			action:    "channel.delete_batch",
			params:    map[string]interface{}{"total": float64(7)},
			untouched: map[string]interface{}{"total": float64(7)},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			other := map[string]interface{}{
				"op": map[string]interface{}{"action": tc.action, "params": tc.params},
			}
			NormalizeLogMoney(other)
			for key, legacy := range tc.scaled {
				assert.EqualValues(t, legacy*common.MicroPerQuota, tc.params[key], key)
			}
			for key, want := range tc.untouched {
				assert.Equal(t, want, tc.params[key], key)
			}
		})
	}
}

// TestNormalizeLogMoneyStr 锁定字符串入口（读路径/序列化边界）：空串与非法 JSON
// 原样返回；已带 marker 的行原样返回；历史行换算后带 marker，且再次归一化不变。
func TestNormalizeLogMoneyStr(t *testing.T) {
	assert.Equal(t, "", NormalizeLogMoneyStr(""))
	assert.Equal(t, "not json", NormalizeLogMoneyStr("not json"))

	marked := `{"money_unit":"micro","original_quota":12500000000}`
	assert.Equal(t, marked, NormalizeLogMoneyStr(marked))

	normalized := NormalizeLogMoneyStr(`{"original_quota":12500,"model_price":0.002}`)
	other := map[string]interface{}{}
	require.NoError(t, common.UnmarshalJsonStr(normalized, &other))
	assert.Equal(t, LogMoneyUnitMicro, other[LogMoneyUnitKey])
	assert.EqualValues(t, 12500*common.MicroPerQuota, other["original_quota"])
	assert.Equal(t, 0.002, other["model_price"])
	assert.Equal(t, normalized, NormalizeLogMoneyStr(normalized))
}

// TestRecordLogWithAdminInfoMicroRoundTrip 锁定管理调额记录的金额口径往返：
// 调用方（controller/user_quota.go）以 micro int64 写 other.op.params，落库行必须
// 带 money_unit marker；否则读路径 NormalizeLogMoney 把它当作迁移前的整数 quota
// 再乘一次 MicroPerQuota，用户/管理视图展示的金额放大百万倍。marker 只声明单位，
// 不改动任何参数值与键。
func TestRecordLogWithAdminInfoMicroRoundTrip(t *testing.T) {
	user := User{Username: "micro-round-trip", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Quota: 1_000}
	require.NoError(t, DB.Create(&user).Error)
	t.Cleanup(func() {
		DB.Exec("DELETE FROM logs WHERE user_id = ?", user.Id)
		DB.Exec("DELETE FROM users WHERE id = ?", user.Id)
	})

	const (
		fromValue int64 = 1_000
		toValue   int64 = 500*common.MicroPerQuota + 1_000
		delta           = toValue - fromValue
	)
	operation := &AuditOperation{Action: "user.quota_add", Params: AuditFields{
		"target_user_id": user.Id,
		"mode":           "add",
		"from_value":     fromValue,
		"to_value":       toValue,
		"quota_value":    delta,
		// 展示态字符串与条数键不参与换算，一并验证 marker 不改变其余键。
		"quota": "500 点额度",
	}}
	RecordLogWithAdminInfo(user.Id, LogTypeTopup, "Increased user quota",
		&AuditAdminInfo{AdminID: 9, AdminUsername: "root", AdminRole: common.RoleAdminUser, AuthMethod: "session"}, operation)

	// 期望等于写入值：读回只补 marker，绝不二次放大。
	wantParams := fmt.Sprintf(`{"target_user_id":%d,"mode":"add","from_value":%d,"to_value":%d,"quota_value":%d,"quota":"500 点额度"}`, user.Id, fromValue, toValue, delta)

	var stored Log
	require.NoError(t, LOG_DB.Where("user_id = ? AND type = ?", user.Id, LogTypeTopup).First(&stored).Error)
	var storedOther AuditOther
	require.NoError(t, common.UnmarshalJsonStr(stored.Other, &storedOther))
	assert.Equal(t, LogMoneyUnitMicro, storedOther.MoneyUnit, "micro 金额行落库必须带 money_unit marker")

	for _, view := range []struct {
		name string
		load func() ([]*Log, error)
	}{
		{"user", func() ([]*Log, error) {
			logs, _, err := GetUserLogs(user.Id, LogFilter{LogType: LogTypeTopup}, 0, 10)
			return logs, err
		}},
		{"admin", func() ([]*Log, error) {
			logs, _, err := GetAllLogs(LogFilter{LogType: LogTypeTopup, Username: user.Username}, 0, 10)
			if err != nil {
				return nil, err
			}
			FormatAdminLogs(logs)
			return logs, nil
		}},
	} {
		t.Run(view.name, func(t *testing.T) {
			logs, err := view.load()
			require.NoError(t, err)
			require.Len(t, logs, 1)
			var other AuditOther
			require.NoError(t, common.UnmarshalJsonStr(logs[0].Other, &other))
			assert.Equal(t, LogMoneyUnitMicro, other.MoneyUnit)
			require.NotNil(t, other.Op)
			assert.Equal(t, operation.Action, other.Op.Action)
			params, err := common.Marshal(other.Op.Params)
			require.NoError(t, err)
			assert.JSONEq(t, wantParams, string(params), "micro 金额读回不得再乘 MicroPerQuota")
		})
	}
}
