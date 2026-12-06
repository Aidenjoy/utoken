package service

import (
	"testing"

	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWorkbenchRangeSplit 锁定运营工作台范围消耗的测试优先累计差值口径：
// 全时段与钱包页一次性推算一致；中途授予只计范围内新增；历史退款造成的
// 非单调累计差值 clamp 到 [0, rangeWallet]，保证两段非负且和等于范围消耗。
func TestWorkbenchRangeSplit(t *testing.T) {
	cases := []struct {
		name        string
		rangeWallet int64
		walletStart int64
		walletEnd   int64
		grantStart  int64
		grantEnd    int64
		wantTest    int64
		wantCash    int64
	}{
		{
			name:        "all time matches wallet page",
			rangeWallet: 700, walletEnd: 700, grantEnd: 500,
			wantTest: 500, wantCash: 200,
		},
		{
			name:        "all time without test grant",
			rangeWallet: 300, walletEnd: 300,
			wantTest: 0, wantCash: 300,
		},
		{
			name:        "grant fully consumed before range",
			rangeWallet: 200, walletStart: 600, walletEnd: 800, grantStart: 500, grantEnd: 500,
			wantTest: 0, wantCash: 200,
		},
		{
			name:        "grant partially consumed before range",
			rangeWallet: 700, walletStart: 100, walletEnd: 800, grantStart: 500, grantEnd: 500,
			wantTest: 400, wantCash: 300,
		},
		{
			name:        "grant issued inside range",
			rangeWallet: 700, walletEnd: 700, grantEnd: 500,
			wantTest: 500, wantCash: 200,
		},
		{
			name:        "grant larger than range usage",
			rangeWallet: 100, walletStart: 50, walletEnd: 150, grantStart: 500, grantEnd: 500,
			wantTest: 100, wantCash: 0,
		},
		{
			name:        "refund makes cumulative difference negative",
			rangeWallet: 200, walletStart: 400, walletEnd: 600, grantStart: 500, grantEnd: 300,
			wantTest: 0, wantCash: 200,
		},
		{
			name:        "negative range wallet clamped",
			rangeWallet: -100, walletEnd: 100, grantEnd: 500,
			wantTest: 0, wantCash: 0,
		},
		{
			name:        "no usage in range",
			rangeWallet: 0, walletStart: 100, walletEnd: 100, grantStart: 50, grantEnd: 500,
			wantTest: 0, wantCash: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testUsed, cashUsed := workbenchRangeSplit(tc.rangeWallet,
				tc.walletStart, tc.walletEnd, tc.grantStart, tc.grantEnd)
			assert.Equal(t, tc.wantTest, testUsed)
			assert.Equal(t, tc.wantCash, cashUsed)
			assert.Equal(t, max(tc.rangeWallet, 0), testUsed+cashUsed)
		})
	}
}

// TestWorkbenchTestUsedCum 锁定累计推算的 clamp：负累计视为 0，测试授予封顶。
func TestWorkbenchTestUsedCum(t *testing.T) {
	cases := []struct {
		name        string
		walletUsed  int64
		testGranted int64
		want        int64
	}{
		{name: "below grant", walletUsed: 100, testGranted: 500, want: 100},
		{name: "above grant", walletUsed: 900, testGranted: 500, want: 500},
		{name: "negative wallet", walletUsed: -10, testGranted: 500, want: 0},
		{name: "negative grant", walletUsed: 100, testGranted: -10, want: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, workbenchTestUsedCum(tc.walletUsed, tc.testGranted))
		})
	}
}

// TestWorkbenchUserRowOrgProfit 锁定单用户收入/利润口径：利润 = 个人现金 + 企业池实付
// − 全部上游成本；测试额度/券/订阅不进利润；总额 = 个人钱包 + 企业池；企业池不参与
// 测试优先拆分。卡片合计必须等于逐用户求和。
func TestWorkbenchUserRowOrgProfit(t *testing.T) {
	cases := []struct {
		name        string
		row         model.WorkbenchConsumptionRow
		walletStart map[int]int64
		walletEnd   map[int]int64
		grantStart  map[int]int64
		grantEnd    map[int]int64
		want        dto.OperationsWorkbenchUserRow
	}{
		{
			name: "personal cash only",
			row: model.WorkbenchConsumptionRow{
				UserID: 1, WalletQuota: 700, CouponQuota: 30, SubscriptionQuota: 50,
				UpstreamPaidQuota: 120, RequestCount: 4,
			},
			walletEnd: map[int]int64{1: 700}, grantEnd: map[int]int64{1: 500},
			want: dto.OperationsWorkbenchUserRow{
				UserID: 1, TestConsume: 500, CashConsume: 200, CouponConsume: 30, SubscriptionConsume: 50,
				WalletConsume: 700, TotalConsume: 700, UpstreamCost: 120, Profit: 80, RequestCount: 4,
			},
		},
		{
			name: "pool paid plus wallet fallback",
			row: model.WorkbenchConsumptionRow{
				UserID: 1, WalletQuota: 950, OrgPaidQuota: 400, UpstreamPaidQuota: 120,
				RequestCount: 3, OrgRequestCount: 3,
			},
			walletEnd: map[int]int64{1: 950}, grantEnd: map[int]int64{1: 200},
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
			walletEnd: map[int]int64{3: 100},
			want: dto.OperationsWorkbenchUserRow{
				UserID: 3, CashConsume: 100, WalletConsume: 100, TotalConsume: 100,
				UpstreamCost: -40, Profit: 140, RequestCount: 1,
			},
		},
	}
	var sumProfit, sumCash, sumOrg, sumUpstream int64
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := workbenchUserRow(tc.row, tc.walletStart, tc.walletEnd, tc.grantStart, tc.grantEnd)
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