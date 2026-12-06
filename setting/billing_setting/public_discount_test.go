package billing_setting

import (
	"testing"

	"github.com/QuantumNous/new-api/setting/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// loadPublicDiscountFixture 覆盖：按模型折扣命中、显式原价覆盖旧版全站折扣、
// 未配置模型回落旧版全站折扣、非法值守卫。
func loadPublicDiscountFixture(t *testing.T) {
	t.Helper()
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.public_discount":        "0.8",
		"billing_setting.public_model_discounts": `{"claude-opus-5":0.6,"gpt-4o":1,"bad-zero":0,"bad-over":1.5}`,
	}))
}

func TestGetPublicModelDiscountFor(t *testing.T) {
	loadPublicDiscountFixture(t)

	tests := []struct {
		name  string
		model string
		want  float64
	}{
		{name: "按模型折扣命中", model: "claude-opus-5", want: 0.6},
		{name: "显式原价覆盖旧版全站折扣", model: "gpt-4o", want: 1},
		{name: "未配置模型回落旧版全站折扣", model: "claude-sonnet-5", want: 0.8},
		{name: "非法零值回落", model: "bad-zero", want: 0.8},
		{name: "非法超 1 值回落", model: "bad-over", want: 0.8},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.InDelta(t, tt.want, GetPublicModelDiscountFor(tt.model), 1e-9)
		})
	}
}

func TestGetPublicModelDiscountForWithoutLegacy(t *testing.T) {
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.public_discount":        "1",
		"billing_setting.public_model_discounts": `{"claude-opus-5":0.6}`,
	}))

	assert.InDelta(t, 0.6, GetPublicModelDiscountFor("claude-opus-5"), 1e-9)
	assert.InDelta(t, 1, GetPublicModelDiscountFor("unlisted-model"), 1e-9)
}
