package service

import (
	"context"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// StartNotifications 定时器只负责唤醒，故障对登录、创作、支付和账本没有反向依赖。
func StartNotifications() {
	if err := model.InitNotifications(); err != nil {
		common.SysError("notification migration failed")
		return
	}
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			func() {
				defer func() {
					if recover() != nil {
						common.SysError("notification worker interrupted")
					}
				}()
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if err := model.RunNotifications(ctx); err != nil {
					common.SysError("notification scan failed")
				}
			}()
		}
	}()
}
