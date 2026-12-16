package common

import (
	"fmt"
	"math"

	"github.com/shopspring/decimal"
)

// Quota conversions are centralized here so every billing path shares one
// saturation + logging policy. Stored amounts are micro-quota: 1 quota (the
// unit ratios and per-call prices are expressed in) is MicroPerQuota micro,
// so the smallest representable amount is 1/500000000000 USD and an 8-decimal
// bill matches upstream digit for digit. An oversized product must clamp to
// the MaxQuota bound instead of wrapping around and turning a charge into a
// credit.
const (
	MicroPerQuota int64 = 1_000_000
	MaxQuota      int64 = math.MaxInt32 * MicroPerQuota
	MinQuota      int64 = math.MinInt32 * MicroPerQuota
)

// Clamp kinds reported by QuotaClamp.Kind.
const (
	QuotaClampOverflow  = "overflow"
	QuotaClampUnderflow = "underflow"
	QuotaClampNaN       = "nan"
)

// QuotaClamp describes a single saturation event: a quota conversion whose
// input fell outside the representable range (or was NaN) and was therefore
// clamped. It is surfaced to billing callers so the event can be recorded on
// the related consume/task log for admin auditing.
type QuotaClamp struct {
	Op       string  `json:"op"`       // "QuotaFromFloat" | "QuotaRound" | "QuotaFromDecimal" | "QuotaScale"
	Kind     string  `json:"kind"`     // "overflow" | "underflow" | "nan"
	Original float64 `json:"original"` // best-effort pre-clamp value (micro; decimal -> float64 approx)
	Clamped  int64   `json:"clamped"`  // the saturated result actually used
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

// MicroPerUnit is the number of micro-quota per 1 USD: the divisor every
// amount -> USD conversion uses. QuotaPerUnit stays the ratio/per-call price
// base (admin-editable), so this must follow the current option value.
func MicroPerUnit() float64 {
	return QuotaPerUnit * float64(MicroPerQuota)
}

// MicroToQuotaFloat converts a stored micro amount back to quota units.
func MicroToQuotaFloat(micro int64) float64 {
	return float64(micro) / float64(MicroPerQuota)
}

// saturateMicro converts an already-rounded micro amount to int64, clamping
// to the MaxQuota bounds. Whenever clamping (what would otherwise be an
// integer wraparound) or a NaN fallback is triggered it logs a warning,
// because in normal operation a single request never approaches these bounds —
// hitting them signals a bug or an abusive request. `op` names the caller.
// When a clamp occurs it returns a non-nil *QuotaClamp so callers can
// additionally record the event (e.g. on the consume log); the returned
// pointer is nil for in-range values.
func saturateMicro(value float64, op string) (int64, *QuotaClamp) {
	switch {
	case math.IsNaN(value):
		SysError(fmt.Sprintf("quota conversion (%s) received NaN, falling back to 0", op))
		return 0, &QuotaClamp{Op: op, Kind: QuotaClampNaN, Original: value, Clamped: 0}
	case value >= float64(MaxQuota):
		SysError(fmt.Sprintf("quota conversion (%s) overflow: %g exceeds max quota, clamped to %d", op, value, MaxQuota))
		return MaxQuota, &QuotaClamp{Op: op, Kind: QuotaClampOverflow, Original: value, Clamped: MaxQuota}
	case value <= float64(MinQuota):
		SysError(fmt.Sprintf("quota conversion (%s) underflow: %g below min quota, clamped to %d", op, value, MinQuota))
		return MinQuota, &QuotaClamp{Op: op, Kind: QuotaClampUnderflow, Original: value, Clamped: MinQuota}
	default:
		return int64(value), nil
	}
}

// QuotaFromFloat converts a quota-unit float (price products, ratios,
// user-controlled multipliers such as image n or video seconds) to micro,
// truncating toward zero, with saturation.
func QuotaFromFloat(value float64) int64 {
	quota, _ := QuotaFromFloatChecked(value)
	return quota
}

// QuotaFromFloatChecked is QuotaFromFloat but also returns a non-nil
// *QuotaClamp when the value was clamped, so billing callers can audit it.
func QuotaFromFloatChecked(value float64) (int64, *QuotaClamp) {
	return saturateMicro(math.Trunc(value*float64(MicroPerQuota)), "QuotaFromFloat")
}

// QuotaRound converts a quota-unit float64 to micro using half-away-from-zero
// rounding, with saturation. Every tiered billing path (pre-consume,
// settlement, breakdown validation, log fields) MUST use this to avoid +-1
// discrepancies.
func QuotaRound(value float64) int64 {
	quota, _ := QuotaRoundChecked(value)
	return quota
}

// QuotaRoundChecked is QuotaRound but also returns a non-nil *QuotaClamp when
// the value was clamped, so billing callers can audit it.
func QuotaRoundChecked(value float64) (int64, *QuotaClamp) {
	return saturateMicro(math.Round(value*float64(MicroPerQuota)), "QuotaRound")
}

// QuotaFromDecimal converts a quota-unit decimal to micro with saturation.
// The decimal is rounded (half away from zero) at micro granularity before
// conversion, so sub-micro fractions are the only precision ever lost.
func QuotaFromDecimal(d decimal.Decimal) int64 {
	quota, _ := QuotaFromDecimalChecked(d)
	return quota
}

// QuotaFromDecimalChecked is QuotaFromDecimal but also returns a non-nil
// *QuotaClamp when the value was clamped, so billing callers can audit it.
func QuotaFromDecimalChecked(d decimal.Decimal) (int64, *QuotaClamp) {
	f, _ := d.Mul(decimal.NewFromInt(MicroPerQuota)).Round(0).Float64()
	return saturateMicro(f, "QuotaFromDecimal")
}

// microFromDecimal converts a decimal that is already in micro units to int64
// with the shared saturation policy.
func microFromDecimal(d decimal.Decimal, op string) (int64, *QuotaClamp) {
	f, _ := d.Round(0).Float64()
	return saturateMicro(f, op)
}

// MicroFromFloat converts a float that is already in micro units to int64 (no
// unit scaling), rounding half away from zero, with saturation.
func MicroFromFloat(value float64) int64 {
	micro, _ := MicroFromFloatChecked(value)
	return micro
}

// MicroFromFloatChecked is MicroFromFloat but also returns a non-nil
// *QuotaClamp when the value was clamped, so billing callers can audit it.
func MicroFromFloatChecked(value float64) (int64, *QuotaClamp) {
	return saturateMicro(math.Round(value), "MicroFromFloat")
}

// MicroFromDecimal converts a decimal that is already in micro units to int64
// (no unit scaling) with saturation, returning a non-nil *QuotaClamp when the
// value was clamped. Use it when summing a stored micro amount with a
// micro-scaled decimal.
func MicroFromDecimal(d decimal.Decimal) (int64, *QuotaClamp) {
	return microFromDecimal(d, "MicroFromDecimal")
}

// ApplyModelDiscount 按用户配置的模型折扣下调额度（四舍五入 + 饱和）。
// 折扣必须落在 (0,1]；非法值（NaN/0/负值/>1）与 quota<=0 一律原样返回，
// 确保折扣配置出错时最坏情况是按原价扣费，绝不会变成免费或负扣费。
func ApplyModelDiscount(quota int64, discount float64) int64 {
	if quota <= 0 || math.IsNaN(discount) || discount <= 0 || discount >= 1 {
		return quota
	}
	return QuotaScale(quota, discount)
}

// QuotaScale 把已落库的 micro 整数按比例缩放（半入取整 + 饱和）。下游用户
// 折扣与渠道进货折扣必须共用本函数作用于同一整数基数：同折扣时两侧扣费/
// 成本逐 micro 相等（利润恒 0），且快照可由落库整数×落库折扣精确复算。
// 不走 decimal 乘法：float 与 decimal 在恰 .5 边界的取整会分叉。
func QuotaScale(quota int64, ratio float64) int64 {
	scaled, _ := QuotaScaleChecked(quota, ratio)
	return scaled
}

// QuotaScaleChecked is QuotaScale but also returns a non-nil *QuotaClamp when
// the value was clamped, so billing callers can audit it.
func QuotaScaleChecked(quota int64, ratio float64) (int64, *QuotaClamp) {
	return saturateMicro(math.Round(float64(quota)*ratio), "QuotaScale")
}

// SubscriptionQuotaWithMarkup 将原始正额度按套餐加价百分比换算为实际扣费额度。
// percent=30、pointsRatio=2 表示金额换点后乘 2.6；历史比例 0 按 1 兼容。
// 零额度不收费，异常比例返回额度上限并记录饱和标记。
func SubscriptionQuotaWithMarkup(quota int64, percent float64, pointsRatios ...float64) (int64, *QuotaClamp) {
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
	return microFromDecimal(decimal.NewFromInt(quota).Mul(ratio).Mul(decimal.NewFromFloat(pointsRatio)), "SubscriptionQuotaWithMarkup")
}
