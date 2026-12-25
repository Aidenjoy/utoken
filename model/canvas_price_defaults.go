package model

import "strings"

// defaultCanvasPricing 逐项保留需求原表 116、119，分辨率展开为独立可编辑项。
// 空基准不计作零价。含视频输入与无视频输入是互斥的两种 token 计量。
func defaultCanvasPricing() CanvasPricing {
	price := func(value string) *string { return &value }
	p := CanvasPricing{FreeUnitPrice: "0.032", Items: []CanvasPrice{
		{Model: "doubao-seedance-2.0-fast", Spec: "480p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("37"), VideoWithInput: price("22")},
		{Model: "doubao-seedance-2.0-fast", Spec: "720p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("37"), VideoWithInput: price("22")},
		{Model: "doubao-seedance-2.0-mini", Spec: "480p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("23"), VideoWithInput: price("14")},
		{Model: "doubao-seedance-2.0-mini", Spec: "720p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("23"), VideoWithInput: price("14")},
		{Model: "dreamina-seedance-2.5", Spec: "480p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("70"), VideoWithInput: price("42")},
		{Model: "dreamina-seedance-2.5", Spec: "720p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("70"), VideoWithInput: price("42")},
		{Model: "dreamina-seedance-2.5", Spec: "1080p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("77"), VideoWithInput: price("46")},
		{Model: "dreamina-seedance-2.5-flash", Spec: "480p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("46"), VideoWithInput: price("28")},
		{Model: "dreamina-seedance-2.5-flash", Spec: "720p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("46"), VideoWithInput: price("28")},
		{Model: "dreamina-seedance-2.0", Spec: "480p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("46"), VideoWithInput: price("28")},
		{Model: "dreamina-seedance-2.0", Spec: "720p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("46"), VideoWithInput: price("28")},
		{Model: "dreamina-seedance-2.0", Spec: "1080p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("51"), VideoWithInput: price("31")},
		{Model: "dreamina-seedance-2.0", Spec: "4k", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("26"), VideoWithInput: price("16")},
		{Model: "dreamina-seedance-2.0-fast", Spec: "480p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("37"), VideoWithInput: price("22")},
		{Model: "dreamina-seedance-2.0-fast", Spec: "720p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("37"), VideoWithInput: price("22")},
		{Model: "dreamina-seedance-2.0-mini", Spec: "480p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("23"), VideoWithInput: price("14")},
		{Model: "dreamina-seedance-2.0-mini", Spec: "720p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("23"), VideoWithInput: price("14")},
		{Model: "gemini-4-carbon", Spec: "", Unit: "million_tokens", Multiplier: "0.5", Input: price("29.2"), Output: price("146"), CacheRead: price("1.46")},
		{Model: "gemini-4-hydrogen", Spec: "", Unit: "million_tokens", Multiplier: "0.5", Input: price("10.95"), Output: price("54.75"), CacheRead: price("0.5475")},
		{Model: "gemini-4-neon", Spec: "", Unit: "million_tokens", Multiplier: "0.5", Input: price("21.9"), Output: price("109.5"), CacheRead: price("1.095")},
		{Model: "gemini-3.1-flash-image", Spec: "", Unit: "million_tokens", Multiplier: "1", Input: price("3.65"), Output: price("438"), CacheRead: price("102.2")},
		{Model: "gemini-3-pro-image", Spec: "", Unit: "million_tokens", Multiplier: "1", Input: price("14.6"), Output: price("876"), CacheRead: price("102.2")},
		{Model: "glm-5.4", Spec: "", Unit: "million_tokens", Multiplier: "1", Input: price("8"), Output: price("28"), CacheRead: price("2")},
		{Model: "glm-5.3", Spec: "", Unit: "million_tokens", Multiplier: "1", Input: price("8"), Output: price("28"), CacheRead: price("2")},
		{Model: "gpt-6.3-astra", Spec: "", Unit: "million_tokens", Multiplier: "0.5", Input: price("58.4"), Output: price("292"), CacheRead: price("2.92"), CacheWrite: price("146")},
		{Model: "gpt-6.2-astra", Spec: "", Unit: "million_tokens", Multiplier: "0.5", Input: price("58.4"), Output: price("292"), CacheRead: price("2.92"), CacheWrite: price("146")},
		{Model: "gpt-6.2-sol", Spec: "", Unit: "million_tokens", Multiplier: "0.5", Input: price("14.6"), Output: price("73"), CacheRead: price("0.73"), CacheWrite: price("36.5")},
		{Model: "gpt-6.1-sol", Spec: "", Unit: "million_tokens", Multiplier: "0.5", Input: price("14.6"), Output: price("73"), CacheRead: price("0.73"), CacheWrite: price("36.5")},
		{Model: "gpt-6-astra", Spec: "", Unit: "million_tokens", Multiplier: "0.5", Input: price("73"), Output: price("365"), CacheRead: price("7.3"), CacheWrite: price("182.5")},
		{Model: "gpt-image-2.5-flare", Spec: "", Unit: "million_tokens", Multiplier: "1", Input: price("58.4"), Output: price("219"), CacheRead: price("14.6")},
		{Model: "gpt-image-2.5-sunburst", Spec: "", Unit: "million_tokens", Multiplier: "1", Input: price("58.4"), Output: price("219"), CacheRead: price("14.6")},
		{Model: "grok-4.7", Spec: "", Unit: "million_tokens", Multiplier: "0.4", Input: price("29.2"), Output: price("87.6"), CacheRead: price("7.3")},
		{Model: "grok-4.6", Spec: "", Unit: "million_tokens", Multiplier: "0.4", Input: price("29.2"), Output: price("87.6"), CacheRead: price("7.3")},
		{Model: "qwen4-max", Spec: "", Unit: "million_tokens", Multiplier: "1", Input: price("10"), Output: price("30"), CacheRead: price("0.5"), CacheWrite: price("20")},
		{Model: "qwen3.8-max", Spec: "", Unit: "million_tokens", Multiplier: "1", Input: price("12"), Output: price("36"), CacheRead: price("1.5"), CacheWrite: price("15")},
		{Model: "qwen3.8-flash", Spec: "", Unit: "million_tokens", Multiplier: "1", Input: price("0.8"), Output: price("2.7"), CacheRead: price("0.1"), CacheWrite: price("1.25")},
		{Model: "wan3.0-video", Spec: "480p", Unit: "second", Multiplier: "1", Output: price("0.3")},
		{Model: "wan3.0-video", Spec: "720p", Unit: "second", Multiplier: "1", Output: price("0.6")},
		{Model: "wan3.0-video", Spec: "1080p", Unit: "second", Multiplier: "1", Output: price("1.2")},
		{Model: "happywan", Spec: "480p", Unit: "second", Multiplier: "1", Input: price("0.3"), Output: price("0.3")},
		{Model: "happywan", Spec: "720p", Unit: "second", Multiplier: "1", Input: price("0.6"), Output: price("0.6")},
		{Model: "happywan", Spec: "1080p", Unit: "second", Multiplier: "1", Input: price("1.2"), Output: price("1.2")},
		{Model: "kimi-k3.1-pro", Spec: "", Unit: "million_tokens", Multiplier: "1", Input: price("13"), Output: price("68"), CacheRead: price("1.3"), CacheWrite: price("13")},
		{Model: "kimi-k3", Spec: "", Unit: "million_tokens", Multiplier: "1", Input: price("20"), Output: price("100"), CacheRead: price("2"), CacheWrite: price("20")},
		{Model: "MiniMax-M4", Spec: "", Unit: "million_tokens", Multiplier: "1", Input: price("5"), Output: price("20"), CacheRead: price("0.3")},
		{Model: "claude-opus-5-5", Spec: "", Unit: "million_tokens", Multiplier: "0.6", Input: price("29.2"), Output: price("146"), CacheRead: price("1.46"), CacheWrite: price("36.5")},
		{Model: "claude-sonnet-5-5", Spec: "", Unit: "million_tokens", Multiplier: "0.6", Input: price("14.6"), Output: price("73"), CacheRead: price("0.73"), CacheWrite: price("18.25")},
		{Model: "claude-fable-5-2", Spec: "", Unit: "million_tokens", Multiplier: "0.6", Input: price("58.4"), Output: price("292"), CacheRead: price("1.46"), CacheWrite: price("73")},
		{Model: "claude-fable-5-1", Spec: "", Unit: "million_tokens", Multiplier: "0.6", Input: price("73"), Output: price("365"), CacheRead: price("1.825"), CacheWrite: price("91.25")},
		{Model: "claude-opus-5", Spec: "", Unit: "million_tokens", Multiplier: "0.6", Input: price("36.5"), Output: price("182.5"), CacheRead: price("3.65"), CacheWrite: price("45.625")},
		{Model: "claude-sonnet-5", Spec: "", Unit: "million_tokens", Multiplier: "0.6", Input: price("14.6"), Output: price("73"), CacheRead: price("1.46"), CacheWrite: price("18.25")},
		{Model: "deepseek-v4.1-flash", Spec: "", Unit: "million_tokens", Multiplier: "1", Input: price("2"), Output: price("8"), CacheRead: price("0.04")},
		{Model: "doubao-seedream-5-5", Spec: "", Unit: "image", Multiplier: "1", Input: price("0.05"), Output: price("0.23")},
		{Model: "doubao-seedream-5-0-pro", Spec: "", Unit: "image", Multiplier: "1", Input: price("0.02"), Output: price("0.3")},
		{Model: "doubao-seedream-5-0-flash", Spec: "", Unit: "image", Multiplier: "1", Input: price("0"), Output: price("0.12")},
		{Model: "doubao-seedance-2.5", Spec: "480p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("70"), VideoWithInput: price("42")},
		{Model: "doubao-seedance-2.5", Spec: "720p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("70"), VideoWithInput: price("42")},
		{Model: "doubao-seedance-2.5", Spec: "1080p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("77"), VideoWithInput: price("46")},
		{Model: "doubao-seedance-2.5-flash", Spec: "480p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("46"), VideoWithInput: price("28")},
		{Model: "doubao-seedance-2.5-flash", Spec: "720p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("46"), VideoWithInput: price("28")},
		{Model: "doubao-seed-2.1-pro", Spec: "", Unit: "million_tokens", Multiplier: "1", Input: price("6"), Output: price("30"), CacheRead: price("1.2"), CacheWrite: price("0.017")},
		{Model: "doubao-seed-2.1-lite", Spec: "", Unit: "million_tokens", Multiplier: "1", Input: price("0.8"), Output: price("2.7"), CacheRead: price("0.16"), CacheWrite: price("0.017")},
		{Model: "doubao-seedance-2.0", Spec: "480p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("46"), VideoWithInput: price("28")},
		{Model: "doubao-seedance-2.0", Spec: "720p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("46"), VideoWithInput: price("28")},
		{Model: "doubao-seedance-2.0", Spec: "1080p", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("51"), VideoWithInput: price("31")},
		{Model: "doubao-seedance-2.0", Spec: "4k", Unit: "million_tokens", Multiplier: "1", VideoWithoutInput: price("26"), VideoWithInput: price("16")},
	}}
	for i := range p.Items {
		row := &p.Items[i]
		row.BillingMethod = "按量计费"
		row.Mode = row.pricingMode()
		tag := "语言模型"
		switch row.Mode {
		case "image":
			tag, row.BillingMethod = "图片模型", "按张计费"
		case "second", "second_io":
			tag, row.BillingMethod = "视频模型", "按秒计费"
		case "video_token":
			tag = "视频模型"
		case "token":
			if strings.Contains(row.Model, "image") {
				tag = "图片模型"
			}
		}
		row.Tags = []string{tag}
	}
	return p
}
