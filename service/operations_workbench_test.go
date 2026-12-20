package service

import (
	"testing"

	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWorkbenchUserRowTestSplit 锁定测试/现金拆分直接读 quota_data.test_quota 原始列：
// 不再做任何累计优先推算；钳制保证 TestConsume ∈ [0, WalletConsume] 且两段之和恒等于钱包消耗。
func TestWorkbenchUserRowTestSplit(t *testing.T) {
	cases := []struct {
		name     string
		row      model.WorkbenchConsumptionRow
		wantTest int64
		wantCash int64
	}{
		{
			name:     "mixed test and cash",
			row:      model.WorkbenchConsumptionRow{UserID: 1, WalletQuota: 700, TestQuota: 500},
			wantTest: 500, wantCash: 200,
		},
		{
			name:     "no test quota in range",
			row:      model.WorkbenchConsumptionRow{UserID: 1, WalletQuota: 300},
			wantTest: 0, wantCash: 300,
		},
		{
			name:     "fully paid by test quota",
			row:      model.WorkbenchConsumptionRow{UserID: 1, WalletQuota: 100, TestQuota: 100},
			wantTest: 100, wantCash: 0,
		},
		{
			name:     "test column exceeds wallet clamps to wallet",
			row:      model.WorkbenchConsumptionRow{UserID: 1, WalletQuota: 100, TestQuota: 300},
			wantTest: 100, wantCash: 0,
		},
		{
			name:     "negative test column clamps to zero",
			row:      model.WorkbenchConsumptionRow{UserID: 1, WalletQuota: 200, TestQuota: -50},
			wantTest: 0, wantCash: 200,
		},
		{
			name:     "net refund wallet never yields test consume",
			row:      model.WorkbenchConsumptionRow{UserID: 1, WalletQuota: -100, TestQuota: 50},
			wantTest: 0, wantCash: -100,
		},
		{
			name:     "no wallet usage in range",
			row:      model.WorkbenchConsumptionRow{UserID: 1, TestQuota: 50},
			wantTest: 0, wantCash: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := workbenchUserRow(tc.row)
			assert.Equal(t, tc.wantTest, got.TestConsume)
			assert.Equal(t, tc.wantCash, got.CashConsume)
			assert.GreaterOrEqual(t, got.TestConsume, int64(0))
			assert.Equal(t, tc.row.WalletQuota, got.TestConsume+got.CashConsume)
		})
	}
}

// TestWorkbenchUserRowOrgProfit 锁定单用户收入/利润口径：利润 = 个人现金 + 企业池实付
// − 全部上游成本；测试额度/券/订阅不进利润；总额 = 个人钱包 + 企业池；企业池行
// test_quota 恒为 0，不参与测试拆分。卡片合计必须等于逐用户求和。
func TestWorkbenchUserRowOrgProfit(t *testing.T) {
	cases := []struct {
		name string
		row  model.WorkbenchConsumptionRow
		want dto.OperationsWorkbenchUserRow
	}{
		{
			name: "personal cash only",
			row: model.WorkbenchConsumptionRow{
				UserID: 1, WalletQuota: 700, CouponQuota: 30, SubscriptionQuota: 50,
				UpstreamPaidQuota: 120, RequestCount: 4, TestQuota: 500,
			},
			want: dto.OperationsWorkbenchUserRow{
				UserID: 1, TestConsume: 500, CashConsume: 200, CouponConsume: 30, SubscriptionConsume: 50,
				WalletConsume: 700, TotalConsume: 700, UpstreamCost: 120, Profit: 80, RequestCount: 4,
			},
		},
		{
			name: "pool paid plus wallet fallback",
			row: model.WorkbenchConsumptionRow{
				UserID: 1, WalletQuota: 950, OrgPaidQuota: 400, UpstreamPaidQuota: 120,
				RequestCount: 3, OrgRequestCount: 3, TestQuota: 200,
			},
			want: dto.OperationsWorkbenchUserRow{
				UserID: 1, TestConsume: 200, CashConsume: 750, WalletConsume: 950, OrgPoolConsume: 400,
				TotalConsume: 1350, UpstreamCost: 120, Profit: 1030, RequestCount: 3, OrgRequestCount: 3,
			},
		},
		{
			name: "pure org member without personal wallet",
			row: model.WorkbenchConsumptionRow{
				UserID: 2, OrgPaidQuota: 500, UpstreamPaidQuota: 300, OrgRequestCount: 2,
			},
			want: dto.OperationsWorkbenchUserRow{
				UserID: 2, OrgPoolConsume: 500, TotalConsume: 500, UpstreamCost: 300,
				Profit: 200, OrgRequestCount: 2,
			},
		},
		{
			name: "upstream refund nets negative cost",
			row: model.WorkbenchConsumptionRow{
				UserID: 3, WalletQuota: 100, UpstreamPaidQuota: -40, RequestCount: 1,
			},
			want: dto.OperationsWorkbenchUserRow{
				UserID: 3, CashConsume: 100, WalletConsume: 100, TotalConsume: 100,
				UpstreamCost: -40, Profit: 140, RequestCount: 1,
			},
		},
	}
	var sumProfit, sumCash, sumOrg, sumUpstream int64
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := workbenchUserRow(tc.row)
			assert.Equal(t, tc.want, got)
			require.Equal(t, got.CashConsume+got.OrgPoolConsume-got.UpstreamCost, got.Profit)
			require.Equal(t, got.WalletConsume+got.OrgPoolConsume, got.TotalConsume)
			sumProfit += got.Profit
			sumCash += got.CashConsume
			sumOrg += got.OrgPoolConsume
			sumUpstream += got.UpstreamCost
		})
	}
	assert.Equal(t, sumCash+sumOrg-sumUpstream, sumProfit, "卡片利润合计等于逐用户求和")
}
