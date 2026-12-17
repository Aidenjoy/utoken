package model

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// 日志 other JSON 里的金额键有两套单位：迁移前写入的整数 quota（无 marker）与
// micro（other.money_unit == "micro"）。读路径一律先经 NormalizeLogMoney 归一化，
// 之后拿到的值都是 micro；写路径经 MarkLogMoneyMicro 打 marker。model_price
// （美元单价）与各倍率不是金额，不参与换算。
const (
	LogMoneyUnitKey   = "money_unit"
	LogMoneyUnitMicro = "micro"
)

var logMoneyTopLevelKeys = []string{
	"original_quota",
	"fee_quota",
	"pre_consumed_quota",
	"actual_quota",
	"cache_saved_quota",
	"subscription_pre_consumed",
	"subscription_post_delta",
	"subscription_consumed",
	"subscription_used",
	"subscription_remain",
	"subscription_total",
}

var logMoneyAdminInfoKeys = []string{
	"upstream_paid_quota",
	"upstream_official_quota",
	"channel_receivable_quota",
	"channel_credit_deducted",
	"subscription_base_quota",
}

// 调额/入账审计参数（other.op.params）里的金额键；quota 可能是展示态字符串，
// 字符串不参与换算（scaleLegacyMoneyValue 只处理数值）。
var logMoneyAuditParamKeys = []string{
	"quota_value",
	"from_value",
	"to_value",
	"delta",
	"quota",
	"before",
	"after",
	"quota_limit",
	"amount",
	"amount_total",
	"amount_used",
	"daily",
	"used",
	"threshold",
}

// alert.member_quota 的 threshold 是使用率百分比而非金额，换算会把 80% 变成
// 八千万；其余 action 的 threshold 都是额度阈值。
const logMoneyPercentThresholdAction = "alert.member_quota"

// MarkLogMoneyMicro 标记 other 内的金额键已是 micro（新写入路径调用）。
func MarkLogMoneyMicro(other map[string]interface{}) {
	if other == nil {
		return
	}
	other[LogMoneyUnitKey] = LogMoneyUnitMicro
}

// NormalizeLogMoney 把 legacy（无 marker）other 的金额键乘以 MicroPerQuota 并打上
// marker，返回 micro 视图；已带 marker 的 other 原样返回。
func NormalizeLogMoney(other map[string]interface{}) {
	if other == nil {
		return
	}
	if unit, _ := other[LogMoneyUnitKey].(string); unit == LogMoneyUnitMicro {
		return
	}
	for _, key := range logMoneyTopLevelKeys {
		scaleLegacyMoneyValue(other, key)
	}
	if adminInfo, _ := other["admin_info"].(map[string]interface{}); adminInfo != nil {
		for _, key := range logMoneyAdminInfoKeys {
			scaleLegacyMoneyValue(adminInfo, key)
		}
		if saturation, _ := adminInfo["quota_saturation"].(map[string]interface{}); saturation != nil {
			scaleLegacyMoneyValue(saturation, "clamped")
			scaleLegacyMoneyValue(saturation, "original")
		}
	}
	if op, _ := other["op"].(map[string]interface{}); op != nil {
		if params, _ := op["params"].(map[string]interface{}); params != nil {
			action, _ := op["action"].(string)
			for _, key := range logMoneyAuditParamKeys {
				if key == "threshold" && action == logMoneyPercentThresholdAction {
					continue
				}
				scaleLegacyMoneyValue(params, key)
			}
		}
	}
	other[LogMoneyUnitKey] = LogMoneyUnitMicro
}

// NormalizeLogsMoney 把一批日志行的 other 归一化为 micro 视图（幂等），供读路径出口
// 调用：历史行没有 marker，金额键按整数 quota 写入，读出时乘以 MicroPerQuota。
func NormalizeLogsMoney(logs []*Log) {
	for _, log := range logs {
		if log == nil {
			continue
		}
		log.Other = NormalizeLogMoneyStr(log.Other)
	}
}

