package common

import (
	"fmt"
	"math"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 2000 quota per call * n=18446744073686646784 overflows int64; the constant
// below reproduces that oversized product for the saturation checks.
const overflowingProduct = 2000 * 1.8446744073686647e19

// TestQuotaFromFloat guards the billing invariant that oversized quota
// products (e.g. price multiplied by a huge user-supplied count) saturate
// instead of wrapping into a negative charge (credit). The input is a
// quota-unit float and the result is micro; QuotaFromFloat truncates toward
// zero, so only sub-micro fractions are ever dropped.
func TestQuotaFromFloat(t *testing.T) {
	assert.Equal(t, int64(42_400_000), QuotaFromFloat(42.4))
	assert.Equal(t, int64(42_900_000), QuotaFromFloat(42.9))
	assert.Equal(t, int64(-42_900_000), QuotaFromFloat(-42.9))
	assert.Equal(t, int64(0), QuotaFromFloat(0.0000005))
	assert.Equal(t, int64(1), QuotaFromFloat(0.0000015))
	assert.Equal(t, MaxQuota, QuotaFromFloat(overflowingProduct))
	assert.Equal(t, MinQuota, QuotaFromFloat(-overflowingProduct))
	assert.Equal(t, MaxQuota, QuotaFromFloat(math.Inf(1)))
	assert.Equal(t, MinQuota, QuotaFromFloat(math.Inf(-1)))
	assert.Equal(t, int64(0), QuotaFromFloat(math.NaN()))
}

// TestQuotaRound checks half-away-from-zero rounding at micro granularity
// (the 8th decimal of a bill) with the same saturation policy.
func TestQuotaRound(t *testing.T) {
	assert.Equal(t, int64(41_500_000), QuotaRound(41.5))
	assert.Equal(t, int64(42_500_000), QuotaRound(42.5))
	assert.Equal(t, int64(-42_500_000), QuotaRound(-42.5))
	assert.Equal(t, int64(1), QuotaRound(0.0000005))
	assert.Equal(t, int64(2), QuotaRound(0.0000015))
	assert.Equal(t, int64(-1), QuotaRound(-0.0000005))
	assert.Equal(t, MaxQuota, QuotaRound(overflowingProduct))
	assert.Equal(t, MinQuota, QuotaRound(-overflowingProduct))
	assert.Equal(t, int64(0), QuotaRound(math.NaN()))
}

// TestQuotaFromDecimal checks the decimal entry point rounds and saturates
// consistently with the float variants.
func TestQuotaFromDecimal(t *testing.T) {
	assert.Equal(t, int64(42_500_000), QuotaFromDecimal(decimal.NewFromFloat(42.5)))
	assert.Equal(t, int64(41_700_000), QuotaFromDecimal(decimal.NewFromFloat(41.7)))
	assert.Equal(t, int64(1), QuotaFromDecimal(decimal.RequireFromString("0.0000005")))
	assert.Equal(t, MaxQuota, QuotaFromDecimal(decimal.NewFromInt(2000).Mul(decimal.NewFromFloat(1.8446744073686647e19))))
	assert.Equal(t, MinQuota, QuotaFromDecimal(decimal.NewFromInt(-2000).Mul(decimal.NewFromFloat(1.8446744073686647e19))))
}

// TestQuotaScale 锁定统一取整契约：下游用户折扣与渠道进货折扣共用同一整数
// 基数 + 同一 float 取整路径，同折扣结果逐 micro 相等；恰 .5 边界以 float
// 乘积为准（与精确 decimal 乘法分叉的行两侧也必须同舍同入）。缩放两侧都已是
// micro，因此不做单位换算。
func TestQuotaScale(t *testing.T) {
	cases := []struct {
		quota int64
		ratio float64
		want  int64
	}{
		{5037, 0.31, 1561},
		{1000, 0.5, 500},
		{-5037, 0.31, -1561},
		{0, 0.31, 0},
		{5037, 1, 5037},
		// 50×0.29 的 float 积为 14.4999…（舍），精确 decimal 积 14.5（入）：
		// 统一走 float 路径后两侧同为 14，不再产生 1 micro 利润噪声。
		{50, 0.29, 14},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, QuotaScale(tc.quota, tc.ratio), "quota=%d ratio=%v", tc.quota, tc.ratio)
	}
	assert.Equal(t, ApplyModelDiscount(5037, 0.31), QuotaScale(5037, 0.31))
	assert.Equal(t, ApplyModelDiscount(50, 0.29), QuotaScale(50, 0.29))

	quota, clamp := QuotaScaleChecked(MaxQuota, 2)
	assert.Equal(t, MaxQuota, quota)
	require.NotNil(t, clamp)
	assert.Equal(t, QuotaClampOverflow, clamp.Kind)

	quota, clamp = QuotaScaleChecked(100, math.NaN())
	assert.Equal(t, int64(0), quota)
	require.NotNil(t, clamp)
	assert.Equal(t, QuotaClampNaN, clamp.Kind)
}

