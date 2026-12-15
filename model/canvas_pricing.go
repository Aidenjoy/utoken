package model

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
)

var voicePattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_-]{0,59}$")

// validCanvasPricing 将画布专用配置限定在画布价目，避免改变历史业务的计费行为。
func (p ModelPrice) validCanvasPricing() bool {
	if p.Business != "canvas" {
		return p.CanvasMode == "" && !p.LimitCharge && !p.LimitDaily && !p.AllowFree && !p.Promote &&
			!p.LevelDiscount && !p.RestrictSources && p.InputLimit == 0 && p.InputPrice == 0 &&
			p.InputCost == 0 && p.MaxCharge == 0 && p.UserDaily == 0 && p.FreeDaily == 0 &&
			p.PromoStart == 0 && p.PromoEnd == 0 && p.PromoPrice == 0 && p.PromoInputPrice == 0 &&
			p.Level == "" && p.LevelRate == 0 && len(p.Sources.Data) == 0
	}
	if p.CanvasMode != "" && !(p.Capability == "video" && p.CanvasMode == "i2v" || p.Capability == "image" && slices.Contains([]string{"img2img", "edit", "expand"}, p.CanvasMode)) {
		return false
	}
	if !validLimits(p.InputLimit, p.InputPrice, p.InputCost, p.Price, p.Minimum, p.Cost, p.MaxCharge, p.UserDaily, p.FreeDaily, p.PromoStart, p.PromoEnd, p.PromoPrice, p.PromoInputPrice) ||
		p.LimitCharge && p.MaxCharge == 0 || p.LimitDaily && p.UserDaily == 0 || p.AllowFree && p.FreeDaily == 0 {
		return false
	}
	if len(p.Level) > 64 || strings.TrimSpace(p.Level) != p.Level || p.LevelDiscount && (p.Level == "" || p.LevelRate < 1 || p.LevelRate > 10000) {
		return false
	}
	if len(p.Sources.Data) > 7 || p.RestrictSources && len(p.Sources.Data) == 0 {
		return false
	}
	for _, source := range p.Sources.Data {
		if !slices.Contains([]string{"member", "bonus", "activity", "manual", "voucher", "purchase", "legacy"}, source) {
			return false
		}
	}
	if p.Promote && (p.PromoStart <= 0 || p.PromoEnd <= p.PromoStart || p.PromoEnd > 253402300799 || p.PromoPrice <= 0 || p.PromoPrice > p.Price) {
		return false
	}
	if p.Capability == "text" && p.Unit == "token" {
		return !p.Promote || p.PromoInputPrice > 0 && p.PromoInputPrice <= p.InputPrice
	}
	return p.InputLimit == 0 && p.InputPrice == 0 && p.InputCost == 0 && p.PromoInputPrice == 0
}

// tokenCost 输入和输出分列按千 Token 报价，合并后仅向上取整一次。限幅先于乘法。
func (p ModelPrice) tokenCost(input, output int64) (int64, int64, error) {
	if p.Business != "canvas" || p.Capability != "text" || p.Unit != "token" ||
		input < 1 || output < 1 || input > p.InputLimit || output > p.Maximum ||
		p.InputLimit > 1000000 || p.Maximum > 131072 || !validLimits(p.Minimum) ||
		min(p.InputPrice, p.Price, p.InputCost, p.Cost) < 1 || max(p.InputPrice, p.Price, p.InputCost, p.Cost) > 9000000000 {
		return 0, 0, ErrBilling
	}
	points := (p.InputPrice*input + p.Price*output + 999) / 1000
	cost := (p.InputCost*input + p.Cost*output + 999) / 1000
	return max(points, p.Minimum), cost, nil
}

// priced 返回当前订单锁定的有效单价，采购成本不跟随营销折扣变化。
func (p ModelPrice) priced(promotion bool) ModelPrice {
	if promotion {
		p.Price, p.InputPrice = p.PromoPrice, p.PromoInputPrice
	}
	return p
}

// discounted 先拆分再乘以万分比，避免大额溢出；无会员时保留标准价。
func discounted(points int64, rate int) int64 {
	if rate == 0 {
		return points
	}
	return points/10000*int64(rate) + (points%10000*int64(rate)+9999)/10000
}

// trialAvailable 按北京时间、用户与模型共享免费次数，未完成的冻结任务同样占位。
func (p ModelPrice) trialAvailable(tx *gorm.DB, uid int, now time.Time) (bool, error) {
	if !p.AllowFree {
		return false, nil
	}
	var used int64
	err := tx.Model(&ConsumeOrder{}).Where("user_id=? AND day=? AND model=? AND is_free=? AND status<>?", uid, now.In(billingZone).Format("2006-01-02"), p.Model, true, "refunded").Count(&used).Error
	return used < p.FreeDaily, err
}

// tokenSettlement 仅从冻结快照和可信计量计算。超出预估或无用量进入对账，禁止追加扣款。
func (o ConsumeOrder) tokenSettlement() (int64, error) {
	p := o.Terms.Data.priced(o.Promotion)
	amount, _, err := p.tokenCost(o.InputTokens, o.OutputTokens)
	if err != nil || o.OutputTokens > o.Quantity || o.Member.Data.Rate < 0 || o.Member.Data.Rate > 10000 {
		return 0, ErrBilling
	}
	if o.Free && o.Points == 0 {
		return 0, nil
	}
	amount = max(discounted(amount, o.Member.Data.Rate), p.Minimum)
	if amount < 1 || amount > o.Points {
		return 0, ErrBilling
	}
	return amount, nil
}
