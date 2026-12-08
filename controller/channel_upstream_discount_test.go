package controller

import (
	"math"
	"testing"

	"github.com/QuantumNous/new-api/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestValidateChannelUpstreamDiscounts 锁定进货折扣入参边界：ratio 必须是
// [0,1] 的有限数；0 = 显式测试渠道（上游 0 成本）合法，负值/超 1/NaN/Inf
// 会污染计费快照，必须在保存前拒绝。空 map 合法（清空配置）。
func TestValidateChannelUpstreamDiscounts(t *testing.T) {
	tests := []struct {
		name      string
		discounts model.ChannelUpstreamDiscounts
		wantErr   bool
	}{
		{"nil 清空合法", nil, false},
		{"空 map 清空合法", model.ChannelUpstreamDiscounts{}, false},
		{"正常折扣", model.ChannelUpstreamDiscounts{"gpt-a": 0.8}, false},
		{"全价 ratio 1 合法", model.ChannelUpstreamDiscounts{"gpt-a": 1}, false},
		{"极小正折扣合法", model.ChannelUpstreamDiscounts{"gpt-a": 0.0001}, false},
		{"零折扣（测试渠道）合法", model.ChannelUpstreamDiscounts{"gpt-a": 0}, false},
		{"负折扣拒绝", model.ChannelUpstreamDiscounts{"gpt-a": -0.5}, true},
		{"超过 1 拒绝", model.ChannelUpstreamDiscounts{"gpt-a": 1.5}, true},
		{"NaN 拒绝", model.ChannelUpstreamDiscounts{"gpt-a": math.NaN()}, true},
		{"正无穷拒绝", model.ChannelUpstreamDiscounts{"gpt-a": math.Inf(1)}, true},
		{"负无穷拒绝", model.ChannelUpstreamDiscounts{"gpt-a": math.Inf(-1)}, true},
		{"空模型名拒绝", model.ChannelUpstreamDiscounts{"": 0.8}, true},
		{"空白模型名拒绝", model.ChannelUpstreamDiscounts{"  ": 0.8}, true},
		{"混合合法与非法拒绝", model.ChannelUpstreamDiscounts{"gpt-a": 0.8, "gpt-b": 2}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateChannelUpstreamDiscounts(tt.discounts)
			if tt.wantErr {
				require.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}
