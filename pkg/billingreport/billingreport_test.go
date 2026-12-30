package billingreport

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withCNYDisplay 固定展示口径（CNY、汇率 1、QuotaPerUnit 500000），
// 使金额列可断言精确字符串：quota 10000 → ¥0.02000000，金额 12.34 → ¥12.34。
func withCNYDisplay(t *testing.T) {
	t.Helper()
	gs := operation_setting.GetGeneralSetting()
	oldType, oldRate, oldUnit := gs.QuotaDisplayType, operation_setting.USDExchangeRate, common.QuotaPerUnit
	gs.QuotaDisplayType = operation_setting.QuotaDisplayTypeCNY
	operation_setting.USDExchangeRate = 1
	common.QuotaPerUnit = 500000
	t.Cleanup(func() {
		gs.QuotaDisplayType = oldType
		operation_setting.USDExchangeRate = oldRate
		common.QuotaPerUnit = oldUnit
	})
}

func parseCSV(t *testing.T, data []byte) [][]string {
	t.Helper()
	require.True(t, bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}), "CSV 必须以 UTF-8 BOM 开头")
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\uFEFF")))
	rows, err := reader.ReadAll()
	require.NoError(t, err)
	return rows
}

func TestTimestampRendersInLocation(t *testing.T) {
	assert.Equal(t, "", Timestamp(0, time.UTC), "0 时间戳渲染为空串")

	shanghai := time.FixedZone("CST", 8*3600)
	ts := time.Date(2025, 2, 1, 0, 30, 0, 0, time.UTC).Unix()
	assert.Equal(t, "2025-02-01 08:30:00", Timestamp(ts, shanghai))
	assert.Equal(t, "2025-02-01 00:30:00", Timestamp(ts, time.UTC))
}

func TestRechargeSourceText(t *testing.T) {
	assert.Equal(t, "在线充值", RechargeSourceText(model.BillingSourceOnlineTopup))
	assert.Equal(t, "用户调额", RechargeSourceText(model.BillingSourceUserAdjust))
	assert.Equal(t, "企业调额", RechargeSourceText(model.BillingSourceOrgAdjust))
	assert.Equal(t, "钱包转入企业", RechargeSourceText(model.BillingSourceWalletTransferIn))
	assert.Equal(t, "钱包转出", RechargeSourceText(model.BillingSourceWalletTransferOut))
	assert.Equal(t, "unknown-source", RechargeSourceText("unknown-source"))
}

func TestRechargeOriginText(t *testing.T) {
	tests := []struct {
		name   string
		record *model.BillingRechargeRecord
		want   string
	}{
		{"online top-up", &model.BillingRechargeRecord{Source: model.BillingSourceOnlineTopup}, "线上"},
		{"unmarked user adjust is test quota", &model.BillingRechargeRecord{Source: model.BillingSourceUserAdjust}, "测试额度"},
		{"unmarked org adjust is test quota", &model.BillingRechargeRecord{Source: model.BillingSourceOrgAdjust}, "测试额度"},
		{"marked offline recharge", &model.BillingRechargeRecord{Source: model.BillingSourceUserAdjust, Mark: model.QuotaAdjustMarkOfflineRecharge}, "线下充值"},
		{"marked offline refund", &model.BillingRechargeRecord{Source: model.BillingSourceOrgAdjust, Mark: model.QuotaAdjustMarkOfflineRefund}, "线下退款"},
		{"transfer in", &model.BillingRechargeRecord{Source: model.BillingSourceWalletTransferIn}, "内部转移"},
		{"transfer out", &model.BillingRechargeRecord{Source: model.BillingSourceWalletTransferOut}, "内部转移"},
		{"unknown source", &model.BillingRechargeRecord{Source: "legacy"}, "未知"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, RechargeOriginText(tt.record))
		})
	}
}

func TestRechargeTargetText(t *testing.T) {
	assert.Equal(t, "alice(ID 7)", RechargeTargetText(&model.BillingRechargeRecord{
		Source: model.BillingSourceOnlineTopup, UserId: 7, Username: "alice",
	}))
	assert.Equal(t, "ID 7", RechargeTargetText(&model.BillingRechargeRecord{
		Source: model.BillingSourceUserAdjust, UserId: 7,
	}))
	assert.Equal(t, "Acme(ID 3)", RechargeTargetText(&model.BillingRechargeRecord{
		Source: model.BillingSourceWalletTransferIn, UserId: 7, Username: "alice", OrgId: 3, OrgName: "Acme",
	}))
	assert.Equal(t, "alice(ID 7) → Acme(ID 3)", RechargeTargetText(&model.BillingRechargeRecord{
		Source: model.BillingSourceWalletTransferOut, UserId: 7, Username: "alice", OrgId: 3, OrgName: "Acme",
	}))
	assert.Equal(t, "ID 7 → ID 3", RechargeTargetText(&model.BillingRechargeRecord{
		Source: model.BillingSourceWalletTransferOut, UserId: 7, OrgId: 3,
	}))
}

