package service

import (
	"context"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"time"
)

// StartCommerce 在启动时恢复待办。迁移或补偿失败不阻断既有创作和登录。
func StartCommerce() {
	if err := model.InitCommerce(); err != nil {
		common.SysError("commerce unavailable: " + err.Error())
		return
	}
	common.SysLog("commerce initialized, real payment channels disabled")
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for ; ; <-ticker.C {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			if err := model.RunMembership(ctx); err != nil {
				common.SysError("membership recovery: " + err.Error())
			}
			if err := model.RunCommerce(ctx); err != nil {
				common.SysError("payment recovery: " + err.Error())
			}
			cancel()
		}
	}()
}

// ShopAction 区分管理命令与本人购买，返回最小回执，历史详情另由权限查询接口提供。
func ShopAction(ctx context.Context, uid int, admin bool, action string, in model.ShopCommand) (receipt ShopReceipt, err error) {
	actor := &model.User{Id: uid}
	if admin && (action == "policy" || action == "save" || action == "on" || action == "off") {
		var p model.Product
		p, err = model.SaveShop(ctx, actor, action, in)
		return ShopReceipt{ID: p.ID, Revision: p.Revision, Status: p.Status}, err
	}
	var o model.PaymentOrder
	if admin {
		o, err = model.ManageOrder(ctx, actor, action, in)
	} else {
		switch action {
		case "buy":
			o, err = model.BuyProduct(ctx, uid, in)
		case "pay":
			o, err = model.PayOrder(ctx, uid, in)
		case "query":
			o, err = model.QueryPayment(ctx, uid, in)
		case "refund":
			var f model.PaymentRefund
			f, err = model.ApplyRefund(ctx, uid, in)
			return ShopReceipt{ID: f.ID, Status: f.Status, Amount: f.Amount}, err
		default:
			return receipt, model.ErrOperation
		}
	}
	return ShopReceipt{ID: o.ID, ProductID: o.ProductID, Revision: o.Revision, Status: o.Status, Amount: o.Amount, Issue: o.Issue}, err
}

// ShopReceipt 返回业务凭据，不暴露定向名单及渠道签名信息。
type ShopReceipt struct {
	ProductID        int64 `json:",string"`
	ID               int64 `json:",string"`
	Revision, Amount int64
	Status, Issue    string
}
