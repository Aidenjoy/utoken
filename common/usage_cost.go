package common

import (
	"os"
	"strconv"
	"strings"
)

// UsageCostTokenAllowed 按令牌 ID 判断是否授权记录创作站请求号和查询渠道实收，缺省拒绝。
func UsageCostTokenAllowed(tokenID int) bool {
	if tokenID <= 0 {
		return false
	}
	for _, value := range strings.Split(os.Getenv("USAGE_COST_TOKEN_IDS"), ",") {
		if id, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && id == tokenID {
			return true
		}
	}
	return false
}

// ValidUsageCostRequestID 只接受创作站生成的 yh_ 加正整数，避免保存任意调用方的幂等键。
func ValidUsageCostRequestID(value string) bool {
	digits, ok := strings.CutPrefix(value, "yh_")
	if !ok || len(digits) == 0 || len(digits) > 19 {
		return false
	}
	id, err := strconv.ParseInt(digits, 10, 64)
	return err == nil && id > 0 && strconv.FormatInt(id, 10) == digits
}