func TestBuildRechargeCSV(t *testing.T) {
	withCNYDisplay(t)
	shanghai := time.FixedZone("CST", 8*3600)

	records := []*model.BillingRechargeRecord{
		{
			Source: model.BillingSourceOnlineTopup, CreatedAt: time.Date(2025, 2, 3, 10, 0, 0, 0, shanghai).Unix(),
			UserId: 7, Username: "alice", OrgId: 3, OrgName: "Acme",
			Quota: 10000, Money: 12.34, PaymentMethod: "alipay", TradeNo: "T-1",
		},
		{
			Source: model.BillingSourceUserAdjust, Mark: model.QuotaAdjustMarkOfflineRecharge,
			CreatedAt: time.Date(2025, 2, 4, 10, 0, 0, 0, shanghai).Unix(),
			UserId:    8, Username: "bob", Quota: 20000, Operator: "admin",
		},
	}
	stat := model.BillingRechargeStat{TotalQuota: 30000}

	data, err := BuildRechargeCSV(records, stat, shanghai)
	require.NoError(t, err)
	rows := parseCSV(t, data)

	require.Len(t, rows, 4, "表头 + 2 条明细 + 合计行")
	assert.Equal(t, []string{"时间", "类型", "资金性质", "对象", "金额", "支付金额", "支付方式", "订单号", "操作人"}, rows[0])
	assert.Equal(t, []string{"2025-02-03 10:00:00", "在线充值", "线上", "alice(ID 7)", "¥0.02000000", "¥12.34", "alipay", "T-1", ""}, rows[1])
	assert.Equal(t, []string{"2025-02-04 10:00:00", "用户调额", "线下充值", "bob(ID 8)", "¥0.04000000", "¥0.00", "", "", "admin"}, rows[2])
	assert.Equal(t, []string{"合计", "", "", "", "¥0.06000000", "¥12.34", "", "", ""}, rows[3],
		"合计行金额取 stat.TotalQuota，支付金额累加各记录 money")
}

func TestBuildRechargeCSVHandlesEmptyRecords(t *testing.T) {
	withCNYDisplay(t)
	data, err := BuildRechargeCSV(nil, model.BillingRechargeStat{}, time.UTC)
	require.NoError(t, err)
	rows := parseCSV(t, data)
	require.Len(t, rows, 2, "无流水时仍保留表头与合计行")
	assert.Equal(t, "合计", rows[1][0])
}

