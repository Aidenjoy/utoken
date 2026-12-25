package service

import (
	"context"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// RecoverCanvasTransactions 在现有创作执行器获租后补偿未完成的履约和视频查询。
// 只有支持签约代扣的渠道可执行续费；易支付保留通知履约和订单超时补偿。
func RecoverCanvasTransactions() {
	if !model.CanvasMembershipReady() {
		return
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := model.RecoverCanvasPayments(ctx); err != nil {
			common.SysError("canvas payment recovery: " + err.Error())
		}
		cancel()

		ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
		if err := model.RecoverCanvasMemberships(ctx); err != nil {
			common.SysError("canvas membership recovery: " + err.Error())
		}
		cancel()

		ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
		if err := CanvasEpayStore(ctx).RecoverSubscriptions(ctx); err != nil {
			common.SysError("canvas subscription recovery: " + err.Error())
		}
		cancel()
		ctx, cancel = context.WithTimeout(context.Background(), 45*time.Second)
		if err := RecoverCanvasVideos(ctx); err != nil {
			common.SysError("canvas video recovery: " + err.Error())
		}
		cancel()
		<-ticker.C
	}
}
