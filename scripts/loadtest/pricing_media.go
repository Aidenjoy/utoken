package main

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/shopspring/decimal"
)

// mediaTier 从接口返回的 JSON 字符串中选择实际分辨率对应档位，忽略大小写但拒绝歧义。
func mediaTier[T any](raw, resolution string, hdrFallback bool) (T, bool) {
	var empty T
	var data map[string]T
	if resolution == "" || common.UnmarshalJsonStr(raw, &data) != nil {
		return empty, false
	}
	tiers := make(map[string]T, len(data))
	for key, value := range data {
		key = strings.ToLower(strings.TrimSpace(key))
		if _, exists := tiers[key]; exists {
			return empty, false
		}
		tiers[key] = value
	}
	tier, found := tiers[resolution]
	if !found && hdrFallback && resolution == "4k-hdr" {
		tier, found = tiers["4k"]
	}
	return tier, found
}

// mediaQuota 根据快照及实际结算用量计算折后额度。线上查询函数依赖全局设置或数据库，
// 这里只复用档位类型与纯计算函数，按 billing_setting 和 service/task_billing.go 的顺序换算。
func (r modelRate) mediaQuota(m pricingModel, perUnit, group, discount float64) (int, string, string) {
	// 步骤1、Seedream 按两侧张数分别计价，先取整再应用模型折扣。
	if r.Mode == billing_setting.BillingModeSeedream {
		var cfg billing_setting.SeedreamConfig
		if m.Kind != "image" || m.InputQuantity == nil || m.Quantity == nil ||
			common.UnmarshalJsonStr(r.Seedream, &cfg) != nil || !(cfg.InputImagePrice >= 0 && cfg.InputImagePrice <= 1e9) ||
			!(cfg.OutputImagePrice > 0 && cfg.OutputImagePrice <= 1e9) {
			return 0, "", "Seedream 缺少有效按张单价或输入、输出张数"
		}
		in := decimal.NewFromFloat(*m.InputQuantity).Mul(decimal.NewFromFloat(cfg.InputImagePrice))
		out := decimal.NewFromFloat(*m.Quantity).Mul(decimal.NewFromFloat(cfg.OutputImagePrice))
		quota, clamp := common.QuotaFromDecimalChecked(in.Add(out).Mul(decimal.NewFromFloat(perUnit)).Mul(decimal.NewFromFloat(group)))
		if clamp != nil {
			return 0, "", "Seedream 结算额度越界"
		}
		rule := fmt.Sprintf("Seedream 输入 %g × %g，输出 %g × %g 单位/张", *m.InputQuantity, cfg.InputImagePrice, *m.Quantity, cfg.OutputImagePrice)
		return common.ApplyModelDiscount(quota, discount), rule, ""
	}

	// 步骤2、视频按响应分辨率结算，缺档时不使用预扣阶段的最高档价格。
	if m.Kind != "video" || m.Resolution == "" {
		return 0, "", "缺少实际视频分辨率 resolution"
	}
	var base float64
	var rule string
	switch r.Mode {
	case billing_setting.BillingModeSeedance:
		tier, ok := mediaTier[billing_setting.SeedanceResolutionPrice](r.Seedance, m.Resolution, false)
		if !ok || m.HasVideo == nil || m.TotalTokens == nil || *m.TotalTokens <= 0 || m.Quantity != nil || m.InputQuantity != nil {
			return 0, "", "Seedance 需要匹配档位、has_video 与结算 total_tokens"
		}
		price, variant := tier.WithoutVideo, "无视频输入"
		if *m.HasVideo {
			price, variant = tier.WithVideo, "含视频输入"
		}
		if !(price > 0 && price <= 1e9) {
			return 0, "", "Seedance 指定档位单价无效"
		}
		base = float64(*m.TotalTokens) * (price / 2)
		rule = fmt.Sprintf("Seedance %s %s，%d Token × 档价 %g ÷ 2", m.Resolution, variant, *m.TotalTokens, price)
	case billing_setting.BillingModeWan:
		price, ok := mediaTier[float64](r.Wan, m.Resolution, false)
		if !ok || !(price > 0 && price <= 1e9) || m.Quantity == nil || m.InputQuantity != nil || m.TotalTokens != nil || m.HasVideo != nil {
			return 0, "", "Wan 需要有效档价和实际秒数 quantity"
		}
		base = *m.Quantity * price * perUnit
		rule = fmt.Sprintf("Wan %s，%g 秒 × %g 单位/秒", m.Resolution, *m.Quantity, price)
	case billing_setting.BillingModeHappyWan:
		tier, ok := mediaTier[billing_setting.HappyWanTierPrice](r.HappyWan, m.Resolution, true)
		if !ok || !(tier.Output > 0 && tier.Output <= 1e9 && tier.Input >= 0 && tier.Input <= 1e9) ||
			m.InputQuantity == nil || m.Quantity == nil || m.TotalTokens != nil || m.HasVideo != nil {
			return 0, "", "HappyWan 需要有效档价及输入、输出视频秒数"
		}
		in, out := service.ResolveHappyWanSeconds(&relaycommon.TaskInfo{InputDuration: *m.InputQuantity, OutputDuration: *m.Quantity})
		base = (in*tier.Input + out*tier.Output) * perUnit
		rule = fmt.Sprintf("HappyWan %s，输入 %g × %g，输出 %g × %g 单位/秒", m.Resolution, in, tier.Input, out, tier.Output)
	}
	// 步骤3、异步任务将折扣作为乘数一次性截断，无法确定最终结算时保留缺失原因。
	quota, clamp := common.QuotaFromFloatChecked(base * group * discount)
	if clamp != nil || quota <= 0 && group != 0 {
		return 0, "", "视频结算额度越界或需核对预扣额"
	}
	return quota, rule, ""
}
