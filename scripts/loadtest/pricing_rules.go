package main

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/shopspring/decimal"
)

// manualPrice 直接使用客户含折扣的成交价，返回人民币金额、计价依据和缺失原因。
func (m pricingModel) manualPrice() (float64, string, string) {
	if m.Unit == "tokens" {
		if m.Input == nil || m.Output == nil || *m.Input == 0 && *m.Output == 0 || m.InputCNY == nil || m.OutputCNY == nil {
			return 0, "", "需提供输入和输出 Token 用量及每百万 Token 人民币单价"
		}
		rule := fmt.Sprintf("输入 %d × %g，输出 %d × %g（元/百万 Token）", *m.Input, *m.InputCNY, *m.Output, *m.OutputCNY)
		input := float64(*m.Input) * *m.InputCNY
		output := float64(*m.Output) * *m.OutputCNY
		return (input + output) / 1e6, rule, ""
	}
	if m.UnitCNY == nil {
		return 0, "", "缺少 unit_cny"
	}
	if m.Unit == "call" {
		return *m.UnitCNY, fmt.Sprintf("%g 元/次", *m.UnitCNY), ""
	}
	if m.Quantity == nil {
		return 0, "", "按量或按秒计费缺少 quantity"
	}
	unit := "单位"
	if m.Unit == "second" {
		unit = "秒"
	}
	return *m.Quantity * *m.UnitCNY, fmt.Sprintf("%g %s × %g 元/%s", *m.Quantity, unit, *m.UnitCNY, unit), ""
}

var contextualExpr = regexp.MustCompile(`\b(header|param|hour|minute|weekday|day|month|now)\b|\|\|\|`)

