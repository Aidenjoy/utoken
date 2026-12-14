package billing_setting

import "math"

// GetPublicModelDiscount 返回旧版全站统一公开折扣比例（热路径）。
// 未设置或非法值（NaN/Inf/<=0/>1）一律按原价 1 处理，
// 与用户折扣的值域守卫一致，避免 0 折扣让整条计费链免费。
func GetPublicModelDiscount() float64 {
	if isValidDiscountRatio(billingSetting.PublicDiscount) {
		return billingSetting.PublicDiscount
	}
	return 1
}

// GetPublicModelDiscountFor 返回指定模型的网站折扣（热路径）：
// 按模型配置优先（精确模型名，显式 1 也生效），未配置或值非法时回落旧版全站统一折扣。
func GetPublicModelDiscountFor(model string) float64 {
	if ratio, ok := billingSetting.PublicModelDiscounts[model]; ok && isValidDiscountRatio(ratio) {
		return ratio
	}
	return GetPublicModelDiscount()
}

func isValidDiscountRatio(ratio float64) bool {
	return !math.IsNaN(ratio) && !math.IsInf(ratio, 0) && ratio > 0 && ratio <= 1
}
