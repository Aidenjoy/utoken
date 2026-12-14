package common

import (
	"fmt"
	"math"

	"github.com/shopspring/decimal"
)

// Quota conversions are centralized here so every billing path shares one
// saturation + logging policy. Quota columns (user/token/log) are 32-bit
// integers in the database, so an oversized product must clamp to the int32
// range instead of wrapping around and turning a charge into a credit.
const (
	MaxQuota = math.MaxInt32
	MinQuota = math.MinInt32
)

// Clamp kinds reported by QuotaClamp.Kind.
const (
	QuotaClampOverflow  = "overflow"
	QuotaClampUnderflow = "underflow"
	QuotaClampNaN       = "nan"
)

// QuotaClamp describes a single saturation event: a quota conversion whose
// input fell outside the representable int32 range (or was NaN) and was
// therefore clamped. It is surfaced to billing callers so the event can be
// recorded on the related consume/task log for admin auditing.
type QuotaClamp struct {
	Op       string  `json:"op"`       // "QuotaFromFloat" | "QuotaRound" | "QuotaFromDecimal"
	Kind     string  `json:"kind"`     // "overflow" | "underflow" | "nan"
	Original float64 `json:"original"` // best-effort pre-clamp value (decimal -> float64 approx)
	Clamped  int     `json:"clamped"`  // the saturated result actually used
}

// AuditMap renders the clamp as the marker stored under a log's
// admin_info.quota_saturation. Centralized here so every billing path (consume
// logs, task billing logs, task compensation logs) records the same shape.
func (c *QuotaClamp) AuditMap() map[string]interface{} {
	if c == nil {
		return nil
	}
	return map[string]interface{}{
		"op":       c.Op,
		"kind":     c.Kind,
		"original": c.Original,
		"clamped":  c.Clamped,
	}
}

// saturateQuota converts an already-rounded quota value to int, clamping to
// the int32 range. Whenever clamping (what would otherwise be an integer
// wraparound) or a NaN fallback is triggered it logs a warning, because in
// normal operation a single request never approaches these bounds — hitting
// them signals a bug or an abusive request. `op` names the caller. When a
// clamp occurs it returns a non-nil *QuotaClamp so callers can additionally
// record the event (e.g. on the consume log); the returned pointer is nil for
// in-range values.
func saturateQuota(value float64, op string) (int, *QuotaClamp) {
	switch {
	case math.IsNaN(value):
		SysError(fmt.Sprintf("quota conversion (%s) received NaN, falling back to 0", op))
		return 0, &QuotaClamp{Op: op, Kind: QuotaClampNaN, Original: value, Clamped: 0}
	case value >= MaxQuota:
		SysError(fmt.Sprintf("quota conversion (%s) overflow: %g exceeds max quota, clamped to %d", op, value, MaxQuota))
		return MaxQuota, &QuotaClamp{Op: op, Kind: QuotaClampOverflow, Original: value, Clamped: MaxQuota}
	case value <= MinQuota:
		SysError(fmt.Sprintf("quota conversion (%s) underflow: %g below min quota, clamped to %d", op, value, MinQuota))
		return MinQuota, &QuotaClamp{Op: op, Kind: QuotaClampUnderflow, Original: value, Clamped: MinQuota}
	default:
		return int(value), nil
	}
}

// QuotaFromFloat converts a computed quota value to int, truncating toward
// zero, with saturation. Use for float products of prices, ratios, and
// user-controlled multipliers (image n, video seconds, resolution ratios).
func QuotaFromFloat(value float64) int {
	quota, _ := QuotaFromFloatChecked(value)
	return quota
}

// QuotaFromFloatChecked is QuotaFromFloat but also returns a non-nil
// *QuotaClamp when the value was clamped, so billing callers can audit it.
func QuotaFromFloatChecked(value float64) (int, *QuotaClamp) {
	return saturateQuota(value, "QuotaFromFloat")
}

// QuotaRound converts a float64 quota value to int using half-away-from-zero
// rounding, with saturation. Every tiered billing path (pre-consume,
// settlement, breakdown validation, log fields) MUST use this to avoid +-1
// discrepancies.
func QuotaRound(value float64) int {
	quota, _ := QuotaRoundChecked(value)
	return quota
}

// QuotaRoundChecked is QuotaRound but also returns a non-nil *QuotaClamp when
// the value was clamped, so billing callers can audit it.
func QuotaRoundChecked(value float64) (int, *QuotaClamp) {
	return saturateQuota(math.Round(value), "QuotaRound")
}

// QuotaFromDecimal converts a computed quota decimal to int with saturation.
// The decimal is rounded (half away from zero) before conversion.
func QuotaFromDecimal(d decimal.Decimal) int {
	quota, _ := QuotaFromDecimalChecked(d)
	return quota
}

