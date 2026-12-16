package model

import (
	"regexp"
	"slices"
)

var voicePattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_-]{0,59}$")

// validCanvasPricing 将画布专用配置限定在画布价目，避免改变历史业务的计费行为。
func (p ModelPrice) validCanvasPricing() bool {
	if p.Business != "canvas" {
		return p.CanvasMode == "" && p.InputLimit == 0 && p.InputPrice == 0
	}
	if p.CanvasMode != "" && !(p.Capability == "video" && p.CanvasMode == "i2v" || p.Capability == "image" && slices.Contains([]string{"img2img", "edit", "expand"}, p.CanvasMode)) {
		return false
	}
	if p.Capability == "text" && p.Unit == "token" {
		return p.InputLimit > 0 && p.InputPrice > 0
	}
	return p.InputLimit == 0 && p.InputPrice == 0
}

// tokenPoints 输入和输出分列按千 Token 报价，合并后仅向上取整一次。限幅先于乘法。
func (p ModelPrice) tokenPoints(input, output int64) (int64, error) {
	if p.Business != "canvas" || p.Capability != "text" || p.Unit != "token" ||
		input < 1 || output < 1 || input > p.InputLimit || output > p.Maximum ||
		p.InputLimit > 1000000 || p.Maximum > 131072 || !validLimits(p.Minimum) ||
		min(p.InputPrice, p.Price) < 1 || max(p.InputPrice, p.Price) > 9000000000 {
		return 0, ErrBilling
	}
	points := (p.InputPrice*input + p.Price*output + 999) / 1000
	return max(points, p.Minimum), nil
}

// tokenSettlement 仅从冻结快照和可信计量计算。超出预估或无用量进入对账，禁止追加扣款。
func (o ConsumeOrder) tokenSettlement() (int64, error) {
	amount, err := o.Terms.Data.tokenPoints(o.InputTokens, o.OutputTokens)
	if err != nil || o.OutputTokens > o.Quantity {
		return 0, ErrBilling
	}
	if amount < 1 || amount > o.Points {
		return 0, ErrBilling
	}
	return amount, nil
}