// NormalizeLogMoneyStr 是 NormalizeLogMoney 的字符串入口，用于读改写路径与
// API 序列化边界；other 为空或非法 JSON 时原样返回。
//
// 以 json.RawMessage 承载各键，只解码/换算金额键，其余值原样保留词法文本，
// 避免把超过 JavaScript 安全整数范围的大整数（如 public_id）经 float64 往返丢精度。
func NormalizeLogMoneyStr(otherStr string) string {
	if strings.TrimSpace(otherStr) == "" {
		return otherStr
	}
	var values map[string]json.RawMessage
	if err := common.UnmarshalJsonStr(otherStr, &values); err != nil {
		return otherStr
	}
	var unit string
	if raw, ok := values[LogMoneyUnitKey]; ok && common.Unmarshal(raw, &unit) == nil && unit == LogMoneyUnitMicro {
		return otherStr
	}
	normalizeLogMoneyRaw(values)
	values[LogMoneyUnitKey] = json.RawMessage(`"` + LogMoneyUnitMicro + `"`)
	data, err := common.Marshal(values)
	if err != nil {
		return otherStr
	}
	return string(data)
}

// normalizeLogMoneyRaw 在 RawMessage 视图上换算 legacy 金额键（顶层、admin_info、
// op.params 与 quota_saturation），非金额键保持原始词法文本不动。
func normalizeLogMoneyRaw(values map[string]json.RawMessage) {
	for _, key := range logMoneyTopLevelKeys {
		scaleRawMoneyKey(values, key)
	}
	if rawAdmin, ok := values["admin_info"]; ok {
		var admin map[string]json.RawMessage
		if common.Unmarshal(rawAdmin, &admin) == nil && admin != nil {
			for _, key := range logMoneyAdminInfoKeys {
				scaleRawMoneyKey(admin, key)
			}
			if rawSat, ok := admin["quota_saturation"]; ok {
				var sat map[string]json.RawMessage
				if common.Unmarshal(rawSat, &sat) == nil && sat != nil {
					scaleRawMoneyKey(sat, "clamped")
					scaleRawMoneyKey(sat, "original")
					if encoded, err := common.Marshal(sat); err == nil {
						admin["quota_saturation"] = encoded
					}
				}
			}
			if encoded, err := common.Marshal(admin); err == nil {
				values["admin_info"] = encoded
			}
		}
	}
	if rawOp, ok := values["op"]; ok {
		var op map[string]json.RawMessage
		if common.Unmarshal(rawOp, &op) == nil && op != nil {
			var action string
			_ = common.Unmarshal(op["action"], &action)
			if rawParams, ok := op["params"]; ok {
				var params map[string]json.RawMessage
				if common.Unmarshal(rawParams, &params) == nil && params != nil {
					for _, key := range logMoneyAuditParamKeys {
						if key == "threshold" && action == logMoneyPercentThresholdAction {
							continue
						}
						scaleRawMoneyKey(params, key)
					}
					if encoded, err := common.Marshal(params); err == nil {
						op["params"] = encoded
					}
				}
			}
			if encoded, err := common.Marshal(op); err == nil {
				values["op"] = encoded
			}
		}
	}
}

// scaleRawMoneyKey 把一个 legacy 金额键（整数 quota）换算为 micro。只处理 JSON
// 数值；字符串展示态与 null 原样保留，与 scaleLegacyMoneyValue 的口径一致。
func scaleRawMoneyKey(holder map[string]json.RawMessage, key string) {
	raw, ok := holder[key]
	if !ok {
		return
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return
	}
	var iv int64
	if err := common.Unmarshal(raw, &iv); err == nil {
		if encoded, err := common.Marshal(iv * common.MicroPerQuota); err == nil {
			holder[key] = encoded
		}
		return
	}
	var fv float64
	if err := common.Unmarshal(raw, &fv); err == nil {
		if encoded, err := common.Marshal(fv * float64(common.MicroPerQuota)); err == nil {
			holder[key] = encoded
		}
	}
}

func scaleLegacyMoneyValue(holder map[string]interface{}, key string) {
	switch v := holder[key].(type) {
	case int:
		holder[key] = int64(v) * common.MicroPerQuota
	case int64:
		holder[key] = v * common.MicroPerQuota
	case float64:
		holder[key] = v * float64(common.MicroPerQuota)
	case json.Number:
		if f, err := v.Float64(); err == nil {
			holder[key] = json.Number(strconv.FormatFloat(f*float64(common.MicroPerQuota), 'f', -1, 64))
		}
	}
}

// microFromJSONValue 读取已归一化（micro）的 JSON 金额值；键缺失或类型非法返回 ok=false。
func microFromJSONValue(v interface{}) (int64, bool) {
	switch value := v.(type) {
	case int:
		return int64(value), true
	case int64:
		return value, true
	case float64:
		return int64(math.Round(value)), true
	case json.Number:
		if f, err := value.Float64(); err == nil {
			return int64(math.Round(f)), true
		}
	}
	return 0, false
}