// settle 按项目成功结算规则返回折后额度和说明。遇到无法还原的参数或饱和时放弃报价。
func (r modelRate) settle(m pricingModel, perUnit, group, discount float64) (int, string, string) {
	// 步骤1、专用计费模式优先，不把未知规则回退为普通倍率或按次价格。
	var quota int
	var clamp *common.QuotaClamp
	var rule string
	if (m.Kind == "text" || m.Kind == "sse") && *m.Input == 0 && *m.Output == 0 {
		return 0, "", "缺少有效 Token 用量"
	}
	switch r.Mode {
	case billing_setting.BillingModeSeedream, billing_setting.BillingModeSeedance, billing_setting.BillingModeWan, billing_setting.BillingModeHappyWan:
		return r.mediaQuota(m, perUnit, group, discount)
	case billing_setting.BillingModeTieredExpr:
		expr := strings.TrimSpace(r.Expression)
		if (m.Kind != "text" && m.Kind != "sse") || expr == "" || len(expr) > 8192 || contextualExpr.MatchString(expr) {
			return 0, "", "缺少可离线复算的文本阶梯表达式或请求上下文"
		}
		params := billingexpr.TokenParams{P: float64(*m.Input), C: float64(*m.Output), Len: float64(*m.Input)}
		snap := billingexpr.BillingSnapshot{
			ExprString: expr, ExprVersion: billingexpr.ExprVersion(expr), ExprHash: billingexpr.ExprHashString(expr),
			GroupRatio: group, QuotaPerUnit: perUnit,
		}
		result, err := billingexpr.ComputeTieredQuota(&snap, params)
		if err != nil || !(result.ActualQuotaBeforeGroup >= 0) {
			return 0, "", "阶梯表达式无法计算"
		}
		quota, clamp = result.ActualQuotaAfterGroup, result.Clamp
		rule = fmt.Sprintf("阶梯表达式，输入 %d、输出 %d Token", *m.Input, *m.Output)
	case "", billing_setting.BillingModeRatio:
		// 步骤2、按次模型在图片通道乘张数，在 Sora 通道按秒计算，其他视频适配器不能套用 Sora。
		if m.InputQuantity != nil || m.HasVideo != nil || m.TotalTokens != nil || m.Resolution != "" {
			return 0, "", "快照缺少指定规格的专用计费模式"
		}
		if r.QuotaType == nil {
			return 0, "", "缺少 quota_type"
		}
		switch *r.QuotaType {
		case 1:
			if r.Price == nil || !(*r.Price >= 0 && *r.Price <= 1e9) {
				return 0, "", "缺少有效按次价格"
			}
			if m.Kind == "video" {
				if m.Name != "sora-2" || m.Quantity == nil {
					return 0, "", "视频需明确适配器计价方式和时长，可填写手工成交价"
				}
				base, overflow := common.QuotaFromFloatChecked(*r.Price * perUnit * group)
				if overflow != nil {
					return 0, "", "视频基础额度超出结算上限"
				}
				quota, clamp = common.QuotaFromFloatChecked(float64(base) * (*m.Quantity * discount))
				rule = fmt.Sprintf("720×1280，%g 秒 × %g 单位/秒", *m.Quantity, *r.Price)
				discount = 1 // 任务折扣与秒数同乘后截断，不再二次打折。
				break
			}
			n := 1.0
			if m.Kind == "image" && m.Quantity != nil {
				n = *m.Quantity
			}
			rule = fmt.Sprintf("%g 单位/次", *r.Price)
			if m.Kind == "image" {
				rule = fmt.Sprintf("标准规格，%g 张 × %g 单位/张", n, *r.Price)
			}
			value := decimal.NewFromFloat(*r.Price).Mul(decimal.NewFromFloat(perUnit)).Mul(decimal.NewFromFloat(group)).Mul(decimal.NewFromFloat(n))
			quota, clamp = common.QuotaFromDecimalChecked(value)
		case 0:
			// 步骤3、纯文本和语音合成按结算用量计算，不把 SSE 帧数或音频字节数另计一次。
			if r.Ratio == nil || !(*r.Ratio >= 0 && *r.Ratio <= 1e9) {
				return 0, "", "缺少有效模型倍率"
			}
			var tokens decimal.Decimal
			switch m.Kind {
			case "text", "sse":
				if r.Completion == nil || !(*r.Completion >= 0 && *r.Completion <= 1e9) {
					return 0, "", "缺少有效输出倍率"
				}
				tokens = decimal.NewFromInt(int64(*m.Input)).Add(decimal.NewFromInt(int64(*m.Output)).Mul(decimal.NewFromFloat(*r.Completion)))
				rule = fmt.Sprintf("（输入 %d + 输出 %d × %g）× 模型倍率 %g", *m.Input, *m.Output, *r.Completion, *r.Ratio)
			case "audio":
				if m.Name != "tts-1" || m.Input == nil || *m.Input == 0 || r.AudioCompletion != nil && *r.AudioCompletion != 0 {
					return 0, "", "缺少可确认的语音计量方式或字符数"
				}
				tokens = decimal.NewFromInt(int64(*m.Input))
				rule = fmt.Sprintf("%d 字符 × 模型倍率 %g", *m.Input, *r.Ratio)
			default:
				return 0, "", "该媒体模型需明确结算用量和计费单位"
			}
			value := tokens.Mul(decimal.NewFromFloat(*r.Ratio)).Mul(decimal.NewFromFloat(group))
			quota, clamp = common.QuotaFromDecimalChecked(value)
			if *r.Ratio > 0 && group > 0 && quota == 0 {
				quota = 1
			}
		default:
			return 0, "", "无法识别 quota_type"
		}
	default:
		return 0, "", "该专用计费模式尚无完整报价依据，可填写手工成交价"
	}
	// 步骤4、先按网关规则取整，再应用个人或公开模型折扣，异常额度不参与规划。
	if clamp != nil || quota < 0 {
		return 0, "", "单笔额度越界"
	}
	return common.ApplyModelDiscount(quota, discount), rule, ""
}