// TestQuotaFromFloatChecked verifies the clamp descriptor is nil in range and
// carries the correct kind/clamped value on saturation, so billing callers can
// audit the event.
func TestQuotaFromFloatChecked(t *testing.T) {
	quota, clamp := QuotaFromFloatChecked(42.9)
	assert.Equal(t, int64(42_900_000), quota)
	assert.Nil(t, clamp)

	quota, clamp = QuotaFromFloatChecked(overflowingProduct)
	assert.Equal(t, MaxQuota, quota)
	require.NotNil(t, clamp)
	assert.Equal(t, "QuotaFromFloat", clamp.Op)
	assert.Equal(t, QuotaClampOverflow, clamp.Kind)
	assert.Equal(t, MaxQuota, clamp.Clamped)

	quota, clamp = QuotaFromFloatChecked(-overflowingProduct)
	assert.Equal(t, MinQuota, quota)
	require.NotNil(t, clamp)
	assert.Equal(t, QuotaClampUnderflow, clamp.Kind)
	assert.Equal(t, MinQuota, clamp.Clamped)

	quota, clamp = QuotaFromFloatChecked(math.NaN())
	assert.Equal(t, int64(0), quota)
	require.NotNil(t, clamp)
	assert.Equal(t, QuotaClampNaN, clamp.Kind)
	assert.Equal(t, int64(0), clamp.Clamped)
}

func TestQuotaFromFloatStrictReturnsTypedClampError(t *testing.T) {
	quota, err := QuotaFromFloatStrict(42.9)
	require.NoError(t, err)
	assert.Equal(t, int64(42_900_000), quota)

	quota, err = QuotaFromFloatStrict(overflowingProduct)
	assert.Zero(t, quota)
	var clamp *QuotaClamp
	require.ErrorAs(t, err, &clamp)
	assert.Equal(t, QuotaClampOverflow, clamp.Kind)
	assert.Equal(t, MaxQuota, clamp.Clamped)
	assert.ErrorContains(t, err, "QuotaFromFloat")
	assert.ErrorContains(t, err, "overflow")
	assert.ErrorContains(t, err, "original=")
	assert.ErrorContains(t, err, fmt.Sprintf("clamped=%d", MaxQuota))
}

// TestQuotaRoundChecked verifies the rounding entry point reports clamps the
// same way.
func TestQuotaRoundChecked(t *testing.T) {
	quota, clamp := QuotaRoundChecked(42.5)
	assert.Equal(t, int64(42_500_000), quota)
	assert.Nil(t, clamp)

	quota, clamp = QuotaRoundChecked(overflowingProduct)
	assert.Equal(t, MaxQuota, quota)
	require.NotNil(t, clamp)
	assert.Equal(t, "QuotaRound", clamp.Op)
	assert.Equal(t, QuotaClampOverflow, clamp.Kind)
}

// TestQuotaFromDecimalChecked verifies the decimal entry point reports clamps.
func TestQuotaFromDecimalChecked(t *testing.T) {
	quota, clamp := QuotaFromDecimalChecked(decimal.NewFromFloat(41.7))
	assert.Equal(t, int64(41_700_000), quota)
	assert.Nil(t, clamp)

	quota, clamp = QuotaFromDecimalChecked(decimal.NewFromInt(2000).Mul(decimal.NewFromFloat(1.8446744073686647e19)))
	assert.Equal(t, MaxQuota, quota)
	require.NotNil(t, clamp)
	assert.Equal(t, "QuotaFromDecimal", clamp.Op)
	assert.Equal(t, QuotaClampOverflow, clamp.Kind)
}

// TestMicroUnitConversions 锁定 micro 口径的换算契约：已按 micro 表达的输入
// 不得再被二次放大（否则金额会翻 1e6 倍）。
func TestMicroUnitConversions(t *testing.T) {
	assert.Equal(t, int64(1), MicroFromFloat(0.5))
	assert.Equal(t, int64(-1), MicroFromFloat(-0.5))
	assert.Equal(t, MaxQuota, MicroFromFloat(overflowingProduct))
	roundedMicro, clamp := MicroFromFloatChecked(1.4)
	assert.Equal(t, int64(1), roundedMicro)
	assert.Nil(t, clamp)
	micro, clamp := MicroFromFloatChecked(math.NaN())
	assert.Equal(t, int64(0), micro)
	require.NotNil(t, clamp)
	assert.Equal(t, QuotaClampNaN, clamp.Kind)

	halfMicro, clamp := MicroFromDecimal(decimal.RequireFromString("0.5"))
	assert.Equal(t, int64(1), halfMicro)
	assert.Nil(t, clamp)
	oversizedMicro, clamp := MicroFromDecimal(decimal.NewFromInt(2000).Mul(decimal.NewFromFloat(1.8446744073686647e19)))
	assert.Equal(t, MaxQuota, oversizedMicro)
	require.NotNil(t, clamp)
	assert.Equal(t, QuotaClampOverflow, clamp.Kind)

	assert.Equal(t, 1.0, MicroToQuotaFloat(int64(MicroPerQuota)))
	assert.Equal(t, QuotaPerUnit*float64(MicroPerQuota), MicroPerUnit())
}

func TestWalletQuotaFromDecimalStrict(t *testing.T) {
	quota, err := WalletQuotaFromDecimalStrict(decimal.NewFromInt(4_294_500_000))
	require.NoError(t, err)
	assert.Equal(t, int64(4_294_500_000), quota)

	quota, err = WalletQuotaFromDecimalStrict(decimal.NewFromInt(MaxWalletQuota))
	require.NoError(t, err)
	assert.Equal(t, MaxWalletQuota, quota)

	quota, err = WalletQuotaFromDecimalStrict(decimal.NewFromInt(MaxWalletQuota + 1))
	assert.Zero(t, quota)
	var clamp *QuotaClamp
	require.ErrorAs(t, err, &clamp)
	assert.Equal(t, "WalletQuotaFromDecimal", clamp.Op)
	assert.Equal(t, QuotaClampOverflow, clamp.Kind)
}
