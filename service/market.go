package service

import (
	"context"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// StartMarket 独立唤醒持久化的执行核验。失败留待重试，不参与模型执行和结算。
func StartMarket() {
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			if err := model.RunMarket(ctx); err != nil {
				common.SysError("market execution verification deferred")
			}
			cancel()
		}
	}()
}