// QuotaFromFloatInt64 converts a quota value to int64, truncating toward zero,
// with int64 saturation and NaN logging. For 64-bit amount columns (channel
// upstream cost counters, recharge/reconciliation flows) where the int32
// quota-column cap does not apply; per-request charges must still use the
// int32 helpers above.
func QuotaFromFloatInt64(value float64) int64 {
	switch {
	case math.IsNaN(value):
		SysError("quota conversion (QuotaFromFloatInt64) received NaN, falling back to 0")
		return 0
	case value >= float64(math.MaxInt64):
		SysError(fmt.Sprintf("quota conversion (QuotaFromFloatInt64) overflow: %g clamped to max int64", value))
		return math.MaxInt64
	case value <= float64(math.MinInt64):
		SysError(fmt.Sprintf("quota conversion (QuotaFromFloatInt64) underflow: %g clamped to min int64", value))
		return math.MinInt64
	default:
		return int64(value)
	}
}

// QuotaFromDecimalChecked is QuotaFromDecimal but also returns a non-nil
// *QuotaClamp when the value was clamped, so billing callers can audit it.
func QuotaFromDecimalChecked(d decimal.Decimal) (int, *QuotaClamp) {
	f, _ := d.Round(0).Float64()
	return saturateQuota(f, "QuotaFromDecimal")
}

// ApplyModelDiscount 按用户配置的模型折扣下调额度（四舍五入 + 饱和）。
// 折扣必须落在 (0,1]；非法值（NaN/0/负数/>1）与 quota<=0 一律原样返回，
// 确保折扣配置出错时最坏情况是按原价扣费，绝不会变成免费或负扣费。
func ApplyModelDiscount(quota int, discount float64) int {
	if quota <= 0 || math.IsNaN(discount) || discount <= 0 || discount >= 1 {
		return quota
	}
	return QuotaScale(quota, discount)
}

// QuotaScale 把已取整的整数 quota 按比例缩放（半入取整 + 饱和）。下游用户
// 折扣与渠道进货折扣必须共用本函数作用于同一整数基数：同折扣时两侧扣费/
// 成本逐 quota 相等（利润恒 0），且快照可由落库整数×落库折扣精确复算。
// 不走 decimal 乘法：float 与 decimal 在恰 .5 边界的取整会分叉。
func QuotaScale(quota int, ratio float64) int {
	quota, _ = QuotaScaleChecked(quota, ratio)
	return quota
}

// QuotaScaleChecked is QuotaScale but also returns a non-nil *QuotaClamp when
// the value was clamped, so billing callers can audit it.
func QuotaScaleChecked(quota int, ratio float64) (int, *QuotaClamp) {
	return QuotaRoundChecked(float64(quota) * ratio)
}

// SubscriptionQuotaWithMarkup 将原始正额度按套餐加价百分比换算为实际扣费额度。
// percent=30、pointsRatio=2 表示金额换点后乘 2.6；历史比例 0 按 1 兼容。
// 零额度不收费，异常比例返回额度上限并记录饱和标记。
func SubscriptionQuotaWithMarkup(quota int, percent float64, pointsRatios ...float64) (int, *QuotaClamp) {
	if quota <= 0 {
		return 0, nil
	}
	pointsRatio := 1.0
	if len(pointsRatios) > 0 && pointsRatios[0] != 0 {
		pointsRatio = pointsRatios[0]
	}
	if math.IsNaN(pointsRatio) || math.IsInf(pointsRatio, 0) || pointsRatio <= 0 || pointsRatio > 1000000 {
		SysError(fmt.Sprintf("invalid subscription points ratio: %v", pointsRatio))
		return MaxQuota, &QuotaClamp{Op: "SubscriptionQuotaWithMarkup", Kind: QuotaClampOverflow, Original: pointsRatio, Clamped: MaxQuota}
	}
	if math.IsNaN(percent) || math.IsInf(percent, 0) || percent < 0 || percent > 100 {
		SysError(fmt.Sprintf("invalid subscription gross profit percent: %v", percent))
		return MaxQuota, &QuotaClamp{Op: "SubscriptionQuotaWithMarkup", Kind: QuotaClampNaN, Original: percent, Clamped: MaxQuota}
	}
	if percent == 0 && pointsRatio == 1 {
		return quota, nil
	}
	ratio := decimal.NewFromInt(1).Add(decimal.NewFromFloat(percent).Div(decimal.NewFromInt(100)))
	return QuotaFromDecimalChecked(decimal.NewFromInt(int64(quota)).Mul(ratio).Mul(decimal.NewFromFloat(pointsRatio)))
}
