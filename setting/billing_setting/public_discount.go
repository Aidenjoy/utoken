package billing_setting

import "math"

// GetPublicModelDiscount 返回平台公开折扣比例（热路径）。
// 未设置或非法值（NaN/Inf/<=0/>1）一律按原价 1 处理，
// 与用户折扣的值域守卫一致，避免 0 折扣让整条计费链免费。
func GetPublicModelDiscount() float64 {
	ratio := billingSetting.PublicDiscount
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio <= 0 || ratio > 1 {
		return 1
	}
	return ratio
}