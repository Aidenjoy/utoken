/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
package controller

import (
	"testing"

	"github.com/QuantumNous/new-api/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNormalizeQuotaAdjustMark 锁定调额接口对资金性质的守卫：线下充值只能配调增、
// 线下退款只能配调减，覆盖模式不参与外部资金定性；缺省一律按测试额度记账，
// 保证不带该字段的老式请求行为不变。
func TestNormalizeQuotaAdjustMark(t *testing.T) {
	cases := []struct {
		name    string
		mode    string
		mark    string
		want    string
		wantErr bool
	}{
		{name: "add defaults to test quota", mode: "add", want: ""},
		{name: "subtract defaults to test quota", mode: "subtract", want: ""},
		{name: "override defaults to test quota", mode: "override", want: ""},
		{
			name: "add accepts offline recharge",
			mode: "add",
			mark: model.QuotaAdjustMarkOfflineRecharge,
			want: model.QuotaAdjustMarkOfflineRecharge,
		},
		{
			name: "subtract accepts offline refund",
			mode: "subtract",
			mark: model.QuotaAdjustMarkOfflineRefund,
			want: model.QuotaAdjustMarkOfflineRefund,
		},
		{
			name:    "add rejects offline refund",
			mode:    "add",
			mark:    model.QuotaAdjustMarkOfflineRefund,
			wantErr: true,
		},
		{
			name:    "subtract rejects offline recharge",
			mode:    "subtract",
			mark:    model.QuotaAdjustMarkOfflineRecharge,
			wantErr: true,
		},
		{
			name:    "override rejects offline recharge",
			mode:    "override",
			mark:    model.QuotaAdjustMarkOfflineRecharge,
			wantErr: true,
		},
		{
			name:    "unknown mark rejected",
			mode:    "add",
			mark:    "bogus",
			wantErr: true,
		},
		{
			name:    "unknown mode rejected",
			mode:    "bogus",
			mark:    model.QuotaAdjustMarkOfflineRecharge,
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normalizeQuotaAdjustMark(tc.mode, tc.mark)
			if tc.wantErr {
				require.Error(t, err)
				assert.Empty(t, got)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}