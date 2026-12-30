package model

import (
	"math/big"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// canvasSalePrice 同时描述渠道收款分和可选的十进制元价。没有元价的历史商品按整数分精确还原。
type canvasSalePrice struct {
	Cents int64
	Yuan  string
}

// canvasPaymentCents 只在对接支付或展示时按分四舍五入，不经过浮点数。超出安全范围时拒绝收款。
func canvasPaymentCents(amount *big.Rat) int64 {
	if amount.Sign() <= 0 {
		return 0
	}
	cents, err := strconv.ParseInt(new(big.Rat).Mul(amount, big.NewRat(100, 1)).FloatString(0), 10, 64)
	if err != nil || !validLimits(cents) {
		return 0
	}
	return cents
}

// amount 校验原始元价和对应收款分的一致性，非法价格不能参与锁价或履约。
func (p canvasSalePrice) amount() *big.Rat {
	if p.Cents < 0 || !validLimits(p.Cents) {
		return nil
	}
	if p.Yuan == "" {
		return big.NewRat(p.Cents, 100)
	}
	whole, fraction, _ := strings.Cut(p.Yuan, ".")
	if len(whole) > 14 || len(fraction) > 8 {
		return nil
	}
	value, err := canvasMoney(p.Yuan, false)
	if err != nil || (p.Cents == 0 && value.Sign() != 0) || canvasPaymentCents(value) != p.Cents {
		return nil
	}
	return value
}

// MarshalJSON 保持整数分锁价原格式，只有高精度商品才在原锁价快照中保存完整价格。
func (p canvasSalePrice) MarshalJSON() ([]byte, error) {
	if p.Yuan == "" {
		return common.Marshal(p.Cents)
	}
	type storedPrice canvasSalePrice
	return common.Marshal(storedPrice(p))
}

// UnmarshalJSON 兼容旧订单的整数分锁价，损坏的锁价不得回退至新目录价格。
func (p *canvasSalePrice) UnmarshalJSON(raw []byte) error {
	type storedPrice canvasSalePrice
	var price storedPrice
	if len(raw) > 0 && raw[0] == '{' {
		if err := common.Unmarshal(raw, &price); err != nil {
			return err
		}
	} else if err := common.Unmarshal(raw, &price.Cents); err != nil {
		return err
	}
	*p = canvasSalePrice(price)
	if p.amount() == nil {
		return ErrPointConflict
	}
	return nil
}

// salePrice 返回同一笔商品的原始金额和渠道分价，供订单、批次及锁价共同使用。
func (p CanvasProduct) salePrice() canvasSalePrice {
	return canvasSalePrice{Cents: p.PriceCents, Yuan: p.PriceYuan}
}

// setBatchPrice 首次发放和后续期次共用原始售价与总积分。不可整分表示的单价用规范分数入账。
func (p CanvasOffer) setBatchPrice(cmd *PointCommand) error {
	amount := p.salePrice().amount()
	if amount == nil || p.TotalPoints <= 0 || !validLimits(p.TotalPoints) || cmd.Amount > p.TotalPoints {
		return ErrPointConflict
	}
	// 旧充值卡订单按支付分价展示并锁定单价，履约时仍使用同一分价。新报价按商品原始元价换算。
	useCents := p.PriceYuan == ""
	if p.Kind == "pack" && !useCents {
		centUnit := new(big.Rat).Quo(big.NewRat(p.PriceCents, 100), big.NewRat(p.TotalPoints, 1))
		useCents = p.ExactUnitPrice == "" || p.ExactUnitPrice == centUnit.FloatString(8)
	}
	if useCents {
		cmd.PriceCents, cmd.PricePoints = p.PriceCents, p.TotalPoints
	} else {
		cmd.PriceRatio = canvasBatchRatio(amount, p.TotalPoints)
	}
	return nil
}

// canvasBatchRatio 账本在发放时锁定八位单价，兼容历史订单的分数格式。极小正值保留原比值，到账八位价仍为零。
func canvasBatchRatio(amount *big.Rat, points int64) string {
	exact := new(big.Rat).Quo(amount, big.NewRat(points, 1))
	unit, _ := new(big.Rat).SetString(exact.FloatString(8))
	if unit.Sign() == 0 {
		return exact.RatString()
	}
	return unit.RatString()
}
