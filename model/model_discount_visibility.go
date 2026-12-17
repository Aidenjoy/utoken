package model

import (
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// FilterDiscountsToOnlineModels 只保留在线模型（模型广场口径）的折扣键。
// 下线模型的折扣在读取时隐藏而非删除，模型重新上线后折扣自动恢复。
func FilterDiscountsToOnlineModels(discounts map[string]float64) map[string]float64 {
	filtered := make(map[string]float64, len(discounts))
	if len(discounts) == 0 {
		return filtered
	}

	GetPricing()

	modelEnableGroupsLock.RLock()
	defer modelEnableGroupsLock.RUnlock()
	for name, ratio := range discounts {
		if strings.HasSuffix(name, "*") {
			prefix := strings.TrimSuffix(name, "*")
			if prefix == "" {
				continue
			}
			// onlineModelNames 已排序，首个 >= prefix 的模型即唯一可能的前缀命中位置
			i := sort.SearchStrings(onlineModelNames, prefix)
			if i < len(onlineModelNames) && strings.HasPrefix(onlineModelNames[i], prefix) {
				filtered[name] = ratio
			}
			continue
		}
		if _, ok := modelEnableGroups[name]; ok {
			filtered[name] = ratio
		}
	}
	return filtered
}

// FilterDiscountsJSONToOnlineModels 过滤序列化后的折扣 JSON，空结果返回 ""，
// 供直接向前端返回原始字符串字段的模型使用。
func FilterDiscountsJSONToOnlineModels(raw string) string {
	discounts := common.ParseModelDiscounts(raw)
	if len(discounts) == 0 {
		return ""
	}
	filtered := FilterDiscountsToOnlineModels(discounts)
	if len(filtered) == 0 {
		return ""
	}
	data, err := common.Marshal(filtered)
	if err != nil {
		return raw
	}
	return string(data)
}
