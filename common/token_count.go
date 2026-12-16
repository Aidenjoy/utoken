package common

import "math"

// TokenCountFromFloat 把 token 估算值饱和转换为 int。token 数不是金额，不能走
// quota 换算（那会把 token 数乘上 MicroPerQuota）；输入常来自用户/上游可控的媒体
// 元数据（音频时长、上游扣费数值），NaN、负值与超出 int 范围的值一律钳制，
// 避免回绕成负数低估预扣费。
func TokenCountFromFloat(value float64) int {
	switch {
	case math.IsNaN(value) || value <= 0:
		return 0
	case value >= float64(math.MaxInt32):
		return math.MaxInt32
	default:
		return int(value)
	}
}