func TestBuildConsumptionCSV(t *testing.T) {
	withCNYDisplay(t)
	shanghai := time.FixedZone("CST", 8*3600)
	paid := 25.5

	logs := []*model.Log{
		{
			CreatedAt: time.Date(2025, 2, 5, 9, 0, 0, 0, shanghai).Unix(),
			Type:      model.LogTypeConsume, UserId: 7, Username: "alice", TokenName: "prod",
			ModelName: "gpt-4o", Quota: 10000, PromptTokens: 100, CompletionTokens: 50, RequestId: "req-1",
		},
		{
			CreatedAt: time.Date(2025, 2, 6, 9, 0, 0, 0, shanghai).Unix(),
			Type:      model.LogTypeRefund, UserId: 7, Username: "alice", TokenName: "prod",
			ModelName: "gpt-4o", Quota: 4000, RequestId: "req-2",
		},
		{
			CreatedAt: time.Date(2025, 2, 7, 9, 0, 0, 0, shanghai).Unix(),
			Type:      model.LogTypeSubscriptionPurchase, UserId: 7, Username: "alice",
			ModelName: "Pro", Quota: 1, RequestId: "T-2",
			BillingPurchaseAmount: &paid, BillingPaymentMethod: "stripe",
		},
		{
			CreatedAt: time.Date(2025, 2, 8, 9, 0, 0, 0, shanghai).Unix(),
			Type:      model.LogTypeConsume, UserId: 8, Username: "bob", TokenName: "dev",
			ModelName: "gpt-4o-mini", Quota: 5000, FundingSource: model.FundingSourceCoupon, RequestId: "req-coupon",
		},
		{
			CreatedAt: time.Date(2025, 2, 9, 9, 0, 0, 0, shanghai).Unix(),
			Type:      model.LogTypeConsume, UserId: 9, Username: "carol", TokenName: "personal",
			ModelName: "deepseek-v3", Quota: 5000, FundingSource: model.FundingSourceMixed,
			TestQuota: 3000, BalanceQuota: 2000, RequestId: "req-test",
		},
		{
			CreatedAt: time.Date(2025, 2, 10, 9, 0, 0, 0, shanghai).Unix(),
			Type:      model.LogTypeRefund, UserId: 9, Username: "carol", TokenName: "personal",
			ModelName: "deepseek-v3", Quota: 2000, TestQuota: 1200, BalanceQuota: 800, RequestId: "req-test-refund",
		},
		{
			// 历史未清洗行：funding_source 为空，回退 other.billing_source。
			CreatedAt: time.Date(2025, 2, 11, 9, 0, 0, 0, shanghai).Unix(),
			Type:      model.LogTypeConsume, UserId: 8, Username: "bob", TokenName: "dev",
			ModelName: "gpt-4o-mini", Quota: 7000, Other: `{"billing_source": "coupon"}`, RequestId: "req-legacy-coupon",
		},
	}
	userOrg := map[int]int{7: 3}
	orgNames := map[int]string{3: "Acme"}

	data, err := BuildConsumptionCSV(logs, userOrg, orgNames, shanghai)
	require.NoError(t, err)
	rows := parseCSV(t, data)

	require.Len(t, rows, 8)
	assert.Equal(t, []string{"时间", "用户", "企业", "令牌", "模型", "类型", "金额", "优惠券消耗", "测试额度消耗", "输入tokens", "输出tokens", "请求ID", "支付方式"}, rows[0])
	assert.Equal(t, []string{"2025-02-05 09:00:00", "alice", "Acme", "prod", "gpt-4o", "消耗", "¥0.02000000", "¥0.00000000", "¥0.00000000", "100", "50", "req-1", ""}, rows[1])
	assert.Equal(t, []string{"2025-02-06 09:00:00", "alice", "Acme", "prod", "gpt-4o", "退款", "¥-0.00800000", "¥0.00000000", "¥0.00000000", "0", "0", "req-2", ""}, rows[2],
		"退款行金额按负数渲染，类型标为退款")
	assert.Equal(t, []string{"2025-02-07 09:00:00", "alice", "Acme", "", "Pro", "购买订阅", "¥25.50", "¥0.00000000", "¥0.00000000", "0", "0", "T-2", "stripe"}, rows[3],
		"订阅购买行直接用订单实付金额，不再做额度换算")
	assert.Equal(t, []string{"2025-02-08 09:00:00", "bob", "", "dev", "gpt-4o-mini", "消耗", "¥0.01000000", "¥0.01000000", "¥0.00000000", "0", "0", "req-coupon", ""}, rows[4],
		"券消耗行的优惠券消耗列等于本行金额")
	assert.Equal(t, []string{"2025-02-09 09:00:00", "carol", "", "personal", "deepseek-v3", "消耗", "¥0.01000000", "¥0.00000000", "¥0.00600000", "0", "0", "req-test", ""}, rows[5],
		"测试额度消耗取 logs.test_quota 原始列")
	assert.Equal(t, []string{"2025-02-10 09:00:00", "carol", "", "personal", "deepseek-v3", "退款", "¥-0.00400000", "¥0.00000000", "¥-0.00240000", "0", "0", "req-test-refund", ""}, rows[6],
		"退款行的测试额度按负值冲销，与汇总净额一致")
	assert.Equal(t, []string{"2025-02-11 09:00:00", "bob", "", "dev", "gpt-4o-mini", "消耗", "¥0.01400000", "¥0.01400000", "¥0.00000000", "0", "0", "req-legacy-coupon", ""}, rows[7],
		"历史行 funding_source 为空时回退 other.billing_source 判定券消耗")
}

func TestBuildConsumptionCSVLeavesOrgBlankWithoutMembership(t *testing.T) {
	withCNYDisplay(t)
	data, err := BuildConsumptionCSV([]*model.Log{{
		CreatedAt: 1700000000, Type: model.LogTypeConsume, UserId: 9, Username: "solo", ModelName: "m",
	}}, map[int]int{}, map[int]string{}, time.UTC)
	require.NoError(t, err)
	rows := parseCSV(t, data)
	require.Len(t, rows, 2)
	assert.Equal(t, "", rows[1][2], "未归属企业的用户企业列留空")
}

func TestEncodeCSVQuotesSpecialCharacters(t *testing.T) {
	data, err := EncodeCSV([]string{"a", "b"}, [][]string{{"x,y", `he said "hi"`}})
	require.NoError(t, err)
	rows := parseCSV(t, data)
	require.Len(t, rows, 2)
	assert.Equal(t, []string{"x,y", `he said "hi"`}, rows[1])
}
